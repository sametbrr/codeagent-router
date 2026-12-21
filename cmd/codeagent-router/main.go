// codeagent-router reads the agent quotas T3 Code caches locally and plans
// which model should run a task.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	codeagentrouter "github.com/sametbrr/codeagent-router"
	"github.com/sametbrr/codeagent-router/internal/router"
)

var version = "0.2.0"

const name = "codeagent-router"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `%[1]s reads the agent quotas T3 Code caches locally and plans which model runs a task.

Usage:
  %[1]s status [--json]
  %[1]s plan <task | -> [--risk small|standard|critical] [--only <provider>] [--skip <provider>]... [--json]
  %[1]s install-skill <skills-dir>
  %[1]s --version

Providers: %s
Pass - as the task to read it from stdin.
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

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, name+": "+format+"\n", a...)
		return 2
	}
	var positional, skip []string
	var risk, only string
	var asJSON bool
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
	if len(positional) == 0 {
		usage(stderr)
		return 2
	}
	command := positional[0]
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
	if command != "status" && command != "plan" {
		return fail("unknown command %q (choose from status, plan, install-skill)", command)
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
	if command == "plan" {
		var task string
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
		if r.State == router.StateInstalled {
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
