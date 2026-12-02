package gateway

import (
	"testing"

	"modelfuse/internal/provider"
)

// A Remote modelfuse's list says "native" for every model it would itself
// search with by the model alone, so a modelfuse that has it as its Remote
// modelfuse may pick that model to search with (#7475, Oranguice): a Claude
// subscription's models (Claude Code's own WebSearch) and an AI Studio
// key's Gemini (googleSearch) were listed as "modelfuse", and the other
// modelfuse's searcher picker had Codex's models alone.
func TestRemoteListSaysNativeForEverySearcher(t *testing.T) {
	claude := provider.Provider{ID: "claude", Name: "Claude", Account: &provider.Account{Agent: "claude", User: "u@example.com"}}
	studio := provider.Provider{ID: "google", Name: "Google Gemini", Chat: provider.AIStudioChat, Gemini: provider.AIStudioGemini, Key: "k"}
	vertex := provider.Provider{ID: "google-vertex", Name: "Google Vertex AI", Preset: provider.VertexPreset, Key: "k",
		Vertex: &provider.Vertex{Location: "global"}}
	plain := provider.Provider{ID: "plain", Name: "Plain", Chat: "https://plain.example/v1", Key: "k"}
	for _, c := range []struct {
		p     provider.Provider
		model string
		want  string
	}{
		{claude, "claude-haiku-5-5", searchNative},
		{claude, "claude-opus-5-5", searchNative},
		{studio, "gemini-4-carbon", searchNative},
		// googleSearch is Gemini's: an image model on the key doesn't
		// search, and is searched for by this modelfuse
		{studio, "gemini-3-pro-image", searchModelFuse},
		// Vertex AI is sent no googleSearch nor web_search by modelfuse
		// (searchesFor), so its models don't search by themselves here
		{vertex, "gemini-4-carbon", searchModelFuse},
		{vertex, "claude-sonnet-5-5", searchModelFuse},
		{plain, "m1", searchModelFuse},
	} {
		if got := webSearchOf(provider.Entry{Provider: &c.p, Model: c.model}, true); got != c.want {
			t.Errorf("%s/%s: web_search %q, want %q", c.p.ID, c.model, got, c.want)
		}
	}
	// a routing group is one this modelfuse searches for, whatever its
	// members do
	if got := webSearchOf(provider.Entry{Provider: &claude, Model: "claude-haiku-5-5", Group: "auto/fast"}, true); got != searchModelFuse {
		t.Errorf("a group of Claude's: web_search %q, want %q", got, searchModelFuse)
	}
}
