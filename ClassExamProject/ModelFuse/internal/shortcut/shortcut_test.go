package shortcut

import "testing"

func TestTarget(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Tools\modelfuse-windows-amd64.exe`:          `C:\Tools\modelfuse-windows-amd64.exe`,
		`C:\Tools\modelfuse.exe.old`:                    `C:\Tools\modelfuse.exe`,
		`C:\Tools\modelfuse.exe.old-3`:                  `C:\Tools\modelfuse.exe`,
		`C:\Tools\modelfuse.exe.new`:                    `C:\Tools\modelfuse.exe`,
		`C:\Tools\MODELFUSE.EXE.OLD`:                    `C:\Tools\MODELFUSE.EXE`,
		`C:\old\modelfuse.exe`:                          `C:\old\modelfuse.exe`,
		`C:\Tools\modelfuse.exe.older`:                  `C:\Tools\modelfuse.exe.older`,
		`/usr/local/bin/modelfuse`:                      `/usr/local/bin/modelfuse`,
		`C:\Users\me\Downloads\modelfuse (1).exe.old-2`: `C:\Users\me\Downloads\modelfuse (1).exe`,
	} {
		if got := Target(in); got != want {
			t.Errorf("Target(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStale(t *testing.T) {
	exe := "/tools/modelfuse.exe"
	for _, c := range []struct {
		target, dir string
		stale       bool
	}{
		{"", "", true},                            // no shortcut yet
		{"/tools/modelfuse.exe", "/tools", false},    // already this one
		{"/TOOLS/ModelFuse.EXE", "/Tools/", false},   // the same, in another case
		{"/downloads/modelfuse.exe", "/tools", true}, // the exe was moved
		{"/tools/modelfuse.exe", "/downloads", true}, // starts in another folder
		{"/tools/modelfuse.exe", "", true},           // in no folder
	} {
		if got := Stale(c.target, c.dir, exe); got != c.stale {
			t.Errorf("Stale(%q, %q) = %v, want %v", c.target, c.dir, got, c.stale)
		}
	}
}

// Installed apps runs the exe it names, quoted, with the arguments the
// CLI opens the window on (the path has spaces under a user's name).
func TestUninstallCommand(t *testing.T) {
	got := UninstallCommand(`C:\Users\Ann Lee\AppData\Local\Programs\modelfuse\modelfuse.exe`)
	want := `"C:\Users\Ann Lee\AppData\Local\Programs\modelfuse\modelfuse.exe" uninstall --window`
	if got != want {
		t.Fatalf("UninstallCommand = %s, want %s", got, want)
	}
}
