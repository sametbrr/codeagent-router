// codeagent-router reads the agent quotas T3 Code caches locally and plans
// which model should run a task.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	codeagentrouter "github.com/sametbrr/codeagent-router"
	"github.com/sametbrr/codeagent-router/internal/router"
	"github.com/sametbrr/codeagent-router/internal/run"
)

var version = "0.2.0"

const name = "codeagent-router"

func main() {
	os.Exit(cli(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `%[1]s reads the agent quotas T3 Code caches locally and plans which model runs a task.

Usage:
  %[1]s status [--json]
  %[1]s plan <task | -> [--risk small|standard|critical] [--only <provider>] [--skip <provider>]... [--json]
  %[1]s run <task | -> [plan options] [--prompt <file>] [--write] [--fallback] [--dir <folder>] [--json]
  %[1]s run --resume <task-id> [--retry-uncertain] [--json]
  %[1]s tasks [--json]
  %[1]s catalog show | check | set <provider> <role> <model> | apply [--unverified] | rollback
  %[1]s install-skill <skills-dir>
  %[1]s --version

Providers: %s
Pass - as the task to read it from stdin.

run starts each step of the plan in the provider's own program and records it
under ~/.codeagent-router/tasks. Steps are read-only unless --write is given.
--prompt sends the text of a file instead of the task; the task still decides the
risk, the model and the effort.
--fallback lets a step move to the next provider when a quota runs out.
API key variables are removed from the steps, so the subscription is used.
`, name, strings.Join(providers(), ", "))
}

func providers() []string {
	var out []string
	for _, e := range router.Catalog {
		out = append(out, e.Provider)
	}
	return out
}

func oneOf(value string, allowed []string) bool {
	for _, a := range allowed {
		if a == value {
			return true
		}
	}
	return false
}

func cli(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, name+": "+format+"\n", a...)
		return 2
	}
	var positional, skip []string
	var risk, only, resume, dir, promptFile string
	var asJSON, write, fallback, retryUncertain, unverified bool
	for i := 0; i < len(args); i++ {
		a := args[i]
		flag, value, inline := strings.Cut(a, "=")
		switch {
		case a == "-h" || a == "--help":
			usage(stdout)
			return 0
		case a == "--version":
			fmt.Fprintf(stdout, "%s version %s\n", name, version)
			return 0
		case a == "--json":
			asJSON = true
		case a == "--unverified":
			unverified = true
		case a == "--write":
			write = true
		case a == "--fallback":
			fallback = true
		case a == "--retry-uncertain":
			retryUncertain = true
		case flag == "--resume" || flag == "--dir" || flag == "--prompt":
			if !inline {
				if i+1 >= len(args) {
					return fail("%s needs a value", flag)
				}
				i++
				value = args[i]
			}
			switch flag {
			case "--resume":
				resume = value
			case "--prompt":
				promptFile = value
			default:
				dir = value
			}
		case flag == "--risk" || flag == "--only" || flag == "--skip":
			if !inline {
				if i+1 >= len(args) {
					return fail("%s needs a value", flag)
				}
				i++
				value = args[i]
			}
			allowed := providers()
			if flag == "--risk" {
				allowed = []string{"small", "standard", "critical"}
			}
			if !oneOf(value, allowed) {
				return fail("invalid value %q for %s (choose from %s)", value, flag, strings.Join(allowed, ", "))
			}
			switch flag {
			case "--risk":
				risk = value
			case "--only":
				only = value
			default:
				skip = append(skip, value)
			}
		case a != "-" && strings.HasPrefix(a, "-"):
			return fail("unknown option %q", a)
		default:
			positional = append(positional, a)
		}
	}
	if resume != "" {
		positional = append([]string{"run"}, positional...)
	}
	if len(positional) == 0 {
		usage(stderr)
		return 2
	}
	command := positional[0]
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	source, note := router.LoadCatalog(router.CatalogDir(home))
	if note != "" {
		fmt.Fprintf(stderr, "%s: %s\n", name, note)
	}
	if promptFile != "" && (command != "run" || resume != "") {
		return fail("--prompt belongs to a new run")
	}
	if command == "catalog" {
		return catalog(positional[1:], source, router.CatalogDir(home), unverified, asJSON, stdout, stderr)
	}
	if command == "install-skill" {
		if len(positional) != 2 {
			return fail("install-skill needs the skills folder, such as ~/.agents/skills")
		}
		path, err := codeagentrouter.InstallSkill(positional[1])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintln(stdout, path)
		return 0
	}
	if command == "tasks" || (command == "run" && resume != "") {
		return runTasks(command, resume, retryUncertain, asJSON, stdout, stderr)
	}
	if command != "status" && command != "plan" && command != "run" {
		return fail("unknown command %q (choose from status, plan, run, tasks, catalog, install-skill)", command)
	}
	if len(positional) > 2 {
		return fail("unexpected argument %q", positional[2])
	}

	root, err := router.CacheDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	now := time.Now().UTC()
	rows := make([]router.Row, 0, len(router.Catalog))
	for _, e := range router.Catalog {
		rows = append(rows, router.Discover(e.Provider, root, now, exec.LookPath))
	}

	var plan *router.Plan
	var task string
	if command == "plan" || command == "run" {
		if len(positional) == 2 {
			task = positional[1]
		}
		if task == "-" {
			data, err := io.ReadAll(stdin)
			if err != nil {
				fmt.Fprintln(stderr, err)
				return 1
			}
			task = string(data)
		}
		if strings.TrimSpace(task) == "" {
			return fail("a task text is required")
		}
		level := router.Classify(task)
		if level != "critical" && risk != "" {
			level = risk
		}
		p := router.Route(rows, level, only, skip)
		plan = &p
	}
	if command == "run" {
		prompt := ""
		if promptFile != "" {
			data, err := os.ReadFile(promptFile)
			if err != nil {
				return fail("cannot read the prompt: %v", err)
			}
			if prompt = strings.TrimSpace(string(data)); prompt == "" {
				return fail("the prompt file %s is empty", promptFile)
			}
		}
		return runNew(task, prompt, dir, *plan, write, fallback, asJSON, stdout, stderr)
	}

	if asJSON {
		out := struct {
			Providers []router.Row `json:"providers"`
			*router.Plan
		}{rows, plan}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		if err := enc.Encode(out); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		text(stdout, rows, plan)
	}
	if plan != nil && plan.Decision == "wait" {
		return 2
	}
	return 0
}

func text(w io.Writer, rows []router.Row, plan *router.Plan) {
	for _, r := range rows {
		var parts []string
		for _, win := range r.Windows {
			parts = append(parts, fmt.Sprintf("%s %%%.1f → %s", win.Kind, win.Left, win.Reset))
		}
		if r.State == router.StateInstalled || r.State == "stale" {
			parts = append(parts, "quota unknown")
		}
		if r.WeeklyPointsPerDay != nil {
			parts = append(parts, "daily target "+strconv.FormatFloat(*r.WeeklyPointsPerDay, 'f', -1, 64)+" points")
		}
		fmt.Fprintf(w, "%-14s %-8s %s\n", r.Provider, r.State, strings.Join(parts, " | "))
	}
	if plan == nil {
		return
	}
	fmt.Fprintln(w, plan.Risk, plan.Decision)
	for i, choice := range plan.Routes {
		label := "Recommended"
		if i > 0 {
			label = "Alternative"
		}
		fmt.Fprintln(w, label, choice.Provider)
		for _, s := range choice.Steps {
			effort := ""
			for _, v := range s.Target.Options {
				effort = v
			}
			fmt.Fprintf(w, "  %s %s %s\n", s.Role, s.Target.Model, effort)
		}
	}
}

// newRunner is replaced by tests.
var newRunner = func() (run.Runner, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return run.Runner{}, err
	}
	return run.Runner{Dir: run.TasksDir(home), Environ: os.Environ(), Now: time.Now, Exec: execProvider}, nil
}

func execProvider(argv, env []string, dir string) (run.Result, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env, cmd.Dir = env, dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return run.Result{Stdout: string(out), ExitCode: exit.ExitCode()}, nil
	}
	return run.Result{Stdout: string(out)}, err
}

func runNew(task, prompt, dir string, plan router.Plan, write, fallback, asJSON bool, stdout, stderr io.Writer) int {
	r, err := newRunner()
	if err == nil && dir == "" {
		dir, err = os.Getwd()
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	t, err := r.New(task, dir, plan, write, fallback)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 2
	}
	t.Prompt = prompt
	if !asJSON {
		fmt.Fprintf(stdout, "Task %s · %s · %s\n", t.ID, t.Risk, t.Provider)
		if len(t.KeysRemoved) > 0 {
			fmt.Fprintf(stdout, "Not passed to the steps: %s\n", strings.Join(t.KeysRemoved, ", "))
		}
	}
	return finish(r, t, false, asJSON, stdout, stderr)
}

func finish(r run.Runner, t *run.Task, retryUncertain, asJSON bool, stdout, stderr io.Writer) int {
	var progress func(run.StepRecord)
	if !asJSON {
		progress = func(s run.StepRecord) { printStep(stdout, s) }
	}
	err := r.Continue(t, retryUncertain, progress)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		enc.Encode(t)
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\nResume with: %s run --resume %s\n", name, err, name, t.ID)
		return 1
	}
	if !asJSON {
		if last := t.Steps[len(t.Steps)-1]; last.Output != "" {
			fmt.Fprintf(stdout, "\n%s\n", last.Output)
		}
	}
	return 0
}

func printStep(w io.Writer, s run.StepRecord) {
	effort := ""
	for _, v := range s.Target.Options {
		effort = v
	}
	actual := s.ActualModel
	if actual == "" {
		actual = "not reported"
	}
	note := ""
	if s.MovedFrom != "" {
		note = " · moved from " + s.MovedFrom
	}
	if s.Failure != "" {
		note += " · " + s.Failure
	}
	fmt.Fprintf(w, "  %-6s %-18s %s %s %s · ran on: %s · %s%s\n", s.Status, s.Role,
		s.Target.ProviderInstanceID, s.Target.Model, effort, actual, s.Permission, note)
}

func runTasks(command, resume string, retryUncertain, asJSON bool, stdout, stderr io.Writer) int {
	r, err := newRunner()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if command == "run" {
		t, err := r.Load(resume)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 2
		}
		if t.Status == run.Done {
			fmt.Fprintf(stdout, "Task %s is already done; nothing was run.\n", t.ID)
			return 0
		}
		if !asJSON {
			fmt.Fprintf(stdout, "Task %s · %s · %s (resumed)\n", t.ID, t.Risk, t.Provider)
		}
		return finish(r, t, retryUncertain, asJSON, stdout, stderr)
	}
	tasks := r.List()
	if asJSON {
		if tasks == nil {
			tasks = []run.Task{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		enc.Encode(tasks)
		return 0
	}
	if len(tasks) == 0 {
		fmt.Fprintln(stdout, "No tasks yet.")
	}
	for _, t := range tasks {
		fmt.Fprintf(stdout, "%s  %-7s %-8s %s\n", t.ID, t.Status, t.Risk, t.Provider)
		for _, s := range t.Steps {
			printStep(stdout, s)
		}
	}
	return 0
}

func catalog(args []string, source, dir string, unverified, asJSON bool, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, name+": "+format+"\n", a...)
		return 2
	}
	sub := "show"
	if len(args) > 0 {
		sub = args[0]
	}
	root, err := router.CacheDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	table := func(c []router.Entry) {
		for _, e := range c {
			fmt.Fprintf(stdout, "%-12s architect %-20s lead %-20s implementer %s\n", e.Provider, e.Architect, e.Lead, e.Implementer)
		}
	}
	findings := func(fs []router.Finding) (blocking bool) {
		for _, f := range fs {
			mark := "·"
			if f.Blocking() {
				mark, blocking = "!", true
			}
			where := f.Provider
			if f.Role != "" {
				where += " " + f.Role + " " + f.Model
			}
			fmt.Fprintf(stdout, "%s %-10s %s: %s\n", mark, f.Kind, where, f.Detail)
		}
		return blocking
	}
	switch sub {
	case "show":
		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			enc.Encode(map[string]any{"source": source, "providers": router.Catalog})
			return 0
		}
		fmt.Fprintf(stdout, "Catalog: %s\n", source)
		table(router.Catalog)
		if c, stored, err := router.Candidate(dir); stored && err == nil {
			fmt.Fprintln(stdout, "\nCandidate (not active):")
			table(c)
		}
		return 0
	case "check":
		c, stored, err := router.Candidate(dir)
		if err != nil {
			fmt.Fprintf(stderr, "%s: the candidate is not usable: %v\n", name, err)
			return 1
		}
		what := "active catalog"
		if stored {
			what = "candidate"
		}
		fs := router.Check(c, root)
		if asJSON {
			if fs == nil {
				fs = []router.Finding{}
			}
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			enc.Encode(map[string]any{"checked": what, "findings": fs})
		} else {
			fmt.Fprintf(stdout, "Checked the %s against the models T3 Code lists.\n", what)
			if findings(fs) {
				return 1
			}
			return 0
		}
		for _, f := range fs {
			if f.Blocking() {
				return 1
			}
		}
		return 0
	case "set":
		if len(args) != 4 {
			return fail("catalog set needs <provider> <role> <model>")
		}
		if err := router.SetCandidate(dir, args[1], args[2], args[3]); err != nil {
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "Candidate updated. The active catalog is unchanged; run %s catalog apply to use it.\n", name)
		return 0
	case "apply":
		fs, err := router.Apply(dir, root, unverified)
		findings(fs)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
		fmt.Fprintf(stdout, "Applied. Go back with %s catalog rollback.\n", name)
		table(router.Catalog)
		return 0
	case "rollback":
		if err := router.Rollback(dir); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
		fmt.Fprintln(stdout, "The previous catalog is active again.")
		table(router.Catalog)
		return 0
	}
	return fail("unknown catalog command %q (choose from show, check, set, apply, rollback)", sub)
}
