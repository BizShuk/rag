package ingest

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/bizshuk/rag/model"
	ragstore "github.com/bizshuk/rag/svc/store"
)

type fakeIndex struct {
	docs  map[string][]model.Child
	roles map[string][]string
}

func (f *fakeIndex) Replace(_ context.Context, d model.Document, c []model.Child) error {
	f.docs[d.ID], f.roles[d.ID] = c, d.AllowedRoles
	return nil
}
func (f *fakeIndex) SetRoles(_ context.Context, id string, r []string) error {
	f.roles[id] = r
	return nil
}
func (f *fakeIndex) DeleteDocument(_ context.Context, id string) error {
	delete(f.docs, id)
	return nil
}

type fakeEmbedder struct{ texts int }

func (f *fakeEmbedder) Model() string { return "fake" }
func (f *fakeEmbedder) Embed(_ context.Context, t []string) ([][]float32, error) {
	f.texts += len(t)
	out := make([][]float32, len(t))
	for i := range out {
		out[i] = []float32{float32(len(t[i])), -0.5}
	}
	return out, nil
}

type env struct {
	t    *testing.T
	kb   model.KB
	ix   *fakeIndex
	em   *fakeEmbedder
	st   *ragstore.Store
	svc  *Service
	root string
}

func newEnv(t *testing.T) *env {
	gdb, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")), &gorm.Config{TranslateError: true})
	require.NoError(t, err)
	st := ragstore.New(gdb)
	require.NoError(t, st.Migrate(t.Context()))
	secrets, err := NewSecretScanner()
	require.NoError(t, err)
	e := &env{t: t, ix: &fakeIndex{map[string][]model.Child{}, map[string][]string{}}, em: &fakeEmbedder{}, st: st, root: t.TempDir()}
	e.kb = model.KB{ID: "k", Root: e.root, Include: []string{"**/*.md"}, Exclude: []string{"skip/**"}, DefaultRoles: []string{"dev"}}
	e.svc = New(st, e.ix, e.em, secrets)
	return e
}

func (e *env) write(path, content string) {
	full := filepath.Join(e.root, path)
	require.NoError(e.t, os.MkdirAll(filepath.Dir(full), 0o755))
	require.NoError(e.t, os.WriteFile(full, []byte(content), 0o644))
}

func (e *env) run(force bool) Report {
	rep, err := e.svc.Run(e.t.Context(), e.kb, force, func(int, int) {})
	require.NoError(e.t, err)
	return rep
}

func TestRerunDoesNotEmbed(t *testing.T) {
	e := newEnv(t)
	e.write("a.md", "# A\n\nhello\n")
	e.write("skip/b.md", "# B\n\nnope\n")
	require.Equal(t, 1, e.run(false).Updated)
	require.Equal(t, 1, e.em.texts)

	rep := e.run(false)
	require.Equal(t, 1, rep.Unchanged)
	rep = e.run(true) // 強制重寫仍走向量快取
	require.Equal(t, 1, rep.Updated)
	require.Equal(t, 1, e.em.texts)
	for _, children := range e.ix.docs {
		require.Equal(t, float32(-0.5), children[0].Vector[1], "向量快取要能還原負數")
	}
}

func TestRoleChangeDoesNotEmbed(t *testing.T) {
	e := newEnv(t)
	e.write("secret/a.md", "# A\n\nhello\n")
	e.run(false)
	e.kb.Restricted = []model.Restricted{{Path: "secret/**", Roles: []string{"ops"}}}
	require.Equal(t, 1, e.run(false).RolesChanged)
	require.Equal(t, 1, e.em.texts)
	for id, roles := range e.ix.roles {
		require.Equal(t, []string{"ops"}, roles)
		doc, _, err := e.st.Document(t.Context(), id)
		require.NoError(t, err)
		require.Equal(t, []string{"ops"}, doc.AllowedRoles)
	}
}

func TestDeletedSourceIsRemoved(t *testing.T) {
	e := newEnv(t)
	e.write("a.md", "# A\n\nhello\n")
	e.write("b.md", "# B\n\nworld\n")
	e.run(false)
	require.NoError(t, os.Remove(filepath.Join(e.root, "b.md")))
	require.Equal(t, 1, e.run(false).Deleted)
	require.Len(t, e.ix.docs, 1)

	// 來源全空視為設定錯誤, 不刪除任何文件.
	require.NoError(t, os.Remove(filepath.Join(e.root, "a.md")))
	_, err := e.svc.Run(t.Context(), e.kb, false, func(int, int) {})
	require.Error(t, err)
	require.Len(t, e.ix.docs, 1)
}

func TestSecretIsQuarantined(t *testing.T) {
	e := newEnv(t)
	e.write("a.md", "# A\n\nhello\n")
	e.run(false)
	require.Len(t, e.ix.docs, 1)

	token := "ghp_" + "Zq7Lw2Xv9Rk4Tn8Bs1Mc6Yd3Hf5Jg0PaUe" + "Wi"
	e.write("a.md", "# A\n\ntoken: "+token+"\n")
	for range 2 { // 重跑仍要列出
		rep := e.run(false)
		require.Len(t, rep.Quarantined, 1)
		require.NotContains(t, rep.Quarantined[0], token)
	}
	require.Empty(t, e.ix.docs)
}

func TestSecretScannerKeepsGlobalViper(t *testing.T) {
	t.Cleanup(viper.Reset)
	require.NoError(t, viper.MergeConfigMap(map[string]any{"embed_model": "x"}))
	_, err := NewSecretScanner()
	require.NoError(t, err)
	require.Equal(t, "x", viper.GetString("embed_model"))
}
