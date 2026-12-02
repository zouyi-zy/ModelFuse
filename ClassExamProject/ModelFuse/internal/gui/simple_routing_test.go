package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"modelfuse/internal/access"
	"modelfuse/internal/provider"
)

func TestSimpleRoutingTaskBudgetScopesToPayAsYouGoModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{
		ID: "payg-test", Name: "Pay as you go test", Billing: provider.BillingPAYG,
		Chat: "http://127.0.0.1:9/v1", Key: "test-key", Models: []string{"m"},
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	simpleRoutingRoutes(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/simple-routing/task", strings.NewReader(`{"name":"night","ttlHours":2,"cost":1.5,"allowPayAsYouGo":true}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("task creation: %d %s", rec.Code, rec.Body)
	}
	var out access.Issued
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = access.RevokeIssued(out.ID, "") })
	if out.Limit == nil || out.Limit.Cost != 1.5 {
		t.Fatalf("task limit = %+v, want a $1.50 limit", out.Limit)
	}
	if len(out.Limit.Models) != 1 || out.Limit.Models[0] != "payg-test/*" {
		t.Fatalf("task limit models = %v, want payg-test/*", out.Limit.Models)
	}
}

func TestSimpleRoutingTaskDefaultsToSubscriptionModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{
		ID: "payg-only", Name: "Pay as you go only", Billing: provider.BillingPAYG,
		Chat: "http://127.0.0.1:9/v1", Key: "test-key", Models: []string{"m"},
	}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	simpleRoutingRoutes(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/simple-routing/task", strings.NewReader(`{"name":"subscription-only","ttlHours":2}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("task creation: %d %s", rec.Code, rec.Body)
	}
	var out access.Issued
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = access.RevokeIssued(out.ID, "") })
	if len(out.Models) != 1 || out.Models[0] != access.NoModels {
		t.Fatalf("task models = %v, want no models when no subscription is configured", out.Models)
	}
	if out.Limit != nil {
		t.Fatalf("subscription-only task unexpectedly has a pay-as-you-go limit: %+v", out.Limit)
	}
}

func TestSimpleRoutingSaveAutoEnablesWhenPolicySelected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	mux := http.NewServeMux()
	simpleRoutingRoutes(mux)

	// Saving policy="last" while simpleMode was off auto-enables simpleMode.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/simple-routing", strings.NewReader(`{"enabled":false,"policy":"last","budget":0}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("save policy: %d %s", rec.Code, rec.Body)
	}
	var st simpleRoutingJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Enabled || st.Policy != "last" {
		t.Fatalf("got enabled=%v policy=%q, want enabled=true policy=last", st.Enabled, st.Policy)
	}

	// Explicitly turning it off while it was already enabled is honored.
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/simple-routing", strings.NewReader(`{"enabled":false,"policy":"last","budget":0}`))
	mux.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("disable simple routing: %d %s", rec2.Code, rec2.Body)
	}
	var st2 simpleRoutingJSON
	if err := json.Unmarshal(rec2.Body.Bytes(), &st2); err != nil {
		t.Fatal(err)
	}
	if st2.Enabled {
		t.Fatalf("expected simple routing to stay disabled when explicitly turned off, got %+v", st2)
	}
}
