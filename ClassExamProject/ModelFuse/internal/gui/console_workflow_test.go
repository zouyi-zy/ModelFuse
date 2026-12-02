package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"modelfuse/internal/gateway"
)

func TestConsoleWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MODELFUSE_ADDR", "127.0.0.1:3435")
	t.Setenv("MODELFUSE_NO_ACCOUNTS", "1")
	before := isolatedDesktopMode.Swap(true)
	t.Cleanup(func() { isolatedDesktopMode.Store(before); served.Store(nil) })
	codex := filepath.Join(dir, ".codex", "config.toml")
	t.Setenv("CODEX_HOME", filepath.Dir(codex))
	if err := os.MkdirAll(filepath.Dir(codex), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codex, []byte("model = \"original\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var attempts []string
	var mu sync.Mutex
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			w.Write([]byte("{\"data\":[{\"id\":\"vendor/model\"},{\"id\":\"other\"}]}"))
			return
		}
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		attempts = append(attempts, key)
		mu.Unlock()
		if key != "test-payg" {
			w.WriteHeader(429)
			w.Write([]byte("{\"error\":{\"message\":\"quota exhausted\"}}"))
			return
		}
		w.Write([]byte("{\"id\":\"reply\",\"choices\":[{\"index\":0,\"message\":{\"role\":\"assistant\",\"content\":\"OK\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":20,\"completion_tokens\":2}}"))
	}))
	defer vendor.Close()
	gw := gateway.New()
	gw.Isolated = true
	console := Handler(nil, gw)
	call := func(handler http.Handler, method, path, body, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:55555"
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, wanted %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}
	for _, p := range []struct{ ID, Name, APIKey, Billing string }{{"plan-one", "Plan One", "test-plan-one", "plan"}, {"plan-two", "Plan Two", "test-plan-two", "plan"}, {"paid", "Paid", "test-payg", "payg"}} {
		body, _ := json.Marshal(consoleProviderInput{ID: p.ID, Name: p.Name, APIKey: p.APIKey, Billing: p.Billing, BaseURL: vendor.URL + "/v1", Protocol: "chat"})
		call(console, "POST", "/api/model-fuse/providers", string(body), "", 200)
	}
	call(console, "POST", "/api/simple-routing", "{\"enabled\":true,\"policy\":\"last\"}", "", 200)
	call(console, "POST", "/api/model-fuse/groups", "{\"id\":\"mixed\",\"name\":\"Mixed\",\"members\":[\"paid/vendor/model\",\"plan-one/vendor/model\",\"plan-two/vendor/model\"]}", "", 200)
	saved := call(console, "POST", "/api/model-fuse/agents/inject/antigravity", "{\"provider\":\"@groups\",\"model\":\"group/mixed\"}", "", 200)
	var profile consoleInjectionResult
	if err := json.Unmarshal(saved.Body.Bytes(), &profile); err != nil || profile.Started || profile.Model != "group/mixed" {
		t.Fatal("saving should configure without launching")
	}
	call(console, "POST", "/api/agents/disconnect/codex", "{}", "", 404)
	call(console, "POST", "/api/model-fuse/agents/launch/antigravity", "{}", "", 400)
	if got, err := os.ReadFile(codex); err != nil || string(got) != "model = \"original\"\n" {
		t.Fatal("the normal Codex config changed")
	}
	catalog := call(gw.Handler(), "GET", "/v1/models?format=antigravity", "", gateway.TokenFor("antigravity"), 200)
	if !strings.Contains(catalog.Body.String(), "paid/vendor/model") || !strings.Contains(catalog.Body.String(), "paid/other") {
		t.Fatal("catalog did not expose both discovered models")
	}
	ask := func(model string) string {
		return "{\"model\":\"" + model + "\",\"messages\":[{\"role\":\"user\",\"content\":\"ping\"}]}"
	}
	call(gw.Handler(), "POST", "/v1/chat/completions", ask("group/mixed"), gateway.TokenFor("antigravity"), 200)
	mu.Lock()
	got := slices.Clone(attempts)
	mu.Unlock()
	if !slices.Equal(got, []string{"test-plan-one", "test-plan-two", "test-payg"}) {
		t.Fatalf("unexpected upstream order: %v", got)
	}
	routes := gw.Trace(context.Background(), 0, 0).Routes
	if len(routes) != 1 || len(routes[0].Tries) != 3 || routes[0].Tries[0].Error == "" || routes[0].Tries[2].Status != 200 {
		t.Fatalf("missing route detail: %+v", routes)
	}
	call(console, "POST", "/api/simple-routing", "{\"budget\":0.001}", "", 200)
	call(gw.Handler(), "POST", "/v1/chat/completions", ask("paid/vendor/model"), gateway.TokenFor("antigravity"), 429)
	mu.Lock()
	count := len(attempts)
	mu.Unlock()
	if count != 3 {
		t.Fatal("exhausted budget reached the upstream")
	}
}
