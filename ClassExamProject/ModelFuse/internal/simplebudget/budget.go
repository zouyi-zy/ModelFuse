// Package simplebudget implements the small user's pay-as-you-go guard.
// It reuses ModelFuse's usage ledger for completed calls and keeps an in-memory
// reservation for concurrent requests, so a daily cap is checked before an
// upstream is contacted.
package simplebudget

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"modelfuse/internal/access"
	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
	"modelfuse/internal/usage"
)

type state struct {
	sync.Mutex
	day         time.Time
	spent       float64
	reserved    float64
	lastRefresh time.Time
}

var current state

// Status is the current daily pay-as-you-go budget state.
type Status struct {
	Enabled  bool      `json:"enabled"`
	Policy   string    `json:"policy"`
	Spent    float64   `json:"spent"`
	Reserved float64   `json:"reserved"`
	Limit    float64   `json:"limit"`
	Reset    time.Time `json:"reset"`
}

type CostLine struct {
	Name   string  `json:"name"`
	Cost   float64 `json:"cost"`
	Calls  int     `json:"calls"`
	Tokens int     `json:"tokens,omitempty"`
}

type Performance struct {
	Calls         int     `json:"calls"`
	StreamCalls   int     `json:"streamCalls,omitempty"`
	UnpricedCalls int     `json:"unpricedCalls,omitempty"`
	TTFTMs        float64 `json:"ttftMs"`
	OutputTPS     float64 `json:"outputTps"`
	Interrupted   int     `json:"interrupted"`
	Failed        int     `json:"failed"`
}

type DailySummary struct {
	Day         time.Time   `json:"day"`
	Today       float64     `json:"today"`
	Providers   []CostLine  `json:"providers,omitempty"`
	Accounts    []CostLine  `json:"accounts,omitempty"`
	Tasks       []CostLine  `json:"tasks,omitempty"`
	Performance Performance `json:"performance"`
}

// Refusal says a pay-as-you-go request was blocked before an upstream call.
type Refusal struct {
	Spent float64
	Limit float64
	Reset time.Time
}

func (r *Refusal) Error() string {
	return fmt.Sprintf("simple routing paused pay-as-you-go use at $%.2f of the daily $%.2f budget; it resets at %s", r.Spent, r.Limit, r.Reset.Format("2006-01-02 15:04 MST"))
}

// Reserve estimates one request and holds that amount until release. A nil
// release means the candidate is not pay-as-you-go or the profile is off.
func Reserve(p provider.Provider, model string, body []byte) (release func(), err error) {
	s := settings.Shared()
	if !s.SimpleModeOn() && s.DailyPayAsYouGoBudget <= 0 {
		return func() {}, nil
	}
	if p.BillingKind() != provider.BillingPAYG && p.BillingKind() != provider.BillingMixed {
		return func() {}, nil
	}
	if s.SimplePayAsYouGoPolicy() == "off" {
		return nil, &Refusal{Limit: 0, Reset: nextReset(time.Now())}
	}
	if s.DailyPayAsYouGoBudget <= 0 {
		return func() {}, nil
	}
	now := time.Now()
	estimate := estimateCost(p, model, body)
	if estimate <= 0 {
		estimate = 0.01
	}
	refresh(s, now)
	current.Lock()
	used := current.spent + current.reserved
	if used+estimate > s.DailyPayAsYouGoBudget+1e-9 {
		current.Unlock()
		return nil, &Refusal{Spent: used, Limit: s.DailyPayAsYouGoBudget, Reset: nextReset(now)}
	}
	current.reserved += estimate
	current.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			current.Lock()
			current.reserved = math.Max(0, current.reserved-estimate)
			current.lastRefresh = time.Time{}
			current.Unlock()
		})
	}, nil
}

// Snapshot returns the current daily state for the GUI.
func Snapshot() Status {
	s := settings.Shared()
	now := time.Now()
	refresh(s, now)
	current.Lock()
	defer current.Unlock()
	return Status{Enabled: s.DailyPayAsYouGoBudget > 0, Policy: s.SimplePayAsYouGoPolicy(), Spent: current.spent, Reserved: current.reserved, Limit: s.DailyPayAsYouGoBudget, Reset: nextReset(now)}
}

// Summary reads today's ledger once and groups cost by provider, account and
// issued task key. It also returns the same stream timing figures ModelFuse
// records for its Usage page.
func TodaySummary() DailySummary {
	now := time.Now()
	day := dayStart(now)
	out := DailySummary{Day: day}
	providers, accounts, tasks := map[string]*CostLine{}, map[string]*CostLine{}, map[string]*CostLine{}
	taskNames := map[string]string{}
	if keys, err := access.List(); err == nil {
		for _, k := range keys {
			if strings.HasPrefix(k.Name, "simple-task/") {
				clean := strings.TrimPrefix(strings.TrimPrefix(k.Name, "simple-task/no-payg/"), "simple-task/")
				if clean == "" {
					clean = k.Name
				}
				taskNames[k.ID] = clean
			}
		}
	}
	var ttftCount, tpsCount int
	coster := usage.NewCoster()
	usage.Visit(day, func(r usage.Record) {
		if r.Failed() {
			out.Performance.Failed++
		}
		if strings.Contains(r.Error, "connection lost mid-reply") || (r.Flow > 0 && r.Output > 0 && r.Stop == "" && r.Failed()) {
			out.Performance.Interrupted++
		}
		if r.Answered() {
			out.Performance.Calls++
			if r.TTFT > 0 {
				out.Performance.TTFTMs += float64(r.TTFT)
				ttftCount++
			}
			if r.Flow > 0 && r.Output > 0 {
				out.Performance.OutputTPS += float64(r.Output) * 1000 / float64(r.Flow)
				tpsCount++
			}
			if r.TTFT > 0 || r.Flow > 0 {
				out.Performance.StreamCalls++
			}
		}
		tokens := r.Input + r.Output
		cost, priced := coster(r)
		if !priced {
			if r.Answered() {
				out.Performance.UnpricedCalls++
			}
			cost = 0
		}
		if cost > 0 {
			out.Today += cost
		}
		if r.Answered() || cost > 0 {
			addLineWithTokens(providers, r.Provider, cost, tokens)
			account := r.Account()
			if account == "" {
				account = r.ProviderKeyName
			}
			if account == "" {
				account = r.ProviderKeyID
			}
			if account != "" {
				addLineWithTokens(accounts, r.Provider+"/"+account, cost, tokens)
			}
			if name := taskNames[r.CallerKeyID]; name != "" {
				addLineWithTokens(tasks, name, cost, tokens)
			}
		}
	})
	out.Providers = sortedLines(providers)
	out.Accounts = sortedLines(accounts)
	out.Tasks = sortedLines(tasks)
	if ttftCount > 0 {
		out.Performance.TTFTMs /= float64(ttftCount)
	}
	if tpsCount > 0 {
		out.Performance.OutputTPS /= float64(tpsCount)
	}
	return out
}

func addLine(m map[string]*CostLine, name string, cost float64) {
	addLineWithTokens(m, name, cost, 0)
}

func addLineWithTokens(m map[string]*CostLine, name string, cost float64, tokens int) {
	if name == "" {
		return
	}
	line := m[name]
	if line == nil {
		line = &CostLine{Name: name}
		m[name] = line
	}
	line.Cost += cost
	line.Calls++
	line.Tokens += tokens
}

func sortedLines(m map[string]*CostLine) []CostLine {
	out := make([]CostLine, 0, len(m))
	for _, line := range m {
		out = append(out, *line)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cost != out[j].Cost {
			return out[i].Cost > out[j].Cost
		}
		return out[i].Calls > out[j].Calls
	})
	return out
}

func refresh(s settings.Settings, now time.Time) {
	day := dayStart(now)
	current.Lock()
	if current.day.Equal(day) && now.Sub(current.lastRefresh) < 2*time.Second {
		current.Unlock()
		return
	}
	current.Unlock()
	spent := spentFor(s, day)
	current.Lock()
	if current.day.Equal(day) && now.Sub(current.lastRefresh) < 2*time.Second {
		current.Unlock()
		return
	}
	current.day, current.lastRefresh, current.spent = day, now, spent
	current.Unlock()
}

func spentFor(s settings.Settings, day time.Time) float64 {
	if s.DailyPayAsYouGoBudget <= 0 {
		return 0
	}
	var spent float64
	coster := usage.NewCoster()
	usage.Visit(day, func(r usage.Record) {
		if r.Status >= 400 || r.Provider == "" {
			return
		}
		p, err := provider.Find(r.Provider)
		if err != nil || p.BillingKind() != provider.BillingPAYG && p.BillingKind() != provider.BillingMixed {
			return
		}
		if cost, priced := coster(r); priced {
			spent += cost
		}
	})
	return spent
}

func estimateCost(p provider.Provider, model string, body []byte) float64 {
	pr, ok := p.PriceAt(settings.Shared(), model, time.Now())
	if !ok {
		return 0
	}
	var request struct {
		MaxTokens           int `json:"max_tokens"`
		MaxCompletionTokens int `json:"max_completion_tokens"`
		MaxOutputTokens     int `json:"max_output_tokens"`
		GenerationConfig    struct {
			MaxOutputTokens int `json:"maxOutputTokens"`
		} `json:"generationConfig"`
	}
	_ = json.Unmarshal(body, &request)
	output := max(request.MaxTokens, request.MaxCompletionTokens, request.MaxOutputTokens, request.GenerationConfig.MaxOutputTokens)
	if output <= 0 {
		output = 8192
	}
	output = min(output, 1_000_000)
	input := max(1, len(body)/4)
	return float64(input)*pr.Input/1e6 + float64(output)*pr.Output/1e6
}

func dayStart(now time.Time) time.Time {
	s := settings.Shared()
	loc := now.Location()
	if s.TimeZone != "" {
		if l, err := time.LoadLocation(s.TimeZone); err == nil {
			loc = l
		}
	}
	local := now.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), s.DayStart, 0, 0, 0, loc)
	if local.Before(day) {
		day = day.AddDate(0, 0, -1)
	}
	return day
}

func nextReset(now time.Time) time.Time {
	return dayStart(now).AddDate(0, 0, 1)
}
