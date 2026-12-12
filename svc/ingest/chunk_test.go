package ingest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChunkMarkdownKeepsHeadingPath(t *testing.T) {
	chunks := ChunkMarkdown("---\nname: x\n---\n# A\n\nintro\n\n## B\n\none\n\n### C\n\ntwo\n\n## D\n\nthree\n")
	var got []string
	for _, c := range chunks {
		got = append(got, c.Heading+"|"+c.Text)
	}
	require.Equal(t, []string{"A|intro", "A > B|one", "A > B > C|two", "A > D|three"}, got)
}

func TestHashInsideCodeIsNotHeading(t *testing.T) {
	chunks := ChunkMarkdown("# A\n\n```bash\n# comment\nls\n```\n\ntext\n")
	require.Len(t, chunks, 1)
	require.Equal(t, "```bash\n# comment\nls\n```\n\ntext", chunks[0].Text)
}

func TestSmallBlocksStayWhole(t *testing.T) {
	table := "| k | v |\n| --- | --- |\n| a | 1 |\n| b | 2 |"
	chunks := ChunkMarkdown("# A\n\n" + table + "\n")
	require.Equal(t, []string{table}, chunks[0].Children)
}

func TestLongTableRepeatsHeader(t *testing.T) {
	var b strings.Builder
	b.WriteString("# A\n\n| key | 說明 |\n| --- | --- |\n")
	for i := range 200 {
		fmt.Fprintf(&b, "| key_%03d | 這是一段說明文字 %d |\n", i, i)
	}
	rows := 0
	for _, c := range ChunkMarkdown(b.String()) {
		for _, child := range c.Children {
			require.True(t, strings.HasPrefix(child, "| key | 說明 |\n| --- | --- |\n"), child)
			require.LessOrEqual(t, EstimateTokens(child), CHILD_MAX_TOKENS+8)
			rows += strings.Count(child, "| key_")
		}
	}
	require.Equal(t, 200, rows)
}

func TestLongFenceIsRewrapped(t *testing.T) {
	src := "# A\n\n- item\n\n```go\n" + strings.Repeat("fmt.Println(\"hello world\")\n", 300) + "```\n\n- nested\n\n  ```sh\n" + strings.Repeat("  echo hello world again\n", 200) + "  ```\n"
	lines := 0
	for _, c := range ChunkMarkdown(src) {
		for _, child := range c.Children {
			require.Zero(t, strings.Count(child, "```")%2, child)
			lines += strings.Count(child, "Println") + strings.Count(child, "echo hello")
		}
	}
	require.Equal(t, 500, lines)
}

func TestLongParagraphSplitsOnSentence(t *testing.T) {
	src := "# A\n\n" + strings.Repeat("這是一個完整的句子。", 100)
	var all string
	for _, child := range ChunkMarkdown(src)[0].Children {
		require.True(t, strings.HasSuffix(child, "。"))
		all += child
	}
	require.Equal(t, strings.Repeat("這是一個完整的句子。", 100), all)
}

// TestCorpus 以真實文件檢查切分: RAG_CORPUS=~/projects go test ./svc/ingest -run Corpus -v
func TestCorpus(t *testing.T) {
	root := os.Getenv("RAG_CORPUS")
	if root == "" {
		t.Skip("RAG_CORPUS 未設定")
	}
	var docs, parents, children, broken, over, lost, tokens int
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.Contains("|node_modules|.git|tmp|third_party|archive|vendor|picoclaw|", "|"+d.Name()+"|") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(path, ".md") || !d.Type().IsRegular() {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		docs++
		src := string(raw)
		balanced := fenceLines(src)%2 == 0
		var joined strings.Builder
		for _, c := range ChunkMarkdown(src) {
			parents++
			joined.WriteString(c.Text)
			for _, child := range c.Children {
				children++
				tokens += EstimateTokens(child)
				if EstimateTokens(child) > 2*CHILD_MAX_TOKENS {
					over++
				}
				if balanced && fenceLines(child)%2 != 0 {
					broken++
					if broken <= 8 {
						t.Logf("broken fence %s\n%.400s", path, child)
					}
				}
				for i, l := range strings.Split(child, "\n") {
					if i == 0 && strings.HasPrefix(l, "|") && !isTable(strings.Split(child, "\n"), 0) {
						broken++
						if broken <= 8 {
							t.Logf("broken table %s\n%.300s", path, child)
						}
					}
				}
			}
		}
		for _, l := range strings.Split(stripFrontMatter(src), "\n") {
			l = strings.TrimSpace(l)
			if EstimateTokens(l) > 12 && EstimateTokens(l) < 200 && !strings.HasPrefix(l, "#") && !strings.Contains(joined.String(), l) {
				lost++
				if lost <= 8 {
					t.Logf("lost %s: %s", path, l)
				}
			}
		}
		return nil
	})
	t.Logf("docs=%d parents=%d children=%d tokens=%d broken=%d oversize=%d lost=%d", docs, parents, children, tokens, broken, over, lost)
}

func fenceLines(s string) int {
	n := 0
	for _, l := range strings.Split(s, "\n") {
		if fenceRE.MatchString(l) {
			n++
		}
	}
	return n
}
