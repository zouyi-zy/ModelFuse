package gui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"modelfuse/internal/catalog"
	"modelfuse/internal/gateway"
	"modelfuse/internal/provider"
	"modelfuse/internal/redact"
)

type consoleCatalogResult struct {
	Count int    `json:"count"`
	Error string `json:"error,omitempty"`
}

func refreshConsoleCatalog(ctx context.Context, p provider.Provider) consoleCatalogResult {
	models, err := p.Fetch(ctx)
	if err == nil {
		return consoleCatalogResult{Count: len(models)}
	}
	var refusal *catalog.ListError
	if errors.As(err, &refusal) {
		message := consoleProviderError(p, refusal.Msg)
		detail := fmt.Sprintf("模型目录请求失败（HTTP %d）", refusal.Status)
		if message != "" {
			detail += " · " + message
		}
		return consoleCatalogResult{Error: detail}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return consoleCatalogResult{Error: "读取模型目录超时"}
	}
	return consoleCatalogResult{Error: "无法从服务商读取模型目录，请检查 API 地址和协议"}
}

func consoleProviderError(p provider.Provider, message string) string {
	if p.Key != "" {
		message = strings.ReplaceAll(message, p.Key, "[已隐藏]")
	}
	for _, key := range p.Keys {
		if key.Key != "" {
			message = strings.ReplaceAll(message, key.Key, "[已隐藏]")
		}
	}
	return redact.Scrub(message)
}

func consoleSupportedAgent(id string) bool {
	switch id {
	case "antigravity", "agy", "codex",
		"vscode", "vscode-insiders", "vscodium",
		"cursor", "cursor-local",
		"claude", "opencode", "gemini", "qwen", "cline", "goose", "kimi":
		return true
	}
	return false
}

func readConsoleProfile(id string) (consoleInjectionResult, error) {
	result := consoleInjectionResult{Agent: id, ProfileDir: consoleProfileDir(id)}
	b, err := os.ReadFile(filepath.Join(result.ProfileDir, "profile.json"))
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(b, &result); err != nil {
		return result, err
	}
	if result.Agent != id || result.Model == "" {
		return result, fmt.Errorf("无效的 ModelFuse 配置")
	}
	return result, nil
}

// Legacy management handlers include writes to the user's active Agent files.
// The console exposes only handlers that act on ModelFuse-owned state.
func consoleRoutesOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") {
			readOnly := slices.Contains([]string{
				"/api/state",
				"/api/providers",
				"/api/upstream",
				"/api/usage",
				"/api/usage/quotas",
				"/api/usage/requests",
				"/api/gateway/trace",
				"/api/gateway/route",
				"/api/gateway/history",
				"/api/login/usage",
			}, p)
			local := strings.HasPrefix(p, "/api/model-fuse/") ||
				strings.HasPrefix(p, "/api/simple-routing/") ||
				p == "/api/simple-routing" ||
				p == "/api/signin" ||
				strings.HasPrefix(p, "/api/signin/") ||
				strings.HasPrefix(p, "/api/window/") ||
				p == "/api/gateway/pause" ||
				p == "/api/gateway/unrest" ||
				p == "/api/usage/quotas/refresh" ||
				p == "/api/usage/codex-reset" ||
				p == "/api/settings/codex-auto-reset"
			if !local && !(readOnly && r.Method == http.MethodGet) {
				http.NotFound(w, r)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func consoleControlRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/model-fuse/agents/launch/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !consoleSupportedAgent(id) {
			http.NotFound(w, r)
			return
		}
		profile, err := readConsoleProfile(id)
		if err != nil {
			fail(w, fmt.Errorf("请先保存此 Agent 的网关配置"))
			return
		}
		gw := served.Load()
		if gw == nil || gw.Addr() == "" || profile.GatewayURL != "http://"+gw.Addr() {
			fail(w, fmt.Errorf("此配置指向的 ModelFuse 网关未运行，请确认网关地址后重新保存"))
			return
		}
		profile.Started, profile.Detail, err = startConsoleAgent(id, profile.Model, profile.GatewayURL)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, profile)
	})
	mux.HandleFunc("POST /api/model-fuse/agents/connect-codex", func(w http.ResponseWriter, r *http.Request) {
		var in consoleInjectionInput
		_ = json.NewDecoder(r.Body).Decode(&in)
		var profile consoleInjectionResult
		var err error
		if strings.TrimSpace(in.Provider) != "" && strings.TrimSpace(in.Model) != "" {
			profile, err = consoleInjectAgent("codex", in)
			if err != nil {
				fail(w, err)
				return
			}
		} else {
			profile, err = readConsoleProfile("codex")
			if err != nil {
				fail(w, fmt.Errorf("请先在上方为 Codex 选择模型并点击「保存网关配置」"))
				return
			}
		}
		gwURL := gateway.URL()
		if gw := served.Load(); gw != nil && gw.Addr() != "" {
			gwURL = "http://" + gw.Addr()
		}
		token := gateway.TokenFor("codex")
		if err := connectConsoleCodexDirect(profile.Model, gwURL, token); err != nil {
			fail(w, err)
			return
		}
		_ = consoleSetAgentConnected("codex", true)
		writeJSON(w, map[string]any{
			"ok":      true,
			"model":   profile.Model,
			"gateway": gwURL,
			"path":    codexDirectConfigPath(),
			"detail":  "已直接写入 ~/.codex/config.toml（原配置已自动备份，可随时一键恢复）",
		})
	})
	mux.HandleFunc("POST /api/model-fuse/agents/restore-codex", func(w http.ResponseWriter, r *http.Request) {
		if err := restoreConsoleCodexDirect(); err != nil {
			fail(w, err)
			return
		}
		_ = consoleSetAgentConnected("codex", false)
		writeJSON(w, map[string]any{
			"ok":     true,
			"detail": "已恢复原始 ~/.codex/config.toml 配置",
		})
	})
	mux.HandleFunc("POST /api/model-fuse/oauth/{action}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent string `json:"agent"`
			User  string `json:"user"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		if strings.TrimSpace(in.Agent) == "" || strings.TrimSpace(in.User) == "" {
			fail(w, fmt.Errorf("请指定订阅平台和账号"))
			return
		}
		var err error
		switch r.PathValue("action") {
		case "switch":
			err = provider.SwitchLogin(in.Agent, in.User)
			if err == nil {
				provider.NoteReordered(in.Agent)
			}
		case "on", "off":
			err = provider.SetLoginOn(in.Agent, in.User, r.PathValue("action") == "on")
		case "forget":
			err = provider.ForgetLogin(in.Agent, in.User)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /api/model-fuse/providers/toggle/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		var in struct {
			Off *bool `json:"off"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in.Off != nil {
			p.Off = *in.Off
		} else {
			p.Off = !p.Off
		}
		if err := provider.Save(*p); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "off": p.Off})
	})
	mux.HandleFunc("POST /api/model-fuse/provider-price", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model         string
			Input, Output *float64
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		if _, _, ok := strings.Cut(in.Model, "/"); !ok || in.Input == nil || in.Output == nil {
			fail(w, fmt.Errorf("请填写模型的输入和输出价格"))
			return
		}
		if err := provider.SetModelPrice(in.Model, &catalog.Price{Input: *in.Input, Output: *in.Output}); err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/model-fuse/provider-key/{action}/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		p, err := provider.Find(id)
		if err != nil || p.Account != nil || p.IsPlugin() {
			fail(w, fmt.Errorf("请选择自定义 API 服务"))
			return
		}
		var in struct {
			Name         string   `json:"name"`
			Key          string   `json:"key"`
			Ref          string   `json:"ref"`
			On           *bool    `json:"on"`
			QuotaUSD     *float64 `json:"quotaUSD"`
			ExpiresUntil string   `json:"expiresUntil"`
			Refill       string   `json:"refill"`
			Clear        bool     `json:"clear"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		switch r.PathValue("action") {
		case "add":
			trimmedKey := strings.TrimSpace(in.Key)
			if trimmedKey == "" {
				fail(w, fmt.Errorf("请输入 API Key"))
				return
			}
			err = provider.AddKey(id, strings.TrimSpace(in.Name), trimmedKey, "")
			if err == nil && (in.QuotaUSD != nil || strings.TrimSpace(in.ExpiresUntil) != "") {
				err = applyConsoleKeyQuota(id, provider.KeyID(trimmedKey), in.QuotaUSD, in.ExpiresUntil, in.Refill, false)
			}
		case "use":
			err = provider.UseKey(id, in.Ref)
		case "toggle":
			on := true
			if in.On != nil {
				on = *in.On
			}
			err = provider.SetKeyOn(id, in.Ref, on)
		case "delete":
			err = provider.RemoveKey(id, in.Ref)
		case "quota":
			ref := strings.TrimSpace(in.Ref)
			if ref == "" && p.Key != "" {
				ref = provider.KeyID(p.Key)
			}
			err = applyConsoleKeyQuota(id, ref, in.QuotaUSD, in.ExpiresUntil, in.Refill, in.Clear)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			fail(w, fmt.Errorf("无法更新服务商账号 / Key：%v", err))
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/model-fuse/groups", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, provider.Groups())
	})
	mux.HandleFunc("POST /api/model-fuse/groups", func(w http.ResponseWriter, r *http.Request) {
		var g struct {
			ID, Name, Routing string
			Members           []string
		}
		if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
			fail(w, err)
			return
		}
		members := make([]string, 0, len(g.Members))
		for _, member := range g.Members {
			if entry, ok := provider.EntryOf(member); !ok || entry.Group != "" {
				fail(w, fmt.Errorf("路由成员不可用：%s", member))
				return
			}
			if !slices.Contains(members, member) {
				members = append(members, member)
			}
		}
		if len(members) < 2 {
			fail(w, fmt.Errorf("路由组至少需要两个不同的模型"))
			return
		}
		routing := strings.TrimSpace(g.Routing)
		if routing == "" {
			routing = provider.Ordered
		}
		groupID := strings.TrimSpace(g.ID)
		if groupID == "" {
			groupID = consoleSafeSlug("grp", g.Name)
		}
		if err := provider.SaveGroup(provider.Group{ID: groupID, Name: g.Name, Members: members, Routing: routing, Affinity: provider.AffinitySession, FirstToken: 0, Patience: provider.PatienceOff}); err != nil {
			fail(w, err)
			return
		}
		syncCodexCatalogIfConnected()
		writeJSON(w, provider.Groups())
	})
	mux.HandleFunc("POST /api/model-fuse/groups/delete/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			http.NotFound(w, r)
			return
		}
		if err := provider.DeleteGroup(id); err != nil {
			fail(w, err)
			return
		}
		syncCodexCatalogIfConnected()
		writeJSON(w, provider.Groups())
	})
	mux.HandleFunc("POST /api/model-fuse/providers/probe/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		writeJSON(w, refreshConsoleCatalog(ctx, *p))
	})
	mux.HandleFunc("POST /api/model-fuse/providers/test-model/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := provider.Find(r.PathValue("id"))
		if err != nil || !p.On() || p.Account != nil || p.IsPlugin() {
			fail(w, fmt.Errorf("请选择已启用的 API 服务"))
			return
		}
		var in struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		if !slices.Contains(consoleProviderModels(*p), in.Model) {
			fail(w, fmt.Errorf("请选择服务商目录中的模型"))
			return
		}
		gw := served.Load()
		if gw == nil || gw.Addr() == "" {
			fail(w, fmt.Errorf("请先启动 ModelFuse 网关"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
		defer cancel()
		writeJSON(w, consoleTestModel(ctx, gw.Addr(), *p, in.Model))
	})
	mux.HandleFunc("POST /api/model-fuse/test-request", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model   string `json:"model"`
			Agent   string `json:"agent"`
			Prompt  string `json:"prompt"`
			TaskKey string `json:"taskKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, err)
			return
		}
		target := strings.TrimSpace(in.Model)
		if target == "" {
			fail(w, fmt.Errorf("请选择要测试的模型或路由组"))
			return
		}
		gw := served.Load()
		if gw == nil || gw.Addr() == "" {
			fail(w, fmt.Errorf("请先启动 ModelFuse 网关"))
			return
		}
		agentID := strings.TrimSpace(in.Agent)
		if agentID == "" {
			agentID = "vscode"
		}
		ua := consoleUserAgentFor(agentID)
		token := strings.TrimSpace(in.TaskKey)
		if token == "" {
			token = gateway.TokenFor(agentID)
		}
		prompt := strings.TrimSpace(in.Prompt)
		if prompt == "" {
			prompt = "请简短回复 OK。"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 75*time.Second)
		defer cancel()
		writeJSON(w, consoleStreamCall(ctx, gw.Addr(), target, ua, token, prompt, nil))
	})
}

func consoleUserAgentFor(agentID string) string {
	switch agentID {
	case "vscode", "vscode-insiders", "vscodium":
		return "GitHubCopilotChat/0.25.0"
	case "cursor", "cursor-local":
		return "cursor/0.48.0"
	case "claude":
		return "claude-cli/1.0.0"
	case "opencode":
		return "opencode/1.0.0"
	case "gemini":
		return "GeminiCLI/1.0.0"
	case "qwen":
		return "QwenCode/1.0.0"
	default:
		return agentID + "/1.0"
	}
}

func consoleTestModel(ctx context.Context, addr string, p provider.Provider, model string) map[string]any {
	target := p.ID + "/" + model
	return consoleStreamCall(ctx, addr, target, consoleUserAgentFor("vscode"), gateway.TokenFor("vscode"), "请用一句话回复 OK。", &p)
}

func consoleStreamCall(ctx context.Context, addr, target, ua, bearer, prompt string, scrub *provider.Provider) map[string]any {
	var body struct {
		Model    string              `json:"model"`
		Messages []map[string]string `json:"messages"`
		Stream   bool                `json:"stream"`
	}
	body.Model, body.Stream = target, true
	body.Messages = []map[string]string{{"role": "user", "content": prompt}}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/v1/chat/completions", bytes.NewReader(data))
	if err != nil {
		return map[string]any{"ok": false, "error": "无法创建网关测试请求"}
	}
	req.Header.Set("Content-Type", "application/json")
	if ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	req.Header.Set("X-ModelFuse-Raw-Model", "1")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	start := time.Now()
	res, err := consoleLocalHTTP.Do(req)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return map[string]any{"ok": false, "error": "等待模型响应超时"}
		}
		return map[string]any{"ok": false, "error": "无法连接 ModelFuse 网关"}
	}
	defer res.Body.Close()
	cleanErr := func(msg string) string {
		if scrub != nil {
			return consoleProviderError(*scrub, msg)
		}
		return redact.Scrub(msg)
	}
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var errBody struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &errBody)
		detail := strings.TrimSpace(errBody.Error.Message)
		if detail == "" {
			detail = strings.TrimSpace(errBody.Message)
		}
		if detail == "" && len(raw) > 0 {
			detail = strings.TrimSpace(string(raw))
		}
		message := fmt.Sprintf("模型请求未成功（HTTP %d）", res.StatusCode)
		if detail != "" {
			message += " · " + cleanErr(detail)
		}
		return map[string]any{"ok": false, "status": res.StatusCode, "error": message, "ms": time.Since(start).Milliseconds()}
	}

	ct := strings.ToLower(res.Header.Get("Content-Type"))
	servedModel := res.Header.Get("X-ModelFuse-Model")
	if !strings.Contains(ct, "text/event-stream") {
		var reply struct {
			Model   string `json:"model"`
			Choices []struct {
				Message struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"message"`
			} `json:"choices"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply)
		text := ""
		if len(reply.Choices) > 0 {
			text = strings.TrimSpace(reply.Choices[0].Message.Content)
			if text == "" {
				text = strings.TrimSpace(reply.Choices[0].Message.ReasoningContent)
			}
		}
		if err != nil || text == "" {
			message := "没有收到有效模型响应"
			if reply.Error.Message != "" {
				message += " · " + cleanErr(reply.Error.Message)
			}
			return map[string]any{"ok": false, "status": res.StatusCode, "error": message}
		}
		if servedModel == "" {
			servedModel = reply.Model
		}
		ms := time.Since(start).Milliseconds()
		return map[string]any{"ok": true, "status": 200, "served": servedModel, "reply": text, "ms": ms}
	}

	scanner := bufio.NewScanner(io.LimitReader(res.Body, 2<<20))
	scanner.Buffer(make([]byte, 0, 64<<10), 512<<10)
	var contentBuf, reasonBuf strings.Builder
	var ttftMs int64
	var streamErr string
	chunks := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error,omitempty"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		if chunk.Error != nil && chunk.Error.Message != "" {
			streamErr = chunk.Error.Message
			break
		}
		if servedModel == "" && chunk.Model != "" {
			servedModel = chunk.Model
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" || ch.Delta.ReasoningContent != "" {
				if ttftMs == 0 {
					ttftMs = time.Since(start).Milliseconds()
				}
				chunks++
			}
			if ch.Delta.Content != "" {
				contentBuf.WriteString(ch.Delta.Content)
			}
			if ch.Delta.ReasoningContent != "" {
				reasonBuf.WriteString(ch.Delta.ReasoningContent)
			}
		}
	}
	totalMs := time.Since(start).Milliseconds()
	if streamErr != "" {
		return map[string]any{"ok": false, "status": 502, "error": "流式响应中断 · " + cleanErr(streamErr), "ms": totalMs, "ttftMs": ttftMs}
	}
	text := strings.TrimSpace(contentBuf.String())
	if text == "" {
		text = strings.TrimSpace(reasonBuf.String())
	}
	if text == "" {
		return map[string]any{"ok": false, "status": 200, "error": "流式连接已建立但未返回内容", "ms": totalMs}
	}
	var outputTps float64
	flowMs := totalMs - ttftMs
	if flowMs > 0 && chunks > 1 {
		outputTps = float64(chunks) * 1000.0 / float64(flowMs)
	}
	if len([]rune(text)) > 160 {
		r := []rune(text)
		text = string(r[:160]) + "…"
	}
	return map[string]any{
		"ok":        true,
		"status":    200,
		"served":    servedModel,
		"reply":     text,
		"ms":        totalMs,
		"ttftMs":    ttftMs,
		"outputTps": outputTps,
	}
}

var consoleLocalHTTP = &http.Client{Transport: &http.Transport{}, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}
