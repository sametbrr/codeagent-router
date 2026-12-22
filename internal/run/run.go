// Package run carries out a plan: it starts each step in the provider's own
// command-line program and records what was asked for and what happened.
package run

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sametbrr/codeagent-router/internal/router"
)

// Step states. A step left "running" was interrupted: whether it finished
// is not known.
const (
	Pending = "pending"
	Running = "running"
	Done    = "done"
	Failed  = "failed"
)

// Failure kinds.
const (
	Quota  = "quota"  // the provider's limit is used up
	Access = "access" // not signed in, or the account may not use the model
	Other  = "error"
)

// TaskEnv is set for every program a task starts. A run started inside one
// refuses to start, so a task cannot launch itself again.
const TaskEnv = "CODEAGENT_TASK_ID"

// keyVars are removed from a step's environment, so a subscription is used
// and a paid API key is never picked up by accident.
var keyVars = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "CODEX_API_KEY",
	"GEMINI_API_KEY", "GOOGLE_API_KEY",
}

// StepRecord is one step of a task and its outcome.
type StepRecord struct {
	Role       string        `json:"role"`
	Target     router.Target `json:"target"`
	Status     string        `json:"status"`
	Permission string        `json:"permission"` // "read-only" or "write"
	// ActualModel is the model the provider reported. Empty when the
	// provider did not say, which is not the same as the requested one.
	ActualModel string `json:"actualModel,omitempty"`
	StartedAt   string `json:"startedAt,omitempty"`
	FinishedAt  string `json:"finishedAt,omitempty"`
	ExitCode    *int   `json:"exitCode,omitempty"`
	Failure     string `json:"failure,omitempty"`
	Output      string `json:"output,omitempty"`
	// MovedFrom names the provider this step was planned on before a
	// fallback moved it.
	MovedFrom string `json:"movedFrom,omitempty"`
	// Part is the piece of the plan this step does, and Tier the worker
	// the plan gave it to, when the plan step split the work.
	Part string `json:"part,omitempty"`
	Tier string `json:"tier,omitempty"`
	// RaisedFrom names the smaller model that failed at this step before
	// it was repeated one tier up.
	RaisedFrom string `json:"raisedFrom,omitempty"`
	// Verdict is what a review concluded: "approve" or "changes".
	Verdict string `json:"verdict,omitempty"`
}

// Task is the record of one run, kept under the tasks folder.
type Task struct {
	SchemaVersion int             `json:"schemaVersion"`
	ID            string          `json:"taskId"`
	CreatedAt     string          `json:"createdAt"`
	UpdatedAt     string          `json:"updatedAt"`
	Dir           string          `json:"dir"`
	Task          string          `json:"task"`
	Prompt        string          `json:"prompt,omitempty"` // sent instead of Task, which chose the plan
	Work          string          `json:"work,omitempty"`
	Sensitive     bool            `json:"sensitive,omitempty"`
	Risk          string          `json:"risk,omitempty"` // records written before 0.3.0
	Write         bool            `json:"write"`
	Fallback      bool            `json:"fallback"`
	Status        string          `json:"status"` // running, done, failed
	Provider      string          `json:"provider"`
	Steps         []StepRecord    `json:"steps"`
	Alternatives  []router.Choice `json:"alternatives,omitempty"`
	KeysRemoved   []string        `json:"apiKeysRemoved,omitempty"`
	// Split, Escalate and Workers come from the plan: whether the plan step
	// divides the work, whether a step is repeated one tier up, and the
	// targets that takes.
	Split    bool                     `json:"split,omitempty"`
	Escalate bool                     `json:"escalate,omitempty"`
	Workers  map[string]router.Target `json:"workers,omitempty"`
	// Verdict is the last review's conclusion.
	Verdict string `json:"verdict,omitempty"`
}

// Class names the kind of work for display.
func (t Task) Class() string {
	switch {
	case t.Work == "":
		return t.Risk
	case t.Sensitive:
		return t.Work + "+"
	}
	return t.Work
}

// Result is what a provider program returned.
type Result struct {
	Stdout   string
	ExitCode int
}

// Exec starts a program and waits for it. lastMessage, when not empty, is a
// file the program writes its final answer to.
type Exec func(argv, env []string, dir string) (Result, error)

// Runner carries out tasks.
type Runner struct {
	Dir     string // where task records are kept
	Exec    Exec
	Environ []string
	Now     func() time.Time
}

// TasksDir is where task records are kept, under the home directory.
func TasksDir(home string) string { return filepath.Join(home, ".codeagent-router", "tasks") }

func readOnly(role string) bool {
	return role != "implement" && role != "implement_and_test" && role != "fix"
}

// New creates the record for a plan's first route. Nothing is started.
func (r Runner) New(task, dir string, plan router.Plan, write, fallback bool) (*Task, error) {
	if os.Getenv(TaskEnv) != "" {
		return nil, fmt.Errorf("this session already runs inside task %s; a task does not start another one", os.Getenv(TaskEnv))
	}
	if len(plan.Routes) == 0 {
		return nil, errors.New("no provider can take this task now")
	}
	suffix := make([]byte, 3)
	rand.Read(suffix)
	now := r.Now().UTC()
	t := &Task{
		SchemaVersion: 1,
		ID:            now.Format("20060102-150405") + "-" + hex.EncodeToString(suffix),
		CreatedAt:     now.Format(time.RFC3339),
		Dir:           dir, Task: task, Work: plan.Work, Sensitive: plan.Sensitive, Write: write, Fallback: fallback,
		Status: Running, Provider: plan.Routes[0].Provider,
		Alternatives: plan.Routes[1:],
		Split:        plan.Routes[0].Split, Escalate: plan.Routes[0].Escalate, Workers: plan.Routes[0].Workers,
	}
	for _, s := range plan.Routes[0].Steps {
		t.Steps = append(t.Steps, r.record(s, write))
	}
	for _, kv := range r.Environ {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(keyVars, name) {
			t.KeysRemoved = append(t.KeysRemoved, name)
		}
	}
	return t, r.save(t)
}

func (r Runner) record(s router.Step, write bool) StepRecord {
	perm := "read-only"
	if write && !readOnly(s.Role) {
		perm = "write"
	}
	return StepRecord{Role: s.Role, Target: s.Target, Status: Pending, Permission: perm}
}

func (r Runner) path(id string) string { return filepath.Join(r.Dir, id+".json") }

func (r Runner) save(t *Task) error {
	t.UpdatedAt = r.Now().UTC().Format(time.RFC3339)
	if err := os.MkdirAll(r.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := r.path(t.ID) + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, r.path(t.ID))
}

var idRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

// Load reads a task record.
func (r Runner) Load(id string) (*Task, error) {
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("%q is not a task id", id)
	}
	data, err := os.ReadFile(r.path(id))
	if err != nil {
		return nil, fmt.Errorf("no task %s", id)
	}
	var t Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("task %s is not readable: %w", id, err)
	}
	return &t, nil
}

// List returns the task records, newest first.
func (r Runner) List() []Task {
	files, _ := filepath.Glob(filepath.Join(r.Dir, "*.json"))
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	var out []Task
	for _, f := range files {
		if t, err := r.Load(strings.TrimSuffix(filepath.Base(f), ".json")); err == nil {
			out = append(out, *t)
		}
	}
	return out
}

// ErrUncertain means a step that may change files was interrupted, so
// running it again could apply the same change twice.
var ErrUncertain = errors.New("a write step was interrupted and its outcome is unknown")

// Continue runs the task's remaining steps. Finished steps are never run
// again. retryUncertain allows repeating an interrupted write step.
func (r Runner) Continue(t *Task, retryUncertain bool, progress func(StepRecord)) error {
	for i := range t.Steps {
		s := &t.Steps[i]
		if s.Status == Running && s.Permission == "write" && !retryUncertain {
			return fmt.Errorf("step %d (%s): %w. Check the files, then resume with --retry-uncertain", i+1, s.Role, ErrUncertain)
		}
	}
	t.Status = Running
	for i := 0; i < len(t.Steps); i++ {
		s := &t.Steps[i]
		if s.Status == Done {
			continue
		}
		s.Status, s.StartedAt, s.FinishedAt = Running, r.Now().UTC().Format(time.RFC3339), ""
		s.Failure, s.Output, s.ExitCode, s.ActualModel = "", "", nil, ""
		if err := r.save(t); err != nil {
			return err
		}
		r.step(t, i)
		s.FinishedAt = r.Now().UTC().Format(time.RFC3339)
		if s.Status == Done {
			switch s.Role {
			case "plan":
				t.split(i)
			case "review":
				t.judge(i)
			}
		}
		s = &t.Steps[i] // the steps may have moved
		if err := r.save(t); err != nil {
			return err
		}
		if progress != nil {
			progress(*s)
		}
		if s.Status == Done {
			continue
		}
		if s.Failure == Quota && t.Fallback && r.fallback(t, i) {
			if err := r.save(t); err != nil {
				return err
			}
			i-- // the same step, now on the next provider
			continue
		}
		if t.raise(i) {
			i-- // the same step, one tier up
			continue
		}
		t.Status = Failed
		r.save(t)
		return fmt.Errorf("step %d (%s) on %s failed: %s", i+1, s.Role, s.Target.ProviderInstanceID, s.Failure)
	}
	t.Status = Done
	return r.save(t)
}

// maxParts limits how many parts a plan may divide the work into.
const maxParts = 8

var partRe = regexp.MustCompile(`(?m)^[\s>*-]*PART\s+(light|daily)\s*:\s*(.+?)\s*$`)

// split replaces the single implement step after a plan with one step per
// part the plan named, each on the worker of its tier. A plan that names
// fewer than two parts leaves the step as it is.
func (t *Task) split(index int) {
	if !t.Split || index+1 >= len(t.Steps) || t.Steps[index+1].Role != "implement" || t.Steps[index+1].Part != "" {
		return
	}
	parts := partRe.FindAllStringSubmatch(t.Steps[index].Output, maxParts+1)
	if len(parts) < 2 || len(parts) > maxParts {
		return
	}
	whole := t.Steps[index+1]
	steps := slices.Clone(t.Steps[:index+1])
	for _, m := range parts {
		s := whole
		s.Tier, s.Part = m[1], m[2]
		if target, ok := t.Workers[s.Tier]; ok {
			s.Target = target
		}
		steps = append(steps, s)
	}
	t.Steps = append(steps, t.Steps[index+2:]...)
}

var verdictRe = regexp.MustCompile(`(?i)VERDICT:\s*\**\s*(APPROVE|CHANGES)`)

// upper names the target one tier above the one a step ran on.
func (t *Task) upper(s StepRecord) (router.Target, bool) {
	tier := "strong"
	if s.Tier == "light" || (s.Tier == "" && t.Work == "light") {
		tier = "daily"
	}
	target, ok := t.Workers[tier]
	return target, ok && target.Model != s.Target.Model
}

// judge reads a review's verdict. The first time a review asks for changes,
// a fix step one tier above the work and a second review are added.
func (t *Task) judge(index int) {
	s := &t.Steps[index]
	if m := verdictRe.FindAllStringSubmatch(s.Output, -1); m != nil {
		s.Verdict = strings.ToLower(m[len(m)-1][1])
	}
	t.Verdict = s.Verdict
	if s.Verdict != "changes" || !t.Escalate || index != len(t.Steps)-1 {
		return
	}
	var worked StepRecord
	for _, w := range t.Steps[:index] {
		if w.Role == "fix" {
			return // one round only
		}
		if !readOnly(w.Role) {
			worked = w
		}
	}
	target, ok := t.upper(worked)
	if worked.Role == "" || !ok {
		return
	}
	t.Steps = append(t.Steps,
		StepRecord{Role: "fix", Target: target, Status: Pending, Permission: worked.Permission},
		StepRecord{Role: "review", Target: s.Target, Status: Pending, Permission: "read-only"})
}

// raise moves a step that failed for a reason other than quota or access to
// the worker one tier up, once.
func (t *Task) raise(index int) bool {
	s := &t.Steps[index]
	if !t.Escalate || readOnly(s.Role) || s.Role == "fix" || s.Failure != Other || s.ExitCode == nil || s.RaisedFrom != "" {
		return false
	}
	target, ok := t.upper(*s)
	if !ok {
		return false
	}
	s.RaisedFrom, s.Target, s.Status = s.Target.Model, target, Pending
	return true
}

// fallback moves the steps from index on to the next alternative provider.
// Steps already done stay where they ran.
func (r Runner) fallback(t *Task, index int) bool {
	failed := t.Steps[index].Target.ProviderInstanceID
next:
	for len(t.Alternatives) > 0 {
		alt := t.Alternatives[0]
		t.Alternatives = t.Alternatives[1:]
		if alt.Provider == failed {
			continue
		}
		moved := slices.Clone(t.Steps)
		for i := index; i < len(moved); i++ {
			s := moved[i]
			if s.Target.ProviderInstanceID != failed {
				continue // a reviewer on another provider is kept
			}
			target, ok := alt.Workers[s.Tier]
			if s.Role == "fix" {
				target, ok = alt.Workers["strong"]
			}
			if !ok {
				j := slices.IndexFunc(alt.Steps, func(a router.Step) bool { return a.Role == s.Role })
				if j < 0 {
					continue next
				}
				target = alt.Steps[j].Target
			}
			moved[i] = StepRecord{Role: s.Role, Target: target, Status: Pending, Permission: s.Permission,
				MovedFrom: failed, Part: s.Part, Tier: s.Tier}
		}
		t.Steps, t.Provider, t.Workers = moved, alt.Provider, alt.Workers
		return true
	}
	return false
}

func (r Runner) step(t *Task, index int) {
	s := &t.Steps[index]
	argv, lastMessage, err := Command(*s, prompt(t, index))
	if err != nil {
		s.Status, s.Failure, s.Output = Failed, Other, err.Error()
		return
	}
	env := []string{TaskEnv + "=" + t.ID}
	for _, kv := range r.Environ {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(keyVars, name) && name != TaskEnv {
			env = append(env, kv)
		}
	}
	if lastMessage != "" {
		defer os.Remove(lastMessage)
	}
	res, err := r.Exec(argv, env, t.Dir)
	if err != nil {
		s.Status, s.Failure, s.Output = Failed, Other, err.Error()
		return
	}
	s.ExitCode = &res.ExitCode
	text, model, failed := parse(s.Target.ProviderInstanceID, res.Stdout)
	if lastMessage != "" {
		if data, err := os.ReadFile(lastMessage); err == nil && len(data) > 0 {
			text = string(data)
		}
	}
	s.ActualModel = model
	s.Output = clip(strings.TrimSpace(text), 20000)
	if res.ExitCode != 0 || failed {
		s.Status, s.Failure = Failed, classify(res.Stdout+"\n"+text)
		return
	}
	s.Status = Done
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… (cut)"
}

var (
	quotaRe  = regexp.MustCompile(`(?i)quota|rate.?limit|usage limit|limit reached|resource_exhausted|\b429\b|out of credits`)
	accessRe = regexp.MustCompile(`(?i)not logged in|please log ?in|sign in|unauthori[sz]ed|\b401\b|\b403\b|authentication|permission denied|not available on your plan|does not have access`)
)

func classify(output string) string {
	switch {
	case quotaRe.MatchString(output):
		return Quota
	case accessRe.MatchString(output):
		return Access
	}
	return Other
}

// Command builds the provider program's arguments for a step. The second
// value is a file the program writes its last message to, when it has one.
func Command(s StepRecord, prompt string) (argv []string, lastMessage string, err error) {
	var effort string
	for _, v := range s.Target.Options {
		effort = v
	}
	write := s.Permission == "write"
	switch s.Target.ProviderInstanceID {
	case "claudeAgent":
		mode := "plan"
		if write {
			mode = "acceptEdits"
		}
		return []string{"claude", "-p", prompt, "--model", s.Target.Model, "--effort", effort,
			"--permission-mode", mode, "--output-format", "json", "--no-session-persistence"}, "", nil
	case "codex":
		f, err := os.CreateTemp("", "codeagent-router-*.txt")
		if err != nil {
			return nil, "", err
		}
		f.Close()
		sandbox := "read-only"
		if write {
			sandbox = "workspace-write"
		}
		return []string{"codex", "exec", "--skip-git-repo-check", "--ephemeral", "--json",
			"-m", s.Target.Model, "-c", "model_reasoning_effort=" + effort,
			"-s", sandbox, "-o", f.Name(), prompt}, f.Name(), nil
	case "antigravity":
		mode := "plan"
		if write {
			mode = "accept-edits"
		}
		// Antigravity names a model once per effort level.
		return []string{"agy", "-p", prompt, "--model", s.Target.Model + "-" + effort,
			"--mode", mode, "--output-format", "json"}, "", nil
	}
	return nil, "", fmt.Errorf("no way to run provider %q", s.Target.ProviderInstanceID)
}

var modelRe = regexp.MustCompile(`"model"\s*:\s*"([^"]+)"`)

// parse reads a provider's output: the answer text, the model it reported
// and whether the provider itself marked the turn as failed.
func parse(provider, stdout string) (text, model string, failed bool) {
	text = stdout
	switch provider {
	case "claudeAgent":
		var out struct {
			Result     string                     `json:"result"`
			IsError    bool                       `json:"is_error"`
			ModelUsage map[string]json.RawMessage `json:"modelUsage"`
		}
		if json.Unmarshal([]byte(stdout), &out) != nil {
			return text, "", false
		}
		var models []string
		for m := range out.ModelUsage {
			models = append(models, m)
		}
		sort.Strings(models)
		return out.Result, strings.Join(models, ", "), out.IsError
	case "antigravity":
		var out map[string]any
		if json.Unmarshal([]byte(stdout), &out) == nil {
			for _, key := range []string{"result", "response", "text"} {
				if v, ok := out[key].(string); ok {
					text = v
					break
				}
			}
			model, _ = out["model"].(string)
			return text, model, out["is_error"] == true || out["error"] != nil
		}
	}
	if m := modelRe.FindStringSubmatch(stdout); m != nil {
		model = m[1]
	}
	return text, model, false
}

// prompt writes the instruction for a step from fixed templates, handing
// over what the earlier steps produced.
func prompt(t *Task, index int) string {
	s := t.Steps[index]
	var b strings.Builder
	if t.Prompt == "" {
		fmt.Fprintf(&b, "## Task\n%s\n\n", strings.TrimSpace(t.Task))
	} else {
		fmt.Fprintf(&b, "## Task\n%s\n\n", strings.TrimSpace(t.Prompt))
		if s.Role == "review" {
			// Judge the work against the request, not only its rewritten form.
			fmt.Fprintf(&b, "## Original request\n%s\n\n", strings.TrimSpace(t.Task))
		}
	}
	for i := 0; i < index; i++ {
		if out := t.Steps[i].Output; out != "" {
			fmt.Fprintf(&b, "## Result of the earlier %q step\n%s\n\n", t.Steps[i].Role, clip(out, 8000))
		}
	}
	if s.Part != "" {
		fmt.Fprintf(&b, "## Your part of the plan\n%s\n\n", s.Part)
	}
	b.WriteString("## Your part\n")
	// The program reads the user's own instruction files, which may ask it to
	// plan or hand over work. This step is already the result of that.
	b.WriteString("CodeAgent Router assigned this step to you. Do it yourself: do not plan its routing, use a cakit skill or hand it to another agent.\n")
	if s.MovedFrom != "" {
		fmt.Fprintf(&b, "An earlier attempt at this step on %s stopped when its quota ran out. Look at the working tree first and do not repeat a change that is already there.\n", s.MovedFrom)
	}
	if s.RaisedFrom != "" {
		fmt.Fprintf(&b, "An earlier attempt at this step by %s failed. Look at the working tree first: keep what is right, and do not repeat a change that is already there.\n", s.RaisedFrom)
	}
	switch s.Role {
	case "plan", "plan_and_accept":
		b.WriteString("Plan this task. Read what you need; do not change any file.\n\n## Output\n- Scope: what will change and what will not\n- Files allowed to change\n- Risks\n- Acceptance checks: commands or observations that show the task is done\n")
		if t.Split && s.Role == "plan" {
			fmt.Fprintf(&b, "\nSmaller models do the work, one after another in the same folder, and each sees this plan. If the work divides into independent parts, end with one line per part, in the order to do them, at most %d:\nPART light: <a part with nothing to decide, such as a rename, a text or a mechanical edit>\nPART daily: <a part that needs judgement>\nSay in each line which files it touches and how to tell it is done. Leave the lines out when the work is one piece.\n", maxParts)
		}
	case "review":
		b.WriteString("Review the work above against the task. Read only; do not change any file.\n\n## Output\nFindings ordered by severity, each with file and line, then one last line: VERDICT: APPROVE or VERDICT: CHANGES.\n")
	case "fix":
		b.WriteString("The review above asked for changes. Make them, and only them. Run the acceptance checks.\n\n## Output\nFiles changed, checks run with their results, and any finding you did not act on with the reason.\n")
	default:
		scope := "Carry out the task."
		if s.Part != "" {
			scope = "Carry out your part of the plan, and only that part."
		}
		if s.Permission == "write" {
			b.WriteString(scope + " Change only the files the plan allows, or the fewest files needed when there is no plan. Run the acceptance checks.\n\n## Output\nFiles changed, checks run with their results, and anything left open.\n")
		} else {
			b.WriteString("You may not change files in this run. " + scope + " Describe the exact change as a patch.\n\n## Output\nA unified diff per file, then the checks to run afterwards.\n")
		}
	}
	return b.String()
}

// Learn reads how the latest tasks of each work class went. "raise" means
// half or more of them needed a stronger model or were sent back by the
// review; "trust" means the reviews of large work kept approving.
func Learn(tasks []Task) map[string]string {
	type tally struct{ seen, trouble, reviewed, clean int }
	classes := map[string]*tally{}
	for _, t := range tasks { // newest first
		if t.Status != Done || t.Work == "" {
			continue
		}
		c := classes[t.Work]
		if c == nil {
			c = &tally{}
			classes[t.Work] = c
		}
		if c.seen == 10 {
			continue
		}
		c.seen++
		trouble, verdict := false, ""
		for _, s := range t.Steps {
			if s.RaisedFrom != "" {
				trouble = true
			}
			if s.Role == "review" && verdict == "" {
				verdict = s.Verdict
			}
		}
		if verdict != "" {
			c.reviewed++
		}
		switch {
		case trouble || verdict == "changes":
			c.trouble++
		case verdict == "approve":
			c.clean++
		}
	}
	hints := map[string]string{}
	for work, c := range classes {
		switch {
		case c.seen >= 4 && c.trouble*2 >= c.seen:
			hints[work] = "raise"
		case work == "large" && c.reviewed >= 5 && c.clean == c.reviewed && c.trouble == 0:
			hints[work] = "trust"
		}
	}
	return hints
}
