package retrieve

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bizshuk/rag/model"
	"github.com/bizshuk/rag/svc/upstream"
)

type fake struct {
	hits    []upstream.Hit
	parents map[string]model.Parent
	docs    map[string]model.Document
}

func (f fake) Embed(context.Context, []string) ([][]float32, error) { return [][]float32{{1}}, nil }
func (f fake) Search(context.Context, string, []string, []float32, int) ([]upstream.Hit, error) {
	return f.hits, nil
}
func (f fake) Parents(context.Context, []string) (map[string]model.Parent, map[string]model.Document, error) {
	return f.parents, f.docs, nil
}

func TestSearchRechecksPermission(t *testing.T) {
	f := fake{
		hits: []upstream.Hit{{ParentID: "p1", Score: .9}, {ParentID: "p1", Score: .8}, {ParentID: "ops", Score: .7},
			{ParentID: "quarantined", Score: .6}, {ParentID: "otherkb", Score: .5}, {ParentID: "gone", Score: .4}},
		parents: map[string]model.Parent{"p1": {DocID: "d1"}, "ops": {DocID: "d2"}, "quarantined": {DocID: "d3"}, "otherkb": {DocID: "d4"}},
		docs: map[string]model.Document{
			"d1": {KBID: "k", Status: model.DOC_INDEXED, AllowedRoles: []string{"dev"}},
			"d2": {KBID: "k", Status: model.DOC_INDEXED, AllowedRoles: []string{"ops"}},
			"d3": {KBID: "k", Status: model.DOC_QUARANTINED, AllowedRoles: []string{"dev"}},
			"d4": {KBID: "x", Status: model.DOC_INDEXED, AllowedRoles: []string{"dev"}},
		},
	}
	got, err := New(f, f, f, 50).Search(t.Context(), Query{KB: "k", Text: "q", Roles: []string{"dev"}})
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "p1", got[0].ParentID)
	require.Equal(t, float32(.9), got[0].Score)
}
