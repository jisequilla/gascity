package formula

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gastownhall/gascity/internal/beadmeta"
)

func packRootCompileFixture(t *testing.T, contract, description string) (formulasDir, packDir string) {
	t.Helper()
	packDir = t.TempDir()
	formulasDir = filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(packDir, "assets", "scripts", "x.py"), "x")
	header := "formula = \"wf\"\nversion = 1\n"
	if contract != "" {
		header += "contract = \"" + contract + "\"\n"
	}
	writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), header+`
[[steps]]
id = "work"
title = "Work"
description = """`+description+`"""
`)
	return formulasDir, packDir
}

func recipeStepByID(t *testing.T, r *Recipe, suffix string) RecipeStep {
	t.Helper()
	for _, s := range r.Steps {
		if strings.HasSuffix(s.ID, suffix) {
			return s
		}
	}
	t.Fatalf("no recipe step with suffix %q in %+v", suffix, r.Steps)
	return RecipeStep{}
}

func TestCompilePackRoot_RendersInlineReference(t *testing.T) {
	for _, contract := range []string{"", "graph.v2"} {
		t.Run("contract="+contract, func(t *testing.T) {
			enableV2ForTest(t)
			formulasDir, packDir := packRootCompileFixture(t, contract, "run {{pack_root}}/assets/scripts/x.py")
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			want := "run " + filepath.Join(packDir, "assets", "scripts", "x.py")
			assertDescriptionWithPack(t, recipeStepByID(t, recipe, "work").Description, want, packDir)
			if len(recipe.Warnings) != 0 {
				t.Fatalf("Warnings = %v, want none", recipe.Warnings)
			}
		})
	}
}

func TestCompilePackRoot_UnresolvedWarnsInBothContracts(t *testing.T) {
	for _, contract := range []string{"", "graph.v2"} {
		t.Run("contract="+contract, func(t *testing.T) {
			enableV2ForTest(t)
			formulasDir, _ := packRootCompileFixture(t, contract, "run {{pack_root}}/assets/scripts/missing.py")
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile must not fail on an unresolved reference: %v", err)
			}
			if got := recipeStepByID(t, recipe, "work").Description; got != "run {{pack_root}}/assets/scripts/missing.py" {
				t.Fatalf("Description = %q, want placeholder kept", got)
			}
			if len(recipe.Warnings) != 1 {
				t.Fatalf("Warnings = %v, want exactly one", recipe.Warnings)
			}
			for _, want := range []string{`"wf"`, `"work"`, "{{pack_root}}/assets/scripts/missing.py"} {
				if !strings.Contains(recipe.Warnings[0], want) {
					t.Errorf("warning %q lacks %s", recipe.Warnings[0], want)
				}
			}
		})
	}
}

func TestCompilePackRoot_NoReferenceYieldsNoWarning(t *testing.T) {
	enableV2ForTest(t)
	formulasDir, _ := packRootCompileFixture(t, "", "plain text {{who}}")
	recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, map[string]string{"who": "me"})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	if len(recipe.Warnings) != 0 {
		t.Fatalf("Warnings = %v, want none", recipe.Warnings)
	}
	if got := recipeStepByID(t, recipe, "work").Description; got != "plain text {{who}}" {
		t.Fatalf("Description = %q, want unchanged", got)
	}
}

func TestCompileExpansionFragmentPackRoot_RendersAndWarns(t *testing.T) {
	enableV2ForTest(t)
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(packDir, "assets", "scripts", "x.py"), "x")
	writePackRootFile(t, filepath.Join(formulasDir, "exp.toml"), `
formula = "exp"
type = "expansion"
version = 1

[[template]]
id = "{target}.step"
title = "Step"
description = "ok {{pack_root}}/assets/scripts/x.py bad {{pack_root}}/assets/scripts/missing.py"
`)
	frag, err := CompileExpansionFragment(context.Background(), "exp", []string{formulasDir}, &Step{ID: "t", Title: "T"}, nil)
	if err != nil {
		t.Fatalf("CompileExpansionFragment: %v", err)
	}
	if len(frag.Steps) != 1 {
		t.Fatalf("fragment steps = %d, want 1", len(frag.Steps))
	}
	want := "ok " + filepath.Join(packDir, "assets", "scripts", "x.py") + " bad {{pack_root}}/assets/scripts/missing.py"
	assertDescriptionWithPack(t, frag.Steps[0].Description, want, packDir)
}

func TestCompileExpansionFragmentPackRoot_ExplicitValueIsNotMangledOrMirrored(t *testing.T) {
	enableV2ForTest(t)
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(formulasDir, "exp.toml"), `
formula = "exp"
type = "expansion"
version = 1

[vars.pack_root]
description = "explicit pack root"
default = "/declared/root"

[[template]]
id = "{target}.step"
title = "Step"
description = "run {{pack_root}}/assets/scripts/x.py"
`)
	for name, vars := range map[string]map[string]string{
		"declared default": nil,
		"caller override":  {"pack_root": "/caller/root"},
	} {
		t.Run(name, func(t *testing.T) {
			frag, err := CompileExpansionFragment(context.Background(), "exp", []string{formulasDir}, &Step{ID: "t", Title: "T"}, vars)
			if err != nil {
				t.Fatalf("CompileExpansionFragment: %v", err)
			}
			step := frag.Steps[0]
			if want := "run {{pack_root}}/assets/scripts/x.py"; step.Description != want {
				t.Fatalf("Description = %q, want %q", step.Description, want)
			}
			if got, ok := step.Metadata[beadmeta.PackRootMetadataKey]; ok {
				t.Fatalf("gc.pack_root = %q, want absent for an explicit pack_root", got)
			}
		})
	}
}

func TestCompileExpansionFragmentPackRoot_ReturnsWarnings(t *testing.T) {
	enableV2ForTest(t)
	formulasDir := filepath.Join(t.TempDir(), "formulas")
	writePackRootFile(t, filepath.Join(formulasDir, "exp.toml"), `
formula = "exp"
type = "expansion"
version = 1

[[template]]
id = "{target}.step"
title = "Step"
description = "bad {{pack_root}}/assets/scripts/missing.py"
`)
	frag, err := CompileExpansionFragment(context.Background(), "exp", []string{formulasDir}, &Step{ID: "t", Title: "T"}, nil)
	if err != nil {
		t.Fatalf("CompileExpansionFragment: %v", err)
	}
	if len(frag.Warnings) != 1 || !strings.Contains(frag.Warnings[0], "scripts/missing.py") {
		t.Fatalf("Warnings = %v, want one for missing.py", frag.Warnings)
	}
}

// assertDescriptionWithPack compares got with want, accepting the pack directory
// spelled either as created or with symlinks resolved (macOS temp dirs).
func assertDescriptionWithPack(t *testing.T, got, want, packDir string) {
	t.Helper()
	if got == want {
		return
	}
	if realPack, err := filepath.EvalSymlinks(packDir); err == nil && got == strings.ReplaceAll(want, packDir, realPack) {
		return
	}
	t.Fatalf("Description = %q, want %q", got, want)
}
