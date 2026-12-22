package router

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The catalog files, in the catalog folder. A change is prepared in the
// candidate, checked, then made current; the one it replaced is kept.
const (
	CatalogFile   = "catalog.json"
	CandidateFile = "catalog.candidate.json"
	PreviousFile  = "catalog.previous.json"
)

// The effort levels a plan asks of the model in each tier.
var tierEfforts = map[string][]string{
	"top":    {"medium", "high"},
	"strong": {"medium", "high"},
	"daily":  {"low", "medium"},
	"light":  {"low", "medium"},
}

// Tiers lists the tier names, strongest first.
var Tiers = []string{"top", "strong", "daily", "light"}

var builtinCatalog = slices.Clone(Catalog)

type catalogEntry struct {
	Provider string `json:"provider"`
	Top      string `json:"top"`
	Strong   string `json:"strong"`
	Daily    string `json:"daily"`
	Light    string `json:"light"`
}

type catalogFile struct {
	SchemaVersion int            `json:"schemaVersion"`
	Providers     []catalogEntry `json:"providers"`
}

// CatalogDir is where the catalog files are kept, under the home directory.
func CatalogDir(home string) string { return filepath.Join(home, ".codeagent-router") }

func toFile(c []Entry) catalogFile {
	f := catalogFile{SchemaVersion: 2}
	for _, e := range c {
		f.Providers = append(f.Providers, catalogEntry{e.Provider, e.Top, e.Strong, e.Daily, e.Light})
	}
	return f
}

// fromFile turns a stored catalog into entries. Only the models can differ
// from the built-in catalog: the providers, their order, effort option and
// program are part of the program.
func fromFile(f catalogFile) ([]Entry, error) {
	if f.SchemaVersion != 2 {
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
		for _, m := range []string{e.Top, e.Strong, e.Daily, e.Light} {
			if strings.TrimSpace(m) == "" || strings.ContainsAny(m, " \t\n\"'") {
				return nil, fmt.Errorf("provider %s has an empty or malformed model name", e.Provider)
			}
		}
		out[i].Top, out[i].Strong, out[i].Daily, out[i].Light = e.Top, e.Strong, e.Daily, e.Light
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
	Tier     string `json:"tier,omitempty"`
	Model    string `json:"model,omitempty"`
	// Kind is "missing" (the provider no longer lists the model),
	// "effort" (it lacks a level the plans ask for), "unverified" (no
	// record to check against), "new" (a listed model no tier uses) or
	// "newer" (a later model of the same family is listed).
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// Blocking reports whether a finding stops a catalog from being applied.
func (f Finding) Blocking() bool { return f.Kind == "missing" || f.Kind == "effort" }

// tier points at the model an entry uses for a tier, or nil for an unknown
// tier name.
func tier(e *Entry, name string) *string {
	switch name {
	case "top":
		return &e.Top
	case "strong":
		return &e.Strong
	case "daily":
		return &e.Daily
	case "light":
		return &e.Light
	}
	return nil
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
		for _, r := range Tiers {
			model := *tier(&e, r)
			used[model] = true
			levels, found := listed[model]
			if !found {
				out = append(out, Finding{e.Provider, r, model, "missing", "the provider does not list this model"})
				continue
			}
			for _, want := range tierEfforts[r] {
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

// SetCandidate changes one tier's model in the candidate. The active
// catalog is not touched.
func SetCandidate(dir, provider, tierName, model string) error {
	c, _, err := Candidate(dir)
	if err != nil {
		return fmt.Errorf("the candidate is not usable (%w); delete %s to start again", err, filepath.Join(dir, CandidateFile))
	}
	i := slices.IndexFunc(c, func(e Entry) bool { return e.Provider == provider })
	if i < 0 {
		return fmt.Errorf("unknown provider %q", provider)
	}
	slot := tier(&c[i], tierName)
	if slot == nil {
		return fmt.Errorf("unknown tier %q (choose from %s)", tierName, strings.Join(Tiers, ", "))
	}
	*slot = model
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

// family splits a model name into its name without the version and the
// version numbers: claude-opus-5-6 is claude-opus and 5, 6.
func family(slug string) (string, []int) {
	var name []string
	var version []int
	for _, part := range strings.Split(slug, "-") {
		var nums []int
		for _, n := range strings.Split(part, ".") {
			v, err := strconv.Atoi(n)
			if err != nil {
				nums = nil
				break
			}
			nums = append(nums, v)
		}
		if nums == nil {
			name = append(name, part)
		} else {
			version = append(version, nums...)
		}
	}
	return strings.Join(name, "-"), version
}

// Suggest moves each tier to the newest listed model of the same family
// that offers the efforts the tier needs. It returns the changed catalog and
// one finding per change; nothing is stored.
func Suggest(c []Entry, root string) ([]Entry, []Finding) {
	out := slices.Clone(c)
	var changes []Finding
	for i := range out {
		listed, ok := Listed(out[i].Provider, root)
		if !ok {
			continue
		}
		names := make([]string, 0, len(listed))
		for m := range listed {
			names = append(names, m)
		}
		sort.Strings(names)
		for _, t := range Tiers {
			slot := tier(&out[i], t)
			name, best := family(*slot)
			pick := *slot
			for _, m := range names {
				n, v := family(m)
				if n != name || slices.Compare(v, best) <= 0 {
					continue
				}
				if slices.ContainsFunc(tierEfforts[t], func(e string) bool { return !slices.Contains(listed[m], e) }) {
					continue
				}
				pick, best = m, v
			}
			if pick != *slot {
				changes = append(changes, Finding{out[i].Provider, t, *slot, "newer", pick + " is listed"})
				*slot = pick
			}
		}
	}
	return out, changes
}

// StoreCandidate keeps a catalog as the candidate.
func StoreCandidate(dir string, c []Entry) error {
	if _, err := fromFile(toFile(c)); err != nil {
		return err
	}
	return writeCatalog(filepath.Join(dir, CandidateFile), c)
}
