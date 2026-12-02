package shortcut

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// A shortcut is made, left be while it opens this exe, and pointed at the
// exe again once that was moved.
func TestWrite(t *testing.T) {
	dir := t.TempDir()
	lnk := filepath.Join(dir, Name+".lnk")
	exe := filepath.Join(dir, "a", "modelfuse.exe")
	moved := filepath.Join(dir, "b", "modelfuse.exe")
	for _, f := range []string{exe, moved} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("MZ"), 0o755)
	}
	for i, c := range []struct {
		exe     string
		written bool
	}{{exe, true}, {exe, false}, {moved, true}, {moved, false}} {
		written, err := write(lnk, c.exe)
		if err != nil {
			t.Fatal(i, err)
		}
		if written != c.written {
			t.Fatalf("%d: written = %v, want %v", i, written, c.written)
		}
	}
	if _, err := os.Stat(lnk); err != nil {
		t.Fatal("no shortcut:", err)
	}
}

// modelfuse is in Installed apps (Jevik_AI on X deleted it by hand, which
// runs no code, and Codex kept pointing at a gateway that was gone): the
// entry opens this exe's Uninstall, follows an exe that moved, goes with
// Remove, and one another modelfuse's exe still holds stays.
func TestInstalledAppsEntry(t *testing.T) {
	was, wasApp := uninstallKey, appPath
	uninstallKey = `Software\modelfuse-test\` + t.Name() + `\Uninstall\modelfuse`
	appPath = `Software\modelfuse-test\` + t.Name() + `\App Paths\modelfuse.exe`
	t.Cleanup(func() {
		registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
		registry.DeleteKey(registry.CURRENT_USER, appPath)
		registry.DeleteKey(registry.CURRENT_USER, `Software\modelfuse-test\`+t.Name()+`\Uninstall`)
		registry.DeleteKey(registry.CURRENT_USER, `Software\modelfuse-test\`+t.Name()+`\App Paths`)
		registry.DeleteKey(registry.CURRENT_USER, `Software\modelfuse-test\`+t.Name())
		uninstallKey, appPath = was, wasApp
	})
	read := func(name string) string {
		k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
		if err != nil {
			return ""
		}
		defer k.Close()
		v, _, _ := k.GetStringValue(name)
		return v
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "a", "modelfuse.exe")
	other := filepath.Join(dir, "b", "modelfuse.exe")
	for _, f := range []string{exe, other} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte("MZ"), 0o755)
	}
	// written where every installed start writes App Paths
	registerAppPath(exe)
	if got := read("UninstallString"); got != UninstallCommand(exe) {
		t.Fatalf("UninstallString = %q", got)
	}
	if read("DisplayName") != Name || read("InstallLocation") != filepath.Dir(exe) || read("DisplayIcon") != exe+",0" {
		t.Fatalf("entry: %q %q %q", read("DisplayName"), read("InstallLocation"), read("DisplayIcon"))
	}
	// another modelfuse, still there, keeps its entry
	if err := unregisterAppPath(other); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") == "" {
		t.Fatal("removed another modelfuse's entry")
	}
	if err := unregisterAppPath(exe); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") != "" {
		t.Fatal("the entry stayed after Remove")
	}
	// one whose exe is gone goes with any modelfuse's uninstall
	registerUninstall(other)
	os.Remove(other)
	if err := unregisterUninstall(exe); err != nil {
		t.Fatal(err)
	}
	if read("UninstallString") != "" {
		t.Fatal("an entry for an exe that is gone stayed")
	}
}
