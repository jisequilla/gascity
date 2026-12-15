package formula

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const nestedWrapperFormula = `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.wrap"
title = "Wrap"
description = "{target.description}"
`

func compileNestedExpansion(t *testing.T, outerChild, wrapper string) *Recipe {
	t.Helper()
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	writePackRootFile(t, filepath.Join(formulasDir, "outer.toml"), outerChild)
	writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"), wrapper)
	writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "over"
title = "Over"
expand = "outer"
[steps.expand_vars]
pack_root = "/chosen"
`)
	recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return recipe
}

func TestCompilePackRoot_NestedExpansionKeepsForwardedExplicitValue(t *testing.T) {
	for name, size := range map[string]int{
		"4096 bytes": descriptionFileInlineMaxBytes,
		"4097 bytes": descriptionFileInlineMaxBytes + 1,
	} {
		t.Run(name, func(t *testing.T) {
			outer := `
formula = "outer"
type = "expansion"
version = 1

[[template]]
id = "{target}.run"
title = "Run"
expand = "wrapper"
description = "` + paddedPrompt("run {{pack_root}}/bin/tool ", size) + `"
`
			recipe := compileNestedExpansion(t, outer, nestedWrapperFormula)
			step := recipeStepByID(t, recipe, "over.run.wrap")
			if !strings.Contains(step.Description, "/chosen") {
				t.Errorf("Description lacks /chosen:\n%.200s", step.Description)
			}
			if strings.Contains(step.Description, "{{pack_root}}") {
				t.Errorf("Description keeps an unrendered {{pack_root}}:\n%.200s", step.Description)
			}
			if got, ok := stepMetadataPackRoot(step); ok {
				t.Errorf("gc.pack_root = %q, want absent for an expansion-bound pack_root", got)
			}
		})
	}
}

func TestCompilePackRoot_NestedExpansionInnerOverrideWins(t *testing.T) {
	outer := `
formula = "outer"
type = "expansion"
version = 1

[[template]]
id = "{target}.run"
title = "Run"
expand = "wrapper"
description = "run {{pack_root}}/bin/tool"
[template.expand_vars]
pack_root = "/inner"
`
	recipe := compileNestedExpansion(t, outer, nestedWrapperFormula)
	step := recipeStepByID(t, recipe, "over.run.wrap")
	if want := "run /inner/bin/tool"; step.Description != want {
		t.Errorf("Description = %q, want %q", step.Description, want)
	}
}

func TestCompilePackRoot_NestedExpansionChildDefaultSurvivesForwarding(t *testing.T) {
	for name, size := range map[string]int{
		"4096 bytes": descriptionFileInlineMaxBytes,
		"4097 bytes": descriptionFileInlineMaxBytes + 1,
	} {
		t.Run(name, func(t *testing.T) {
			packDir := t.TempDir()
			formulasDir := filepath.Join(packDir, "formulas")
			writePackRootFile(t, filepath.Join(formulasDir, "outer.toml"), `
formula = "outer"
type = "expansion"
version = 1

[vars.pack_root]
description = "explicit pack root"
default = "/declared"

[[template]]
id = "{target}.run"
title = "Run"
expand = "wrapper"
description = "`+paddedPrompt("run {{pack_root}}/bin/tool ", size)+`"
`)
			writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"), nestedWrapperFormula)
			writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "dflt"
title = "Default"
expand = "outer"
`)
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			step := recipeStepByID(t, recipe, "dflt.run.wrap")
			if !strings.Contains(step.Description, "/declared/bin/tool") {
				t.Errorf("Description lacks /declared/bin/tool:\n%.200s", step.Description)
			}
			if got, ok := stepMetadataPackRoot(step); ok {
				t.Errorf("gc.pack_root = %q, want absent for an expansion-bound pack_root", got)
			}
		})
	}
}
