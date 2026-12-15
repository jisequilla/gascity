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
	for name, tc := range map[string]struct {
		vars map[string]string
		want string
	}{
		"declared default": {nil, "run /declared/root/assets/scripts/x.py"},
		"caller override":  {map[string]string{"pack_root": "/caller/root"}, "run /caller/root/assets/scripts/x.py"},
	} {
		t.Run(name, func(t *testing.T) {
			frag, err := CompileExpansionFragment(context.Background(), "exp", []string{formulasDir}, &Step{ID: "t", Title: "T"}, tc.vars)
			if err != nil {
				t.Fatalf("CompileExpansionFragment: %v", err)
			}
			step := frag.Steps[0]
			if step.Description != tc.want {
				t.Fatalf("Description = %q, want %q", step.Description, tc.want)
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

func paddedPrompt(prefix string, size int) string {
	return prefix + strings.Repeat("p", size-len(prefix))
}

func stepMetadataPackRoot(s RecipeStep) (string, bool) {
	v, ok := s.Metadata[beadmeta.PackRootMetadataKey]
	return v, ok
}

func TestCompilePackRoot_ExpansionLocalExplicitValueBindsPerStep(t *testing.T) {
	const childTmpl = `
formula = "child"
type = "expansion"
version = 1

[vars.pack_root]
description = "explicit pack root"
default = "/declared"

[[template]]
id = "{target}.run"
title = "Run"
`
	cases := map[string]struct {
		template string
		extra    map[string]string
		render   func(t *testing.T, description, root string)
	}{
		"inline": {
			template: "description = \"run {{pack_root}}/bin/tool\"\n",
			render: func(t *testing.T, description, root string) {
				if want := "run " + root + "/bin/tool"; description != want {
					t.Fatalf("Description = %q, want %q", description, want)
				}
			},
		},
		"oversized stub": {
			template: "description_file = \"../assets/big.md\"\n",
			extra:    map[string]string{"big.md": paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1)},
			render: func(t *testing.T, description, root string) {
				if want := `pack_root="` + root + `"`; !strings.Contains(description, want) {
					t.Fatalf("stub lacks %s:\n%s", want, description)
				}
			},
		},
	}
	parents := map[string]struct {
		header string
		vars   map[string]string
	}{
		"unbound parent":       {},
		"parent declared root": {header: "[vars.pack_root]\ndefault = \"/parent\"\n", vars: nil},
		"caller var root":      {vars: map[string]string{"pack_root": "/parent"}},
	}
	for name, tc := range cases {
		for parentName, parent := range parents {
			t.Run(name+"/"+parentName, func(t *testing.T) {
				testExpansionLocalExplicitValue(t, childTmpl, tc.template, tc.extra, tc.render, parent.header, parent.vars)
			})
		}
	}
}

func testExpansionLocalExplicitValue(t *testing.T, childTmpl, template string, extra map[string]string, render func(t *testing.T, description, root string), parentHeader string, callerVars map[string]string) {
	t.Helper()
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(packDir, "assets", "scripts", "x.py"), "x")
	for file, content := range extra {
		writePackRootFile(t, filepath.Join(packDir, "assets", file), content)
	}
	writePackRootFile(t, filepath.Join(formulasDir, "child.toml"), childTmpl+template)
	writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1
`+parentHeader+`
[[steps]]
id = "over"
title = "Over"
expand = "child"
[steps.expand_vars]
pack_root = "/chosen"

[[steps]]
id = "dflt"
title = "Default"
expand = "child"

[[steps]]
id = "plain"
title = "Plain"
description = "root {{pack_root}}"
`)
	recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, callerVars)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	over := recipeStepByID(t, recipe, "over.run")
	render(t, over.Description, "/chosen")
	dflt := recipeStepByID(t, recipe, "dflt.run")
	render(t, dflt.Description, "/declared")
	for _, s := range []RecipeStep{over, dflt} {
		if got, ok := stepMetadataPackRoot(s); ok {
			t.Errorf("%s: gc.pack_root = %q, want absent for an expansion-bound pack_root", s.ID, got)
		}
	}
	plain := recipeStepByID(t, recipe, "plain")
	if parentHeader != "" || callerVars != nil {
		if want := "root {{pack_root}}"; plain.Description != want {
			t.Errorf("plain Description = %q, want %q (the parent value renders at bead creation)", plain.Description, want)
		}
		if got, ok := stepMetadataPackRoot(plain); ok {
			t.Errorf("plain gc.pack_root = %q, want absent for a parent-bound pack_root", got)
		}
		return
	}
	got, ok := stepMetadataPackRoot(plain)
	if !ok {
		t.Fatal("sibling step lost its derived gc.pack_root")
	}
	assertSamePath(t, "gc.pack_root", got, packDir)
	assertDescriptionWithPack(t, plain.Description, "root "+packDir, packDir)
}

func TestCompileExpansionFragmentPackRoot_StubCarriesExplicitValue(t *testing.T) {
	enableV2ForTest(t)
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(packDir, "assets", "big.md"),
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1))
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
description_file = "../assets/big.md"
`)
	for name, tc := range map[string]struct {
		vars map[string]string
		want string
	}{
		"declared default": {nil, "/declared/root"},
		"caller override":  {map[string]string{"pack_root": "/caller/root"}, "/caller/root"},
	} {
		t.Run(name, func(t *testing.T) {
			frag, err := CompileExpansionFragment(context.Background(), "exp", []string{formulasDir}, &Step{ID: "t", Title: "T"}, tc.vars)
			if err != nil {
				t.Fatalf("CompileExpansionFragment: %v", err)
			}
			step := frag.Steps[0]
			if want := `pack_root="` + tc.want + `"`; !strings.Contains(step.Description, want) {
				t.Fatalf("stub lacks %s:\n%s", want, step.Description)
			}
			if got, ok := stepMetadataPackRoot(step); ok {
				t.Fatalf("gc.pack_root = %q, want absent", got)
			}
		})
	}
}

func TestCompilePackRoot_ForwardedTargetPromptKeepsTargetPack(t *testing.T) {
	const refs = "root={{pack_root}} x={{pack_root}}/assets/scripts/x.py missing={{pack_root}}/assets/scripts/missing.py\n"
	for name, size := range map[string]int{
		"4096 bytes (inline)": descriptionFileInlineMaxBytes,
		"4097 bytes (stub)":   descriptionFileInlineMaxBytes + 1,
	} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			packA := filepath.Join(tmp, "a")
			packB := filepath.Join(tmp, "b")
			writePackRootFile(t, filepath.Join(packA, "assets", "p.md"), paddedPrompt(refs, size))
			writePackRootFile(t, filepath.Join(packA, "assets", "scripts", "x.py"), "a")
			writePackRootFile(t, filepath.Join(packB, "assets", "scripts", "x.py"), "decoy")
			writePackRootFile(t, filepath.Join(packA, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/p.md"
expand = "fwd"
`)
			writePackRootFile(t, filepath.Join(packB, "formulas", "fwd.toml"), `
formula = "fwd"
type = "expansion"
version = 1

[[template]]
id = "{target}.fwd"
title = "Forward"
description = "{target.description}"
`)
			recipe, err := Compile(context.Background(), "wf", []string{filepath.Join(packA, "formulas"), filepath.Join(packB, "formulas")}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			step := recipeStepByID(t, recipe, "work.fwd")
			got, ok := stepMetadataPackRoot(step)
			if !ok {
				t.Fatal("forwarded step has no gc.pack_root")
			}
			assertSamePath(t, "gc.pack_root", got, packA)
			winner := filepath.Join(packB, "assets", "scripts", "x.py")
			if size > descriptionFileInlineMaxBytes {
				for _, want := range []string{`pack_root="` + packA + `"`, "-> `" + winner + "`"} {
					if !strings.Contains(step.Description, want) && !strings.Contains(step.Description, strings.ReplaceAll(want, packA, evalSymlinksOr(packA))) {
						t.Errorf("stub lacks %s:\n%s", want, step.Description)
					}
				}
			} else {
				if !strings.Contains(step.Description, "root="+packA+" ") && !strings.Contains(step.Description, "root="+evalSymlinksOr(packA)+" ") {
					t.Errorf("bare root is not the target's pack %s:\n%s", packA, step.Description)
				}
				if !strings.Contains(step.Description, winner) && !strings.Contains(step.Description, evalSymlinksOr(winner)) {
					t.Errorf("description lacks winning asset %s:\n%s", winner, step.Description)
				}
			}
			if len(recipe.Warnings) != 1 || !strings.Contains(recipe.Warnings[0], "scripts/missing.py") {
				t.Errorf("Warnings = %v, want exactly one for missing.py", recipe.Warnings)
			}
		})
	}
}

func evalSymlinksOr(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func TestCompilePackRoot_RelativeLayerShadowedPromptKeepsAbsoluteRoots(t *testing.T) {
	tmp := t.TempDir()
	writePackRootFile(t, filepath.Join(tmp, "low", "assets", "scripts", "x.py"), "low")
	writePackRootFile(t, filepath.Join(tmp, "low", "assets", "p.md"), "low prompt")
	writePackRootFile(t, filepath.Join(tmp, "high", "assets", "p.md"), "root={{pack_root}} x={{pack_root}}/assets/scripts/x.py")
	writePackRootFile(t, filepath.Join(tmp, "high", "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(tmp, "low", "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/p.md"
`)
	t.Chdir(tmp)
	recipe, err := Compile(context.Background(), "wf", []string{filepath.Join("low", "formulas"), filepath.Join("high", "formulas")}, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	step := recipeStepByID(t, recipe, "work")
	high, low := filepath.Join(tmp, "high"), filepath.Join(tmp, "low")
	want := "root=" + high + " x=" + filepath.Join(low, "assets", "scripts", "x.py")
	assertDescriptionWithPack(t, step.Description, want, tmp)
	got, ok := stepMetadataPackRoot(step)
	if !ok {
		t.Fatal("step has no gc.pack_root")
	}
	assertSamePath(t, "gc.pack_root", got, high)
}
