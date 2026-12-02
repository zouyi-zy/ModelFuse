package gui

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modelfuse/internal/gateway"
)

// Opt-in live test uses only the explicitly selected ModelFuse provider.
func TestConsoleLiveFlashL(t *testing.T) {
	source := os.Getenv("MODELFUSE_FLASHL_SMOKE_FILE")
	if source == "" {
		t.Skip("live Flash-L smoke test is opt-in")
	}
	var config struct {
		Providers []struct{ ID, Key, Chat, Gemini string }
	}
	raw, err := os.ReadFile(source)
	if err != nil || json.Unmarshal(raw, &config) != nil {
		t.Fatal("could not read ModelFuse provider settings")
	}
	var base, key string
	for _, item := range config.Providers {
		if item.ID == "flash-l-gemini" {
			base, key = item.Chat, item.Key
			if base == "" {
				base = item.Gemini
			}
			break
		}
	}
	if (base != "https://sub.flash-l.cloud" && base != "https://sub.flash-l.cloud/v1") || key == "" {
		t.Fatal("expected a Flash-L Gemini endpoint with a credential")
	}
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("MODELFUSE_NO_ACCOUNTS", "1")
	t.Setenv("MODELFUSE_ADDR", "127.0.0.1:0")
	if err := consoleSaveProvider(consoleProviderInput{ID: "flash-l-gemini", Name: "Flash-L Gemini", APIKey: key, BaseURL: base, Protocol: "chat"}); err != nil {
		t.Fatal("could not save the isolated provider")
	}
	gw := gateway.New()
	gw.Isolated = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- gw.ListenAndServe(ctx) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(8 * time.Second); gw.Addr() == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("isolated gateway did not start")
		}
	}
	if host, port, err := net.SplitHostPort(gw.Addr()); err != nil || host != "127.0.0.1" || port == "3425" {
		t.Fatal("gateway address is not isolated")
	}
	client := &http.Client{Timeout: 45 * time.Second, Transport: &http.Transport{}}
	send := func(method, path, body string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, "http://"+gw.Addr()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+gateway.TokenFor("antigravity"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "antigravity/hub/2.35.2")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, data
	}
	status, data := send("GET", "/v1/models?format=antigravity", "")
	var catalog struct{ List []struct{ ModelID string } }
	if status != 200 || json.Unmarshal(data, &catalog) != nil {
		t.Fatalf("Antigravity catalog HTTP %d", status)
	}
	for _, model := range []string{"argon", "carbon", "hydrogen", "neon"} {
		id := "flash-l-gemini/gemini-4-" + model
		found := false
		for _, entry := range catalog.List {
			if entry.ModelID == id || strings.HasPrefix(entry.ModelID, id+":") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing model %s in %d entries", id, len(catalog.List))
		}
	}
	t.Log("Antigravity catalog returned all four Flash-L Gemini models")
	status, data = send("POST", "/v1/chat/completions", "{\"model\":\"flash-l-gemini/gemini-4-carbon\",\"messages\":[{\"role\":\"user\",\"content\":\"Reply with only OK.\"}],\"max_tokens\":64,\"stream\":true}")
	if status != 200 || !strings.Contains(string(data), "[DONE]") || !strings.Contains(string(data), "OK") {
		t.Fatalf("Flash-L request HTTP %d, complete stream %v, expected reply %v", status, strings.Contains(string(data), "[DONE]"), strings.Contains(string(data), "OK"))
	}
	routes := gw.Trace(ctx, 0, 0).Routes
	for _, r := range routes {
		if r.Status == 200 && r.Agent == "antigravity" && r.Provider == "flash-l-gemini" && r.TTFT > 0 {
			t.Logf("gateway streamed a real Flash-L reply, first content in %d ms", r.TTFT)
			return
		}
	}
	t.Fatal("expected a successful Antigravity trace with stream timing")
}
