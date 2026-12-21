package router

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	for _, m := range []string{cat.Architect, cat.Lead, cat.Implementer} {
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
	steps := map[string]int{"small": 1, "standard": 2, "critical": 3}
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
					plan := Route(rows, risk, "", nil)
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

func TestTargets(t *testing.T) {
	rows := []Row{read(t, claude, fixture(claude, 80)), read(t, codex, fixture(codex, 80)), read(t, gemini, fixture(gemini, 80))}
	if got := Route(rows, "critical", "", nil).Routes[0].Steps[2].Target.ProviderInstanceID; got != codex {
		t.Errorf("critical review runs on %s", got)
	}
	options := Route(rows, "small", gemini, nil).Routes[0].Steps[0].Target.Options
	if len(options) != 1 || options["thought_level"] != "low" {
		t.Errorf("options %v", options)
	}
	if got := Route(rows, "standard", "", []string{claude}).Routes[0].Provider; got != codex {
		t.Errorf("skip: %s", got)
	}
	rows[0].Models = map[string][]string{}
	if got := Route(rows, "standard", claude, nil).Decision; got != "wait" {
		t.Errorf("no models: %s", got)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]string{
		"Ödeme etiketi":  "critical",
		"İmla":           "small",
		"Arama filtresi": "standard",
		"prod deploy":    "critical",
		"product page":   "standard",
		"kaydı sil":      "critical",
		"silindir çizim": "standard",
	}
	for task, want := range cases {
		if got := Classify(task); got != want {
			t.Errorf("%q: %s, want %s", task, got, want)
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
	for risk, count := range map[string]int{"small": 1, "standard": 2, "critical": 3} {
		plan := Route(rows, risk, "", nil)
		if plan.Decision != "ready" || plan.Routes[0].Provider != claude || len(plan.Routes[0].Steps) != count {
			t.Errorf("%s: %+v", risk, plan)
		}
	}
	if got := Discover(claude, empty, now, missing).State; got != "unknown" {
		t.Errorf("no record and no program: %s", got)
	}
	// A provider with a known quota comes before one whose quota is unknown.
	rows[1] = read(t, codex, fixture(codex, 20))
	if got := Route(rows, "small", "", nil).Routes[0].Provider; got != codex {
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
	if plan := Route([]Row{stale}, "small", claude, nil); plan.Decision != "ready" {
		t.Errorf("only a stale provider: %+v", plan)
	}
	if got := Route([]Row{stale, rows[1]}, "small", "", nil).Routes; len(got) != 2 || got[0].Provider != codex {
		t.Errorf("stale must come last: %+v", got)
	}
	if plan := Route([]Row{Discover(claude, dir, now, missing)}, "small", "", nil); plan.Decision != "wait" {
		t.Errorf("stale without its program: %+v", plan)
	}
	// Used up when last measured and not reset since: still out of quota.
	windows(d)[0].(map[string]any)["usedPercent"] = 100
	if got := read(t, claude, d).State; got != "empty" {
		t.Errorf("old record of a used-up quota: %s", got)
	}
}
