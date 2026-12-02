package settings

import "testing"

func TestSimpleRoutingDefaultsToSubscriptionFirst(t *testing.T) {
	var on = true
	if got := (Settings{}).SimplePayAsYouGoPolicy(); got != "normal" {
		t.Fatalf("disabled profile policy = %q, want normal", got)
	}
	if got := (Settings{SimpleMode: &on}).SimplePayAsYouGoPolicy(); got != "last" {
		t.Fatalf("enabled profile policy = %q, want last", got)
	}
	if got := (Settings{SimpleMode: &on, PayAsYouGoPolicy: "normal"}).SimplePayAsYouGoPolicy(); got != "normal" {
		t.Fatalf("explicit normal policy = %q, want normal", got)
	}
}

func TestSimpleRoutingSettingsRoundTrip(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	on := true
	want := Settings{SimpleMode: &on, PayAsYouGoPolicy: "off", DailyPayAsYouGoBudget: 5}
	if err := Save(want); err != nil {
		t.Fatal(err)
	}
	got := Load()
	if !got.SimpleModeOn() || got.PayAsYouGoPolicy != "off" || got.DailyPayAsYouGoBudget != 5 {
		t.Fatalf("saved simple routing settings = %+v", got)
	}
}
