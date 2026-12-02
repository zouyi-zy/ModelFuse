package gateway

import (
	"slices"
	"testing"

	"modelfuse/internal/claudetui"
)

// Claude Code records an accepted Bypass Permissions disclaimer in its
// config folder's settings.json for good (#5042). The shim may accept it
// only in an account folder of modelfuse's; in the account Claude Code is
// signed in to (configDir "", the user's own config folder) it never does,
// though modelfuse's folder is trusted for the run there.
func TestClaudeBypassOnlyInModelFusesAccountFolder(t *testing.T) {
	yes := claudetui.BypassEnv + "=1"
	if got := claudeBypassEnv(true, ""); slices.Contains(got, yes) {
		t.Fatalf("user's own account: got %v, want no %s", got, yes)
	}
	if got := claudeBypassEnv(false, "/x/accounts/a"); slices.Contains(got, yes) {
		t.Fatalf("-p run: got %v, want no %s", got, yes)
	}
	if got := claudeBypassEnv(true, "/x/accounts/a"); !slices.Contains(got, yes) {
		t.Fatalf("modelfuse's account folder: got %v, want %s", got, yes)
	}
}
