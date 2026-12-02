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

// The ModelFuse console's one-click Antigravity action uses the same agent
// connection path as the full GUI. The fixture contains only Antigravity's
// own files and a local provider, so Codex's configuration is not touched.
func TestAntigravityConnectAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Cleanup(provider.AntigravityBuiltinForTest())

	if err := provider.Save(provider.Provider{
		ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"gemini-4-carbon"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "antigravity", "agyhub_summaries_proto.pb"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".antigravity", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"models":{"defaultModelId":"gemini-3.8-flash"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	Handler(nil, nil).ServeHTTP(rec, httptest.NewRequest("POST", "/api/agents/connect/antigravity", strings.NewReader("{}")))
	if rec.Code != 200 {
		t.Fatalf("connect returned %d: %s", rec.Code, rec.Body)
	}
	var state stateJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	var found *agentJSON
	for i := range state.Agents {
		if state.Agents[i].ID == "antigravity" {
			found = &state.Agents[i]
			break
		}
	}
	if found == nil || !found.Wired {
		t.Fatalf("Antigravity was not connected: %+v", state.Agents)
	}
	if len(found.Fields) == 0 || !strings.HasPrefix(found.Fields[0].Value, "modelfuse/") {
		t.Fatalf("Antigravity model was not routed through ModelFuse: %+v", found.Fields)
	}

	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("the Antigravity action touched Codex's config: %v", err)
	}
}
