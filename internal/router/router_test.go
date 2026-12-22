package router

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	claude = "claudeAgent"
	codex  = "codex"
	gemini = "antigravity"
)

var now = time.Now().UTC()

func fixture(provider string, left float64) map[string]any {
	cat, _ := entry(provider)
	levels := []any{}
	for _, l := range []string{"low", "medium", "high"} {
		levels = append(levels, map[string]any{"id": l})
	}
	models := []any{}
	for _, m := range cat.models() {
		models = append(models, map[string]any{"slug": m, "capabilities": map[string]any{
			"optionDescriptors": []any{map[string]any{"id": cat.EffortField, "options": levels}},
		}})
	}
	kinds := []string{"weekly"}
	if provider == codex {
		kinds = []string{"weekly", "session"}
	}
	windows := []any{}
	for _, k := range kinds {
		windows = append(windows, map[string]any{
			"id": k, "kind": k, "usedPercent": 100 - left,
			"resetsAt": now.Add(24 * time.Hour).Format(time.RFC3339Nano),
		})
	}
	return map[string]any{
		"driver": provider, "instanceId": provider, "enabled": true, "status": "ready",
		"models": models,
		"usageLimits": map[string]any{
			"checkedAt": now.Format(time.RFC3339Nano),
			"windows":   windows,
		},
	}
}

func limits(d map[string]any) map[string]any { return d["usageLimits"].(map[string]any) }

func windows(d map[string]any) []any { return limits(d)["windows"].([]any) }

func read(t *testing.T, provider string, data map[string]any) Row {
	t.Helper()
	dir := t.TempDir()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, provider+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return Inspect(provider, dir, now)
}

func TestCombinations(t *testing.T) {
	levels := []float64{0, 10, 30, 80}
	steps := map[string]int{"light": 1, "routine": 1, "large": 3, "hard": 3}
	for _, c := range levels {
		for _, x := range levels {
			for _, g := range levels {
				left := map[string]float64{claude: c, codex: x, gemini: g}
				rows := []Row{read(t, claude, fixture(claude, c)), read(t, codex, fixture(codex, x)), read(t, gemini, fixture(gemini, g))}
				want := ""
				switch {
				case c > 30:
					want = claude
				case x > 30:
					want = codex
				case c > 10:
					want = claude
				case x > 10:
					want = codex
				case g > 10:
					want = gemini
				}
				for risk, count := range steps {
					plan := route(rows, risk, false, "", nil)
					got := ""
					if len(plan.Routes) > 0 {
						got = plan.Routes[0].Provider
					}
					wantDecision := "wait"
					if want != "" {
						wantDecision = "ready"
					}
					if got != want || plan.Decision != wantDecision {
						t.Fatalf("left %v risk %s: got %q %s, want %q %s", left, risk, got, plan.Decision, want, wantDecision)
					}
					for _, choice := range plan.Routes {
						if len(choice.Steps) != count {
							t.Fatalf("left %v risk %s: %d steps, want %d", left, risk, len(choice.Steps), count)
						}
						for _, s := range choice.Steps {
							if left[s.Target.ProviderInstanceID] <= 10 {
								t.Fatalf("left %v risk %s: step runs on %s", left, risk, s.Target.ProviderInstanceID)
							}
						}
					}
				}
			}
		}
	}
}

func TestStale(t *testing.T) {
	d := fixture(claude, 90)
	limits(d)["checkedAt"] = now.Add(-16 * time.Minute).Format(time.RFC3339Nano)
	if got := read(t, claude, d).State; got != "stale" {
		t.Errorf("old record: %s", got)
	}
	d = fixture(claude, 90)
	windows(d)[0].(map[string]any)["resetsAt"] = now.Format(time.RFC3339Nano)
	if got := read(t, claude, d).State; got != "stale" {
		t.Errorf("past reset: %s", got)
	}
}

func TestScope(t *testing.T) {
	d := fixture(claude, 0)
	limits(d)["windows"] = append(windows(d), map[string]any{"id": "seven_day_fable", "usedPercent": 44})
	if got := read(t, claude, d).State; got != "empty" {
		t.Errorf("fable window must be ignored: %s", got)
	}
	d = fixture(codex, 90)
	windows(d)[1].(map[string]any)["usedPercent"] = 100
	if got := read(t, codex, d).State; got != "empty" {
		t.Errorf("used session: %s", got)
	}
	limits(d)["windows"] = windows(d)[:1]
	if got := read(t, codex, d).State; got != "unknown" {
		t.Errorf("codex without session: %s", got)
	}
	if got := read(t, gemini, map[string]any{}).State; got != "unknown" {
		t.Errorf("empty record: %s", got)
	}
	if got := Inspect(gemini, t.TempDir(), now); got.State != "unknown" || got.Windows == nil {
		t.Errorf("missing file: %+v", got)
	}
}

func target(s Step) string {
	for _, effort := range s.Target.Options {
		return s.Target.ProviderInstanceID + " " + s.Target.Model + " " + effort
	}
	return ""
}

func TestTargets(t *testing.T) {
	rows := []Row{read(t, claude, fixture(claude, 80)), read(t, codex, fixture(codex, 80)), read(t, gemini, fixture(gemini, 80))}
	even := 14.0 // neither tight nor generous
	for i := range rows {
		rows[i].WeeklyPointsPerDay = &even
	}
	routes := func(work string, sensitive bool, only string) []string {
		var out []string
		for _, s := range route(rows, work, sensitive, only, nil).Routes[0].Steps {
			out = append(out, s.Role+" "+target(s))
		}
		return out
	}
	cases := []struct {
		work      string
		sensitive bool
		only      string
		want      []string
	}{
		{"light", false, claude, []string{"implement_and_test claudeAgent claude-haiku-5-5 low"}},
		{"light", false, codex, []string{"implement_and_test codex gpt-6.1-terra low"}},
		{"routine", false, claude, []string{"implement_and_test claudeAgent claude-sonnet-5-6 medium"}},
		{"routine", false, codex, []string{"implement_and_test codex gpt-6.1-terra medium"}},
		{"large", false, claude, []string{"plan claudeAgent claude-opus-5-6 medium", "implement claudeAgent claude-sonnet-5-6 medium", "review claudeAgent claude-opus-5-6 medium"}},
		{"large", false, codex, []string{"plan codex gpt-6.2-sol medium", "implement codex gpt-6.1-terra medium", "review codex gpt-6.2-sol medium"}},
		{"hard", false, "", []string{"plan claudeAgent claude-fable-5-2 high", "implement claudeAgent claude-sonnet-5-6 medium", "review claudeAgent claude-opus-5-6 medium"}},
		{"hard", false, codex, []string{"plan codex gpt-6.3-astra high", "implement codex gpt-6.1-terra medium", "review codex gpt-6.2-sol medium"}},
		// Sensitive work keeps its models and gains a check by Codex.
		{"light", true, "", []string{"implement_and_test claudeAgent claude-haiku-5-5 low", "review codex gpt-6.2-sol medium"}},
		{"routine", true, "", []string{"implement_and_test claudeAgent claude-sonnet-5-6 medium", "review codex gpt-6.2-sol medium"}},
		{"hard", true, "", []string{"plan claudeAgent claude-fable-5-2 high", "implement claudeAgent claude-sonnet-5-6 medium", "review codex gpt-6.2-sol medium"}},
		{"routine", true, codex, []string{"implement_and_test codex gpt-6.1-terra medium", "review codex gpt-6.2-sol medium"}},
	}
	for _, c := range cases {
		if got := routes(c.work, c.sensitive, c.only); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s sensitive=%v only=%q:\n got %v\nwant %v", c.work, c.sensitive, c.only, got, c.want)
		}
	}
	// With little quota left the work is done at low effort and the strong
	// model designs in place of the top one.
	eco := []Row{read(t, claude, fixture(claude, 25))}
	if got := target(route(eco, "routine", false, "", nil).Routes[0].Steps[0]); got != "claudeAgent claude-sonnet-5-6 low" {
		t.Errorf("eco: %s", got)
	}
	if got := target(route(eco, "hard", false, "", nil).Routes[0].Steps[0]); got != "claudeAgent claude-opus-5-6 high" {
		t.Errorf("eco design: %s", got)
	}
	// The top model has a window of its own: nearly used up, or the model
	// not offered, the strong model designs.
	d := fixture(claude, 80)
	limits(d)["windows"] = append(windows(d), map[string]any{"id": "seven_day_fable", "usedPercent": 95})
	spent := read(t, claude, d)
	spent.WeeklyPointsPerDay = &even
	if got := target(route([]Row{spent}, "hard", false, "", nil).Routes[0].Steps[0]); spent.State != "normal" || got != "claudeAgent claude-opus-5-6 high" {
		t.Errorf("top window used up: %s %s", spent.State, got)
	}
	without := read(t, claude, fixture(claude, 80))
	delete(without.Models, "claude-fable-5-2")
	if got := target(route([]Row{without}, "hard", false, "", nil).Routes[0].Steps[0]); got != "claudeAgent claude-opus-5-6 high" {
		t.Errorf("top not offered: %s", got)
	}
	if got := route(rows, "large", false, "", []string{claude}).Routes[0].Provider; got != codex {
		t.Errorf("skip: %s", got)
	}
	rows[0].Models = map[string][]string{}
	if got := route(rows, "large", false, claude, nil).Decision; got != "wait" {
		t.Errorf("no models: %s", got)
	}
}

func TestClassify(t *testing.T) {
	sensitive := map[string]bool{
		"Ödeme etiketi": true, "İmla": false, "Arama filtresi": false, "prod deploy": true,
		"product page": false, "kaydı sil": true, "silindir çizim": false,
	}
	for task, want := range sensitive {
		if got := Sensitive(task); got != want {
			t.Errorf("sensitive %q: %v, want %v", task, got, want)
		}
	}
	works := map[string]string{
		"Arama filtresi": "routine", "Ödeme etiketi": "routine",
		"Sipariş arada bir kayboluyor, kök neden belirsiz": "hard", "Find the root cause": "hard",
	}
	for task, want := range works {
		if got := Classify(task); got != want {
			t.Errorf("work %q: %s, want %s", task, got, want)
		}
	}
}

func TestDiscoverWithoutT3(t *testing.T) {
	found := func(string) (string, error) { return "/bin/x", nil }
	missing := func(string) (string, error) { return "", os.ErrNotExist }
	empty := t.TempDir()
	var rows []Row
	for _, e := range Catalog {
		rows = append(rows, Discover(e.Provider, empty, now, found))
	}
	for _, r := range rows {
		if r.State != StateInstalled || r.WeeklyPointsPerDay != nil {
			t.Fatalf("%s: %+v", r.Provider, r)
		}
	}
	for risk, count := range map[string]int{"light": 1, "routine": 1, "large": 3, "hard": 3} {
		plan := route(rows, risk, false, "", nil)
		if plan.Decision != "ready" || plan.Routes[0].Provider != claude || len(plan.Routes[0].Steps) != count {
			t.Errorf("%s: %+v", risk, plan)
		}
	}
	if got := Discover(claude, empty, now, missing).State; got != "unknown" {
		t.Errorf("no record and no program: %s", got)
	}
	// A provider with a known quota comes before one whose quota is unknown.
	rows[1] = read(t, codex, fixture(codex, 20))
	if got := route(rows, "routine", false, "", nil).Routes[0].Provider; got != codex {
		t.Errorf("known quota must come first: %s", got)
	}
	// A stale record is not replaced by the fallback.
	d := fixture(claude, 90)
	limits(d)["checkedAt"] = now.Add(-time.Hour).Format(time.RFC3339Nano)
	dir := t.TempDir()
	raw, _ := json.Marshal(d)
	os.WriteFile(filepath.Join(dir, claude+".json"), raw, 0o600)
	if got := Discover(claude, dir, now, found).State; got != "stale" {
		t.Errorf("stale record: %s", got)
	}
	// It can still be used, after providers whose quota is known.
	stale := Discover(claude, dir, now, found)
	if plan := route([]Row{stale}, "routine", false, claude, nil); plan.Decision != "ready" {
		t.Errorf("only a stale provider: %+v", plan)
	}
	if got := route([]Row{stale, rows[1]}, "routine", false, "", nil).Routes; len(got) != 2 || got[0].Provider != codex {
		t.Errorf("stale must come last: %+v", got)
	}
	if plan := route([]Row{Discover(claude, dir, now, missing)}, "routine", false, "", nil); plan.Decision != "wait" {
		t.Errorf("stale without its program: %+v", plan)
	}
	// Used up when last measured and not reset since: still out of quota.
	windows(d)[0].(map[string]any)["usedPercent"] = 100
	if got := read(t, claude, d).State; got != "empty" {
		t.Errorf("old record of a used-up quota: %s", got)
	}
}

// route plans with the default preferences.
func route(rows []Row, work string, sensitive bool, only string, skip []string) Plan {
	return Route(rows, work, sensitive, Options{Only: only, Skip: skip, Prefs: DefaultPrefs()})
}

func steps(p Plan) string {
	var out []string
	for _, s := range p.Routes[0].Steps {
		out = append(out, s.Role+" "+s.Target.Model+" "+s.Target.Options["effort"])
	}
	return strings.Join(out, " | ")
}

func TestPaceLearningAndPrefs(t *testing.T) {
	row := func(pace float64) []Row {
		r := read(t, claude, fixture(claude, 80))
		r.WeeklyPointsPerDay = &pace
		c := read(t, codex, fixture(codex, 80))
		c.WeeklyPointsPerDay = &pace
		return []Row{r, c}
	}
	plan := func(pace float64, work string, sensitive bool, change func(*Options)) Plan {
		o := Options{Only: claude, Prefs: DefaultPrefs()}
		if change != nil {
			change(&o)
		}
		return Route(row(pace), work, sensitive, o)
	}
	hint := func(work, h string) func(*Options) {
		return func(o *Options) { o.Hints = map[string]string{work: h} }
	}
	cases := []struct {
		name string
		got  Plan
		want string
	}{
		// Quota to spare: the top model checks. Quota short: the light model
		// does routine work and the strong one designs.
		{"generous", plan(20, "large", false, nil), "plan claude-opus-5-6 medium | implement claude-sonnet-5-6 medium | review claude-fable-5-2 medium"},
		{"tight routine", plan(4, "routine", false, nil), "implement_and_test claude-haiku-5-5 medium"},
		{"tight hard", plan(4, "hard", false, nil), "plan claude-opus-5-6 high | implement claude-sonnet-5-6 medium | review claude-opus-5-6 medium"},
		{"shift off", plan(4, "routine", false, func(o *Options) { o.Prefs.Shift = false }), "implement_and_test claude-sonnet-5-6 medium"},
		// What past tasks taught.
		{"raise routine", plan(14, "routine", false, hint("routine", "raise")), "implement_and_test claude-opus-5-6 medium"},
		{"raise light", plan(14, "light", false, hint("light", "raise")), "implement_and_test claude-sonnet-5-6 medium"},
		{"trust large", plan(14, "large", false, hint("large", "trust")), "plan claude-opus-5-6 medium | implement claude-sonnet-5-6 medium"},
		{"trust never drops a sensitive check", plan(14, "large", true, hint("large", "trust")), "plan claude-opus-5-6 medium | implement claude-sonnet-5-6 medium | review claude-opus-5-6 medium"},
		{"learn off", plan(14, "routine", false, func(o *Options) { o.Hints = map[string]string{"routine": "raise"}; o.Prefs.Learn = false }), "implement_and_test claude-sonnet-5-6 medium"},
		// The user's own choices.
		{"efforts", plan(14, "hard", false, func(o *Options) {
			o.Prefs.WorkEffort, o.Prefs.CheckEffort, o.Prefs.DesignEffort = "low", "high", "medium"
		}), "plan claude-fable-5-2 medium | implement claude-sonnet-5-6 low | review claude-opus-5-6 high"},
		{"no split", plan(14, "large", false, func(o *Options) { o.Prefs.Split = false }), "implement claude-sonnet-5-6 medium | review claude-opus-5-6 medium"},
		{"no cross check", plan(14, "routine", true, func(o *Options) { o.Prefs.CrossCheck = false }), "implement_and_test claude-sonnet-5-6 medium | review claude-opus-5-6 medium"},
	}
	for _, c := range cases {
		if got := steps(c.got); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
	if p := plan(4, "routine", false, nil).Routes[0]; p.Pace != "tight" || p.Split || !p.Escalate {
		t.Errorf("tight route: %+v", p)
	}
	if p := plan(14, "large", false, nil).Routes[0]; !p.Split || p.Workers["light"].Model != "claude-haiku-5-5" || p.Workers["strong"].Model != "claude-opus-5-6" {
		t.Errorf("large route: %+v", p)
	}
	order := Options{Prefs: DefaultPrefs()}
	order.Prefs.Order = []string{codex}
	if got := Route(row(14), "routine", false, order).Routes[0].Provider; got != codex {
		t.Errorf("order: %s", got)
	}
}

func TestPrefsFile(t *testing.T) {
	dir := t.TempDir()
	if p, note := LoadPrefs(dir); note != "" || !p.Split || p.CheckEffort != "medium" {
		t.Fatalf("defaults: %+v %s", p, note)
	}
	p := DefaultPrefs()
	for key, value := range map[string]string{"order": "codex, claudeAgent", "checkEffort": "high", "split": "false"} {
		if err := p.Set(key, value); err != nil {
			t.Fatal(key, err)
		}
	}
	for key, value := range map[string]string{"order": "codex,nope", "workEffort": "ultra", "shift": "maybe", "colour": "red"} {
		if err := p.Set(key, value); err == nil {
			t.Errorf("%s=%s was accepted", key, value)
		}
	}
	if err := SavePrefs(dir, p); err != nil {
		t.Fatal(err)
	}
	if got, note := LoadPrefs(dir); note != "" || strings.Join(got.Order, ",") != "codex,claudeAgent" || got.CheckEffort != "high" || got.Split || !got.Learn {
		t.Errorf("stored: %+v %s", got, note)
	}
	os.WriteFile(filepath.Join(dir, PrefsFile), []byte(`{"checkEffort":"ultra"}`), 0o644)
	if got, note := LoadPrefs(dir); note == "" || got.CheckEffort != "medium" {
		t.Errorf("broken file: %+v %q", got, note)
	}
}
