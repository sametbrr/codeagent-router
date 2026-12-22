package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// PrefsFile holds the user's choices, in the catalog folder.
const PrefsFile = "preferences.json"

// Prefs are the choices a user can change without touching the program.
type Prefs struct {
	// Order lists providers, most preferred first. Those left out follow in
	// the catalog's order.
	Order []string `json:"order"`
	// WorkEffort is the effort the work is done at, CheckEffort the effort
	// of a check and of splitting large work, DesignEffort the effort hard
	// work is designed at.
	WorkEffort   string `json:"workEffort"`
	CheckEffort  string `json:"checkEffort"`
	DesignEffort string `json:"designEffort"`
	// Split lets the designing model divide large and hard work into parts
	// for smaller models.
	Split bool `json:"split"`
	// CrossCheck sends the check of sensitive work on Claude to Codex.
	CrossCheck bool `json:"crossCheck"`
	// Escalate repeats a failed or rejected step one tier up.
	Escalate bool `json:"escalate"`
	// Learn changes a class's tier or check from how past tasks went.
	Learn bool `json:"learn"`
	// Shift moves work between tiers by how fast the weekly quota is spent.
	Shift bool `json:"shift"`
}

// PrefKeys lists the names prefs set accepts.
var PrefKeys = []string{"order", "workEffort", "checkEffort", "designEffort", "split", "crossCheck", "escalate", "learn", "shift"}

var prefEfforts = []string{"low", "medium", "high"}

// DefaultPrefs is what applies without a preferences file.
func DefaultPrefs() Prefs {
	return Prefs{Order: []string{}, WorkEffort: "medium", CheckEffort: "medium", DesignEffort: "high",
		Split: true, CrossCheck: true, Escalate: true, Learn: true, Shift: true}
}

func (p Prefs) valid() error {
	for _, e := range []string{p.WorkEffort, p.CheckEffort, p.DesignEffort} {
		if !slices.Contains(prefEfforts, e) {
			return fmt.Errorf("effort %q is not one of %s", e, strings.Join(prefEfforts, ", "))
		}
	}
	seen := map[string]bool{}
	for _, name := range p.Order {
		if _, idx := entry(name); idx < 0 || seen[name] {
			return fmt.Errorf("order names %q, which is unknown or repeated", name)
		}
		seen[name] = true
	}
	return nil
}

// LoadPrefs reads the preferences. A missing file gives the defaults; so
// does a broken one, with a note saying why.
func LoadPrefs(dir string) (Prefs, string) {
	path := filepath.Join(dir, PrefsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultPrefs(), ""
	}
	p := DefaultPrefs()
	if err == nil {
		if err = json.Unmarshal(data, &p); err == nil {
			err = p.valid()
		}
	}
	if err != nil {
		return DefaultPrefs(), fmt.Sprintf("%s is not usable (%v); the defaults are used", path, err)
	}
	if p.Order == nil {
		p.Order = []string{}
	}
	return p, ""
}

// Set changes one preference by name.
func (p *Prefs) Set(key, value string) error {
	next := *p
	flag := func(to *bool) error {
		v, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("%s takes true or false", key)
		}
		*to = v
		return nil
	}
	var err error
	switch key {
	case "order":
		next.Order = []string{}
		for _, name := range strings.Split(value, ",") {
			if name = strings.TrimSpace(name); name != "" {
				next.Order = append(next.Order, name)
			}
		}
	case "workEffort":
		next.WorkEffort = value
	case "checkEffort":
		next.CheckEffort = value
	case "designEffort":
		next.DesignEffort = value
	case "split":
		err = flag(&next.Split)
	case "crossCheck":
		err = flag(&next.CrossCheck)
	case "escalate":
		err = flag(&next.Escalate)
	case "learn":
		err = flag(&next.Learn)
	case "shift":
		err = flag(&next.Shift)
	default:
		return fmt.Errorf("unknown preference %q (choose from %s)", key, strings.Join(PrefKeys, ", "))
	}
	if err == nil {
		err = next.valid()
	}
	if err != nil {
		return err
	}
	*p = next
	return nil
}

// SavePrefs writes the preferences file.
func SavePrefs(dir string, p Prefs) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, PrefsFile)
	if err := os.WriteFile(path+".tmp", append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
