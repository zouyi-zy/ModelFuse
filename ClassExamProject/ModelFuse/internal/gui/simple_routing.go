package gui

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"modelfuse/internal/access"
	"modelfuse/internal/budget"
	"modelfuse/internal/provider"
	"modelfuse/internal/settings"
	"modelfuse/internal/simplebudget"
)

type simpleRoutingJSON struct {
	Enabled     bool                      `json:"enabled"`
	Policy      string                    `json:"policy"`
	Budget      float64                   `json:"budget"`
	BudgetState simplebudget.Status       `json:"budgetState"`
	Summary     simplebudget.DailySummary `json:"summary"`
}

type simpleTaskJSON struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Expires         time.Time       `json:"expires"`
	AllowPayAsYouGo bool            `json:"allowPayAsYouGo"`
	Limits          []budget.Status `json:"limits,omitempty"`
}

const (
	simpleTaskPrefix       = "simple-task/"
	simpleTaskNoPayGPrefix = "simple-task/no-payg/"
)

func simpleTaskName(name string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, simpleTaskNoPayGPrefix), simpleTaskPrefix)
}

func payAsYouGoModels() []string {
	var models []string
	for _, p := range provider.All() {
		switch p.BillingKind() {
		case provider.BillingPAYG, provider.BillingMixed:
			models = append(models, p.ID+"/*")
		}
	}
	return models
}

func subscriptionAccounts() []string {
	seen := map[string]bool{}
	var accounts []string
	for _, p := range provider.All() {
		if !p.On() || strings.HasPrefix(p.ID, provider.GroupPrefix) {
			continue
		}
		if p.BillingKind() != provider.BillingPlan {
			continue
		}
		var refs []string
		if p.Account != nil {
			refs = p.AccountRefs()
		} else {
			for _, key := range p.KeyList() {
				if key.On {
					refs = append(refs, key.ID)
				}
			}
		}
		for _, ref := range refs {
			account := p.ID + "/" + ref
			if !seen[strings.ToLower(account)] {
				seen[strings.ToLower(account)] = true
				accounts = append(accounts, account)
			}
		}
	}
	return accounts
}

func taskAllowsPayAsYouGo(k access.Key) bool {
	if strings.HasPrefix(k.Name, simpleTaskNoPayGPrefix) {
		return false
	}
	models := access.HeldModels(k.Models, k.Accounts)
	if len(models) == 0 {
		return true
	}
	payg := payAsYouGoModels()
	return slices.ContainsFunc(models, func(model string) bool {
		return slices.ContainsFunc(payg, func(candidate string) bool {
			return strings.EqualFold(model, candidate)
		})
	})
}

func simpleRoutingState() simpleRoutingJSON {
	s := settings.Load()
	return simpleRoutingJSON{
		Enabled:     s.SimpleModeOn(),
		Policy:      s.SimplePayAsYouGoPolicy(),
		Budget:      s.DailyPayAsYouGoBudget,
		BudgetState: simplebudget.Snapshot(),
		Summary:     simplebudget.TodaySummary(),
	}
}

func simpleRoutingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/simple-routing", func(rw http.ResponseWriter, r *http.Request) {
		writeJSON(rw, simpleRoutingState())
	})
	mux.HandleFunc("GET /api/simple-routing/tasks", func(rw http.ResponseWriter, r *http.Request) {
		keys, err := access.List()
		if err != nil {
			fail(rw, err)
			return
		}
		now := time.Now()
		var out []simpleTaskJSON
		for _, k := range keys {
			if k.Expires.IsZero() || !strings.HasPrefix(k.Name, simpleTaskPrefix) {
				continue
			}
			out = append(out, simpleTaskJSON{ID: k.ID, Name: simpleTaskName(k.Name), Expires: k.Expires, AllowPayAsYouGo: taskAllowsPayAsYouGo(k), Limits: budget.All(k, now)})
		}
		writeJSON(rw, out)
	})
	mux.HandleFunc("GET /api/simple-routing/task/{id}", func(rw http.ResponseWriter, r *http.Request) {
		keys, err := access.List()
		if err != nil {
			fail(rw, err)
			return
		}
		id := r.PathValue("id")
		for _, k := range keys {
			if k.ID != id || !strings.HasPrefix(k.Name, simpleTaskPrefix) {
				continue
			}
			writeJSON(rw, simpleTaskJSON{ID: k.ID, Name: simpleTaskName(k.Name), Expires: k.Expires, AllowPayAsYouGo: taskAllowsPayAsYouGo(k), Limits: budget.All(k, time.Now())})
			return
		}
		http.NotFound(rw, r)
	})
	mux.HandleFunc("POST /api/simple-routing", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Enabled *bool    `json:"enabled"`
			Policy  *string  `json:"policy"`
			Budget  *float64 `json:"budget"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		wasEnabled := s.SimpleModeOn()
		if in.Enabled != nil {
			s.SimpleMode = in.Enabled
		}
		if in.Policy != nil {
			s.PayAsYouGoPolicy = *in.Policy
		}
		if in.Budget != nil {
			s.DailyPayAsYouGoBudget = *in.Budget
		}
		// If simple routing was previously off and the user explicitly saves a
		// subscription-priority policy ("last"/"off") or a daily PAYG budget,
		// automatically enable SimpleMode so the saved strategy actually takes
		// effect instead of silently snapping back to "normal".
		if !wasEnabled && !s.SimpleModeOn() {
			if s.PayAsYouGoPolicy == "last" || s.PayAsYouGoPolicy == "off" || s.DailyPayAsYouGoBudget > 0 {
				on := true
				s.SimpleMode = &on
			}
		}
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, simpleRoutingState())
	})
	mux.HandleFunc("POST /api/simple-routing/task", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Name            string   `json:"name"`
			TTLHours        float64  `json:"ttlHours"`
			Cost            float64  `json:"cost"`
			AllowPayAsYouGo *bool    `json:"allowPayAsYouGo"`
			Models          []string `json:"models"`
			Accounts        []string `json:"accounts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		if math.IsNaN(in.TTLHours) || math.IsInf(in.TTLHours, 0) || math.IsNaN(in.Cost) || math.IsInf(in.Cost, 0) {
			http.Error(rw, "task hours and cost must be finite numbers", http.StatusBadRequest)
			return
		}
		allowPayAsYouGo := in.AllowPayAsYouGo != nil && *in.AllowPayAsYouGo
		if in.Cost <= 0 && allowPayAsYouGo {
			in.Cost = settings.Load().DailyPayAsYouGoBudget
		}
		if allowPayAsYouGo && in.Cost <= 0 {
			http.Error(rw, "a pay-as-you-go task needs a positive cost budget", http.StatusBadRequest)
			return
		}
		if in.TTLHours <= 0 {
			in.TTLHours = time.Until(simplebudget.Snapshot().Reset).Hours()
		}
		if in.TTLHours <= 0 {
			in.TTLHours = 1
		}
		if strings.TrimSpace(in.Name) == "" {
			in.Name = "background"
		}
		if !allowPayAsYouGo {
			in.Models = nil
			in.Accounts = subscriptionAccounts()
			if len(in.Accounts) == 0 {
				in.Models = []string{access.NoModels}
			}
		}
		if in.TTLHours > access.MaxTTL.Hours() {
			fail(rw, fmt.Errorf("任务有效期不能超过 30 天"))
			return
		}
		keyName := simpleTaskPrefix + in.Name
		if !allowPayAsYouGo {
			keyName = simpleTaskNoPayGPrefix + in.Name
		}
		issued, err := access.IssueKey(access.Issue{
			Name:     keyName,
			TTL:      time.Duration(in.TTLHours * float64(time.Hour)),
			Models:   in.Models,
			Accounts: in.Accounts,
		})
		if err != nil {
			fail(rw, err)
			return
		}
		if allowPayAsYouGo && in.Cost > 0 {
			models := payAsYouGoModels()
			if len(models) == 0 {
				_ = access.RevokeIssued(issued.ID, "")
				http.Error(rw, "no pay-as-you-go provider is configured", http.StatusBadRequest)
				return
			}
			hours := max(1, int(math.Ceil(in.TTLHours)))
			limit := &access.Limit{Period: "hours", Hours: hours, Cost: in.Cost, Models: models}
			if _, err := access.Update("limit-key", access.Change{Key: issued.ID, Limit: limit}); err != nil {
				_ = access.RevokeIssued(issued.ID, "")
				fail(rw, err)
				return
			}
			issued.Limit = limit
		}
		writeJSON(rw, issued)
	})
	mux.HandleFunc("POST /api/simple-routing/task/delete/{id}", func(rw http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" {
			http.Error(rw, "missing task id", http.StatusBadRequest)
			return
		}
		if err := access.RevokeIssued(id, ""); err != nil {
			if _, rmErr := access.Update("remove-key", access.Change{Key: id}); rmErr != nil {
				fail(rw, err)
				return
			}
		}
		writeJSON(rw, map[string]bool{"ok": true})
	})
}
