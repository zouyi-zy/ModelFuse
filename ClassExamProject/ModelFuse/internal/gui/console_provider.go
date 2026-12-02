package gui

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"modelfuse/internal/agent"
	"modelfuse/internal/catalog"
	"modelfuse/internal/codexcat"
	"modelfuse/internal/edit"
	"modelfuse/internal/gateway"
	"modelfuse/internal/proc"
	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
)

type consoleProviderInput struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	BaseURL      string   `json:"baseURL"`
	APIKey       string   `json:"apiKey"`
	Protocol     string   `json:"protocol"`
	Models       []string `json:"models"`
	Billing      string   `json:"billing"`
	InputPrice   *float64 `json:"inputPrice,omitempty"`
	OutputPrice  *float64 `json:"outputPrice,omitempty"`
	QuotaUSD     *float64 `json:"quotaUSD,omitempty"`
	ExpiresUntil string   `json:"expiresUntil,omitempty"`
}

type consoleInjectionInput struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Account  string `json:"account,omitempty"`
}

type consoleInjectionResult struct {
	Agent         string   `json:"agent"`
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	ProfileDir    string   `json:"profileDir"`
	Started       bool     `json:"started"`
	Detail        string   `json:"detail"`
	GatewayURL    string   `json:"gatewayURL"`
	LaunchCommand string   `json:"launchCommand,omitempty"`
	Models        []string `json:"models,omitempty"`
}

type consoleProviderEdit struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	BaseURL  string   `json:"baseURL"`
	Protocol string   `json:"protocol"`
	Models   []string `json:"models,omitempty"`
	Billing  string   `json:"billing"`
}

type consoleOpenAIModelList struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

var isolatedDesktopMode atomic.Bool

func enableIsolatedDesktopMode() {
	isolatedDesktopMode.Store(true)
}

func consoleProfileDir(id string) string {
	return filepath.Join(settings.Dir(), "agent-profiles", id)
}

func consoleProviderBase(p provider.Provider, protocol string) (string, string) {
	switch protocol {
	case "responses":
		return p.Responses, "responses"
	case "anthropic":
		return p.Anthropic, "anthropic"
	case "gemini":
		return p.Gemini, "gemini"
	case "chat":
		return p.Chat, "chat"
	}
	if p.Responses != "" {
		return p.Responses, "responses"
	}
	if p.Chat != "" {
		return p.Chat, "chat"
	}
	if p.Anthropic != "" {
		return p.Anthropic, "anthropic"
	}
	return p.Gemini, "gemini"
}

func consoleProviderProtocol(p provider.Provider) string {
	_, protocol := consoleProviderBase(p, "")
	return protocol
}

// consoleProviderModels returns the provider's complete model catalog. A
// provider's Models field contains only explicit picks, while Fetch stores
// the vendor's discovered list in the shared catalog. The console uses both
// so an Agent connected to ModelFuse can see every model the API offers.
func consoleProviderModels(p provider.Provider) []string {
	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, id := range p.Models {
		add(id)
	}
	if live, _, ok := catalog.Live(p.ID); ok {
		for _, model := range live {
			add(model.ID)
		}
	}
	return out
}

func consoleGatewayModel(providerID, model string) string {
	model = strings.TrimSpace(model)
	if model == "" {
		return ""
	}
	return strings.TrimSpace(providerID) + "/" + model
}

func consoleOpenAIModels(ctx context.Context, base, key string) ([]string, bool) {
	endpoint := strings.TrimRight(strings.TrimSpace(base), "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false
	}
	var list consoleOpenAIModelList
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil || len(list.Data) == 0 {
		return nil, false
	}
	models := make([]string, 0, len(list.Data))
	for _, model := range list.Data {
		if id := strings.TrimSpace(model.ID); id != "" {
			models = append(models, id)
		}
	}
	return models, len(models) > 0
}

func consoleNormalizeProvider(p provider.Provider) (provider.Provider, bool) {
	changed := false
	if p.Gemini != "" && p.Chat == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, ok := consoleOpenAIModels(ctx, p.Gemini, p.Key)
		cancel()
		if ok {
			p.Chat = p.Gemini
			p.Gemini = ""
			p.BaseAPI = string(provider.Chat)
			changed = true
		}
	}
	ensureV1 := func(raw string) (string, bool) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" {
			return raw, false
		}
		u, err := url.Parse(trimmed)
		if err != nil || (u.Path != "" && u.Path != "/") {
			return raw, false
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if _, ok := consoleOpenAIModels(ctx, trimmed+"/v1", p.Key); ok {
			return trimmed + "/v1", true
		}
		return raw, false
	}
	if next, ok := ensureV1(p.Chat); ok {
		p.Chat = next
		changed = true
	}
	if next, ok := ensureV1(p.Responses); ok {
		p.Responses = next
		changed = true
	}
	return p, changed
}

func consoleSaveProvider(in consoleProviderInput) error {
	_, _, err := saveConsoleProvider(in)
	return err
}

func consoleSafeSlug(prefix, raw string) string {
	if s := provider.Slug(raw); s != "" {
		return s
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(raw)))
	return prefix + "-" + hex.EncodeToString(sum[:])[:6]
}

func saveConsoleProvider(in consoleProviderInput) (string, consoleCatalogResult, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = strings.TrimSpace(in.ID)
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = consoleSafeSlug("svc", name)
	}
	base := strings.TrimSpace(in.BaseURL)
	if base == "" {
		return "", consoleCatalogResult{}, fmt.Errorf("请输入 Base URL")
	}
	if !provider.BillingOK(in.Billing) {
		return "", consoleCatalogResult{}, fmt.Errorf("请选择有效的计费类型")
	}
	p := provider.Provider{ID: id, Name: name, Key: strings.TrimSpace(in.APIKey), Billing: in.Billing}
	if p.Billing == "" {
		p.Billing = provider.BillingPAYG
	}
	if existing, err := provider.Find(id); err == nil {
		if existing.Account != nil || existing.IsPlugin() {
			return "", consoleCatalogResult{}, fmt.Errorf("此编辑器仅管理自定义 API 服务")
		}
		key := p.Key
		p = *existing
		p.Name = name
		if key != "" {
			p.Key = key
		}
		if in.Billing != "" {
			p.Billing = in.Billing
		}
		p.Chat, p.Responses, p.Anthropic, p.Gemini, p.BaseAPI = "", "", "", "", ""
		if in.Models != nil {
			p.Models = nil
		}
	}

	switch strings.ToLower(strings.TrimSpace(in.Protocol)) {
	case "responses":
		p.Responses = base
	case "anthropic":
		p.Anthropic = base
	case "gemini":
		p.Gemini = base
	default:
		p.Chat = base
	}
	for _, model := range in.Models {
		if model = strings.TrimSpace(model); model != "" {
			p.Models = append(p.Models, model)
		}
	}
	if normalized, changed := consoleNormalizeProvider(p); changed {
		p = normalized
	}
	if err := provider.Save(p); err != nil {
		return "", consoleCatalogResult{}, err
	}
	// Fetch the vendor's model list immediately. A failed list request leaves
	// the provider saved, so the next refresh can retry without losing it.
	saved, err := provider.Find(p.ID)
	if err != nil {
		return p.ID, consoleCatalogResult{Error: "已保存的服务商暂时无法读取"}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	catRes := refreshConsoleCatalog(ctx, *saved)
	if refreshed, findErr := provider.Find(p.ID); findErr == nil {
		saved = refreshed
	}
	if in.InputPrice != nil && in.OutputPrice != nil && *in.InputPrice >= 0 && *in.OutputPrice >= 0 {
		for _, m := range consoleProviderModels(*saved) {
			_ = provider.SetModelPrice(p.ID+"/"+m, &catalog.Price{Input: *in.InputPrice, Output: *in.OutputPrice})
		}
	}
	if (in.QuotaUSD != nil || strings.TrimSpace(in.ExpiresUntil) != "") && saved.Key != "" {
		_ = applyConsoleKeyQuota(p.ID, provider.KeyID(saved.Key), in.QuotaUSD, in.ExpiresUntil, "", false)
	}
	return p.ID, catRes, nil
}

func applyConsoleKeyQuota(providerID, keyRef string, quotaUSD *float64, expiresUntil, refillEvery string, clear bool) error {
	if clear {
		return provider.SetKeyOwnBalance(providerID, keyRef, nil)
	}
	var amount float64
	if quotaUSD != nil {
		amount = *quotaUSD
	}
	until := strings.TrimSpace(expiresUntil)
	_ = provider.SetKeyOwnBalance(providerID, keyRef, nil)
	b := &provider.OwnBalance{}
	if until != "" && amount > 0 {
		b.USD = 0
		b.Expiring = []provider.Expiring{{
			Amount: amount,
			Until:  until,
			At:     time.Now().UTC(),
		}}
	} else {
		b.USD = amount
	}
	switch strings.ToLower(strings.TrimSpace(refillEvery)) {
	case "day", "daily":
		b.Refill = &provider.Refill{Every: provider.RefillDay}
	case "week", "weekly":
		b.Refill = &provider.Refill{Every: provider.RefillWeek, Day: 1}
	case "month", "monthly":
		b.Refill = &provider.Refill{Every: provider.RefillMonth, Day: 1}
	}
	return provider.SetKeyOwnBalance(providerID, keyRef, b)
}

func writeConsoleCodexProfile(dir string, model, base, wire string) error {
	if wire != "responses" && wire != "chat" {
		return fmt.Errorf("Codex 只支持 OpenAI Responses 或 Chat 接口")
	}
	config := strings.Join([]string{
		"model = " + strconv.Quote(model),
		"model_provider = \"modelfuse\"",
		"",
		"[model_providers.modelfuse]",
		"name = \"ModelFuse\"",
		"base_url = " + strconv.Quote(base),
		"wire_api = " + strconv.Quote(wire),
		"env_key = \"MODELFUSE_AGENT_KEY\"",
		"",
	}, "\n")
	return os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600)
}

func codexDirectConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex", "config.toml")
}

func codexDirectBackupPath() string {
	return filepath.Join(settings.Dir(), "backups", "codex-config.toml.bak")
}

func codexDirectStatus() (connected bool, hasBackup bool) {
	if _, err := os.Stat(codexDirectBackupPath()); err == nil {
		hasBackup = true
	}
	b, err := os.ReadFile(codexDirectConfigPath())
	if err != nil {
		return false, hasBackup
	}
	text := string(b)
	if strings.Contains(text, `model_provider = "modelfuse"`) && strings.Contains(text, `[model_providers.modelfuse]`) {
		connected = true
	}
	return connected, hasBackup
}

func upsertCodexDirectTOML(orig, model, gatewayURL, token, catalogRef string) string {
	norm := strings.ReplaceAll(orig, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	out := make([]string, 0, len(lines)+12)
	baseRoot := strings.TrimRight(gatewayURL, "/")
	codexBase := baseRoot + "/backend-api/codex"
	inSection := ""
	skipSection := false
	seenModel := false
	seenProvider := false
	seenCatalog := false
	seenOpenAIBase := false
	insertedTop := false

	insertMissingTop := func() {
		if insertedTop {
			return
		}
		insertedTop = true
		if !seenModel {
			out = append(out, "model = "+strconv.Quote(model))
		}
		if !seenProvider {
			out = append(out, `model_provider = "modelfuse"`)
		}
		if !seenOpenAIBase {
			out = append(out, "openai_base_url = "+strconv.Quote(codexBase))
		}
		if catalogRef != "" && !seenCatalog {
			out = append(out, "model_catalog_json = "+strconv.Quote(catalogRef))
		}
	}

	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			if inSection == "" {
				insertMissingTop()
			}
			inSection = trim
			if trim == "[model_providers.modelfuse]" {
				skipSection = true
				continue
			}
			skipSection = false
			out = append(out, line)
			continue
		}
		if skipSection {
			continue
		}
		if inSection == "[model_providers.modelfuse]" || inSection == "[model_providers.OpenAI]" {
			if strings.HasPrefix(trim, "base_url ") || strings.HasPrefix(trim, "base_url=") {
				out = append(out, "base_url = "+strconv.Quote(codexBase))
				continue
			}
			if strings.HasPrefix(trim, "experimental_bearer_token ") || strings.HasPrefix(trim, "experimental_bearer_token=") {
				out = append(out, "experimental_bearer_token = "+strconv.Quote(token))
				continue
			}
		}
		if inSection == "" {
			if strings.HasPrefix(trim, "model ") || strings.HasPrefix(trim, "model=") {
				out = append(out, "model = "+strconv.Quote(model))
				seenModel = true
				continue
			}
			if strings.HasPrefix(trim, "model_provider ") || strings.HasPrefix(trim, "model_provider=") {
				out = append(out, `model_provider = "modelfuse"`)
				seenProvider = true
				continue
			}
			if strings.HasPrefix(trim, "openai_base_url ") || strings.HasPrefix(trim, "openai_base_url=") {
				out = append(out, "openai_base_url = "+strconv.Quote(codexBase))
				seenOpenAIBase = true
				continue
			}
			if catalogRef != "" && (strings.HasPrefix(trim, "model_catalog_json ") || strings.HasPrefix(trim, "model_catalog_json=")) {
				out = append(out, "model_catalog_json = "+strconv.Quote(catalogRef))
				seenCatalog = true
				continue
			}
		}
		out = append(out, line)
	}
	if inSection == "" {
		insertMissingTop()
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	out = append(out,
		"",
		"[model_providers.modelfuse]",
		`name = "ModelFuse"`,
		"base_url = "+strconv.Quote(codexBase),
		`wire_api = "responses"`,
		"experimental_bearer_token = "+strconv.Quote(token),
		"requires_openai_auth = true",
		"",
	)
	return strings.Join(out, "\n")
}

func writeConsoleCodexCatalogJSON(codexDir, routedModel string) (string, error) {
	defer provider.Hold()()
	shown, _ := provider.CatalogFor("codex")
	ms := provider.CodexCatalog(shown)
	hasRouted := false
	for _, m := range ms {
		if m.ID == routedModel {
			hasRouted = true
			break
		}
	}
	if routedModel != "" && !hasRouted {
		ms = append([]catalog.Model{{ID: routedModel, Name: routedModel}}, ms...)
	}
	entries := codexcat.Entries(ms, 0)
	payload := map[string]any{"models": entries}
	b, err := json.MarshalIndent(payload, "", " ")
	if err != nil {
		return "", err
	}
	const fileName = "modelfuse-models.json"
	if err := edit.WriteAtomic(filepath.Join(codexDir, fileName), append(b, '\n')); err != nil {
		return "", err
	}
	return fileName, nil
}

func syncCodexCatalogIfConnected() {
	connected, _ := codexDirectStatus()
	if !connected {
		return
	}
	cfgPath := codexDirectConfigPath()
	if cfgPath == "" {
		return
	}
	routed := ""
	if prof, err := readConsoleProfile("codex"); err == nil {
		routed = prof.Model
	}
	_, _ = writeConsoleCodexCatalogJSON(filepath.Dir(cfgPath), routed)
}

func consoleHotRoute(agentID, requestedModel string) string {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || agentID == "ModelFuse-Model-Test" {
		return ""
	}
	if prof, err := readConsoleProfile(agentID); err == nil && strings.TrimSpace(prof.Model) != "" {
		target := strings.TrimSpace(prof.Model)
		// If the user bound this Agent to a routing group, hot-apply it live
		// so changes in ModelFuse take effect immediately without restarting the Agent.
		if strings.HasPrefix(target, "group/") {
			return target
		}
		// If the requested model's provider is currently disabled or unknown,
		// automatically fall back to the Agent's active ModelFuse target.
		if _, _, ok := provider.Resolve(requestedModel); !ok {
			return target
		}
	}
	// Even without a saved group binding, if the requested model's provider was
	// switched off, rescue it into any enabled routing group that includes it.
	if _, _, ok := provider.Resolve(requestedModel); !ok {
		for _, g := range provider.Groups() {
			if _, _, gOK := provider.Resolve("group/" + g.ID); !gOK {
				continue
			}
			for _, m := range g.Members {
				if m == requestedModel {
					return "group/" + g.ID
				}
			}
		}
	}
	return ""
}

func connectConsoleCodexDirect(routedModel, gatewayURL, token string) error {
	cfgPath := codexDirectConfigPath()
	if cfgPath == "" {
		return fmt.Errorf("无法定位本机 ~/.codex/config.toml")
	}
	codexDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		return err
	}
	origBytes, err := os.ReadFile(cfgPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	backupPath := codexDirectBackupPath()
	if _, statErr := os.Stat(backupPath); os.IsNotExist(statErr) && len(origBytes) > 0 {
		if err := os.MkdirAll(filepath.Dir(backupPath), 0o700); err != nil {
			return err
		}
		if err := edit.WriteAtomic(backupPath, origBytes); err != nil {
			return err
		}
	}
	catalogRef, err := writeConsoleCodexCatalogJSON(codexDir, routedModel)
	if err != nil {
		return err
	}
	updated := upsertCodexDirectTOML(string(origBytes), routedModel, gatewayURL, token, catalogRef)
	return edit.WriteAtomic(cfgPath, []byte(updated))
}

func restoreConsoleCodexDirect() error {
	cfgPath := codexDirectConfigPath()
	backupPath := codexDirectBackupPath()
	b, err := os.ReadFile(backupPath)
	if err != nil {
		return fmt.Errorf("未找到原 Codex 配置备份文件")
	}
	if err := edit.WriteAtomic(cfgPath, b); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(filepath.Dir(cfgPath), "modelfuse-models.json"))
	_ = os.Remove(backupPath)
	return nil
}

func writeConsoleAntigravityProfile(dir, gatewayURL, key, model string) error {
	config := map[string]any{
		"gateway": map[string]any{
			"enabled": true, "url": gatewayURL, "apiKey": key, "wireProtocol": "openai",
		},
		"models": map[string]any{
			"defaultModelId": model,
			"listSource":     strings.TrimRight(gatewayURL, "/") + "/v1/models?format=antigravity",
		},
	}
	b, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	for _, path := range []string{
		filepath.Join(dir, ".gemini", "config", "config.json"),
		filepath.Join(dir, ".antigravity", "settings.json"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func writeConsoleAgyProfile(dir, gatewayURL, key, model string) error {
	config := map[string]any{
		"modelProvider": "gemini",
		"model":         model,
		"customModelsConfig": map[string]any{"customModels": []map[string]any{{
			"modelName": model, "modelDisplayName": model, "apiProvider": "google-genai",
		}}},
	}
	b, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, ".gemini", "antigravity-cli", "modelfuse-settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return nil
}

func writeConsoleVSCodeProfile(dir, gatewayURL, key, model string) error {
	userDir := filepath.Join(dir, "User")
	if err := os.MkdirAll(userDir, 0o700); err != nil {
		return err
	}
	settingsCfg := map[string]any{
		"chat.defaultModel": model,
	}
	sb, err := json.MarshalIndent(settingsCfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(userDir, "settings.json"), append(sb, '\n'), 0o600); err != nil {
		return err
	}
	modelsCfg := []map[string]any{{
		"vendor": "customendpoint",
		"name":   "modelfuse",
		"models": []map[string]any{{
			"id":              model,
			"name":            model,
			"url":             strings.TrimRight(gatewayURL, "/") + "/v1/chat/completions",
			"toolCalling":     true,
			"vision":          true,
			"maxInputTokens":  128000,
			"maxOutputTokens": 16384,
			"requestHeaders": map[string]string{
				"Authorization": "Bearer " + key,
			},
		}},
	}}
	mb, err := json.MarshalIndent(modelsCfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(userDir, "chatLanguageModels.json"), append(mb, '\n'), 0o600)
}

func writeConsoleCursorProfile(dir, gatewayURL, key, model string) error {
	cursorDir := filepath.Join(dir, ".cursor")
	if err := os.MkdirAll(cursorDir, 0o700); err != nil {
		return err
	}
	cfg := map[string]any{
		"hasChangedDefaultModel": true,
		"model": map[string]any{
			"modelId":        model,
			"displayModelId": model,
			"displayName":    model,
		},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(cursorDir, "cli-config.json"), append(b, '\n'), 0o600)
}

func writeConsoleClaudeProfile(dir, gatewayURL, key, model string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	cfg := map[string]any{
		"model": model,
		"env": map[string]string{
			"ANTHROPIC_BASE_URL":   gatewayURL,
			"ANTHROPIC_AUTH_TOKEN": key,
			"ANTHROPIC_MODEL":      model,
		},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "settings.json"), append(b, '\n'), 0o600)
}

func writeConsoleOpenCodeProfile(dir, gatewayURL, key, model string) error {
	ocDir := filepath.Join(dir, "opencode")
	if err := os.MkdirAll(ocDir, 0o700); err != nil {
		return err
	}
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"model":   "modelfuse/" + model,
		"provider": map[string]any{
			"modelfuse": map[string]any{
				"npm":  "@ai-sdk/openai-compatible",
				"name": "ModelFuse",
				"options": map[string]string{
					"baseURL": strings.TrimRight(gatewayURL, "/") + "/v1",
					"apiKey":  key,
				},
				"models": map[string]any{
					model: map[string]string{"name": model},
				},
			},
		},
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(ocDir, "opencode.json"), append(b, '\n'), 0o600)
}

func consoleLaunchCommand(id, dir, gatewayURL, key, model string) string {
	v1 := strings.TrimRight(gatewayURL, "/") + "/v1"
	switch id {
	case "vscode", "vscode-insiders", "vscodium":
		bin := id
		if id == "vscode" {
			bin = "code"
		}
		return fmt.Sprintf(`%s --user-data-dir %q`, bin, dir)
	case "cursor", "cursor-local":
		return fmt.Sprintf(`$env:CURSOR_LOCAL_AGENT_BASE_URL=%q; $env:CURSOR_LOCAL_AGENT_API_KEY=%q; $env:OPENAI_BASE_URL=%q; $env:OPENAI_API_KEY=%q; cursor-agent --model %q`, v1, key, v1, key, model)
	case "claude":
		return fmt.Sprintf(`$env:CLAUDE_CONFIG_DIR=%q; $env:ANTHROPIC_BASE_URL=%q; $env:ANTHROPIC_AUTH_TOKEN=%q; claude --model %q`, dir, gatewayURL, key, model)
	case "opencode":
		return fmt.Sprintf(`$env:XDG_CONFIG_HOME=%q; opencode -m %q`, dir, "modelfuse/"+model)
	case "codex":
		return fmt.Sprintf(`$env:CODEX_HOME=%q; $env:MODELFUSE_AGENT_KEY=%q; codex`, dir, key)
	case "antigravity":
		return fmt.Sprintf(`$env:AGY_LLM_GATEWAY_URL=%q; $env:AGY_LLM_GATEWAY_API_KEY=%q; antigravity --user-data-dir %q`, gatewayURL, key, dir)
	default:
		return fmt.Sprintf(`$env:OPENAI_BASE_URL=%q; $env:OPENAI_API_KEY=%q; $env:OPENAI_MODEL=%q`, v1, key, model)
	}
}

func startConsoleAgent(id string, model, gatewayURL string) (bool, string, error) {
	profile := consoleProfileDir(id)
	key := gateway.TokenFor(id)
	if os.Getenv("MODELFUSE_CONSOLE_NO_START") == "1" {
		return false, "已生成独立网关配置（测试模式未启动 Agent）", nil
	}
	switch id {
	case "codex":
		bin := proc.FindTool("codex")
		if bin == "" {
			return false, "找不到 Codex CLI，已生成独立配置", nil
		}
		cmd := proc.Command(bin)
		cmd.Env = append(os.Environ(), "CODEX_HOME="+profile, "MODELFUSE_AGENT_KEY="+key)
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用独立 CODEX_HOME 的 Codex 会话", nil
	case "antigravity", "agy":
		bin := proc.FindTool(id)
		if bin == "" && id == "antigravity" {
			bin = filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "antigravity", "Antigravity.exe")
		}
		if bin == "" {
			return false, "找不到 Antigravity 可执行文件，已生成独立启动配置", nil
		}
		cmd := proc.Command(bin)
		cmd.Env = append(os.Environ(),
			"HOME="+profile, "USERPROFILE="+profile,
			"APPDATA="+filepath.Join(profile, "AppData", "Roaming"),
			"LOCALAPPDATA="+filepath.Join(profile, "AppData", "Local"),
			"GEMINI_API_KEY="+key,
			"GOOGLE_GEMINI_BASE_URL="+gatewayURL,
		)
		if id == "antigravity" {
			cmd.Env = append(cmd.Env, "AGY_LLM_GATEWAY_URL="+gatewayURL, "AGY_LLM_GATEWAY_API_KEY="+key, "AGY_LLM_GATEWAY_WIRE_PROTOCOL=openai")
			cmd.Args = append(cmd.Args, "--user-data-dir", profile)
		} else {
			cmd.Args = append(cmd.Args, "--settings", filepath.Join(profile, ".gemini", "antigravity-cli", "modelfuse-settings.json"), "--model", model)
		}
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用 ModelFuse 独立环境的 Antigravity 会话", nil
	case "vscode", "vscode-insiders", "vscodium":
		toolName := "code"
		if id == "vscode-insiders" {
			toolName = "code-insiders"
		} else if id == "vscodium" {
			toolName = "codium"
		}
		bin := proc.FindTool(toolName)
		if bin == "" && id == "vscode" {
			candidate := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Microsoft VS Code", "Code.exe")
			if _, stErr := os.Stat(candidate); stErr == nil {
				bin = candidate
			}
		}
		if bin == "" {
			return false, "找不到 VS Code 可执行文件，已生成独立配置目录", nil
		}
		cmd := proc.Command(bin, "--user-data-dir", profile)
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用 ModelFuse 独立环境的 VS Code 会话", nil
	case "cursor", "cursor-local":
		bin := proc.FindTool("cursor-agent")
		if bin == "" {
			candidate := filepath.Join(os.Getenv("LOCALAPPDATA"), "cursor-agent", "cursor-agent.cmd")
			if _, stErr := os.Stat(candidate); stErr == nil {
				bin = candidate
			}
		}
		if bin == "" {
			return false, "已保存独立 Cursor 配置，可复制启动命令在终端运行", nil
		}
		v1 := strings.TrimRight(gatewayURL, "/") + "/v1"
		cmd := proc.Command(bin, "--model", model)
		cmd.Env = append(os.Environ(),
			"HOME="+profile,
			"USERPROFILE="+profile,
			"CURSOR_LOCAL_AGENT_BASE_URL="+v1,
			"CURSOR_LOCAL_AGENT_API_KEY="+key,
			"OPENAI_BASE_URL="+v1,
			"OPENAI_API_KEY="+key,
		)
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用 ModelFuse 独立环境的 Cursor CLI 会话", nil
	case "claude":
		bin := proc.FindTool("claude")
		if bin == "" {
			return false, "已保存独立 Claude Code 配置，可复制启动命令在终端运行", nil
		}
		cmd := proc.Command(bin, "--model", model)
		cmd.Env = append(os.Environ(),
			"CLAUDE_CONFIG_DIR="+profile,
			"ANTHROPIC_BASE_URL="+gatewayURL,
			"ANTHROPIC_AUTH_TOKEN="+key,
			"ANTHROPIC_MODEL="+model,
		)
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用独立 CLAUDE_CONFIG_DIR 的 Claude Code 会话", nil
	case "opencode":
		bin := proc.FindTool("opencode")
		if bin == "" {
			return false, "已保存独立 OpenCode 配置，可复制启动命令在终端运行", nil
		}
		cmd := proc.Command(bin, "-m", "modelfuse/"+model)
		cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+profile)
		if err := proc.StartReaped(cmd); err != nil {
			return false, "", err
		}
		return true, "已启动使用独立配置的 OpenCode 会话", nil
	default:
		return false, "已保存独立配置，可复制网关启动环境变量运行", nil
	}
}

func consoleInjectAgent(id string, in consoleInjectionInput) (consoleInjectionResult, error) {
	if !consoleSupportedAgent(id) {
		return consoleInjectionResult{}, fmt.Errorf("%s 暂未实现独立接入", id)
	}
	if _, err := agent.Find(id); err != nil {
		return consoleInjectionResult{}, err
	}
	if in.Provider == "@groups" {
		if _, _, ok := provider.GroupFinder()(in.Model); !ok {
			return consoleInjectionResult{}, fmt.Errorf("请选择可用的路由组")
		}
		return saveConsoleProfile(id, in.Provider, in.Model, nil)
	}
	p, err := provider.Find(strings.TrimSpace(in.Provider))
	if err != nil {
		return consoleInjectionResult{}, err
	}
	if normalized, changed := consoleNormalizeProvider(*p); changed {
		if err := provider.Save(normalized); err != nil {
			return consoleInjectionResult{}, err
		}
		p, err = provider.Find(normalized.ID)
		if err != nil {
			return consoleInjectionResult{}, err
		}
	}
	model := strings.TrimSpace(in.Model)
	models := consoleProviderModels(*p)
	if model == "" || !slices.Contains(models, model) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		fetched, fetchErr := p.Fetch(ctx)
		cancel()
		if fetchErr == nil {
			for _, candidate := range fetched {
				id := strings.TrimSpace(candidate.ID)
				if id == "" || slices.Contains(models, id) {
					continue
				}
				models = append(models, id)
			}
		}
	}
	if model == "" && len(models) > 0 {
		model = models[0]
	}
	if model == "" {
		return consoleInjectionResult{}, fmt.Errorf("%s 没有可注入的模型", p.Name)
	}
	base, _ := consoleProviderBase(*p, "")
	if base == "" && p.Account == nil && !p.IsPlugin() {
		return consoleInjectionResult{}, fmt.Errorf("%s 没有可用的上游 API 地址", p.Name)
	}
	if !slices.Contains(models, model) {
		return consoleInjectionResult{}, fmt.Errorf("所选模型已不在服务商目录中")
	}
	if strings.TrimSpace(in.Account) != "" && p.Account == nil && !p.IsPlugin() {
		_ = provider.UseKey(p.ID, strings.TrimSpace(in.Account))
	}
	return saveConsoleProfile(id, p.ID, consoleGatewayModel(p.ID, model), models)
}

func saveConsoleProfile(id, providerID, routedModel string, models []string) (consoleInjectionResult, error) {
	gatewayURL := gateway.URL()
	if gw := served.Load(); gw != nil && gw.Addr() != "" {
		gatewayURL = "http://" + gw.Addr()
	}
	dir := consoleProfileDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return consoleInjectionResult{}, err
	}
	token := gateway.TokenFor(id)
	launchCmd := consoleLaunchCommand(id, dir, gatewayURL, token, routedModel)
	meta := map[string]string{
		"agent":         id,
		"provider":      providerID,
		"model":         routedModel,
		"gatewayURL":    gatewayURL,
		"launchCommand": launchCmd,
	}
	metaBytes, _ := json.MarshalIndent(meta, "", "  ")
	switch id {
	case "codex":
		if err := writeConsoleCodexProfile(dir, routedModel, strings.TrimRight(gatewayURL, "/")+"/v1", "responses"); err != nil {
			return consoleInjectionResult{}, err
		}
	case "antigravity":
		if err := writeConsoleAntigravityProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	case "agy":
		if err := writeConsoleAgyProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	case "vscode", "vscode-insiders", "vscodium":
		if err := writeConsoleVSCodeProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	case "cursor", "cursor-local":
		if err := writeConsoleCursorProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	case "claude":
		if err := writeConsoleClaudeProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	case "opencode":
		if err := writeConsoleOpenCodeProfile(dir, gatewayURL, token, routedModel); err != nil {
			return consoleInjectionResult{}, err
		}
	}
	if err := edit.WriteAtomic(filepath.Join(dir, "profile.json"), append(metaBytes, '\n')); err != nil {
		return consoleInjectionResult{}, err
	}
	if id == "codex" {
		syncCodexCatalogIfConnected()
	}
	return consoleInjectionResult{
		Agent:         id,
		Provider:      providerID,
		Model:         routedModel,
		ProfileDir:    dir,
		Detail:        "独立网关配置已保存",
		GatewayURL:    gatewayURL,
		LaunchCommand: launchCmd,
		Models:        models,
	}, nil
}
