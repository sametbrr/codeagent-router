package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// The catalog files, in the catalog folder. A change is prepared in the
// candidate, checked, then made current; the one it replaced is kept.
const (
	CatalogFile   = "catalog.json"
	CandidateFile = "catalog.candidate.json"
	PreviousFile  = "catalog.previous.json"
)

// Roles a provider's models fill, and the effort levels a plan asks of each.
var roleEfforts = map[string][]string{
	"architect":   {"high"},
	"lead":        {"low", "medium"},
	"implementer": {"low"},
}

// Roles lists the role names in order.
var Roles = []string{"architect", "lead", "implementer"}

var builtinCatalog = slices.Clone(Catalog)

type catalogEntry struct {
	Provider    string `json:"provider"`
	Architect   string `json:"architect"`
	Lead        string `json:"lead"`
	Implementer string `json:"implementer"`
}

type catalogFile struct {
	SchemaVersion int            `json:"schemaVersion"`
	Providers     []catalogEntry `json:"providers"`
}

// CatalogDir is where the catalog files are kept, under the home directory.
func CatalogDir(home string) string { return filepath.Join(home, ".codeagent-router") }

func toFile(c []Entry) catalogFile {
	f := catalogFile{SchemaVersion: 1}
	for _, e := range c {
		f.Providers = append(f.Providers, catalogEntry{e.Provider, e.Architect, e.Lead, e.Implementer})
	}
	return f
}

// fromFile turns a stored catalog into entries. Only the models can differ
// from the built-in catalog: the providers, their order, effort option and
// program are part of the program.
func fromFile(f catalogFile) ([]Entry, error) {
	if f.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported schemaVersion %d", f.SchemaVersion)
	}
	if len(f.Providers) != len(builtinCatalog) {
		return nil, fmt.Errorf("expected %d providers, found %d", len(builtinCatalog), len(f.Providers))
	}
	out := slices.Clone(builtinCatalog)
	for i := range out {
		j := slices.IndexFunc(f.Providers, func(e catalogEntry) bool { return e.Provider == out[i].Provider })
		if j < 0 {
			return nil, fmt.Errorf("provider %s is missing", out[i].Provider)
		}
		e := f.Providers[j]
		for _, m := range []string{e.Architect, e.Lead, e.Implementer} {
			if strings.TrimSpace(m) == "" || strings.ContainsAny(m, " \t\n\"'") {
				return nil, fmt.Errorf("provider %s has an empty or malformed model name", e.Provider)
			}
		}
		out[i].Architect, out[i].Lead, out[i].Implementer = e.Architect, e.Lead, e.Implementer
	}
	return out, nil
}

func readCatalog(path string) ([]Entry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f catalogFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("not valid JSON: %w", err)
	}
	return fromFile(f)
}

func writeCatalog(path string, c []Entry) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(toFile(c), "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadCatalog makes the stored catalog the active one. A broken current
// catalog is not used: the previous one takes over, or the built-in one when
// there is none. The source says which was loaded, the note why.
func LoadCatalog(dir string) (source, note string) {
	Catalog = slices.Clone(builtinCatalog)
	current := filepath.Join(dir, CatalogFile)
	c, err := readCatalog(current)
	if errors.Is(err, os.ErrNotExist) {
		return "built-in", ""
	}
	if err == nil {
		Catalog = c
		return current, ""
	}
	note = fmt.Sprintf("%s is not usable (%v)", current, err)
	previous := filepath.Join(dir, PreviousFile)
	if c, perr := readCatalog(previous); perr == nil {
		Catalog = c
		return previous, note + "; the previous catalog is used"
	}
	return "built-in", note + "; the built-in catalog is used"
}

// Listed reads the models a provider offers and their effort levels from
// its T3 Code record, whatever the record's age. ok is false when there is
// no readable record, so nothing can be verified.
func Listed(provider, root string) (models map[string][]string, ok bool) {
	cat, idx := entry(provider)
	if idx < 0 {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(root, provider+".json"))
	if err != nil {
		return nil, false
	}
	var d struct {
		Models []struct {
			Slug         string `json:"slug"`
			Capabilities struct {
				OptionDescriptors []struct {
					ID      string `json:"id"`
					Options []struct {
						ID string `json:"id"`
					} `json:"options"`
				} `json:"optionDescriptors"`
			} `json:"capabilities"`
		} `json:"models"`
	}
	if json.Unmarshal(data, &d) != nil || len(d.Models) == 0 {
		return nil, false
	}
	models = map[string][]string{}
	for _, m := range d.Models {
		levels := []string{}
		for _, o := range m.Capabilities.OptionDescriptors {
			if o.ID == cat.EffortField {
				for _, l := range o.Options {
					levels = append(levels, l.ID)
				}
			}
		}
		models[m.Slug] = levels
	}
	return models, true
}

// Finding is one result of checking a catalog against what providers list.
type Finding struct {
	Provider string `json:"provider"`
	Role     string `json:"role,omitempty"`
	Model    string `json:"model,omitempty"`
	// Kind is "missing" (the provider no longer lists the model),
	// "effort" (it lacks a level the plans ask for), "unverified" (no
	// record to check against) or "new" (a listed model no role uses).
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// Blocking reports whether a finding stops a catalog from being applied.
func (f Finding) Blocking() bool { return f.Kind == "missing" || f.Kind == "effort" }

func role(e Entry, name string) string {
	switch name {
	case "architect":
		return e.Architect
	case "lead":
		return e.Lead
	}
	return e.Implementer
}

// Check compares a catalog with the models each provider lists.
func Check(c []Entry, root string) []Finding {
	var out []Finding
	for _, e := range c {
		listed, ok := Listed(e.Provider, root)
		if !ok {
			out = append(out, Finding{Provider: e.Provider, Kind: "unverified", Detail: "T3 Code has no record of this provider, so its models cannot be checked"})
			continue
		}
		used := map[string]bool{}
		for _, r := range Roles {
			model := role(e, r)
			used[model] = true
			levels, found := listed[model]
			if !found {
				out = append(out, Finding{e.Provider, r, model, "missing", "the provider does not list this model"})
				continue
			}
			for _, want := range roleEfforts[r] {
				if !slices.Contains(levels, want) {
					out = append(out, Finding{e.Provider, r, model, "effort", "the model does not offer effort " + want})
				}
			}
		}
		var unused []string
		for m := range listed {
			if !used[m] {
				unused = append(unused, m)
			}
		}
		sort.Strings(unused)
		if len(unused) > 0 {
			out = append(out, Finding{Provider: e.Provider, Kind: "new", Detail: "listed and not used: " + strings.Join(unused, ", ")})
		}
	}
	return out
}

// Candidate returns the catalog being prepared: the stored candidate, or a
// copy of the active catalog when there is none.
func Candidate(dir string) ([]Entry, bool, error) {
	c, err := readCatalog(filepath.Join(dir, CandidateFile))
	if errors.Is(err, os.ErrNotExist) {
		return slices.Clone(Catalog), false, nil
	}
	return c, err == nil, err
}

// SetCandidate changes one role's model in the candidate. The active
// catalog is not touched.
func SetCandidate(dir, provider, roleName, model string) error {
	c, _, err := Candidate(dir)
	if err != nil {
		return fmt.Errorf("the candidate is not usable (%w); delete %s to start again", err, filepath.Join(dir, CandidateFile))
	}
	i := slices.IndexFunc(c, func(e Entry) bool { return e.Provider == provider })
	if i < 0 {
		return fmt.Errorf("unknown provider %q", provider)
	}
	switch roleName {
	case "architect":
		c[i].Architect = model
	case "lead":
		c[i].Lead = model
	case "implementer":
		c[i].Implementer = model
	default:
		return fmt.Errorf("unknown role %q (choose from %s)", roleName, strings.Join(Roles, ", "))
	}
	if _, err := fromFile(toFile(c)); err != nil {
		return err
	}
	return writeCatalog(filepath.Join(dir, CandidateFile), c)
}

// ErrNoCandidate means there is nothing prepared to apply.
var ErrNoCandidate = errors.New("there is no candidate catalog; prepare one with catalog set")

// Apply makes the candidate the current catalog when the check finds
// nothing blocking. The catalog it replaces is kept for rollback.
// allowUnverified accepts providers that cannot be checked.
func Apply(dir, root string, allowUnverified bool) ([]Finding, error) {
	c, stored, err := Candidate(dir)
	if err != nil {
		return nil, fmt.Errorf("the candidate is not usable: %w", err)
	}
	if !stored {
		return nil, ErrNoCandidate
	}
	findings := Check(c, root)
	for _, f := range findings {
		if f.Blocking() || (f.Kind == "unverified" && !allowUnverified) {
			return findings, errors.New("the candidate was not applied")
		}
	}
	// Keep what is active now, even when that is the built-in catalog.
	if err := writeCatalog(filepath.Join(dir, PreviousFile), Catalog); err != nil {
		return findings, err
	}
	if err := writeCatalog(filepath.Join(dir, CatalogFile), c); err != nil {
		return findings, err
	}
	Catalog = c
	return findings, os.Remove(filepath.Join(dir, CandidateFile))
}

// Rollback makes the previous catalog current again.
func Rollback(dir string) error {
	previous := filepath.Join(dir, PreviousFile)
	c, err := readCatalog(previous)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("there is no previous catalog to go back to")
	}
	if err != nil {
		return fmt.Errorf("the previous catalog is not usable: %w", err)
	}
	if err := writeCatalog(filepath.Join(dir, CatalogFile), c); err != nil {
		return err
	}
	Catalog = c
	return os.Remove(previous)
}
