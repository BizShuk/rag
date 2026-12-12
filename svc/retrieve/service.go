// Package retrieve 依呼叫者的權限, 找出回答問題所需的證據.
package retrieve

import (
	"context"
	"slices"

	"github.com/bizshuk/rag/model"
	"github.com/bizshuk/rag/svc/upstream"
)

type store interface {
	Parents(ctx context.Context, ids []string) (map[string]model.Parent, map[string]model.Document, error)
}

type index interface {
	Search(ctx context.Context, kbID string, roles []string, vector []float32, limit int) ([]upstream.Hit, error)
}

type embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// Service 執行檢索.
type Service struct {
	store      store
	index      index
	embedder   embedder
	candidates int
}

func New(st store, ix index, em embedder, candidates int) *Service {
	return &Service{store: st, index: ix, embedder: em, candidates: candidates}
}

// Query 是一次檢索的條件.
type Query struct {
	KB    string
	Text  string
	Roles []string
}

// Evidence 是一個可交給 LLM 的 Parent.
type Evidence struct {
	ParentID string
	Path     string
	Heading  string
	Text     string
	Score    float32 // 最佳 Child 的分數
}

// Search 回傳依分數排序的證據, 同一個 Parent 只出現一次.
func (s *Service) Search(ctx context.Context, q Query) ([]Evidence, error) {
	vectors, err := s.embedder.Embed(ctx, []string{q.Text})
	if err != nil {
		return nil, err
	}
	hits, err := s.index.Search(ctx, q.KB, q.Roles, vectors[0], s.candidates)
	if err != nil {
		return nil, err
	}
	var ids []string
	best := map[string]float32{}
	for _, h := range hits {
		if _, ok := best[h.ParentID]; !ok {
			best[h.ParentID] = h.Score
			ids = append(ids, h.ParentID)
		}
	}
	parents, docs, err := s.store.Parents(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []Evidence
	for _, id := range ids {
		parent, ok := parents[id]
		if !ok {
			continue // 索引還沒清掉的舊片段
		}
		doc := docs[parent.DocID]
		if !allowed(doc, q) {
			continue
		}
		out = append(out, Evidence{ParentID: id, Path: doc.Path, Heading: parent.Heading, Text: parent.Text, Score: best[id]})
	}
	return out, nil
}

// allowed 以 MySQL 的事實重驗權限: 索引可能落後.
func allowed(doc model.Document, q Query) bool {
	return doc.KBID == q.KB && doc.Status == model.DOC_INDEXED &&
		slices.ContainsFunc(q.Roles, func(r string) bool { return slices.Contains(doc.AllowedRoles, r) })
}
