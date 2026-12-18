// Package archtest checks drydock's module import graph against the
// dependency rules in AGENTS.md.
package archtest

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// ModulePrefix is the Go module import path prefix for drydock packages.
const ModulePrefix = "github.com/LatentLink/drydock"

var coreRoots = []string{
	ModulePrefix + "/registry",
	ModulePrefix + "/cache",
	ModulePrefix + "/verify",
	ModulePrefix + "/convert",
	ModulePrefix + "/model_spec",
	ModulePrefix + "/inspect",
	ModulePrefix + "/emit",
	ModulePrefix + "/bundle",
}

// Package is the subset of `go list -json` metadata used by the architecture
// checker.
type Package struct {
	ImportPath   string   `json:"ImportPath"`
	Imports      []string `json:"Imports"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

// Violation describes one forbidden module dependency.
type Violation struct {
	Package string
	Context string
	Import  string
	Rule    string
}

func (v Violation) Error() string {
	return fmt.Sprintf("%s (%s): forbidden import %q (%s)", v.Package, v.Context, v.Import, v.Rule)
}

type policy struct {
	rule   string
	allows func(importPath string) bool
}

func isStdlib(importPath string) bool {
	first, _, _ := strings.Cut(importPath, "/")
	switch first {
	case "internal", "vendor", "cmd":
		return false
	}
	return !strings.Contains(first, ".")
}

func hasPrefix(importPath, prefix string) bool {
	return importPath == prefix || strings.HasPrefix(importPath, prefix+"/")
}

func ownModule(importPath string) bool {
	return hasPrefix(importPath, ModulePrefix)
}

func underRoot(importPath string, roots ...string) bool {
	for _, root := range roots {
		if hasPrefix(importPath, root) {
			return true
		}
	}
	return false
}

func ownCorePackage(importPath string) bool {
	return ownModule(importPath) && importPath != ModulePrefix &&
		!underRoot(importPath, ModulePrefix+"/adapters", ModulePrefix+"/cmd", ModulePrefix+"/tools")
}

func ownAdapterDependency(importPath string) bool {
	return ownModule(importPath) && importPath != ModulePrefix &&
		!underRoot(importPath, ModulePrefix+"/cmd", ModulePrefix+"/tools")
}

func ownCmdDependency(importPath string) bool {
	return ownModule(importPath) && importPath != ModulePrefix &&
		!underRoot(importPath, ModulePrefix+"/tools")
}

func isToolPackage(importPath string) bool {
	return hasPrefix(importPath, ModulePrefix+"/tools")
}

func isCoreRoot(importPath string) bool {
	for _, root := range coreRoots {
		if hasPrefix(importPath, root) {
			return true
		}
	}
	return false
}

func policiesFor(importPath string) (prod, test policy, ok bool) {
	switch {
	case importPath == ModulePrefix:
		p := policy{rule: "module root documentation package imports stdlib only", allows: isStdlib}
		return p, p, true
	case hasPrefix(importPath, ModulePrefix+"/adapters/source"):
		prod := policy{rule: "source adapters may import only stdlib and the registry source-port contract", allows: func(imp string) bool {
			return isStdlib(imp) || hasPrefix(imp, ModulePrefix+"/registry")
		}}
		testPolicy := policy{rule: "source adapter tests may additionally import own source adapter packages", allows: func(imp string) bool {
			return isStdlib(imp) || hasPrefix(imp, ModulePrefix+"/registry") || hasPrefix(imp, ModulePrefix+"/adapters/source")
		}}
		return prod, testPolicy, true
	case hasPrefix(importPath, ModulePrefix+"/adapters"):
		p := policy{rule: "adapters may import only stdlib, own module core/adapters, Linkport public contract/ports, and the Quay public runtime facade", allows: func(imp string) bool {
			if isStdlib(imp) || ownAdapterDependency(imp) {
				return true
			}
			switch imp {
			case "github.com/LatentLink/linkport/contract",
				"github.com/LatentLink/linkport/ports",
				"github.com/LatentLink/quay/runtime":
				return true
			default:
				return false
			}
		}}
		return p, p, true
	case hasPrefix(importPath, ModulePrefix+"/cmd"):
		p := policy{rule: "cmd composition roots may import only stdlib, own module non-tools packages, Linkport public contract/ports/endpoint, and the Quay public runtime facade/engine", allows: func(imp string) bool {
			if isStdlib(imp) || ownCmdDependency(imp) {
				return true
			}
			switch imp {
			case "github.com/LatentLink/linkport/contract",
				"github.com/LatentLink/linkport/ports",
				"github.com/LatentLink/linkport/endpoint",
				"github.com/LatentLink/quay/runtime",
				"github.com/LatentLink/quay/engine":
				return true
			default:
				return false
			}
		}}
		return p, p, true
	case hasPrefix(importPath, ModulePrefix+"/tools"):
		p := policy{rule: "tools may import only stdlib and tools packages", allows: func(imp string) bool {
			return isStdlib(imp) || isToolPackage(imp)
		}}
		return p, p, true
	case isCoreRoot(importPath):
		p := policy{rule: "core packages may import only stdlib and own module core packages", allows: func(imp string) bool {
			return isStdlib(imp) || ownCorePackage(imp)
		}}
		return p, p, true
	default:
		return policy{}, policy{}, false
	}
}

// Check validates all module packages and returns deterministic violations.
func Check(packages []Package) []Violation {
	var violations []Violation
	seen := make(map[string]struct{})
	add := func(pkg Package, context string, imports []string, p policy) {
		for _, imp := range imports {
			if p.allows(imp) {
				continue
			}
			key := pkg.ImportPath + "\x00" + context + "\x00" + imp
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			violations = append(violations, Violation{Package: pkg.ImportPath, Context: context, Import: imp, Rule: p.rule})
		}
	}
	sortedPackages := slices.Clone(packages)
	slices.SortFunc(sortedPackages, func(a, b Package) int { return cmp.Compare(a.ImportPath, b.ImportPath) })
	for _, pkg := range sortedPackages {
		if !ownModule(pkg.ImportPath) {
			continue
		}
		prod, testPolicy, ok := policiesFor(pkg.ImportPath)
		if !ok {
			violations = append(violations, Violation{
				Package: pkg.ImportPath,
				Context: "package",
				Import:  pkg.ImportPath,
				Rule:    "no architecture classification for module package",
			})
			continue
		}
		add(pkg, "imports", pkg.Imports, prod)
		add(pkg, "test_imports", pkg.TestImports, testPolicy)
		add(pkg, "xtest_imports", pkg.XTestImports, testPolicy)
	}
	slices.SortFunc(violations, func(a, b Violation) int {
		if c := cmp.Compare(a.Package, b.Package); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Context, b.Context); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Import, b.Import); c != 0 {
			return c
		}
		return cmp.Compare(a.Rule, b.Rule)
	})
	return violations
}
