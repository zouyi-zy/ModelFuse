package gui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"modelfuse/internal/gateway"
	"modelfuse/internal/provider"
)

func TestConsoleNormalizesGeminiNamedOpenAIRelay(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gemini-4-carbon"}]}`))
	}))
	defer server.Close()

	normalized, changed := consoleNormalizeProvider(provider.Provider{
		ID:     "flash-l-gemini",
		Name:   "flash-L gemini",
		Key:    "key",
		Gemini: server.URL,
	})
	if !changed || normalized.Gemini != "" || normalized.Chat != server.URL {
		t.Fatalf("normalized provider = %+v, changed = %v", normalized, changed)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := consoleOpenAIModels(ctx, server.URL, "key"); ok {
		t.Fatal("a canceled request unexpectedly succeeded")
	}
}

func TestConsoleInjectionUsesChatWhenResponsesIsEmpty(t *testing.T) {
	base, wire := consoleProviderBase(provider.Provider{
		Chat: "https://sub.flash-l.cloud",
	}, "")
	if base != "https://sub.flash-l.cloud" || wire != "chat" {
		t.Fatalf("base = %q, wire = %q", base, wire)
	}
}

func TestConsoleProviderUsesModelFuseStorage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MODELFUSE_CONSOLE_STATE", filepath.Join(home, "console", "state.json"))
	t.Setenv("MODELFUSE_CONSOLE_NO_START", "1")

	if err := consoleSaveProvider(consoleProviderInput{
		Name:     "Flash-L",
		BaseURL:  "https://sub.flash-l.cloud/v1",
		APIKey:   "secret-key",
		Protocol: "responses",
		Models:   []string{"gemini-4-carbon", "gpt-6.2-sol"},
	}); err != nil {
		t.Fatal(err)
	}
	saved, err := provider.Find("flash-l")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Responses != "https://sub.flash-l.cloud/v1" || saved.Key != "secret-key" {
		t.Fatalf("saved provider: %+v", saved)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "config.toml")); !os.IsNotExist(err) {
		t.Fatalf("saving a ModelFuse provider created Codex config: %v", err)
	}

	profile := filepath.Join(home, "profile")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeConsoleCodexProfile(profile, "relay/gpt-6.2-sol", saved.Responses, "responses"); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(profile, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `model_provider = "modelfuse"`) ||
		!strings.Contains(string(config), `base_url = "https://sub.flash-l.cloud/v1"`) {
		t.Fatalf("isolated Codex profile: %s", config)
	}
}

func TestConsoleProviderEditAndDeleteRoutes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))

	if err := consoleSaveProvider(consoleProviderInput{
		ID:       "relay",
		Name:     "Relay",
		BaseURL:  "https://relay.example/v1",
		APIKey:   "secret",
		Protocol: "chat",
	}); err != nil {
		t.Fatal(err)
	}
	handler := Handler(nil, nil)
	editResponse := httptest.NewRecorder()
	handler.ServeHTTP(editResponse, httptest.NewRequest("GET", "/api/model-fuse/providers/relay/edit", nil))
	if editResponse.Code != 200 {
		t.Fatalf("edit returned %d: %s", editResponse.Code, editResponse.Body)
	}
	if strings.Contains(editResponse.Body.String(), "secret") {
		t.Fatal("edit response exposed the provider API key")
	}

	deleteResponse := httptest.NewRecorder()
	handler.ServeHTTP(deleteResponse, httptest.NewRequest("POST", "/api/model-fuse/providers/delete/relay", strings.NewReader("{}")))
	if deleteResponse.Code != 200 {
		t.Fatalf("delete returned %d: %s", deleteResponse.Code, deleteResponse.Body)
	}
	if _, err := provider.Find("relay"); err == nil {
		t.Fatal("provider remained after delete")
	}
}

func TestConsoleInjectionUsesTheModelFuseGatewayProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("MODELFUSE_CONSOLE_STATE", filepath.Join(home, "console", "state.json"))
	t.Setenv("MODELFUSE_CONSOLE_NO_START", "1")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gemini-4-carbon"},{"id":"gemini-4-argon"}]}`))
	}))
	defer server.Close()
	if err := consoleSaveProvider(consoleProviderInput{ID: "flash-l-gemini", Name: "flash-L gemini", BaseURL: server.URL, APIKey: "secret", Protocol: "chat"}); err != nil {
		t.Fatal(err)
	}
	result, err := consoleInjectAgent("antigravity", consoleInjectionInput{Provider: "flash-l-gemini"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Model != "flash-l-gemini/gemini-4-carbon" || result.GatewayURL != gateway.URL() {
		t.Fatalf("injection result = %+v", result)
	}
	config, err := os.ReadFile(filepath.Join(result.ProfileDir, ".gemini", "config", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(config), `"url": "`+gateway.URL()+`"`) || !strings.Contains(string(config), `"defaultModelId": "flash-l-gemini/gemini-4-carbon"`) {
		t.Fatalf("isolated Antigravity config = %s", config)
	}
	if strings.Contains(string(config), server.URL) || strings.Contains(string(config), "secret") {
		t.Fatal("the upstream URL or API key was injected into Antigravity")
	}
}

func TestConsoleCatalogKeepsModelsAndReportsUpstreamRefusal(t *testing.T) {
	var allowed atomic.Bool
	allowed.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !allowed.Load() {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"code":"GROUP_DELETED","message":"API Key 所属分组已删除: synthetic-secret"}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"gemini-a"},{"id":"gemini-b"}]}`))
	}))
	defer server.Close()
	handler := Handler(nil, nil)
	call := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec
	}
	input, err := json.Marshal(consoleProviderInput{ID: "relay", Name: "Relay", APIKey: "synthetic-secret", BaseURL: server.URL + "/v1", Protocol: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	saved := call("/api/model-fuse/providers", string(input))
	var reply struct {
		ID      string
		Catalog consoleCatalogResult
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &reply); err != nil || saved.Code != 200 || reply.ID != "relay" || reply.Catalog.Count != 2 {
		t.Fatalf("save did not report two discovered models (HTTP %d)", saved.Code)
	}
	allowed.Store(false)
	probe := call("/api/model-fuse/providers/probe/relay", "{}")
	if probe.Code != 200 || !strings.Contains(probe.Body.String(), "HTTP 403") || !strings.Contains(probe.Body.String(), "API Key 所属分组已删除") || strings.Contains(probe.Body.String(), "synthetic-secret") {
		t.Fatal("probe did not report the upstream refusal with its credential redacted")
	}
	p, err := provider.Find("relay")
	if err != nil || len(consoleProviderModels(*p)) != 2 {
		t.Fatal("cached models disappeared after a failed catalog refresh")
	}
}
