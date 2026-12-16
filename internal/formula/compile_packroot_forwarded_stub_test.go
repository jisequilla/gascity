package formula

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// compileForwardedStub compiles wf -> outer -> wrapper, where outer's template
// carries an oversized description_file and forwards it through the wrapper's
// {target.description}. outerHeader is inserted before outer's template,
// outerExtra is appended to it, and wfVars is the expand_vars table of the
// step that expands outer.
func compileForwardedStub(t *testing.T, rawPath, outerHeader, outerExtra, wfVars string) (RecipeStep, string) {
	t.Helper()
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	promptFile := filepath.Join(packDir, "assets", filepath.FromSlash(strings.TrimPrefix(rawPath, "../assets/")))
	writePackRootFile(t, promptFile, paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1))
	writePackRootFile(t, filepath.Join(formulasDir, "outer.toml"), `
formula = "outer"
type = "expansion"
version = 1
`+outerHeader+`
[[template]]
id = "{target}.run"
title = "Run"
expand = "wrapper"
description_file = "`+rawPath+`"
`+outerExtra)
	writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"), nestedWrapperFormula)
	writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "over"
title = "Over"
expand = "outer"
`+wfVars)
	recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return recipeStepByID(t, recipe, "over.run.wrap"), promptFile
}

func assertStubPackRootVariable(t *testing.T, step RecipeStep, want, unwanted string) {
	t.Helper()
	if !strings.Contains(step.Description, "# External Prompt Required") {
		t.Fatalf("step is not a description_file stub:\n%.300s", step.Description)
	}
	if line := `pack_root="` + want + `"`; !strings.Contains(step.Description, line) {
		t.Errorf("stub lacks %s:\n%s", line, step.Description)
	}
	if unwanted != "" && strings.Contains(step.Description, unwanted) {
		t.Errorf("stub keeps %s:\n%s", unwanted, step.Description)
	}
	if got, ok := stepMetadataPackRoot(step); ok {
		t.Errorf("gc.pack_root = %q, want absent for an expansion-bound pack_root", got)
	}
}

const chosenVars = `[steps.expand_vars]
pack_root = "/chosen"
`

func TestCompilePackRoot_ForwardedStubInnerOverrideWinsInVariablesBlock(t *testing.T) {
	step, _ := compileForwardedStub(t, "../assets/forwarded.md", "", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	assertStubPackRootVariable(t, step, "/inner", "/chosen")
}

func TestCompilePackRoot_ForwardedStubChildDefaultInVariablesBlock(t *testing.T) {
	step, _ := compileForwardedStub(t, "../assets/forwarded.md", `
[vars.pack_root]
description = "explicit pack root"
default = "/declared"
`, "", "")
	assertStubPackRootVariable(t, step, "/declared", "")
}

func TestCompilePackRoot_ForwardedStubKeepsPlaceholderNamedPromptFile(t *testing.T) {
	const rawPath = "../assets/{{pack_root}}.md"
	step, promptFile := compileForwardedStub(t, rawPath, "", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	wantResolved := "- Resolved prompt file: `" + promptFile + "`"
	wantResolvedReal := "- Resolved prompt file: `" + evalSymlinksOr(promptFile) + "`"
	if !strings.Contains(step.Description, wantResolved) && !strings.Contains(step.Description, wantResolvedReal) {
		t.Errorf("stub lacks %s:\n%s", wantResolved, step.Description)
	}
	wantOriginal := "- Original formula description_file: `" + rawPath + "`"
	if !strings.Contains(step.Description, wantOriginal) {
		t.Errorf("stub lacks %s:\n%s", wantOriginal, step.Description)
	}
}
