package run

import (
	"encoding/json"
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
	return router.Plan{Work: "large", Decision: "ready", Routes: []router.Choice{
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

// orchestrated is a large plan the way the router builds it: the strong
// model plans, the daily model works, the strong model checks.
func orchestrated() router.Plan {
	workers := func(p, light, daily, strong string) map[string]router.Target {
		return map[string]router.Target{"light": step(p, "", light, "low").Target, "daily": step(p, "", daily, "medium").Target, "strong": step(p, "", strong, "medium").Target}
	}
	return router.Plan{Work: "large", Decision: "ready", Routes: []router.Choice{
		{Provider: "claudeAgent", Mode: "normal", Split: true, Escalate: true,
			Workers: workers("claudeAgent", "haiku", "sonnet", "opus"),
			Steps:   []router.Step{step("claudeAgent", "plan", "opus", "medium"), step("claudeAgent", "implement", "sonnet", "medium"), step("claudeAgent", "review", "opus", "medium")}},
		{Provider: "codex", Mode: "normal", Split: true, Escalate: true,
			Workers: workers("codex", "terra", "terra", "sol"),
			Steps:   []router.Step{step("codex", "plan", "sol", "medium"), step("codex", "implement", "terra", "medium"), step("codex", "review", "sol", "medium")}},
	}}
}

func answer(argv []string, text string) Result {
	body, _ := json.Marshal(map[string]any{"result": text, "modelUsage": map[string]any{flagValue(argv, "--model"): map[string]any{}}})
	return Result{Stdout: string(body)}
}

func trail(t *Task) string {
	var out []string
	for _, s := range t.Steps {
		out = append(out, s.Role+" "+s.Target.Model)
	}
	return strings.Join(out, ", ")
}

func TestPlanSplitsTheWorkAmongSmallerModels(t *testing.T) {
	f := &fake{reply: func(n int, argv []string) Result {
		switch n {
		case 1:
			return answer(argv, "Scope: the filter.\nPART light: rename Query to Filter in api.go\n- PART daily: add the date filter to search.go, done when go test passes\n")
		case 4:
			return answer(argv, "Looks right.\nVERDICT: APPROVE")
		}
		return answer(argv, "done")
	}}
	r := f.runner(t)
	task, _ := r.New("Add a date filter", "/work", orchestrated(), true, false)
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := trail(task); got != "plan opus, implement haiku, implement sonnet, review opus" || task.Verdict != "approve" {
		t.Fatalf("%s · %s", got, task.Verdict)
	}
	if p := flagValue(f.calls[0].argv, "-p"); !strings.Contains(p, "PART light:") {
		t.Errorf("the plan step was not asked for parts:\n%s", p)
	}
	p := flagValue(f.calls[1].argv, "-p")
	if !strings.Contains(p, "## Your part of the plan\nrename Query to Filter in api.go") || !strings.Contains(p, "only that part") || flagValue(f.calls[1].argv, "--permission-mode") != "acceptEdits" {
		t.Errorf("the part was not handed over:\n%s", p)
	}
	// One piece of work is not split.
	whole := &fake{reply: func(n int, argv []string) Result { return answer(argv, "PART daily: all of it\nVERDICT: APPROVE") }}
	r = whole.runner(t)
	task, _ = r.New("x", "/work", orchestrated(), true, false)
	r.Continue(task, false, nil)
	if got := trail(task); got != "plan opus, implement sonnet, review opus" {
		t.Errorf("unsplit: %s", got)
	}
}

func TestRejectedWorkIsFixedOneTierUp(t *testing.T) {
	f := &fake{reply: func(n int, argv []string) Result {
		if n == 3 || n == 5 {
			return answer(argv, "api.go:4 misses the empty case\nVERDICT: CHANGES")
		}
		return answer(argv, "done")
	}}
	r := f.runner(t)
	task, _ := r.New("x", "/work", orchestrated(), true, false)
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	// One round: a second rejection is recorded and not fixed again.
	if got := trail(task); got != "plan opus, implement sonnet, review opus, fix opus, review opus" || task.Verdict != "changes" || len(f.calls) != 5 {
		t.Fatalf("%s · %s · %d calls", got, task.Verdict, len(f.calls))
	}
	if p := flagValue(f.calls[3].argv, "-p"); !strings.Contains(p, "misses the empty case") || flagValue(f.calls[3].argv, "--permission-mode") != "acceptEdits" {
		t.Errorf("fix prompt:\n%s", p)
	}
}

func TestFailedWorkIsRepeatedOneTierUp(t *testing.T) {
	f := &fake{reply: func(n int, argv []string) Result {
		if n == 2 {
			return Result{Stdout: `{"result":"could not finish","is_error":true}`, ExitCode: 1}
		}
		return answer(argv, "VERDICT: APPROVE")
	}}
	r := f.runner(t)
	task, _ := r.New("x", "/work", orchestrated(), true, false)
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	if s := task.Steps[1]; s.Target.Model != "opus" || s.RaisedFrom != "sonnet" || s.Status != Done || len(f.calls) != 4 {
		t.Fatalf("%+v · %d calls", s, len(f.calls))
	}
	if p := flagValue(f.calls[2].argv, "-p"); !strings.Contains(p, "earlier attempt at this step by sonnet failed") {
		t.Errorf("raised prompt:\n%s", p)
	}
}

func TestSplitWorkMovesToAnotherProvider(t *testing.T) {
	f := &fake{reply: func(n int, argv []string) Result {
		switch {
		case n == 1:
			return answer(argv, "PART light: a\nPART daily: b")
		case n == 3:
			return Result{Stdout: "usage limit reached", ExitCode: 1}
		case argv[0] == "codex":
			return Result{Stdout: "VERDICT: APPROVE"}
		}
		return answer(argv, "done")
	}}
	r := f.runner(t)
	task, _ := r.New("x", "/work", orchestrated(), true, true)
	if err := r.Continue(task, false, nil); err != nil {
		t.Fatal(err)
	}
	if got := trail(task); got != "plan opus, implement haiku, implement terra, review sol" || task.Steps[2].Part != "b" || task.Steps[2].MovedFrom != "claudeAgent" {
		t.Fatalf("%s %+v", got, task.Steps[2])
	}
}

func TestLearnFromPastTasks(t *testing.T) {
	task := func(work, verdict string, raised bool) Task {
		t := Task{Work: work, Status: Done, Steps: []StepRecord{{Role: "implement"}}}
		if raised {
			t.Steps[0].RaisedFrom = "sonnet"
		}
		if verdict != "" {
			t.Steps = append(t.Steps, StepRecord{Role: "review", Verdict: verdict})
		}
		return t
	}
	var tasks []Task
	for i := 0; i < 5; i++ {
		tasks = append(tasks, task("large", "approve", false))
	}
	tasks = append(tasks, task("routine", "changes", false), task("routine", "", true), task("routine", "", false), task("routine", "", false))
	tasks = append(tasks, task("light", "", false), task("light", "", true))
	tasks = append(tasks, Task{Work: "hard", Status: Failed})
	got := Learn(tasks)
	if got["large"] != "trust" || got["routine"] != "raise" || len(got) != 2 {
		t.Errorf("%v", got)
	}
	// One rejection ends the trust.
	if got := Learn(append([]Task{task("large", "changes", false)}, tasks...)); got["large"] != "" {
		t.Errorf("after a rejection: %v", got)
	}
}
