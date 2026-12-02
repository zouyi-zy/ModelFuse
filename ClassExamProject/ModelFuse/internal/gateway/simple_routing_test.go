package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
)

func TestSimpleBillingOrderKeepsSubscriptionsBeforePayAsYouGo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	on := true
	if err := settings.Save(settings.Settings{SimpleMode: &on, PayAsYouGoPolicy: "last"}); err != nil {
		t.Fatal(err)
	}
	plan := provider.Provider{ID: "plan", Billing: provider.BillingPlan}
	payg := provider.Provider{ID: "payg", Billing: provider.BillingPAYG}
	got := simpleBillingOrder([]candidate{{p: payg}, {p: plan}}, provider.Provider{})
	var ids []string
	for _, c := range got {
		ids = append(ids, c.p.ID)
	}
	if len(got) != 2 || got[0].p.ID != "plan" || got[1].p.ID != "payg" {
		t.Fatalf("simple order = %v, want plan before payg", ids)
	}
}

func TestSimpleBillingOrderLeavesNormalPolicyAlone(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	on := true
	if err := settings.Save(settings.Settings{SimpleMode: &on, PayAsYouGoPolicy: "normal"}); err != nil {
		t.Fatal(err)
	}
	plan := provider.Provider{ID: "plan", Billing: provider.BillingPlan}
	payg := provider.Provider{ID: "payg", Billing: provider.BillingPAYG}
	got := simpleBillingOrder([]candidate{{p: payg}, {p: plan}}, provider.Provider{})
	var ids []string
	for _, c := range got {
		ids = append(ids, c.p.ID)
	}
	if len(got) != 2 || got[0].p.ID != "payg" || got[1].p.ID != "plan" {
		t.Fatalf("normal order = %v, want original order", ids)
	}
}

func TestSimplePayAsYouGoOffStopsBeforeUpstream(t *testing.T) {
	fresh(t)
	var asked atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"unexpected","choices":[{"message":{"role":"assistant","content":"unexpected"}}]}`)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{
		ID: "payg", Name: "Pay as you go", Billing: provider.BillingPAYG,
		Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1",
	}); err != nil {
		t.Fatal(err)
	}
	on := true
	if err := settings.Save(settings.Settings{SimpleMode: &on, PayAsYouGoPolicy: "off"}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"payg/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusTooManyRequests || !strings.Contains(body, "pay-as-you-go") {
		t.Fatalf("request = %d %s, want a pay-as-you-go refusal", code, body)
	}
	if asked.Load() != 0 {
		t.Fatalf("upstream was asked %d times after pay-as-you-go was disabled", asked.Load())
	}
}
