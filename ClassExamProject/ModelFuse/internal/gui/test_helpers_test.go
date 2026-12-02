package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func sandboxHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	_ = os.MkdirAll(filepath.Join(home, ".config"), 0o755)
	return home
}

func builtinHome(t *testing.T) http.Handler {
	sandboxHome(t)
	return Handler(folderOnly{}, nil)
}

type folderOnly struct {
	Windows
}

func (folderOnly) OpenFolder(string) error           { return nil }
func (folderOnly) RevealFolder(string) error         { return nil }
func (folderOnly) ChooseFolder(string) (string, error) { return "", nil }

type pickFolder struct {
	folderOnly
	dir string
	err error
}

func (p pickFolder) ChooseFolder(string) (string, error) { return p.dir, p.err }
