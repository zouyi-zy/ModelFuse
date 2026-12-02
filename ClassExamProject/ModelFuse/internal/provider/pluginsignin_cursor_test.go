package provider

import (
	"testing"

	"modelfuse/internal/plugin"
)

func TestCursorBrowserSignInDoesNotNeedCLI(t *testing.T) {
	plugin.UseCached([]plugin.Provider{{
		ID: "cursor",
		Methods: []plugin.Method{
			{Type: "oauth", Label: "Cursor (browser)"},
			{Type: "oauth", Label: "cursor-agent's sign-in"},
		},
	}})
	t.Cleanup(plugin.Settle)

	if PluginSignInNeedsCLI("cursor", 0) {
		t.Fatal("Cursor browser sign-in requires cursor-agent")
	}
	if !PluginSignInNeedsCLI("cursor", 1) {
		t.Fatal("cursor-agent sign-in no longer requires cursor-agent")
	}
}
