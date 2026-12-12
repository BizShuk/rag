package ingest

import (
	"regexp"
	"strings"
	"unicode"
)

// HARD_LINE_TOKENS 是單行的絕對上限, 超過就不顧語法直接切, 避免超出 embedding 模型的輸入長度.
const HARD_LINE_TOKENS = 2048

var (
	fenceRE     = regexp.MustCompile("^\\s*(?:[-*+]\\s+|\\d+[.)]\\s+|>\\s*)*(```+|~~~+)")
	delimiterRE = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	sentenceRE  = regexp.MustCompile(`[^。！？；.!?;]*(?:[。！？；]|[.!?;](?:\s+|$)|[.!?;]|$)`)
)

// EstimateTokens 估算 token 數: CJK 每字 1, 其餘每 4 字元 1.
func EstimateTokens(s string) int {
	cjk, other := 0, 0
	for _, r := range s {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			cjk++
		} else {
			other++
		}
	}
	return cjk + (other+3)/4
}

// splitBlock 把過大的區塊拆到 limit 以內: code block 每塊補上 fence, 表格每塊重複表頭, 其餘依行再依句.
func splitBlock(block string, limit int) []string {
	if EstimateTokens(block) <= limit {
		return []string{block}
	}
	var units []string
	lines := strings.Split(block, "\n")
	for i := 0; i < len(lines); {
		switch end := i + 1; {
		case fenceRE.MatchString(lines[i]):
			end = fenceEnd(lines, i)
			units = append(units, splitFence(lines[i:end], limit)...)
			i = end
		case isTable(lines, i):
			for end < len(lines) && strings.Contains(lines[end], "|") {
				end++
			}
			units = append(units, splitTable(lines[i:end], limit)...)
			i = end
		default:
			units = append(units, splitProse(lines[i], limit)...)
			i = end
		}
	}
	return pack(units, limit)
}

// fenceEnd 回傳 fence 結束行的下一個索引; 沒有結束行時到底.
func fenceEnd(lines []string, start int) int {
	marker := fenceRE.FindStringSubmatch(lines[start])[1]
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(strings.TrimLeft(lines[i], " >"))
		if strings.HasPrefix(t, marker) && strings.Trim(t, marker[:1]) == "" {
			return i + 1
		}
	}
	return len(lines)
}

func isTable(lines []string, i int) bool {
	return i+1 < len(lines) && strings.Contains(lines[i], "|") &&
		strings.Contains(lines[i+1], "|") && delimiterRE.MatchString(lines[i+1])
}

func splitFence(lines []string, limit int) []string {
	if EstimateTokens(strings.Join(lines, "\n")) <= limit || len(lines) < 3 {
		return hardSplit(strings.Join(lines, "\n"))
	}
	open, closing, body := lines[0], lines[len(lines)-1], lines[1:len(lines)-1]
	if !fenceRE.MatchString(closing) {
		body, closing = lines[1:], fenceRE.FindStringSubmatch(open)[1]
	}
	return wrapEach(body, limit, open, closing)
}

func splitTable(lines []string, limit int) []string {
	if len(lines) < 3 {
		return hardSplit(strings.Join(lines, "\n"))
	}
	return wrapEach(lines[2:], limit, strings.Join(lines[:2], "\n"), "")
}

// wrapEach 把 body 的行裝成數塊, 每塊都帶上 head 與 tail.
func wrapEach(body []string, limit int, head, tail string) []string {
	room := max(limit-EstimateTokens(head)-EstimateTokens(tail), limit/2)
	var out []string
	var rows []string
	for _, row := range body {
		rows = append(rows, hardSplit(row)...)
	}
	for _, group := range pack(rows, room) {
		s := head + "\n" + group
		if tail != "" {
			s += "\n" + tail
		}
		out = append(out, s)
	}
	return out
}

func splitProse(line string, limit int) []string {
	if EstimateTokens(line) <= limit {
		return []string{line}
	}
	var out []string
	cur := ""
	for _, s := range sentenceRE.FindAllString(line, -1) {
		if cur != "" && EstimateTokens(cur+s) > limit {
			out, cur = append(out, hardSplit(cur)...), ""
		}
		cur += s
	}
	return append(out, hardSplit(cur)...)
}

// hardSplit 只處理超過 HARD_LINE_TOKENS 的單行.
func hardSplit(s string) []string {
	if EstimateTokens(s) <= HARD_LINE_TOKENS {
		return []string{s}
	}
	var out []string
	for r := []rune(s); len(r) > 0; {
		n := min(len(r), HARD_LINE_TOKENS)
		out, r = append(out, string(r[:n])), r[n:]
	}
	return out
}

// pack 以換行把 units 依序組到不超過 limit.
func pack(units []string, limit int) []string {
	var (
		out, cur []string
		size     int
	)
	flush := func() {
		if s := strings.Trim(strings.Join(cur, "\n"), "\n"); strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
		cur, size = nil, 0
	}
	for _, u := range units {
		n := EstimateTokens(u)
		if len(cur) > 0 && size+n > limit {
			flush()
		}
		cur, size = append(cur, u), size+n
	}
	flush()
	return out
}
