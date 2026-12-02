package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modelfuse/internal/update"
)

// `modelfuse update` from the AUR's modelfuse-bin (/usr/bin/modelfuse) asked for the
// password and replaced the package's file under pacman (shuhai on
// Discord). It now says the version is out and the command that updates
// the package, and replaces nothing.
func TestUpdatePackagedSaysTheManager(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asset" {
			t.Errorf("a packaged binary downloaded the release")
		}
		json.NewEncoder(w).Encode(update.Release{Version: "0.1.11", URL: "https://modelfuse-releases/releases/tag/v0.1.11",
			Assets: map[string]update.Asset{update.BinaryAsset(): {URL: "http://" + r.Host + "/asset"}}})
	}))
	defer srv.Close()
	t.Setenv("MODELFUSE_UPDATE_FEED", srv.URL)
	exe := filepath.Join(t.TempDir(), "modelfuse")
	if err := os.WriteFile(exe, []byte("modelfuse"), 0o755); err != nil {
		t.Fatal(err)
	}
	wasV, wasX, wasE, wasP := version, updateExecutable, updateCanElevate, updatePackagedBy
	t.Cleanup(func() { version, updateExecutable, updateCanElevate, updatePackagedBy = wasV, wasX, wasE, wasP })
	version = "0.1.10"
	updateExecutable = func() (string, error) { return exe, nil }
	updateCanElevate = func() bool { return true }
	updatePackagedBy = func(string) *update.Packaged { return &update.Packaged{Manager: "pacman", Package: "modelfuse-bin"} }

	err := updateCmd([]string{"update"})
	if err == nil || !strings.Contains(err.Error(), "pacman") || !strings.Contains(err.Error(), "yay -S modelfuse-bin") {
		t.Fatalf("%v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "modelfuse" {
		t.Fatalf("the package's file was changed: %q", b)
	}
}
