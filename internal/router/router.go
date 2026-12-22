// Package router reads the agent quotas T3 Code caches locally and plans
// which provider and model should run a task.
package router

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Entry names the effort option and the models a provider offers, one per
// tier: Top is the strongest and scarcest, Strong designs and reviews, Daily
// does the work and Light does the small things.
type Entry struct {
	Provider    string
	EffortField string
	Top         string
	Strong      string
	Daily       string
	Light       string

	// Program is the provider's command-line program.
	Program string
}

// Catalog lists the providers in order of preference.
var Catalog = []Entry{
	{"claudeAgent", "effort", "claude-fable-5-2", "claude-opus-5-6", "claude-sonnet-5-6", "claude-haiku-5-5", "claude"},
	{"codex", "reasoningEffort", "gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-6.1-terra", "codex"},
	{"antigravity", "thought_level", "gemini-4-hydrogen", "gemini-4-hydrogen", "gemini-4-hydrogen", "gemini-helium", "agy"},
}

// models lists the models of an entry once each, strongest first.
func (e Entry) models() []string {
	var out []string
	for _, m := range []string{e.Top, e.Strong, e.Daily, e.Light} {
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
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
	for _, m := range cat.models() {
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
	// TopLeft is the percentage left in the window the top model has to
	// itself, when the provider keeps one.
	TopLeft *float64 `json:"top_left,omitempty"`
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
	// Pace is "tight" or "generous" when the speed the weekly quota is
	// spent at moved a step to another tier.
	Pace string `json:"pace,omitempty"`
	// Learned is "raise" or "trust" when past tasks of this class changed
	// the plan.
	Learned string `json:"learned,omitempty"`
	// Split says the plan step divides the work into parts, each done by
	// the worker of the tier the plan names.
	Split bool `json:"split,omitempty"`
	// Escalate says a failed or rejected step is repeated one tier up.
	Escalate bool `json:"escalate,omitempty"`
	// Workers are the targets for parts and for escalation, by tier:
	// light, daily and strong.
	Workers map[string]Target `json:"workers,omitempty"`
}

// Plan is the result of routing a task. The first route is the
// recommendation; the rest are alternatives.
type Plan struct {
	Work string `json:"work"`
	// Sensitive marks work on money, live data, permissions, releases or
	// deletion. It adds a review and changes no model.
	Sensitive bool     `json:"sensitive"`
	Decision  string   `json:"decision"`
	Routes    []Choice `json:"routes"`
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
			// The top model's own window does not decide the provider's state.
			if used, ok := w["usedPercent"].(float64); ok && used >= 0 && used <= 100 {
				left := 100 - used
				row.TopLeft = &left
			}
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

// Works are the classes of work a plan is made for, from least to most
// demanding. The caller judges the class; the wording is only a fallback.
var Works = []string{"light", "routine", "large", "hard"}

var sensitiveWords = []string{
	"ödeme", "odeme", "narpay", "tahsil", "stok", "bakiye", "kredi", "fatura",
	"taksit", "payment", "canlı", "migration", "silme", "yetki", "auth",
	"deploy", "güvenlik", "refund",
}

// sensitiveWholeWords count only when no letter or digit follows them.
var sensitiveWholeWords = []string{"production", "prod", "sil"}

// hardWords hint at work whose cause or design is not settled yet.
var hardWords = []string{
	"kök neden", "root cause", "belirsiz", "neden olduğu bilinm", "mimari", "architecture",
	"yeniden tasarla", "redesign", "intermittent", "arada bir",
}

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

// Classify estimates the class of a task from its wording when the caller
// names none: "hard" on a sign of an open cause or design, else "routine".
func Classify(task string) string {
	t := strings.ReplaceAll(strings.ToLower(task), "\u0307", "")
	for _, w := range hardWords {
		if strings.Contains(t, w) {
			return "hard"
		}
	}
	return "routine"
}

// Sensitive reports wording about money, live data, permissions, releases
// or deletion.
func Sensitive(task string) bool {
	t := strings.ReplaceAll(strings.ToLower(task), "\u0307", "")
	for _, w := range sensitiveWords {
		if strings.Contains(t, w) {
			return true
		}
	}
	for _, w := range sensitiveWholeWords {
		if endsWord(t, w) {
			return true
		}
	}
	return false
}

// topReserve is the percentage of its own window the top model keeps
// unused: at or below it the strong model takes its place.
const topReserve = 10

// The weekly quota left, less a reserve, divided by the days to the reset
// gives the points a day can spend. An even week is about 14 a day.
const (
	tightPace    = 6  // at or below: routine work moves to the light model
	generousPace = 18 // at or above: the top model checks large and hard work
)

// Options narrow and tune a plan.
type Options struct {
	Only  string   // limit the plan to one provider
	Skip  []string // providers to leave out
	Prefs Prefs
	// Hints are learned from past tasks, by work class: "raise" moves the
	// work one tier up, "trust" drops the check of large work.
	Hints map[string]string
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

// Route builds the plan for a class of work. Light work goes to the light
// model at low effort and routine work to the daily model. Large work is
// split by the strong model, done by the smaller ones and checked by the
// strong one; hard work is designed by the top model first. Sensitive work
// always ends with a check, by another provider when one has quota. With
// little quota left the work is done at low effort and the strong model
// stands in for the top one.
func Route(rows []Row, work string, sensitive bool, o Options) Plan {
	p := o.Prefs
	skipped := map[string]bool{}
	for _, s := range o.Skip {
		skipped[s] = true
	}
	var valid []Row
	for _, r := range rows {
		if (o.Only == "" || r.Provider == o.Only) && !skipped[r.Provider] &&
			(r.State == "normal" || r.State == "eco" || quotaUnknown(r)) {
			valid = append(valid, r)
		}
	}
	rank := func(r Row) int {
		_, n := entry(r.Provider)
		n += len(p.Order)
		if i := slices.Index(p.Order, r.Provider); i >= 0 {
			n = i
		} else if r.Provider == "antigravity" {
			n += 5000 // last unless the user's order names it
		}
		switch {
		case r.State == "eco":
			n += 1000
		case quotaUnknown(r):
			n += 2000
		}
		return n
	}
	sort.SliceStable(valid, func(i, j int) bool { return rank(valid[i]) < rank(valid[j]) })

	hint := ""
	if p.Learn {
		hint = o.Hints[work]
	}
	plan := Plan{Work: work, Sensitive: sensitive, Decision: "wait", Routes: []Choice{}}
	for _, r := range valid {
		cat, _ := entry(r.Provider)
		choice := Choice{Provider: r.Provider, Mode: r.State, Escalate: p.Escalate}
		effort := p.WorkEffort
		if r.State == "eco" {
			effort = "low"
		}
		pace := ""
		if p.Shift && r.State == "normal" && r.WeeklyPointsPerDay != nil {
			switch v := *r.WeeklyPointsPerDay; {
			case v <= tightPace:
				pace = "tight"
			case v >= generousPace:
				pace = "generous"
			}
		}
		topSpare := r.State != "eco" && pace != "tight" && (r.TopLeft == nil || *r.TopLeft > topReserve)

		// worker is the model that does the work, and its effort.
		worker, workerEffort := cat.Daily, effort
		switch {
		case work == "light" && hint != "raise":
			worker, workerEffort = cat.Light, "low"
		case work != "light" && hint == "raise":
			worker, choice.Learned = cat.Strong, hint
		case work == "light":
			choice.Learned = hint
		case work == "routine" && pace == "tight" && cat.Light != cat.Daily:
			worker, choice.Pace = cat.Light, pace
		}
		// design opens hard work: the top model, unless the provider is
		// short of quota or the model's own window is nearly out.
		design := func() *Step {
			if topSpare {
				if s := step(r, "plan", cat.Top, p.DesignEffort); s != nil {
					return s
				}
			}
			return step(r, "plan", cat.Strong, p.DesignEffort)
		}
		// review builds the closing check. Sensitive work on Claude is
		// checked by Codex when Codex has quota to spare; with quota to
		// spare here, the top model checks large and hard work.
		review := func() *Step {
			if sensitive && p.CrossCheck && r.Provider == "claudeAgent" {
				for _, x := range valid {
					if x.Provider == "codex" && x.State == "normal" {
						other, _ := entry(x.Provider)
						if s := step(x, "review", other.Strong, p.CheckEffort); s != nil {
							return s
						}
					}
				}
			}
			if pace == "generous" && topSpare && (work == "large" || work == "hard") {
				if s := step(r, "review", cat.Top, p.CheckEffort); s != nil {
					choice.Pace = pace
					return s
				}
			}
			return step(r, "review", cat.Strong, p.CheckEffort)
		}
		var stages []*Step
		switch work {
		case "hard":
			stages = []*Step{design(), step(r, "implement", worker, workerEffort), review()}
			choice.Split = p.Split
		case "large":
			if p.Split {
				stages = append(stages, step(r, "plan", cat.Strong, p.CheckEffort))
				choice.Split = true
			}
			stages = append(stages, step(r, "implement", worker, workerEffort))
			if hint == "trust" && !sensitive {
				choice.Learned = hint
			} else {
				stages = append(stages, review())
			}
		default:
			stages = []*Step{step(r, "implement_and_test", worker, workerEffort)}
			if sensitive {
				stages = append(stages, review())
			}
		}
		steps := make([]Step, 0, len(stages))
		for _, s := range stages {
			if s != nil {
				steps = append(steps, *s)
			}
		}
		if len(steps) != len(stages) {
			continue
		}
		choice.Steps = steps
		choice.Workers = map[string]Target{}
		for tier, s := range map[string]*Step{
			"light":  step(r, "implement", cat.Light, "low"),
			"daily":  step(r, "implement", worker, workerEffort),
			"strong": step(r, "implement", cat.Strong, effort),
		} {
			if s != nil {
				choice.Workers[tier] = s.Target
			}
		}
		if work == "light" && hint != "raise" {
			if s := step(r, "implement", cat.Daily, effort); s != nil {
				choice.Workers["daily"] = s.Target
			}
		}
		plan.Routes = append(plan.Routes, choice)
	}
	if len(plan.Routes) > 0 {
		plan.Decision = "ready"
	}
	return plan
}
