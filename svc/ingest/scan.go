package ingest

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/bizshuk/rag/model"
)

// source 是掃描到的一份檔案; path 相對於知識庫的 root.
type source struct {
	path, content string
}

// scan 讀出知識庫範圍內的檔案. 一份都沒有時回錯, 避免設定錯誤被當成全部刪除.
// 任何目錄讀取失敗也回錯, 理由相同.
func scan(kb model.KB) ([]source, error) {
	root := expandHome(kb.Root)
	var out []source
	err := filepath.WalkDir(root, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if slices.Contains(kb.SkipDirs, d.Name()) || matchAny(kb.Exclude, rel+"/x") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !matchAny(kb.Include, rel) || matchAny(kb.Exclude, rel) {
			return nil
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		out = append(out, source{path: rel, content: strings.ToValidUTF8(string(raw), "")})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ingest.scan %s: %w", root, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ingest.scan %s: 找不到任何檔案", root)
	}
	return out, nil
}

func rolesFor(kb model.KB, path string) []string {
	for _, r := range kb.Restricted {
		if matchAny([]string{r.Path}, path) {
			return r.Roles
		}
	}
	return kb.DefaultRoles
}

func matchAny(patterns []string, path string) bool {
	for _, p := range patterns {
		if ok, _ := doublestar.Match(p, path); ok {
			return true
		}
	}
	return false
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}
