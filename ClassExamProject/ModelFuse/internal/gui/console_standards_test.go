package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"modelfuse/internal/budget"
	"modelfuse/internal/gateway"
	"modelfuse/internal/gwbudget"
)

func TestConsoleAllStandardsWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", filepath.Join(dir, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MODELFUSE_ADDR", "127.0.0.1:3435")
	t.Setenv("MODELFUSE_NO_ACCOUNTS", "1")
	t.Setenv("MODELFUSE_CONSOLE_NO_START", "1")

	before := isolatedDesktopMode.Swap(true)
	stopBudget := gwbudget.Limit(budget.Limiter{})
	t.Cleanup(func() { stopBudget(); isolatedDesktopMode.Store(before); served.Store(nil) })

	// Create untouched Codex & Antigravity user configs and a real VS Code & Cursor CLI marker to ensure isolation.
	codexCfg := filepath.Join(dir, ".codex", "config.toml")
	t.Setenv("CODEX_HOME", filepath.Dir(codexCfg))
	if err := os.MkdirAll(filepath.Dir(codexCfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexCfg, []byte("model = \"untouched-codex\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vscodeUserCfg := filepath.Join(dir, "AppData", "Roaming", "Code", "User", "settings.json")
	if err := os.MkdirAll(filepath.Dir(vscodeUserCfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(vscodeUserCfg, []byte("{\"editor.fontSize\":14}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cursorCfg := filepath.Join(dir, ".cursor", "cli-config.json")
	if err := os.MkdirAll(filepath.Dir(cursorCfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cursorCfg, []byte("{\"hasChangedDefaultModel\":false}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var attempts []string
	var failPlanLater atomic.Bool

	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/models", "/v1/models":
			w.Write([]byte(`{"data":[{"id":"deepseek-v4.1-flash"}]}`))
			return
		case "/v1/usage":
			w.Write([]byte(`{"balance":9.88,"remaining":9.88,"unit":"USD","isValid":true}`))
			return
		case "/v1/chat/completions":
			key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			mu.Lock()
			attempts = append(attempts, key)
			mu.Unlock()
			if key == "key-plan-later" && failPlanLater.Load() {
				w.WriteHeader(http.StatusTooManyRequests)
				w.Write([]byte(`{"error":{"message":"subscription rate limit exceeded"}}`))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"reasoning_content\":\"thinking\"}}]}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(15 * time.Millisecond)
			fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"OK\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":500,\"total_tokens\":1500}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			return
		default:
			http.NotFound(w, r)
		}
	}))
	defer vendor.Close()

	gw := gateway.New()
	gw.Isolated = true
	console := Handler(nil, gw)

	call := func(h http.Handler, method, path, body, bearer, ua string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:54321"
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if ua != "" {
			req.Header.Set("User-Agent", ua)
		}
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}

	now := time.Now()
	soonDate := now.AddDate(0, 0, 1).Format(time.DateOnly)
	laterDate := now.AddDate(0, 0, 14).Format(time.DateOnly)
	qSoon := 5.0
	qLater := 20.0
	inPrice := 100.0
	outPrice := 200.0

	// Add 2 subscription providers (different expiry dates) + 1 PAYG provider (bare URL without /v1!).
	for _, p := range []consoleProviderInput{
		{ID: "plan-later", Name: "Sub Later", APIKey: "key-plan-later", Billing: "plan", BaseURL: vendor.URL, Protocol: "chat", QuotaUSD: &qLater, ExpiresUntil: laterDate},
		{ID: "plan-soon", Name: "Sub Soon", APIKey: "key-plan-soon", Billing: "plan", BaseURL: vendor.URL, Protocol: "chat", QuotaUSD: &qSoon, ExpiresUntil: soonDate},
		{ID: "payg-flash", Name: "Flash PAYG", APIKey: "key-payg", Billing: "payg", BaseURL: vendor.URL, Protocol: "chat", InputPrice: &inPrice, OutputPrice: &outPrice},
	} {
		raw, _ := json.Marshal(p)
		call(console, "POST", "/api/model-fuse/providers", string(raw), "", "", 200)
	}

	// Verify bare URL normalized to /v1 when /v1/models answered 200.
	editRec := call(console, "GET", "/api/model-fuse/providers/payg-flash/edit", "", "", "", 200)
	if !strings.Contains(editRec.Body.String(), vendor.URL+"/v1") {
		t.Fatalf("expected bare BaseURL normalized to /v1, got: %s", editRec.Body.String())
	}

	// Verify /api/upstream and /api/usage/quotas are accessible in isolated console mode.
	call(console, "GET", "/api/upstream", "", "", "", 200)
	call(console, "GET", "/api/usage/quotas", "", "", "", 200)

	// Enable Simple Routing: subscription first + daily budget $1.00.
	call(console, "POST", "/api/simple-routing", `{"enabled":true,"policy":"last","budget":1.0}`, "", "", 200)

	// Put PAYG first and Sub-Later second, Sub-Soon last in group list — routing must still pick Sub-Soon first!
	call(console, "POST", "/api/model-fuse/groups", `{"id":"pool","name":"Smart Pool","members":["payg-flash/deepseek-v4.1-flash","plan-later/deepseek-v4.1-flash","plan-soon/deepseek-v4.1-flash"]}`, "", "", 200)
	// Also verify pure Chinese group name works without explicit ASCII id.
	call(console, "POST", "/api/model-fuse/groups", `{"name":"主力智能池","members":["plan-soon/deepseek-v4.1-flash","payg-flash/deepseek-v4.1-flash"]}`, "", "", 200)

	// Configure non-Codex/non-Antigravity agents: VS Code and Cursor CLI!
	call(console, "POST", "/api/model-fuse/agents/inject/vscode", `{"provider":"@groups","model":"group/pool"}`, "", "", 200)
	call(console, "POST", "/api/model-fuse/agents/inject/cursor", `{"provider":"@groups","model":"group/pool"}`, "", "", 200)

	// Ensure user's real Codex, VS Code, and Cursor configs were NEVER modified.
	if got, _ := os.ReadFile(codexCfg); string(got) != "model = \"untouched-codex\"\n" {
		t.Fatalf("Codex config was touched: %s", got)
	}
	if got, _ := os.ReadFile(vscodeUserCfg); string(got) != "{\"editor.fontSize\":14}\n" {
		t.Fatalf("VS Code user settings were touched: %s", got)
	}
	if got, _ := os.ReadFile(cursorCfg); string(got) != "{\"hasChangedDefaultModel\":false}\n" {
		t.Fatalf("Cursor user config was touched: %s", got)
	}

	// Standard 6: Expiring subscription quota is prioritized first (plan-soon before plan-later and payg-flash).
	askBody := `{"model":"group/pool","messages":[{"role":"user","content":"ping"}],"max_tokens":500,"stream":true}`
	call(gw.Handler(), "POST", "/v1/chat/completions", askBody, gateway.TokenFor("vscode"), "GitHubCopilotChat/0.25.0", 200)
	mu.Lock()
	step1 := slices.Clone(attempts)
	attempts = nil
	mu.Unlock()
	if !slices.Equal(step1, []string{"key-plan-soon"}) {
		t.Fatalf("Standard 6 failed: expected soonest-expiring plan-soon first, got %v", step1)
	}

	// Standard 7: When plan-soon's subscription quota is exhausted ($0), switch to other subscription account (plan-later) without hitting PAYG.
	call(console, "POST", "/api/model-fuse/provider-key/quota/plan-soon", `{"quotaUSD":0}`, "", "", 200)
	call(gw.Handler(), "POST", "/v1/chat/completions", askBody, gateway.TokenFor("vscode"), "GitHubCopilotChat/0.25.0", 200)
	mu.Lock()
	step2 := slices.Clone(attempts)
	attempts = nil
	mu.Unlock()
	if !slices.Equal(step2, []string{"key-plan-later"}) {
		t.Fatalf("Standard 7 failed: expected automatic switch to plan-later, got %v", step2)
	}

	// Standard 4, 5, 8: When ALL subscription accounts are unavailable (plan-soon exhausted, plan-later 429), fall back to PAYG!
	failPlanLater.Store(true)
	call(gw.Handler(), "POST", "/v1/chat/completions", askBody, gateway.TokenFor("cursor"), "cursor/0.48.0", 200)
	mu.Lock()
	step3 := slices.Clone(attempts)
	attempts = nil
	mu.Unlock()
	if !slices.Equal(step3, []string{"key-plan-later", "key-payg"}) {
		t.Fatalf("Standard 8 failed: expected plan-later fail then payg fallback, got %v", step3)
	}

	// Standard 10 & 11: Single-task cost limit stops PAYG requests once exceeded.
	taskRec := call(console, "POST", "/api/simple-routing/task", `{"name":"eval-run","ttlHours":2,"cost":0.05,"allowPayAsYouGo":true}`, "", "", 200)
	var issued struct {
		ID  string `json:"id"`
		Key string `json:"key"`
	}
	if err := json.Unmarshal(taskRec.Body.Bytes(), &issued); err != nil || issued.Key == "" {
		t.Fatalf("expected issued task key, got %s", taskRec.Body.String())
	}
	// First task PAYG call costs 1000*$100/1e6 + 500*$200/1e6 = $0.10 + $0.10 = $0.20 > $0.05!
	call(gw.Handler(), "POST", "/v1/chat/completions", `{"model":"payg-flash/deepseek-v4.1-flash","messages":[{"role":"user","content":"task-1"}],"max_tokens":500,"stream":true}`, issued.Key, "cursor/0.48.0", 200)
	mu.Lock()
	attempts = nil
	mu.Unlock()
	// Second task PAYG call must be blocked by single-task budget before reaching upstream!
	call(gw.Handler(), "POST", "/v1/chat/completions", `{"model":"payg-flash/deepseek-v4.1-flash","messages":[{"role":"user","content":"task-2"}],"max_tokens":500,"stream":true}`, issued.Key, "cursor/0.48.0", 429)
	mu.Lock()
	if len(attempts) != 0 {
		t.Fatalf("Standard 10/11 failed: task budget exceeded still reached upstream: %v", attempts)
	}
	mu.Unlock()

	// Standard 9 & 11: Daily PAYG budget limit stops PAYG requests before reaching upstream.
	call(console, "POST", "/api/simple-routing", `{"budget":0.10}`, "", "", 200)
	call(gw.Handler(), "POST", "/v1/chat/completions", `{"model":"payg-flash/deepseek-v4.1-flash","messages":[{"role":"user","content":"over-daily"}],"max_tokens":500,"stream":true}`, gateway.TokenFor("vscode"), "GitHubCopilotChat/0.25.0", 429)
	mu.Lock()
	if len(attempts) != 0 {
		t.Fatalf("Standard 9/11 failed: daily budget exceeded still reached upstream: %v", attempts)
	}
	mu.Unlock()

	// Standard 12 & 13: Verify Today's Cost, Task Cost, Account Cost, TTFT, and Output Speed in /api/simple-routing, plus Route Trace explanations.
	srRec := call(console, "GET", "/api/simple-routing", "", "", "", 200)
	var sr simpleRoutingJSON
	if err := json.Unmarshal(srRec.Body.Bytes(), &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Summary.Today <= 0 || len(sr.Summary.Providers) == 0 || len(sr.Summary.Accounts) == 0 || len(sr.Summary.Tasks) == 0 {
		t.Fatalf("Standard 12 failed: missing cost breakdown: %+v", sr.Summary)
	}
	if sr.Summary.Tasks[0].Name != "eval-run" {
		t.Fatalf("expected clean task name 'eval-run', got %q", sr.Summary.Tasks[0].Name)
	}
	if sr.Summary.Performance.Calls == 0 || sr.Summary.Performance.TTFTMs <= 0 || sr.Summary.Performance.OutputTPS <= 0 {
		t.Fatalf("Standard 13 failed: expected positive streaming TTFT and OutputTPS, got %+v", sr.Summary.Performance)
	}

	routes := gw.Trace(context.Background(), 0, 0).Routes
	if len(routes) < 4 {
		t.Fatalf("expected trace routes recorded, got %d", len(routes))
	}

	// Revoke task key via delete endpoint.
	call(console, "POST", "/api/simple-routing/task/delete/"+issued.ID, "{}", "", "", 200)
}
