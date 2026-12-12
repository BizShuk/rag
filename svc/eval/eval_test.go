package eval

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bizshuk/rag/svc/retrieve"
)

type fake map[string][]retrieve.Evidence

func (f fake) Search(_ context.Context, q retrieve.Query) ([]retrieve.Evidence, error) {
	return f[q.Text], nil
}

func TestRun(t *testing.T) {
	other := retrieve.Evidence{Path: "other.md", Text: "x"}
	want := retrieve.Evidence{Path: "a.md", Text: "the answer", Score: .9}
	s := fake{
		"first":  {want},
		"second": {other, want},
		"sixth":  {other, other, other, other, other, want},
		"wrong":  {{Path: "a.md", Text: "same file, other passage"}},
		"leak":   {{Path: "secret.md"}},
	}
	c := func(q string) Case { return Case{Query: q, Path: "a.md", Contains: "answer"} }
	rep, err := Run(t.Context(), s, Golden{
		KB: "k", Roles: []string{"dev"},
		Answerable:   []Case{c("first"), c("second"), c("sixth"), c("wrong")},
		Unanswerable: []string{"nothing"},
		Forbidden:    []Case{{Query: "leak", Path: "secret.md"}, {Query: "safe", Path: "secret.md"}},
	})
	require.NoError(t, err)
	require.InDelta(t, 0.75, rep.RecallAll, 1e-9)
	require.InDelta(t, 0.5, rep.Recall5, 1e-9)
	require.InDelta(t, (1+0.5+1.0/6)/4, rep.MRR, 1e-9)
	require.Len(t, rep.Missed, 2)
	require.Equal(t, []string{"leak"}, rep.Leaks)
	require.Equal(t, []float32{0}, rep.NoAnswerScores)
}

func TestGoldenFileIsValid(t *testing.T) {
	g, err := Load("../../config/golden/workspace-docs.yaml")
	require.NoError(t, err)
	require.Len(t, g.Answerable, 60)
	require.Len(t, g.Unanswerable, 20)
	require.Len(t, g.Forbidden, 20)
}
