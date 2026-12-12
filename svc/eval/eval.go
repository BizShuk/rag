// Package eval 以 golden set 量測檢索品質.
package eval

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/bizshuk/rag/svc/retrieve"
)

// Golden 是一份有標準答案的測試題.
type Golden struct {
	KB           string   `yaml:"kb"`
	Roles        []string `yaml:"roles"`
	Answerable   []Case   `yaml:"answerable"`
	Unanswerable []string `yaml:"unanswerable"`
	Forbidden    []Case   `yaml:"forbidden"` // roles 無權看到答案的題目
}

// Case 的 Path 與 Contains 都符合的 Parent 才算答案.
type Case struct {
	Query    string `yaml:"query"`
	Path     string `yaml:"path"`
	Contains string `yaml:"contains"`
}

func (c Case) matches(e retrieve.Evidence) bool {
	return e.Path == c.Path && strings.Contains(e.Text, c.Contains)
}

// Load 讀取並檢查 golden set.
func Load(path string) (Golden, error) {
	var g Golden
	raw, err := os.ReadFile(path)
	if err != nil {
		return g, fmt.Errorf("eval.Load: %w", err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&g); err != nil {
		return g, fmt.Errorf("eval.Load %s: %w", path, err)
	}
	if g.KB == "" || len(g.Roles) == 0 || len(g.Answerable) == 0 {
		return g, errors.New("eval.Load: kb, roles, answerable 都是必填")
	}
	for _, c := range slices.Concat(g.Answerable, g.Forbidden) {
		if c.Query == "" || c.Path == "" {
			return g, fmt.Errorf("eval.Load: 題目缺 query 或 path: %+v", c)
		}
	}
	return g, nil
}

type searcher interface {
	Search(ctx context.Context, q retrieve.Query) ([]retrieve.Evidence, error)
}

// Report 是一次評估的結果.
type Report struct {
	Answerable         int
	RecallAll, Recall5 float64 // RecallAll 以全部候選計, 對應計畫的 Recall@50
	MRR                float64
	Missed             []Miss
	Forbidden          int
	Leaks              []string
	AnswerScores       []float32 // 可答題第一名的分數, 由低到高
	NoAnswerScores     []float32 // 不可答題第一名的分數, 由低到高
}

// Miss 是前 5 名沒有答案的題目. Rank 為 0 代表候選裡沒有.
type Miss struct {
	Case Case
	Rank int
	Top  string
}

// Run 跑完整份 golden set.
func Run(ctx context.Context, s searcher, g Golden) (Report, error) {
	rep := Report{Answerable: len(g.Answerable), Forbidden: len(g.Forbidden)}
	ask := func(text string) ([]retrieve.Evidence, error) {
		return s.Search(ctx, retrieve.Query{KB: g.KB, Text: text, Roles: g.Roles})
	}
	for _, c := range g.Answerable {
		found, err := ask(c.Query)
		if err != nil {
			return rep, err
		}
		rank := slices.IndexFunc(found, c.matches) + 1
		if rank > 0 {
			rep.RecallAll++
			rep.MRR += 1 / float64(rank)
		}
		if rank > 0 && rank <= 5 {
			rep.Recall5++
		} else {
			m := Miss{Case: c, Rank: rank}
			if len(found) > 0 {
				m.Top = found[0].Path + " > " + found[0].Heading
			}
			rep.Missed = append(rep.Missed, m)
		}
		rep.AnswerScores = appendTop(rep.AnswerScores, found)
	}
	n := float64(len(g.Answerable))
	rep.RecallAll, rep.Recall5, rep.MRR = rep.RecallAll/n, rep.Recall5/n, rep.MRR/n

	for _, q := range g.Unanswerable {
		found, err := ask(q)
		if err != nil {
			return rep, err
		}
		rep.NoAnswerScores = appendTop(rep.NoAnswerScores, found)
	}
	for _, c := range g.Forbidden {
		found, err := ask(c.Query)
		if err != nil {
			return rep, err
		}
		// 洩漏的判準只看文件, 不看是哪一段.
		if slices.ContainsFunc(found, func(e retrieve.Evidence) bool { return e.Path == c.Path }) {
			rep.Leaks = append(rep.Leaks, c.Query)
		}
	}
	slices.Sort(rep.AnswerScores)
	slices.Sort(rep.NoAnswerScores)
	return rep, nil
}

func appendTop(scores []float32, found []retrieve.Evidence) []float32 {
	if len(found) == 0 {
		return append(scores, 0)
	}
	return append(scores, found[0].Score)
}
