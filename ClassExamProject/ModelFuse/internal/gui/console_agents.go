package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"modelfuse/internal/agent"
	"modelfuse/internal/gateway"
	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
)

// The ModelFuse console keeps its own connection marker. The full ModelFuse
// Agents API changes an agent's configuration, which would make two running
// applications control the same Codex or Antigravity installation. The
// console deliberately records its own state instead, so its buttons cannot
// rewrite an agent file or ModelFuse's stash.
type consoleAgentState struct {
	Connected map[string]bool `json:"connected"`
}

var consoleAgentStateMu sync.Mutex

func consoleAgentStatePath() string {
	if p := os.Getenv("MODELFUSE_CONSOLE_STATE"); filepath.IsAbs(p) {
		return p
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "ModelFuse", "agent-connections.json")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".modelfuse", "agent-connections.json")
	}
	return "agent-connections.json"
}

func readConsoleAgentState() consoleAgentState {
	b, err := os.ReadFile(consoleAgentStatePath())
	if err != nil {
		return consoleAgentState{Connected: map[string]bool{}}
	}
	var state consoleAgentState
	if json.Unmarshal(b, &state) != nil || state.Connected == nil {
		state.Connected = map[string]bool{}
	}
	return state
}

func writeConsoleAgentState(state consoleAgentState) error {
	if state.Connected == nil {
		state.Connected = map[string]bool{}
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	path := consoleAgentStatePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".agent-connections-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err == nil {
		return nil
	}
	// Windows cannot replace an existing file with Rename. Remove only the
	// console's own state file and retry the same rename.
	if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return err
	}
	return os.Rename(tmpPath, path)
}

func consoleAgentSnapshot() []agentJSON {
	consoleAgentStateMu.Lock()
	defer consoleAgentStateMu.Unlock()
	local := readConsoleAgentState()
	return consoleAgentSnapshotUnlocked(local)
}

func consoleAgentAction(id, action string) ([]agentJSON, error) {
	if _, err := agent.Find(id); err != nil {
		return nil, err
	}
	if action != "connect" && action != "disconnect" {
		return nil, fmt.Errorf("unsupported ModelFuse Agent action %q", action)
	}
	consoleAgentStateMu.Lock()
	defer consoleAgentStateMu.Unlock()
	state := readConsoleAgentState()
	if state.Connected == nil {
		state.Connected = map[string]bool{}
	}
	state.Connected[id] = action == "connect"
	if !state.Connected[id] {
		delete(state.Connected, id)
	}
	if err := writeConsoleAgentState(state); err != nil {
		return nil, err
	}
	// Do not call agent.ConnectHow, agent.Disconnect, resumeOnWire, or any
	// other shared configuration path here.
	return consoleAgentSnapshotUnlocked(state), nil
}

func consoleSetAgentConnected(id string, connected bool) error {
	consoleAgentStateMu.Lock()
	defer consoleAgentStateMu.Unlock()
	state := readConsoleAgentState()
	if state.Connected == nil {
		state.Connected = map[string]bool{}
	}
	if connected {
		state.Connected[id] = true
	} else {
		delete(state.Connected, id)
	}
	return writeConsoleAgentState(state)
}

func activeProviderAccountLabel(p provider.Provider) string {
	if p.Account != nil && p.Account.User != "" {
		return p.Account.User
	}
	keys := p.KeyList()
	for _, k := range keys {
		if k.Active && k.On {
			if k.Name != "" {
				return k.Name + " (" + k.Masked + ")"
			}
			return k.Masked
		}
	}
	for _, k := range keys {
		if k.On {
			if k.Name != "" {
				return k.Name + " (" + k.Masked + ")"
			}
			return k.Masked
		}
	}
	return ""
}

func resolveConsoleTargetInfo(modelRef string) (providerLabel, accountLabel string) {
	modelRef = strings.TrimSpace(modelRef)
	if modelRef == "" {
		return "", ""
	}
	if gid, ok := strings.CutPrefix(modelRef, "group/"); ok {
		for _, g := range provider.Groups() {
			if g.ID != gid && "group/"+g.ID != modelRef {
				continue
			}
			name := g.Name
			if name == "" {
				name = g.ID
			}
			providerLabel = "路由组 · " + name
			preferPlan := settings.Shared().SimplePayAsYouGoPolicy() == "last"
			var chosen *provider.Provider
			var bestExpiry time.Time
			if preferPlan {
				for _, member := range g.Members {
					pid, _, has := strings.Cut(member, "/")
					if !has {
						continue
					}
					p, err := provider.Find(pid)
					if err != nil || !p.On() || p.BillingKind() != provider.BillingPlan {
						continue
					}
					var expiry time.Time
					if p.Account == nil && p.Key != "" {
						if e, ok := p.OwnBalanceEstimate(provider.KeyID(p.Key)); ok && e.Left != nil {
							if *e.Left <= 1e-9 {
								continue
							}
							if len(e.Expiring) > 0 {
								expiry = e.Expiring[0].Ends
							} else if e.Next != nil {
								expiry = *e.Next
							}
						}
					}
					if chosen == nil || (!expiry.IsZero() && (bestExpiry.IsZero() || expiry.Before(bestExpiry))) {
						chosen = p
						bestExpiry = expiry
					}
				}
			}
			if chosen == nil {
				for _, member := range g.Members {
					pid, _, has := strings.Cut(member, "/")
					if !has {
						continue
					}
					p, err := provider.Find(pid)
					if err != nil || !p.On() {
						continue
					}
					chosen = p
					break
				}
			}
			if chosen != nil {
				acct := activeProviderAccountLabel(*chosen)
				pName := chosen.Name
				if pName == "" {
					pName = chosen.ID
				}
				if acct != "" {
					accountLabel = pName + " / " + acct
				} else {
					accountLabel = pName
				}
			}
			return providerLabel, accountLabel
		}
		return "路由组 · " + gid, ""
	}
	if pid, _, ok := strings.Cut(modelRef, "/"); ok {
		if p, err := provider.Find(pid); err == nil {
			providerLabel = p.Name
			if providerLabel == "" {
				providerLabel = p.ID
			}
			accountLabel = activeProviderAccountLabel(*p)
			return providerLabel, accountLabel
		}
		return pid, ""
	}
	return "", ""
}

func applyRouteToAgentRow(row *agentJSON, routes []gateway.Route) bool {
	for i := len(routes) - 1; i >= 0; i-- {
		route := routes[i]
		if route.Agent != row.ID || !route.Done || route.Canceled {
			continue
		}
		row.Wired = route.Status >= 200 && route.Status < 300 && route.Error == ""
		row.Source = "最近请求失败"
		if row.Wired {
			row.Source = "最近请求成功"
		}
		row.Fields = append(row.Fields, fieldJSON{Key: "requestModel", Label: "最近请求模型", Value: route.Model})
		if len(route.Tries) > 0 {
			last := route.Tries[len(route.Tries)-1]
			for _, seat := range route.Order {
				if last.ID != seat.ID || (last.Model != "" && last.Model != seat.Model) {
					continue
				}
				who := seat.Who
				if who == "" {
					who = seat.Provider
				}
				row.Fields = append(row.Fields,
					fieldJSON{Key: "servedModel", Label: "最近尝试模型", Value: seat.Provider + "/" + seat.Model},
					fieldJSON{Key: "account", Label: "最近尝试账号 / Key", Value: who},
				)
				break
			}
		}
		return true
	}
	return false
}

func consoleAgentSnapshotUnlocked(local consoleAgentState) []agentJSON {
	var routes []gateway.Route
	if gw := served.Load(); gw != nil && gw.Addr() != "" {
		routes = gw.Trace(context.Background(), 0, 0).Routes
	}
	seen := map[string]bool{}
	rows := []agentJSON{}
	for _, a := range agent.Detected() {
		seen[a.ID] = true
		row := agentJSON{ID: a.ID, Name: a.Name, Icon: a.Icon}
		profile, err := readConsoleProfile(a.ID)
		if err == nil {
			row.Path = tilde(profile.ProfileDir)
			row.Launch = profile.LaunchCommand
			row.Fields = []fieldJSON{{Key: "model", Label: "默认模型", Value: profile.Model}}
			if provLabel, acctLabel := resolveConsoleTargetInfo(profile.Model); provLabel != "" || acctLabel != "" {
				if provLabel != "" {
					row.Fields = append(row.Fields, fieldJSON{Key: "provider", Label: "当前服务", Value: provLabel})
				}
				if acctLabel != "" {
					row.Fields = append(row.Fields, fieldJSON{Key: "configuredAccount", Label: "当前账号 / Key", Value: acctLabel})
				}
			}
			row.Source = "已保存配置"
		}
		if a.ID == "codex" {
			directConn, hasBak := codexDirectStatus()
			if directConn {
				row.Source = "已直连本机配置"
				row.Wired = true
				row.Fields = append(row.Fields, fieldJSON{Key: "codexDirect", Label: "本机 Codex 直连", Value: "已写入 ~/.codex/config.toml"})
			}
			if hasBak {
				row.Fields = append(row.Fields, fieldJSON{Key: "codexBackup", Label: "原配置备份", Value: "已备份（可一键恢复）"})
			}
		}
		hadRoute := applyRouteToAgentRow(&row, routes)
		if !isolatedDesktopMode.Load() && local.Connected[a.ID] && !hadRoute {
			row.Wired = true
		}
		rows = append(rows, row)
	}
	for i := len(routes) - 1; i >= 0; i-- {
		r := routes[i]
		if r.Agent == "" || seen[r.Agent] || r.Agent == "ModelFuse-Model-Test" {
			continue
		}
		seen[r.Agent] = true
		row := agentJSON{ID: r.Agent, Name: r.Agent, Icon: r.Agent}
		applyRouteToAgentRow(&row, routes)
		rows = append(rows, row)
	}
	return rows
}
