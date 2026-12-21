package run

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sametbrr/codeagent-router/internal/router"
)

type call struct {
	argv []string
	env  []string
}

type fake struct {
	calls []call
	// reply decides what a provider program returns, by call number.
	reply func(n int, argv []string) Result
}

func (f *fake) runner(t *testing.T) Runner {
	return Runner{
		Dir: t.TempDir(), Now: time.Now,
		Environ: []string{"PATH=/bin", "ANTHROPIC_API_KEY=x", "OPENAI_API_KEY=y", "HOME=/h"},
		Exec: func(argv, env []string, dir string) (Result, error) {
			f.calls = append(f.calls, call{argv, env})
			if f.reply != nil {
				return f.reply(len(f.calls), argv), nil
			}
			return Result{Stdout: `{"result":"ok","modelUsage":{"` + flagValue(argv, "--model") + `":{}}}`}, nil
		},
	}
}

func flagValue(argv []string, flag string) string {
	for i, a := range argv {
		if a == flag && i+1 < len(argv) {
			return argv[i+1]
		}
	}
	return ""
}

func step(provider, role, model, effort string) router.Step {
	return router.Step{Role: role, Target: router.Target{ProviderInstanceID: provider, Model: model, Options: map[string]string{"effort": effort}}}
}

func plan() router.Plan {
	return router.Plan{Risk: "standard", Decision: "ready", Routes: []router.Choice{
		{Provider: "claudeAgent", Mode: "normal", Steps: []router.Step{
			step("claudeAgent", "plan_and_accept", "claude-sonnet-5-5", "medium"),
			step("claudeAgent", "implement", "claude-haiku-5-5", "low")}},
		{Provider: "codex", Mode: "normal", Steps: []router.Step{
			step("codex", "plan_and_accept", "gpt-6.3-astra", "medium"),
			step("codex", "implement", "gpt-6.2-sol", "low")}},
	}}
}

func TestRunRecordsWhatWasAskedAndWhatRan(t *testing.T) {
	f := &fake{}
	r := f.runner(t)
	task, err := r.New("Add a filter", "/work", plan(), false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	saved, err := r.Load(task.ID)
	if err != nil || saved.Status != Done || len(f.calls) != 2 {
		t.Fatalf("%+v %v calls %d", saved, err, len(f.calls))
	}
	for i, s := range saved.Steps {
		if s.Status != Done || s.ActualModel != s.Target.Model || s.Permission != "read-only" || s.Output != "ok" {
			t.Errorf("step %d: %+v", i, s)
		}
	}
	if got := strings.Join(saved.KeysRemoved, ","); got != "ANTHROPIC_API_KEY,OPENAI_API_KEY" {
		t.Errorf("keys removed: %s", got)
	}
	for _, c := range f.calls {
		env := strings.Join(c.env, " ")
		if strings.Contains(env, "API_KEY") || !strings.Contains(env, TaskEnv+"="+task.ID) || !strings.Contains(env, "HOME=/h") {
			t.Errorf("step environment: %s", env)
		}
		if flagValue(c.argv, "--permission-mode") != "plan" {
			t.Errorf("read-only step ran as %v", c.argv)
		}
	}
	// The implementer is handed the plan.
	if p := flagValue(f.calls[1].argv, "-p"); !strings.Contains(p, "Add a filter") || !strings.Contains(p, "plan_and_accept") {
		t.Errorf("second prompt lacks the handover:\n%s", p)
	}
}

func TestWriteAppliesOnlyToImplementSteps(t *testing.T) {
	f := &fake{}
	r := f.runner(t)
	task, _ := r.New("x", "/work", plan(), true, false)
	r.Continue(task, false, nil)
	if a, b := flagValue(f.calls[0].argv, "--permission-mode"), flagValue(f.calls[1].argv, "--permission-mode"); a != "plan" || b != "acceptEdits" {
		t.Errorf("permission modes %s %s", a, b)
	}
}

func TestCommandPerProvider(t *testing.T) {
	for provider, want := range map[string]string{
		"claudeAgent": "claude -p P --model m --effort high --permission-mode plan",
		"codex":       "-m m -c model_reasoning_effort=high -s read-only",
		"antigravity": "agy -p P --model m-high --mode plan",
	} {
		rec := StepRecord{Role: "review", Permission: "read-only", Target: step(provider, "review", "m", "high").Target}
		argv, last, err := Command(rec, "P")
		if last != "" {
			os.Remove(last)
		}
		if err != nil || !strings.Contains(strings.Join(argv, " "), want) {
			t.Errorf("%s: %v %v", provider, argv, err)
		}
	}
}

func TestQuotaFailureStopsWithoutFallback(t *testing.T) {
	f := &fake{reply: func(n int, _ []string) Result {
		return Result{Stdout: "error: Individual quota reached. RESOURCE_EXHAUSTED (code 429)", ExitCode: 1}
	}}
	r := f.runner(t)
	task, _ := r.New("x", "/work", plan(), true, false)
	if err := r.Continue(task, false, nil); err == nil {
		t.Fatal("run succeeded")
	}
	if len(f.calls) != 1 || task.Status != Failed || task.Steps[0].Failure != Quota || task.Steps[1].Status != Pending {
		t.Errorf("calls %d task %+v", len(f.calls), task)
	}
}

func TestFallbackMovesOnlyTheUnfinishedSteps(t *testing.T) {
	f := &fake{}
	f.reply = func(n int, argv []string) Result {
		if n == 2 { // the claude implement step runs out of quota
			return Result{Stdout: "You have hit your usage limit", ExitCode: 1}
		}
		return Result{Stdout: `{"result":"ok"}`}
	}
	r := f.runner(t)
	task, _ := r.New("x", "/work", plan(), true, true)
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 {
		t.Fatalf("%d calls, want 3: the finished plan step must not run again", len(f.calls))
	}
	if f.calls[0].argv[0] != "claude" || f.calls[2].argv[0] != "codex" {
		t.Errorf("order: %s %s %s", f.calls[0].argv[0], f.calls[1].argv[0], f.calls[2].argv[0])
	}
	s := task.Steps[1]
	if s.Target.ProviderInstanceID != "codex" || s.MovedFrom != "claudeAgent" || task.Steps[0].Target.ProviderInstanceID != "claudeAgent" {
		t.Errorf("steps after fallback: %+v", task.Steps)
	}
	if p := f.calls[2].argv[len(f.calls[2].argv)-1]; !strings.Contains(p, "do not repeat a change") {
		t.Errorf("moved step is not warned about earlier changes:\n%s", p)
	}
}

func TestAccessFailureIsNotTreatedAsQuota(t *testing.T) {
	f := &fake{reply: func(int, []string) Result { return Result{Stdout: "Not logged in. Please run /login", ExitCode: 1} }}
	r := f.runner(t)
	task, _ := r.New("x", "/work", plan(), false, true)
	r.Continue(task, false, nil)
	if len(f.calls) != 1 || task.Steps[0].Failure != Access {
		t.Errorf("an access failure must not fall back: calls %d failure %s", len(f.calls), task.Steps[0].Failure)
	}
}

func TestResume(t *testing.T) {
	f := &fake{}
	fail := true
	f.reply = func(n int, _ []string) Result {
		if n == 2 && fail {
			return Result{Stdout: "boom", ExitCode: 1}
		}
		return Result{Stdout: `{"result":"ok"}`}
	}
	r := f.runner(t)
	task, _ := r.New("x", "/work", plan(), true, false)
	r.Continue(task, false, nil)
	fail = false
	saved, _ := r.Load(task.ID)
	if err := r.Continue(saved, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 || saved.Status != Done {
		t.Errorf("resume ran %d calls, want 3 (the done step is skipped)", len(f.calls))
	}

	// An interrupted write step is not repeated without being told to.
	task2, _ := r.New("x", "/work", plan(), true, false)
	task2.Steps[0].Status = Done
	task2.Steps[1].Status = Running
	r.save(task2)
	before := len(f.calls)
	if err := r.Continue(task2, false, nil); !errors.Is(err, ErrUncertain) || len(f.calls) != before {
		t.Errorf("uncertain write step: %v, calls %d → %d", err, before, len(f.calls))
	}
	if err := r.Continue(task2, true, nil); err != nil || len(f.calls) != before+1 {
		t.Errorf("with --retry-uncertain: %v, calls %d → %d", err, before, len(f.calls))
	}
	// An interrupted read-only step is safe to repeat.
	task3, _ := r.New("x", "/work", plan(), false, false)
	task3.Steps[0].Status = Running
	if err := r.Continue(task3, false, nil); err != nil {
		t.Errorf("interrupted read-only step: %v", err)
	}
}

func TestNestedRunIsRefused(t *testing.T) {
	t.Setenv(TaskEnv, "20261221-000000-abcdef")
	f := &fake{}
	if _, err := f.runner(t).New("x", "/work", plan(), false, false); err == nil {
		t.Error("a task started another task")
	}
}

func TestLoadRejectsBadIDs(t *testing.T) {
	f := &fake{}
	r := f.runner(t)
	for _, id := range []string{"../x", "", "20261221-000000-abcdef"} {
		if _, err := r.Load(id); err == nil {
			t.Errorf("%q loaded", id)
		}
	}
}

func TestPromptReplacesTheTaskText(t *testing.T) {
	f := &fake{}
	r := f.runner(t)
	p := plan()
	p.Routes[0].Steps = append(p.Routes[0].Steps, step("claudeAgent", "review", "claude-opus-5-5", "high"))
	task, _ := r.New("short task", "/work", p, true, false)
	task.Prompt = "tuned prompt"
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	for i, c := range f.calls {
		sent := flagValue(c.argv, "-p")
		if !strings.Contains(sent, "tuned prompt") {
			t.Errorf("step %d did not get the prompt: %s", i, sent)
		}
		if got, want := strings.Contains(sent, "short task"), i == 2; got != want {
			t.Errorf("step %d original request: %v, want %v", i, got, want)
		}
	}
	if saved, err := r.Load(task.ID); err != nil || saved.Prompt != "tuned prompt" {
		t.Errorf("prompt not recorded: %+v %v", saved, err)
	}
}
