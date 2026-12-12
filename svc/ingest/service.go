// Package ingest 把來源檔切成片段, 轉成向量, 寫入 MySQL 與 Qdrant.
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/bizshuk/rag/model"
)

type store interface {
	Document(ctx context.Context, id string) (model.Document, bool, error)
	DocumentIDs(ctx context.Context, kbID string) ([]string, error)
	SaveDocument(ctx context.Context, doc model.Document, parents []model.Parent) error
	UpdateRoles(ctx context.Context, doc model.Document) error
	DeleteDocument(ctx context.Context, id string) error
	Embeddings(ctx context.Context, hashes []string) (map[string][]float32, error)
	SaveEmbeddings(ctx context.Context, vectors map[string][]float32) error
}

type index interface {
	Replace(ctx context.Context, doc model.Document, children []model.Child) error
	SetRoles(ctx context.Context, docID string, roles []string) error
	DeleteDocument(ctx context.Context, docID string) error
}

type embedder interface {
	Model() string
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

type scanner interface{ Scan(content string) string }

// Service 攝取知識庫.
type Service struct {
	store    store
	index    index
	embedder embedder
	secrets  scanner
}

func New(st store, ix index, em embedder, sc scanner) *Service {
	return &Service{store: st, index: ix, embedder: em, secrets: sc}
}

// Report 是一次攝取的結果.
type Report struct {
	Scanned, Updated, Unchanged, RolesChanged, Deleted int
	Children, Embedded                                 int      // Embedded 是實際送去計算的片段數
	Quarantined                                        []string // "路徑 (規則)"
}

// Run 攝取一個知識庫. force 略過內容比對, 全部重寫 (向量仍走快取).
// 一份文件失敗就停止; 已完成的不受影響, 重跑會從失敗處繼續.
func (s *Service) Run(ctx context.Context, kb model.KB, force bool, progress func(done, total int)) (Report, error) {
	var rep Report
	if len(kb.DefaultRoles) == 0 {
		return rep, errors.New("ingest: default_roles 未設定")
	}
	sources, err := scan(kb)
	if err != nil {
		return rep, err
	}
	rep.Scanned = len(sources)
	seen := make(map[string]bool, len(sources))
	for i, src := range sources {
		id := hash(kb.ID, src.path)[:32]
		seen[id] = true
		if err := s.document(ctx, kb, id, src, force, &rep); err != nil {
			return rep, fmt.Errorf("ingest %s: %w", src.path, err)
		}
		progress(i+1, len(sources))
	}
	return rep, s.prune(ctx, kb.ID, seen, &rep)
}

func (s *Service) document(ctx context.Context, kb model.KB, id string, src source, force bool, rep *Report) error {
	doc := model.Document{
		ID: id, KBID: kb.ID, Path: src.path, Status: model.DOC_INDEXED, UpdatedAt: time.Now().UTC(),
		ContentHash:  hash(CHUNK_VERSION, s.embedder.Model(), src.path, src.content),
		AllowedRoles: rolesFor(kb, src.path),
	}
	old, exists, err := s.store.Document(ctx, id)
	if err != nil {
		return err
	}
	if exists && !force && old.ContentHash == doc.ContentHash {
		if old.Status == model.DOC_QUARANTINED {
			rep.Quarantined = append(rep.Quarantined, old.Path+" ("+old.Reason+")")
			return nil
		}
		if slices.Equal(old.AllowedRoles, doc.AllowedRoles) {
			rep.Unchanged++
			return nil
		}
		if err := s.index.SetRoles(ctx, id, doc.AllowedRoles); err != nil {
			return err
		}
		rep.RolesChanged++
		return s.store.UpdateRoles(ctx, doc)
	}
	if reason := s.secrets.Scan(src.content); reason != "" {
		doc.Status, doc.Reason = model.DOC_QUARANTINED, reason
		rep.Quarantined = append(rep.Quarantined, src.path+" ("+reason+")")
		if err := s.index.DeleteDocument(ctx, id); err != nil {
			return err
		}
		return s.store.SaveDocument(ctx, doc, nil)
	}

	parents, children, texts := build(doc, src)
	embedded, err := s.embed(ctx, children, texts)
	if err != nil {
		return err
	}
	// 先寫索引, 最後才寫 MySQL 的 content_hash: 中途失敗時重跑會重做這一份.
	if err := s.index.Replace(ctx, doc, children); err != nil {
		return err
	}
	if err := s.store.SaveDocument(ctx, doc, parents); err != nil {
		return err
	}
	rep.Updated++
	rep.Children += len(children)
	rep.Embedded += embedded
	return nil
}

// build 切分文件. texts 是每個 Child 加上路徑與章節前綴後的 embedding 輸入.
func build(doc model.Document, src source) (parents []model.Parent, children []model.Child, texts []string) {
	for i, c := range ChunkMarkdown(src.content) {
		parent := model.Parent{ID: hash(doc.ID, strconv.Itoa(i), c.Heading, c.Text)[:32], DocID: doc.ID, Heading: c.Heading, Text: c.Text}
		parents = append(parents, parent)
		prefix := doc.Path
		if c.Heading != "" {
			prefix += HEADING_SEP + c.Heading
		}
		for j, text := range c.Children {
			children = append(children, model.Child{
				ID:       uuid.NewSHA1(uuid.NameSpaceOID, []byte(parent.ID+strconv.Itoa(j))).String(),
				ParentID: parent.ID, Heading: c.Heading, Text: text,
			})
			texts = append(texts, prefix+"\n"+text)
		}
	}
	return parents, children, texts
}

// embed 填入向量, 快取沒有的才計算. 回傳實際計算的數量.
func (s *Service) embed(ctx context.Context, children []model.Child, texts []string) (int, error) {
	keys := make([]string, len(texts))
	for i, t := range texts {
		keys[i] = hash(s.embedder.Model(), t)
	}
	vectors, err := s.store.Embeddings(ctx, keys)
	if err != nil {
		return 0, err
	}
	var missKeys, missTexts []string
	queued := map[string]bool{}
	for i, k := range keys {
		if _, ok := vectors[k]; !ok && !queued[k] {
			queued[k] = true
			missKeys, missTexts = append(missKeys, k), append(missTexts, texts[i])
		}
	}
	computed, err := s.embedder.Embed(ctx, missTexts)
	if err != nil {
		return 0, err
	}
	fresh := make(map[string][]float32, len(computed))
	for i, v := range computed {
		fresh[missKeys[i]], vectors[missKeys[i]] = v, v
	}
	if err := s.store.SaveEmbeddings(ctx, fresh); err != nil {
		return 0, err
	}
	for i := range children {
		children[i].Vector = vectors[keys[i]]
	}
	return len(computed), nil
}

// prune 刪除來源已不存在的文件. 先刪 MySQL, 檢索立即看不到它.
func (s *Service) prune(ctx context.Context, kbID string, seen map[string]bool, rep *Report) error {
	ids, err := s.store.DocumentIDs(ctx, kbID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if err := s.store.DeleteDocument(ctx, id); err != nil {
			return err
		}
		if err := s.index.DeleteDocument(ctx, id); err != nil {
			return err
		}
		rep.Deleted++
	}
	return nil
}

func hash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])
}
