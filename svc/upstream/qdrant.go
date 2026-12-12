package upstream

import (
	"context"
	"fmt"

	"github.com/qdrant/go-client/qdrant"

	"github.com/bizshuk/rag/model"
)

const upsertBatch = 128

// Payload 欄位名稱.
const (
	fieldKB      = "kb_id"
	fieldRoles   = "allowed_roles"
	fieldDoc     = "doc_id"
	fieldParent  = "parent_id"
	fieldHeading = "heading"
	fieldPath    = "path"
	fieldText    = "text"
)

// Index 是 Qdrant 上的 Child 索引.
type Index struct {
	client     *qdrant.Client
	collection string
}

// Hit 是一個命中的 Child.
type Hit struct {
	ParentID string
	Path     string
	Heading  string
	Text     string
	Score    float32
}

func NewIndex(host string, port int, collection string) (*Index, error) {
	client, err := qdrant.NewClient(&qdrant.Config{Host: host, Port: port})
	if err != nil {
		return nil, fmt.Errorf("upstream.NewIndex: %w", err)
	}
	return &Index{client: client, collection: collection}, nil
}

func (x *Index) Close() error { return x.client.Close() }

// Ensure 建立 collection 與 payload index. 回傳 true 代表剛建立, 既有文件需要全部重寫.
// payload index 必須先於資料存在, 否則 HNSW 缺少過濾用的邊.
func (x *Index) Ensure(ctx context.Context, dim int) (created bool, err error) {
	exists, err := x.client.CollectionExists(ctx, x.collection)
	if err != nil {
		return false, fmt.Errorf("upstream.Ensure: %w", err)
	}
	if exists {
		return false, nil
	}
	err = x.client.CreateCollection(ctx, &qdrant.CreateCollection{
		CollectionName: x.collection,
		VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
			Size:     uint64(dim),
			Distance: qdrant.Distance_Cosine,
		}),
		HnswConfig: &qdrant.HnswConfigDiff{M: qdrant.PtrOf(uint64(16)), EfConstruct: qdrant.PtrOf(uint64(100))},
	})
	if err != nil {
		return false, fmt.Errorf("upstream.Ensure: %w", err)
	}
	for _, field := range []string{fieldKB, fieldRoles, fieldDoc} {
		req := &qdrant.CreateFieldIndexCollection{
			CollectionName: x.collection, FieldName: field, Wait: qdrant.PtrOf(true),
			FieldType: qdrant.FieldType_FieldTypeKeyword.Enum(),
		}
		if field == fieldKB {
			req.FieldIndexParams = qdrant.NewPayloadIndexParamsKeyword(&qdrant.KeywordIndexParams{IsTenant: qdrant.PtrOf(true)})
		}
		if _, err := x.client.CreateFieldIndex(ctx, req); err != nil {
			return false, fmt.Errorf("upstream.Ensure: index %s: %w", field, err)
		}
	}
	return true, nil
}

// Replace 寫入一份文件的所有 Child, 並刪除它已不存在的舊 Child.
func (x *Index) Replace(ctx context.Context, doc model.Document, children []model.Child) error {
	roles := make([]any, len(doc.AllowedRoles))
	for i, r := range doc.AllowedRoles {
		roles[i] = r
	}
	points := make([]*qdrant.PointStruct, len(children))
	keep := make([]*qdrant.PointId, len(children))
	for i, c := range children {
		keep[i] = qdrant.NewID(c.ID)
		points[i] = &qdrant.PointStruct{
			Id:      keep[i],
			Vectors: qdrant.NewVectorsDense(c.Vector),
			Payload: qdrant.NewValueMap(map[string]any{
				fieldKB: doc.KBID, fieldRoles: roles, fieldDoc: doc.ID, fieldParent: c.ParentID,
				fieldPath: doc.Path, fieldHeading: c.Heading, fieldText: c.Text,
			}),
		}
	}
	for start := 0; start < len(points); start += upsertBatch {
		_, err := x.client.Upsert(ctx, &qdrant.UpsertPoints{
			CollectionName: x.collection, Wait: qdrant.PtrOf(true),
			Points: points[start:min(start+upsertBatch, len(points))],
		})
		if err != nil {
			return fmt.Errorf("upstream.Replace %s: %w", doc.Path, err)
		}
	}
	stale := &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch(fieldDoc, doc.ID)}}
	if len(keep) > 0 {
		stale.MustNot = []*qdrant.Condition{qdrant.NewHasID(keep...)}
	}
	return x.deleteWhere(ctx, stale)
}

// SetRoles 只更新一份文件的權限, 不重寫向量.
func (x *Index) SetRoles(ctx context.Context, docID string, roles []string) error {
	values := make([]any, len(roles))
	for i, r := range roles {
		values[i] = r
	}
	_, err := x.client.SetPayload(ctx, &qdrant.SetPayloadPoints{
		CollectionName: x.collection, Wait: qdrant.PtrOf(true),
		Payload:        qdrant.NewValueMap(map[string]any{fieldRoles: values}),
		PointsSelector: qdrant.NewPointsSelectorFilter(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch(fieldDoc, docID)}}),
	})
	if err != nil {
		return fmt.Errorf("upstream.SetRoles: %w", err)
	}
	return nil
}

// DeleteDocument 刪除一份文件的所有 Child.
func (x *Index) DeleteDocument(ctx context.Context, docID string) error {
	return x.deleteWhere(ctx, &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch(fieldDoc, docID)}})
}

func (x *Index) deleteWhere(ctx context.Context, f *qdrant.Filter) error {
	_, err := x.client.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: x.collection, Wait: qdrant.PtrOf(true), Points: qdrant.NewPointsSelectorFilter(f),
	})
	if err != nil {
		return fmt.Errorf("upstream.delete: %w", err)
	}
	return nil
}

// Search 找出最相近的 Child. kbID 與 roles 是必要條件, roles 為空一律沒有結果.
func (x *Index) Search(ctx context.Context, kbID string, roles []string, vector []float32, limit int) ([]Hit, error) {
	if kbID == "" || len(roles) == 0 {
		return nil, nil
	}
	points, err := x.client.Query(ctx, &qdrant.QueryPoints{
		CollectionName: x.collection,
		Query:          qdrant.NewQueryDense(vector),
		Filter: &qdrant.Filter{Must: []*qdrant.Condition{
			qdrant.NewMatch(fieldKB, kbID), qdrant.NewMatchKeywords(fieldRoles, roles...),
		}},
		Limit:       qdrant.PtrOf(uint64(limit)),
		Params:      &qdrant.SearchParams{HnswEf: qdrant.PtrOf(uint64(128))},
		WithPayload: qdrant.NewWithPayload(true),
	})
	if err != nil {
		return nil, fmt.Errorf("upstream.Search: %w", err)
	}
	hits := make([]Hit, len(points))
	for i, p := range points {
		hits[i] = Hit{
			ParentID: p.Payload[fieldParent].GetStringValue(),
			Path:     p.Payload[fieldPath].GetStringValue(),
			Heading:  p.Payload[fieldHeading].GetStringValue(),
			Text:     p.Payload[fieldText].GetStringValue(),
			Score:    p.Score,
		}
	}
	return hits, nil
}

// Count 回傳一個知識庫的 Child 數.
func (x *Index) Count(ctx context.Context, kbID string) (uint64, error) {
	n, err := x.client.Count(ctx, &qdrant.CountPoints{
		CollectionName: x.collection, Exact: qdrant.PtrOf(true),
		Filter: &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch(fieldKB, kbID)}},
	})
	if err != nil {
		return 0, fmt.Errorf("upstream.Count: %w", err)
	}
	return n, nil
}
