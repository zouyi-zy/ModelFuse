package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

// The Nix flake's Linux package runs libexec/modelfuse/modelfuse through the
// wrapper bin/modelfuse, which sets MODELFUSE_EXECUTABLE to itself, and a profile
// links bin/modelfuse. Entries the system keeps name the profile's link: the
// wrapper's store path is gone after an upgrade and a collection, and the
// real binary can't start the GUI without the wrapper's environment.
func TestLauncherNamesTheProfilesLink(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(root, "store") + "/"
	pkg := filepath.Join(root, "store", "abc-modelfuse-0.1.4674")
	real := filepath.Join(pkg, "libexec", "modelfuse", "modelfuse")
	wrapper := filepath.Join(pkg, "bin", "modelfuse")
	app := filepath.Join(pkg, "Applications", "modelfuse.app", "Contents", "MacOS", "modelfuse")
	for _, f := range []string{real, wrapper, app} {
		write(t, f)
	}
	// a profile is a store path of links, and the profile's name a link to it
	env := filepath.Join(root, "store", "def-profile")
	link(t, wrapper, filepath.Join(env, "bin", "modelfuse"))
	link(t, filepath.Join(pkg, "Applications"), filepath.Join(env, "Applications"))
	profile := filepath.Join(root, "home", ".nix-profile")
	link(t, env, profile)
	// another modelfuse on the PATH, a copy install.sh put there
	other := filepath.Join(root, "home", ".local", "bin", "modelfuse")
	write(t, other)
	stores := []string{store}

	byProfile := filepath.Join(profile, "bin", "modelfuse")
	candidates := []string{other, filepath.Join(env, "bin", "modelfuse"), byProfile}
	if got := launcher(real, wrapper, candidates, stores); got != byProfile {
		t.Fatalf("the wrapper with a profile: %q, want %q", got, byProfile)
	}
	// nix run: no profile has it, so the wrapper itself
	if got := launcher(real, wrapper, []string{other}, stores); got != wrapper {
		t.Fatalf("the wrapper with no profile: %q, want %q", got, wrapper)
	}
	// no wrapper named: the running file, when it is in a store (the Mac's
	// app, whose bin/modelfuse is a link to its program)
	appLink := filepath.Join(profile, "Applications", "modelfuse.app", "Contents", "MacOS", "modelfuse")
	if got := launcher(app, "", []string{appLink, byProfile}, stores); got != appLink {
		t.Fatalf("the Mac's app: %q, want %q", got, appLink)
	}
	// a name that is no file, or relative, is not taken
	for _, named := range []string{filepath.Join(root, "gone"), "bin/modelfuse"} {
		if got := launcher(other, named, candidates, stores); got != "" {
			t.Fatalf("MODELFUSE_EXECUTABLE=%s: %q", named, got)
		}
	}
	// a wrapper out of any store stays put already
	stable := filepath.Join(root, "opt", "modelfuse")
	write(t, stable)
	if got := launcher(real, stable, candidates, stores); got != stable {
		t.Fatalf("a stable wrapper: %q", got)
	}
	// and a modelfuse out of any store, with nothing named, is its own launcher
	if got := launcher(other, "", candidates, stores); got != "" {
		t.Fatalf("a plain install: %q", got)
	}
}

func write(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("modelfuse"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Skip("no symlinks here:", err)
	}
}
