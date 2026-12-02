package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modelfuse/internal/provider"
)

func TestConsoleAgentActionsAreIsolatedFromCodex(t *testing.T) {
	home := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "console", "agent-connections.json")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("MODELFUSE_CONSOLE_STATE", statePath)
	if err := os.MkdirAll(filepath.Dir(filepath.Join(home, ".codex", "config.toml")), 0o700); err != nil {
		t.Fatal(err)
	}
	codexConfig := filepath.Join(home, ".codex", "config.toml")
	original := []byte("model = \"m2\"\n")
	if err := os.WriteFile(codexConfig, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}

	call := func(path string) map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		method := "GET"
		body := ""
		if strings.Contains(path, "/connect/") || strings.Contains(path, "/disconnect/") {
			method, body = "POST", "{}"
		}
		Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("%s returned %d: %s", path, rec.Code, rec.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	connected := call("/api/model-fuse/agents/connect/codex")
	if got, ok := connected["isolated"].(bool); !ok || !got {
		t.Fatalf("connect response was not isolated: %v", connected)
	}
	if got, err := os.ReadFile(codexConfig); err != nil || string(got) != string(original) {
		t.Fatalf("console connect changed Codex config: %q, %v", got, err)
	}
	if got, err := os.ReadFile(statePath); err != nil || !strings.Contains(string(got), "codex") {
		t.Fatalf("console state was not written independently: %q, %v", got, err)
	}
	call("/api/model-fuse/agents/disconnect/codex")
	if got, err := os.ReadFile(codexConfig); err != nil || string(got) != string(original) {
		t.Fatalf("console disconnect changed Codex config: %q, %v", got, err)
	}
}
