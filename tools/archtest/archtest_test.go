package archtest

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCheckSyntheticRules(t *testing.T) {
	corePkg := ModulePrefix + "/registry"
	packages := []Package{
		{ImportPath: ModulePrefix, Imports: []string{"fmt", "github.com/LatentLink/linkport/contract", corePkg}},
		{ImportPath: corePkg, Imports: []string{"strings", ModulePrefix + "/adapters/linkport"}, TestImports: []string{"github.com/LatentLink/quay/runtime/session"}},
		{ImportPath: ModulePrefix + "/adapters/linkport", Imports: []string{"github.com/LatentLink/linkport/contract", "github.com/LatentLink/linkport/ports", "github.com/LatentLink/quay/runtime"}},
		{ImportPath: ModulePrefix + "/adapters/quay", Imports: []string{"github.com/LatentLink/quay/runtime", ModulePrefix + "/cmd/drydock", "github.com/LatentLink/linkport/endpoint"}},
		{ImportPath: ModulePrefix + "/adapters/linkport/sub", Imports: []string{"github.com/LatentLink/quay/runtime/session"}},
		{ImportPath: ModulePrefix + "/adapters/source/hf", Imports: []string{ModulePrefix + "/registry"}},
		{ImportPath: ModulePrefix + "/adapters/source/hf/bad", Imports: []string{ModulePrefix + "/cache"}},
		{ImportPath: ModulePrefix + "/cmd/drydock", Imports: []string{"github.com/LatentLink/linkport/endpoint", "github.com/LatentLink/linkport/ports", "github.com/LatentLink/quay/runtime"}},
		{ImportPath: ModulePrefix + "/tools", Imports: []string{"github.com/LatentLink/linkport/contract"}},
		{ImportPath: ModulePrefix + "/unknownpkg", Imports: []string{"fmt"}},
		{ImportPath: ModulePrefix + "/hf", Imports: []string{"fmt"}},
		{ImportPath: "example.com/external/pkg", Imports: []string{"example.com/other"}},
	}
	violations := Check(packages)
	want := map[string]bool{
		ModulePrefix + "|imports|github.com/LatentLink/linkport/contract":                          true,
		ModulePrefix + "|imports|" + corePkg:                                                       true,
		corePkg + "|imports|" + ModulePrefix + "/adapters/linkport":                                true,
		corePkg + "|test_imports|github.com/LatentLink/quay/runtime/session":                       true,
		ModulePrefix + "/adapters/quay|imports|" + ModulePrefix + "/cmd/drydock":                   true,
		ModulePrefix + "/adapters/quay|imports|github.com/LatentLink/linkport/endpoint":            true,
		ModulePrefix + "/adapters/linkport/sub|imports|github.com/LatentLink/quay/runtime/session": true,
		ModulePrefix + "/adapters/source/hf/bad|imports|" + ModulePrefix + "/cache":                true,
		ModulePrefix + "/tools|imports|github.com/LatentLink/linkport/contract":                    true,
		ModulePrefix + "/unknownpkg|package|" + ModulePrefix + "/unknownpkg":                       true,
		ModulePrefix + "/hf|package|" + ModulePrefix + "/hf":                                       true,
	}
	if len(violations) != len(want) {
		t.Fatalf("Check() violations = %+v, want %d", violations, len(want))
	}
	for _, violation := range violations {
		key := violation.Package + "|" + violation.Context + "|" + violation.Import
		if !want[key] {
			t.Errorf("unexpected violation: %s", violation)
		}
		delete(want, key)
		if violation.Rule == "" {
			t.Errorf("violation has empty rule: %+v", violation)
		}
	}
	for key := range want {
		t.Errorf("missing violation %q", key)
	}
}

func TestCheckModuleArchitecture(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("filepath.Abs() = %v", err)
	}
	cmd := exec.CommandContext(t.Context(), "go", "list", "-json", "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list ./... = %v", err)
	}
	var packages []Package
	decoder := json.NewDecoder(bytes.NewReader(out))
	for decoder.More() {
		var pkg Package
		if err := decoder.Decode(&pkg); err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		packages = append(packages, pkg)
	}
	if violations := Check(packages); len(violations) != 0 {
		t.Fatalf("architecture violations: %v", violations)
	}
}
