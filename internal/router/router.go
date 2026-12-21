// Package router reads the agent quotas T3 Code caches locally and plans
// which provider and model should run a task.
package router

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Entry names the effort option and the three models a provider offers.
type Entry struct {
	Provider    string
	EffortField string
	Architect   string
	Lead        string
	Implementer string

	// Program is the provider's command-line program.
	Program string
}

// Catalog lists the providers in order of preference.
var Catalog = []Entry{
	{"claudeAgent", "effort", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude"},
	{"codex", "reasoningEffort", "gpt-6.3-astra", "gpt-6.3-astra", "gpt-6.2-sol", "codex"},
	{"antigravity", "thought_level", "gemini-4-hydrogen", "gemini-4-hydrogen", "gemini-helium", "agy"},
}

// StateInstalled marks a provider whose program is on this machine but whose
// quota is not known, because T3 Code has no record of it.
const StateInstalled = "installed"

// Discover is Inspect with a fallback: when T3 Code has no record of the
// provider and its program is installed, the provider is usable with an
// unknown quota. A stale record keeps its state, and is usable the same way.
// A record that is offline or malformed is left as it is.
func Discover(provider, root string, now time.Time, lookPath func(string) (string, error)) Row {
	row := Inspect(provider, root, now)
	if row.State != "unknown" && row.State != "stale" {
		return row
	}
	if _, err := os.Lstat(filepath.Join(root, provider+".json")); err == nil && row.State != "stale" {
		return row
	}
	cat, idx := entry(provider)
	if idx < 0 || lookPath == nil {
		return row
	}
	if _, err := lookPath(cat.Program); err != nil {
		return row
	}
	if row.State != "stale" {
		row.State = StateInstalled
	}
	row.Models = map[string][]string{}
	for _, m := range []string{cat.Architect, cat.Lead, cat.Implementer} {
		row.Models[m] = []string{"low", "medium", "high"}
	}
	return row
}

const (
	maxCacheFile = 2 << 20
	maxAge       = 15 * time.Minute
)

// Window is one quota window of a provider.
type Window struct {
	Kind  string  `json:"kind"`
	Left  float64 `json:"left"`
	Reset string  `json:"reset"`
}

// Row is what is known about one provider.
type Row struct {
	Provider string   `json:"provider"`
	State    string   `json:"state"`
	Windows  []Window `json:"windows"`
	// WeeklyPointsPerDay is the weekly percentage left, minus 10 points,
	// divided by the days until the reset.
	WeeklyPointsPerDay *float64 `json:"weekly_points_per_day,omitempty"`
	Checked            string   `json:"checked,omitempty"`
	// Models maps a model slug to the effort levels it accepts.
	Models map[string][]string `json:"-"`
}

// Target is where one step of a plan runs.
type Target struct {
	ProviderInstanceID string            `json:"providerInstanceId"`
	Model              string            `json:"model"`
	Options            map[string]string `json:"options"`
}

// Step is one stage of a plan.
type Step struct {
	Role   string `json:"role"`
	Target Target `json:"target"`
}

// Choice is one complete route through a provider.
type Choice struct {
	Provider string `json:"provider"`
	Mode     string `json:"mode"`
	Steps    []Step `json:"steps"`
}

// Plan is the result of routing a task. The first route is the
// recommendation; the rest are alternatives.
type Plan struct {
	Risk     string   `json:"risk"`
	Decision string   `json:"decision"`
	Routes   []Choice `json:"routes"`
}

// CacheDir is where T3 Code writes the provider records.
func CacheDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".t3", "caches"), nil
}

func entry(provider string) (Entry, int) {
	for i, e := range Catalog {
		if e.Provider == provider {
			return e, i
		}
	}
	return Entry{}, -1
}

var errBad = errors.New("unusable record")

func timestamp(v any) (time.Time, error) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, errBad
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, errBad
	}
	return t, nil
}

func object(v any) (map[string]any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errBad
	}
	return m, nil
}

func list(v any) ([]any, error) {
	l, ok := v.([]any)
	if !ok {
		return nil, errBad
	}
	return l, nil
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Inspect reads one provider record from root. A record that is missing,
// malformed or incomplete yields the state "unknown", never an error.
func Inspect(provider, root string, now time.Time) Row {
	row, err := inspect(provider, root, now)
	if err != nil {
		return Row{Provider: provider, State: "unknown", Windows: []Window{}}
	}
	return row
}

// exhausted reports whether an old measurement still tells that the quota is
// out: a window that was used up and has not been reset since.
func exhausted(provider string, v any, now time.Time) bool {
	windows, _ := list(v)
	for _, item := range windows {
		w, _ := item.(map[string]any)
		if provider == "claudeAgent" && w["id"] == "seven_day_fable" {
			continue
		}
		used, _ := w["usedPercent"].(float64)
		if reset, err := timestamp(w["resetsAt"]); err == nil && used >= 100 && reset.After(now) {
			return true
		}
	}
	return false
}

func inspect(provider, root string, now time.Time) (Row, error) {
	row := Row{Provider: provider, State: "unknown", Windows: []Window{}}
	cat, idx := entry(provider)
	if idx < 0 {
		return row, errBad
	}
	path := filepath.Join(root, provider+".json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCacheFile {
		return row, errBad
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return row, errBad
	}
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		return row, errBad
	}
	if d["instanceId"] != provider || d["driver"] != provider {
		return row, errBad
	}
	if d["enabled"] != true || d["status"] != "ready" {
		row.State = "offline"
		return row, nil
	}
	limits, err := object(d["usageLimits"])
	if err != nil {
		return row, err
	}
	checked, err := timestamp(limits["checkedAt"])
	if err != nil {
		return row, err
	}
	if age := now.Sub(checked); truthy(limits["needsUsageAccess"]) || age < 0 || age > maxAge {
		row.State = "stale"
		if age >= 0 && exhausted(provider, limits["windows"], now) {
			row.State = "empty"
		}
		return row, nil
	}
	windows, err := list(limits["windows"])
	if err != nil {
		return row, err
	}
	type weekly struct {
		left  float64
		reset time.Time
	}
	var weeks []weekly
	kinds := map[string]bool{}
	for _, item := range windows {
		w, err := object(item)
		if err != nil {
			return row, err
		}
		id, present := w["id"]
		if !present {
			return row, errBad
		}
		if provider == "claudeAgent" && id == "seven_day_fable" {
			continue
		}
		used, ok := w["usedPercent"].(float64)
		if !ok || used < 0 || used > 100 {
			return row, errBad
		}
		reset, err := timestamp(w["resetsAt"])
		if err != nil {
			return row, err
		}
		if !reset.After(now) {
			row.State = "stale"
			row.Windows = []Window{}
			return row, nil
		}
		kind, ok := w["kind"].(string)
		if !ok {
			return row, errBad
		}
		reset = reset.Truncate(time.Minute)
		row.Windows = append(row.Windows, Window{
			Kind:  kind,
			Left:  100 - used,
			Reset: reset.Local().Format("2006-01-02T15:04-07:00"),
		})
		kinds[kind] = true
		if kind == "weekly" {
			weeks = append(weeks, weekly{100 - used, reset})
		}
	}
	if !kinds["weekly"] || (provider == "codex" && !kinds["session"]) {
		return row, errBad
	}
	remaining := math.Inf(1)
	for _, w := range row.Windows {
		remaining = math.Min(remaining, w.Left)
	}
	daily := math.Inf(1)
	for _, w := range weeks {
		days := math.Max(1, w.reset.Sub(now).Seconds()/86400)
		daily = math.Min(daily, math.Max(0, w.left-10)/days)
	}
	daily = math.Round(daily*100) / 100
	row.WeeklyPointsPerDay = &daily
	switch {
	case remaining == 0:
		row.State = "empty"
	case remaining <= 10:
		row.State = "reserve"
	case remaining <= 30:
		row.State = "eco"
	default:
		row.State = "normal"
	}
	models, err := list(d["models"])
	if err != nil {
		return row, err
	}
	row.Models = map[string][]string{}
	for _, item := range models {
		model, err := object(item)
		if err != nil {
			return row, err
		}
		caps, _ := model["capabilities"].(map[string]any)
		descriptors, _ := caps["optionDescriptors"].([]any)
		for _, item := range descriptors {
			opt, err := object(item)
			if err != nil {
				return row, err
			}
			id, present := opt["id"]
			if !present {
				return row, errBad
			}
			if id != cat.EffortField {
				continue
			}
			slug, ok := model["slug"].(string)
			if !ok {
				return row, errBad
			}
			options, err := list(opt["options"])
			if err != nil {
				return row, err
			}
			levels := []string{}
			for _, item := range options {
				o, err := object(item)
				if err != nil {
					return row, err
				}
				level, ok := o["id"].(string)
				if !ok {
					return row, errBad
				}
				levels = append(levels, level)
			}
			row.Models[slug] = levels
		}
	}
	layout := "2006-01-02T15:04:05-07:00"
	if checked.Nanosecond() != 0 {
		layout = "2006-01-02T15:04:05.000000-07:00"
	}
	row.Checked = checked.Local().Format(layout)
	return row, nil
}

var criticalWords = []string{
	"ödeme", "odeme", "narpay", "tahsil", "stok", "bakiye", "kredi", "fatura",
	"taksit", "payment", "canlı", "migration", "silme", "yetki", "auth",
	"deploy", "güvenlik", "refund",
}

// criticalWholeWords count only when no letter or digit follows them.
var criticalWholeWords = []string{"production", "prod", "sil"}

var smallWords = []string{"yazım", "imla", "etiket", "typo", "metin düzelt", "renk değiştir"}

func endsWord(text, word string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		end := from + i + len(word)
		if end == len(text) {
			return true
		}
		r := []rune(text[end:])[0]
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			return true
		}
		from += i + 1
	}
}

// Classify estimates the risk of a task from its wording: "critical",
// "small" or "standard".
func Classify(task string) string {
	t := strings.ReplaceAll(strings.ToLower(task), "\u0307", "")
	for _, w := range criticalWords {
		if strings.Contains(t, w) {
			return "critical"
		}
	}
	for _, w := range criticalWholeWords {
		if endsWord(t, w) {
			return "critical"
		}
	}
	for _, w := range smallWords {
		if strings.Contains(t, w) {
			return "small"
		}
	}
	return "standard"
}

func step(row Row, role, model, effort string) *Step {
	for _, level := range row.Models[model] {
		if level == effort {
			cat, _ := entry(row.Provider)
			return &Step{Role: role, Target: Target{
				ProviderInstanceID: row.Provider,
				Model:              model,
				Options:            map[string]string{cat.EffortField: effort},
			}}
		}
	}
	return nil
}

// quotaUnknown reports a provider that can run although its quota is not
// known. It is planned after those with a known quota.
func quotaUnknown(r Row) bool {
	return r.State == StateInstalled || (r.State == "stale" && len(r.Models) > 0)
}

// Route builds the plan for a task of the given risk. only limits the plan
// to one provider; skip leaves providers out.
func Route(rows []Row, risk, only string, skip []string) Plan {
	skipped := map[string]bool{}
	for _, s := range skip {
		skipped[s] = true
	}
	var valid []Row
	for _, r := range rows {
		if (only == "" || r.Provider == only) && !skipped[r.Provider] &&
			(r.State == "normal" || r.State == "eco" || quotaUnknown(r)) {
			valid = append(valid, r)
		}
	}
	rank := func(r Row) int {
		_, idx := entry(r.Provider)
		n := idx
		switch {
		case r.State == "eco":
			n += 10
		case quotaUnknown(r):
			n += 20
		}
		if r.Provider == "antigravity" {
			n += 100
		}
		return n
	}
	sort.SliceStable(valid, func(i, j int) bool { return rank(valid[i]) < rank(valid[j]) })

	plan := Plan{Risk: risk, Decision: "wait", Routes: []Choice{}}
	for _, r := range valid {
		cat, _ := entry(r.Provider)
		var stages []*Step
		switch risk {
		case "small":
			stages = []*Step{step(r, "implement_and_test", cat.Implementer, "low")}
		case "critical":
			reviewer := r
			if r.Provider == "claudeAgent" {
				for _, x := range valid {
					if x.Provider == "codex" && x.State == "normal" {
						reviewer = x
						break
					}
				}
			}
			reviewerCat, _ := entry(reviewer.Provider)
			review := step(reviewer, "review", reviewerCat.Architect, "high")
			if review == nil {
				review = step(r, "review", cat.Architect, "high")
			}
			implementer := cat.Implementer
			if r.Provider == "claudeAgent" {
				implementer = cat.Lead
			}
			stages = []*Step{
				step(r, "plan", cat.Architect, "high"),
				step(r, "implement", implementer, "medium"),
				review,
			}
		default:
			effort := "medium"
			if r.State == "eco" {
				effort = "low"
			}
			stages = []*Step{
				step(r, "plan_and_accept", cat.Lead, effort),
				step(r, "implement", cat.Implementer, "low"),
			}
		}
		steps := make([]Step, 0, len(stages))
		for _, s := range stages {
			if s != nil {
				steps = append(steps, *s)
			}
		}
		if len(steps) == len(stages) {
			plan.Routes = append(plan.Routes, Choice{Provider: r.Provider, Mode: r.State, Steps: steps})
		}
	}
	if len(plan.Routes) > 0 {
		plan.Decision = "ready"
	}
	return plan
}
