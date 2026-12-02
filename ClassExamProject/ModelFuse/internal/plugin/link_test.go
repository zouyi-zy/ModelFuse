package plugin

import (
	"strings"
	"testing"
)

func TestParseLink(t *testing.T) {
	good := map[string]string{
		"modelfuse://plugin?name=%40modelfuse-community%2Fopencode-zed-auth": "@modelfuse-community/opencode-zed-auth",
		"modelfuse://plugin?name=@modelfuse-community/opencode-zed-auth":     "@modelfuse-community/opencode-zed-auth",
		"MODELFUSE://Plugin?name=opencode-foo":                            "opencode-foo",
		"modelfuse:plugin?name=opencode-foo":                              "opencode-foo",
		"modelfuse:///plugin?name=opencode-foo":                           "opencode-foo",
		"  modelfuse://plugin/?name=a.b_c~d-e  ":                          "a.b_c~d-e",
	}
	for link, want := range good {
		got, err := ParseLink(link)
		if err != nil || got != want {
			t.Errorf("ParseLink(%q) = %q, %v; want %q", link, got, err, want)
		}
		if !IsLink(link) {
			t.Errorf("IsLink(%q) = false", link)
		}
	}
	// a link names a package and nothing else: no version, path, git
	// repository, URL, upper case or a name npm wouldn't take
	bad := []string{
		"modelfuse://plugin",
		"modelfuse://plugin?name=",
		"modelfuse://plugin?name=opencode-foo@1.2.3",
		"modelfuse://plugin?name=opencode-foo%40latest",
		"modelfuse://plugin?name=..%2F..%2Fetc",
		"modelfuse://plugin?name=%2Ftmp%2Fevil",
		"modelfuse://plugin?name=.%2Fevil",
		"modelfuse://plugin?name=C%3A%5Cevil",
		"modelfuse://plugin?name=github%3Aowner%2Frepo",
		"modelfuse://plugin?name=owner%2Frepo",
		"modelfuse://plugin?name=https%3A%2F%2Fevil.example%2Fx.tgz",
		"modelfuse://plugin?name=file%3A%2F%2F%2Ftmp%2Fx",
		"modelfuse://plugin?name=OpenCode-Foo",
		"modelfuse://plugin?name=.hidden",
		"modelfuse://plugin?name=_under",
		"modelfuse://plugin?name=%40scope%2F",
		"modelfuse://plugin?name=%40%2Fx",
		"modelfuse://plugin?name=a%20b",
		"modelfuse://plugin?name=a%0Ab",
		"modelfuse://plugin?name=" + strings.Repeat("a", 215),
	}
	for _, link := range bad {
		if got, err := ParseLink(link); err == nil {
			t.Errorf("ParseLink(%q) = %q, want an error", link, got)
		}
		if !IsLink(link) {
			t.Errorf("IsLink(%q) = false: a bad plugin link is still one, for the dialog to say why", link)
		}
	}
	for _, link := range []string{"modelfuse://import?preset=deepseek", "https://plugin?name=x", "modelfuse://plugins?name=x", "ccswitch://plugin?name=x"} {
		if IsLink(link) {
			t.Errorf("IsLink(%q) = true", link)
		}
		if _, err := ParseLink(link); err == nil {
			t.Errorf("ParseLink(%q) took it", link)
		}
	}
	if !NPMName(strings.Repeat("a", 214)) || NPMName(strings.Repeat("a", 215)) {
		t.Error("npm's 214-character limit")
	}
}
