package router

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// t3 writes provider records that list the built-in models plus one new one.
func t3(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, e := range builtinCatalog {
		d := fixture(e.Provider, 80)
		levels := []any{map[string]any{"id": "low"}, map[string]any{"id": "medium"}, map[string]any{"id": "high"}}
		d["models"] = append(d["models"].([]any),
			map[string]any{"slug": e.Provider + "-next", "capabilities": map[string]any{"optionDescriptors": []any{map[string]any{"id": e.EffortField, "options": levels}}}},
			map[string]any{"slug": e.Provider + "-weak", "capabilities": map[string]any{"optionDescriptors": []any{map[string]any{"id": e.EffortField, "options": levels[:1]}}}})
		raw, _ := json.Marshal(d)
		os.WriteFile(filepath.Join(root, e.Provider+".json"), raw, 0o600)
	}
	return root
}

func kinds(fs []Finding) map[string]int {
	out := map[string]int{}
	for _, f := range fs {
		out[f.Kind]++
	}
	return out
}

func TestCatalogLifecycle(t *testing.T) {
	t.Cleanup(func() { LoadCatalog(t.TempDir()) })
	dir, root := t.TempDir(), t3(t)
	if src, note := LoadCatalog(dir); src != "built-in" || note != "" {
		t.Fatalf("fresh machine: %s %s", src, note)
	}
	if k := kinds(Check(Catalog, root)); k["missing"]+k["effort"]+k["unverified"] != 0 || k["new"] != 3 {
		t.Fatalf("built-in catalog against its own models: %v", k)
	}
	if _, err := Apply(dir, root, false); !errors.Is(err, ErrNoCandidate) {
		t.Errorf("apply without a candidate: %v", err)
	}

	// A model the provider does not list is kept as a candidate, not applied.
	if err := SetCandidate(dir, claude, "lead", "claude-imaginary-9"); err != nil {
		t.Fatal(err)
	}
	if Catalog[0].Lead == "claude-imaginary-9" {
		t.Fatal("setting the candidate changed the active catalog")
	}
	if fs, err := Apply(dir, root, false); err == nil || kinds(fs)["missing"] != 1 {
		t.Errorf("unlisted model applied: %v %v", fs, err)
	}
	if err := SetCandidate(dir, claude, "lead", claude+"-weak"); err != nil {
		t.Fatal(err)
	}
	if fs, err := Apply(dir, root, false); err == nil || kinds(fs)["effort"] != 1 {
		t.Errorf("model without the needed effort applied: %v %v", fs, err)
	}

	// A listed model with the needed efforts is applied.
	SetCandidate(dir, claude, "lead", claude+"-next")
	if _, err := Apply(dir, root, false); err != nil {
		t.Fatal(err)
	}
	if src, _ := LoadCatalog(dir); src == "built-in" || Catalog[0].Lead != claude+"-next" {
		t.Fatalf("applied catalog not loaded: %s %+v", src, Catalog[0])
	}
	rows := []Row{read(t, claude, fixture(claude, 80))}
	rows[0].Models[claude+"-next"] = []string{"low", "medium", "high"}
	if got := Route(rows, "standard", "", nil).Routes[0].Steps[0].Target.Model; got != claude+"-next" {
		t.Errorf("plans still use %s", got)
	}

	if err := Rollback(dir); err != nil {
		t.Fatal(err)
	}
	if LoadCatalog(dir); Catalog[0].Lead != builtinCatalog[0].Lead {
		t.Errorf("rollback left %s", Catalog[0].Lead)
	}
	if err := Rollback(dir); err == nil {
		t.Error("second rollback succeeded")
	}
}

func TestBrokenCatalogFallsBack(t *testing.T) {
	t.Cleanup(func() { LoadCatalog(t.TempDir()) })
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, CatalogFile), []byte("{not json"), 0o644)
	if src, note := LoadCatalog(dir); src != "built-in" || note == "" || Catalog[0] != builtinCatalog[0] {
		t.Errorf("broken catalog, no previous: %s %q", src, note)
	}
	good := slices0()
	good[1].Implementer = "gpt-kept"
	writeCatalog(filepath.Join(dir, PreviousFile), good)
	if src, note := LoadCatalog(dir); src != filepath.Join(dir, PreviousFile) || note == "" || Catalog[1].Implementer != "gpt-kept" {
		t.Errorf("broken catalog with a previous one: %s %q", src, note)
	}
	// A catalog that drops a provider is broken too.
	os.WriteFile(filepath.Join(dir, CatalogFile), []byte(`{"schemaVersion":1,"providers":[]}`), 0o644)
	os.Remove(filepath.Join(dir, PreviousFile))
	if src, _ := LoadCatalog(dir); src != "built-in" {
		t.Errorf("catalog without providers was loaded from %s", src)
	}
}

func slices0() []Entry { return append([]Entry(nil), builtinCatalog...) }

func TestUnverifiedProviderNeedsConsent(t *testing.T) {
	t.Cleanup(func() { LoadCatalog(t.TempDir()) })
	dir, empty := t.TempDir(), t.TempDir()
	LoadCatalog(dir)
	SetCandidate(dir, codex, "implementer", "gpt-7-sol")
	if _, err := Apply(dir, empty, false); err == nil {
		t.Error("applied without anything to check against")
	}
	if _, err := Apply(dir, empty, true); err != nil {
		t.Errorf("with consent: %v", err)
	}
	if err := SetCandidate(dir, "nope", "lead", "x"); err == nil {
		t.Error("unknown provider accepted")
	}
	if err := SetCandidate(dir, codex, "boss", "x"); err == nil {
		t.Error("unknown role accepted")
	}
	if err := SetCandidate(dir, codex, "lead", "bad name"); err == nil {
		t.Error("malformed model name accepted")
	}
}
