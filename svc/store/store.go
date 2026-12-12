// Package store 是 MySQL 的唯一出入口.
package store

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bizshuk/rag/model"
)

const batchSize = 100

type Store struct{ db *gorm.DB }

func New(db *gorm.DB) *Store { return &Store{db: db} }

// Migrate 建立或更新三張表, 不寫入任何資料.
func (s *Store) Migrate(ctx context.Context) error {
	if err := s.db.WithContext(ctx).AutoMigrate(&model.Document{}, &model.Parent{}, &model.Embedding{}); err != nil {
		return fmt.Errorf("store.Migrate: %w", err)
	}
	return nil
}

// Document 依 id 讀一份文件; 不存在時 ok 為 false.
func (s *Store) Document(ctx context.Context, id string) (doc model.Document, ok bool, err error) {
	err = s.db.WithContext(ctx).First(&doc, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return doc, false, nil
	}
	if err != nil {
		return doc, false, fmt.Errorf("store.Document: %w", err)
	}
	return doc, true, nil
}

// DocumentIDs 列出一個知識庫的所有文件 id.
func (s *Store) DocumentIDs(ctx context.Context, kbID string) ([]string, error) {
	var ids []string
	if err := s.db.WithContext(ctx).Model(&model.Document{}).Where("kb_id = ?", kbID).Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("store.DocumentIDs: %w", err)
	}
	return ids, nil
}

// SaveDocument 在一個交易內寫入文件, 並以 parents 取代它原有的片段.
func (s *Store) SaveDocument(ctx context.Context, doc model.Document, parents []model.Parent) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ?", doc.ID).Delete(&model.Parent{}).Error; err != nil {
			return err
		}
		if len(parents) > 0 {
			if err := tx.CreateInBatches(parents, batchSize).Error; err != nil {
				return err
			}
		}
		return tx.Save(&doc).Error
	})
	if err != nil {
		return fmt.Errorf("store.SaveDocument %s: %w", doc.Path, err)
	}
	return nil
}

// UpdateRoles 只改一份文件的權限.
func (s *Store) UpdateRoles(ctx context.Context, doc model.Document) error {
	if err := s.db.WithContext(ctx).Save(&doc).Error; err != nil {
		return fmt.Errorf("store.UpdateRoles %s: %w", doc.Path, err)
	}
	return nil
}

// DeleteDocument 刪除文件與它的片段. 刪除後檢索立即看不到它, 即使向量索引還沒清.
func (s *Store) DeleteDocument(ctx context.Context, id string) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ?", id).Delete(&model.Parent{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.Document{}).Error
	})
	if err != nil {
		return fmt.Errorf("store.DeleteDocument: %w", err)
	}
	return nil
}

// Parents 依 id 讀出片段與它們的文件.
func (s *Store) Parents(ctx context.Context, ids []string) (map[string]model.Parent, map[string]model.Document, error) {
	parents, docs := map[string]model.Parent{}, map[string]model.Document{}
	if len(ids) == 0 {
		return parents, docs, nil
	}
	var rows []model.Parent
	if err := s.db.WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, nil, fmt.Errorf("store.Parents: %w", err)
	}
	var docIDs []string
	for _, p := range rows {
		parents[p.ID] = p
		docIDs = append(docIDs, p.DocID)
	}
	var docRows []model.Document
	if err := s.db.WithContext(ctx).Where("id IN ?", docIDs).Find(&docRows).Error; err != nil {
		return nil, nil, fmt.Errorf("store.Parents: %w", err)
	}
	for _, d := range docRows {
		docs[d.ID] = d
	}
	return parents, docs, nil
}

// Embeddings 讀出已快取的向量.
func (s *Store) Embeddings(ctx context.Context, hashes []string) (map[string][]float32, error) {
	out := make(map[string][]float32, len(hashes))
	for start := 0; start < len(hashes); start += batchSize {
		var rows []model.Embedding
		if err := s.db.WithContext(ctx).Where("hash IN ?", hashes[start:min(start+batchSize, len(hashes))]).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("store.Embeddings: %w", err)
		}
		for _, r := range rows {
			out[r.Hash] = decode(r.Vector)
		}
	}
	return out, nil
}

// SaveEmbeddings 寫入向量快取; 已存在的略過.
func (s *Store) SaveEmbeddings(ctx context.Context, vectors map[string][]float32) error {
	rows := make([]model.Embedding, 0, len(vectors))
	for hash, v := range vectors {
		rows = append(rows, model.Embedding{Hash: hash, Vector: encode(v)})
	}
	if len(rows) == 0 {
		return nil
	}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, batchSize).Error; err != nil {
		return fmt.Errorf("store.SaveEmbeddings: %w", err)
	}
	return nil
}

func encode(v []float32) []byte {
	out := make([]byte, 0, len(v)*4)
	for _, f := range v {
		out = binary.LittleEndian.AppendUint32(out, math.Float32bits(f))
	}
	return out
}

func decode(b []byte) []float32 {
	out := make([]float32, len(b)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return out
}
