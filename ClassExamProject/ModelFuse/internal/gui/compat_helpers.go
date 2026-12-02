package gui

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"modelfuse/internal/gateway"
)

type claudeCacheJSON struct{}

func claudeCacheState() []claudeCacheJSON { return nil }

type archiveJSON struct {
	On bool `json:"on,omitempty"`
}

func archiveState() archiveJSON { return archiveJSON{} }

func downloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return filepath.Join(home, "Downloads")
}

func saveDownload(dir, stem, ext string, src io.Reader) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, stem+ext)
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.Copy(f, src); err != nil {
		return "", err
	}
	return path, nil
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func writeGone(rw http.ResponseWriter, reason string) {
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(http.StatusGone)
	writeJSON(rw, map[string]string{"gone": reason})
}

func archivedPromptText(rw http.ResponseWriter, _ *http.Request, _ int64, _ string, _ bool) (gateway.PromptText, bool) {
	writeGone(rw, "not_found")
	return gateway.PromptText{}, false
}

func contextReplyAPI(_ *http.ServeMux) {}

func memoryDistillRoutes(_ *http.ServeMux) {}

func tuneRoutes(_ *http.ServeMux) {}

func servedModels() []modelRef { return nil }

func barkPush(_, _ string) {}

func watchBarkDaily(_ context.Context) {}
