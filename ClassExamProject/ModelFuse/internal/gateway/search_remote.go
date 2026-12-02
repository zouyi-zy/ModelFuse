package gateway

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"modelfuse/internal/catalog"
	"modelfuse/internal/provider"
)

// A Remote modelfuse searches the web for the models it serves as it would
// for its own agents: by the model's provider, when that searches by
// itself, else with its own searcher. Its list says which of the two for
// each model (web_search: "native" or "modelfuse"), and a web search offered
// to one of them goes to it as it was offered rather than being run here
// with this modelfuse's searcher (Player on Discord: remoteModelFuse/glm-5.3's
// searches went to another model). Only a model it searches by itself,
// natively, is one this modelfuse may search with for its other models: a
// search modelfuse runs for another model is marked (SearchingHeader), and
// the other modelfuse runs no searcher of its own for it, so two modelfuses
// that each name the other never ask each other in turn.

// SearchingHeader marks a request a modelfuse made to search for another
// model, to a remote modelfuse, which then searches only by the model itself.
const SearchingHeader = "X-ModelFuse-Searching"

// Web search as a Remote modelfuse's list says it.
const (
	searchNative = "native"
	searchModelFuse = "modelfuse"
)

// remoteSearch is how a Remote modelfuse says it searches the web for model,
// "" for another provider or a model it doesn't.
func remoteSearch(p provider.Provider, model string) string {
	if !p.IsRemoteModelFuse() {
		return ""
	}
	if i := slices.IndexFunc(p.Available(), func(m catalog.Model) bool { return m.ID == model }); i >= 0 {
		return p.Available()[i].WebSearch
	}
	return ""
}

// remoteSearchesAny is whether a Remote modelfuse searches natively for any
// of its models, which makes it one this modelfuse may search with.
func remoteSearchesAny(p provider.Provider) bool {
	return p.IsRemoteModelFuse() && slices.ContainsFunc(p.Available(), func(m catalog.Model) bool { return m.WebSearch == searchNative })
}

// searchableModel is a model of p that modelfuse may search with: a Gemini
// on a Google sign-in, one a Remote modelfuse searches natively for, one of
// searchModels or a plugin marks that searches by itself (partSearcher),
// any other
// provider's.
func searchableModel(p provider.Provider, model string) bool {
	switch {
	case googleAccount(p), geminiKeySearches(p):
		return searchModel(model)
	case p.IsRemoteModelFuse():
		return remoteSearch(p, model) == searchNative
	case partSearcher(p):
		return searchesAlone(p, model)
	}
	return true
}

// webSearchOf is what this modelfuse's list tells another modelfuse of how it
// searches for e (remoteSearch): modelfuse is whether it has a searcher.
// Native is every model this modelfuse would itself search with by the
// model alone (searchRank's searchers, each with its own models): the
// other modelfuse's search comes marked (SearchingHeader), so only the
// model's own search answers it. A Claude subscription (Claude Code's
// WebSearch, as for this modelfuse's own searches) and a plugin's model it
// marks as one that searches were left at "modelfuse", so another modelfuse
// could pick none of them to search with (#7475); an AI Studio key's
// image models were said to search, which googleSearch doesn't do for
// them.
func webSearchOf(e provider.Entry, modelfuse bool) string {
	p := *e.Provider
	if e.Group == "" {
		if p.IsRemoteModelFuse() && remoteSearch(p, e.Model) == searchNative || codeAssistSearches(p, provider.CodeAssist, e.Model) ||
			claudeAccount(p) || pluginSearches(p, e.Model) {
			return searchNative
		}
		for _, proto := range p.Speaks() {
			if proto == provider.Gemini && geminiKeySearches(p) {
				// googleSearch is Gemini's own (searchesFor): an image
				// model on the key searches for nothing
				if searchModel(e.Model) {
					return searchNative
				}
				continue
			}
			if searchesItself(p, proto) || modelSearches(p, proto, e.Model) {
				return searchNative
			}
		}
	}
	if modelfuse || searchesOwn(p) {
		return searchModelFuse
	}
	return ""
}

// claudeAccount is a Claude subscription's sign-in, whose Claude Code runs
// a search offered to it with its own WebSearch (claudeCLIArgs): the
// searcher modelfuse picks first (searchRank).
func claudeAccount(p provider.Provider) bool {
	return p.Account != nil && p.Account.Agent == "claude"
}

// markSearching marks a request to a remote modelfuse made for a search.
func markSearching(ctx context.Context, req *http.Request) {
	if searching(ctx) {
		req.Header.Set(SearchingHeader, "1")
	}
}

// searchingFrom is whether a request is a search another modelfuse made.
func searchingFrom(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("User-Agent"), "modelfuse/") && r.Header.Get(SearchingHeader) != ""
}
