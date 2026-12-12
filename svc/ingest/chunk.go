package ingest

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

const (
	// CHUNK_VERSION 改變會讓所有文件重新切分. 修改切分規則時必須遞增.
	CHUNK_VERSION = "1"
	// PARENT_MAX_TOKENS 是 Parent 的上限.
	PARENT_MAX_TOKENS = 1024
	// CHILD_MAX_TOKENS 是 Child 的上限; 單獨一列表格或一行程式碼可以超過.
	CHILD_MAX_TOKENS = 256
	// HEADING_SEP 連接章節路徑.
	HEADING_SEP = " > "
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()

// Chunk 是一個 Parent 與它底下的 Child 文字.
type Chunk struct {
	Heading  string
	Text     string
	Children []string
}

type section struct {
	heading string
	blocks  []string
}

// ChunkMarkdown 依標題切成 section, section 再組成 Parent 與 Child.
func ChunkMarkdown(src string) []Chunk {
	var chunks []Chunk
	for _, sec := range sections(stripFrontMatter(src)) {
		for _, blocks := range packBlocks(sec.blocks, PARENT_MAX_TOKENS) {
			c := Chunk{Heading: sec.heading, Text: strings.Join(blocks, "\n\n")}
			for _, child := range packBlocks(blocks, CHILD_MAX_TOKENS) {
				c.Children = append(c.Children, strings.Join(child, "\n\n"))
			}
			chunks = append(chunks, c)
		}
	}
	return chunks
}

// sections 以標題為界, 把頂層 Markdown 區塊分組.
func sections(src string) []section {
	root := markdown.Parse(text.NewReader([]byte(src)))
	var (
		out  []section
		cur  section
		path [7]string // 以標題層級為索引
	)
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok {
			if len(cur.blocks) > 0 {
				out = append(out, cur)
			}
			path[h.Level] = headingText(h, src)
			clear(path[h.Level+1:])
			cur = section{heading: joinHeadings(path[:])}
			continue
		}
		end := len(src)
		if next := n.NextSibling(); next != nil {
			end = lineStart(src, next.Pos())
		}
		if block := strings.Trim(src[lineStart(src, n.Pos()):end], "\n"); strings.TrimSpace(block) != "" {
			cur.blocks = append(cur.blocks, strings.TrimRight(block, " \n"))
		}
	}
	if len(cur.blocks) > 0 {
		out = append(out, cur)
	}
	return out
}

func headingText(h *ast.Heading, src string) string {
	var b strings.Builder
	for i := range h.Lines().Len() {
		seg := h.Lines().At(i)
		b.WriteString(src[seg.Start:seg.Stop])
	}
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "`", ""))
}

func joinHeadings(path []string) string {
	var parts []string
	for _, p := range path {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, HEADING_SEP)
}

func lineStart(src string, pos int) int {
	return strings.LastIndexByte(src[:pos], '\n') + 1
}

func stripFrontMatter(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(src, "---\n"); ok {
		if _, body, ok := strings.Cut(rest, "\n---\n"); ok {
			return body
		}
	}
	return src
}

// packBlocks 把區塊依序裝進不超過 limit 的群組; 單一區塊過大時先拆開.
func packBlocks(blocks []string, limit int) [][]string {
	var (
		out  [][]string
		cur  []string
		size int
	)
	for _, block := range blocks {
		for _, piece := range splitBlock(block, limit) {
			n := EstimateTokens(piece)
			if len(cur) > 0 && size+n > limit {
				out, cur, size = append(out, cur), nil, 0
			}
			cur, size = append(cur, piece), size+n
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}
