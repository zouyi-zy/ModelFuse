package simplebudget

import (
	"testing"

	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
)

func TestPayAsYouGoOffRefusesBeforeUpstream(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	on := true
	if err := settings.Save(settings.Settings{SimpleMode: &on, PayAsYouGoPolicy: "off"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Reserve(provider.Provider{Billing: provider.BillingPAYG}, "model", []byte(`{"model":"model"}`)); err == nil {
		t.Fatal("pay-as-you-go request was allowed while the policy was off")
	}
}

func TestPayAsYouGoBudgetReservesConcurrentRequests(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	on := true
	if err := settings.Save(settings.Settings{SimpleMode: &on, PayAsYouGoPolicy: "last", DailyPayAsYouGoBudget: 0.01}); err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{Billing: provider.BillingPAYG}
	release, err := Reserve(p, "model", []byte(`{"model":"model"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Reserve(p, "model", []byte(`{"model":"model"}`)); err == nil {
		t.Fatal("second concurrent request exceeded the daily reservation")
	}
	release()
	if release, err := Reserve(p, "model", []byte(`{"model":"model"}`)); err != nil {
		t.Fatal(err)
	} else {
		release()
	}
}
