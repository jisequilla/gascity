package formula

import (
	"context"
	"path/filepath"
	"regexp"
	"slices"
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
	return compileForwardedAsset(t, rawPath, paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1), nestedWrapperFormula, outerHeader, outerExtra, wfVars)
}

// compileForwardedAsset is compileForwardedStub with the asset content and the
// wrapper formula supplied by the caller.
func compileForwardedAsset(t *testing.T, rawPath, assetContent, wrapper, outerHeader, outerExtra, wfVars string) (RecipeStep, string) {
	t.Helper()
	return compileForwardedChain(t, rawPath, assetContent, wrapper, "", "over.run.wrap", outerHeader, outerExtra, wfVars)
}

// compileForwardedChain is compileForwardedAsset with an optional second
// wrapper formula, named wrapper2, and the suffix of the step to return.
func compileForwardedChain(t *testing.T, rawPath, assetContent, wrapper, wrapper2, stepSuffix, outerHeader, outerExtra, wfVars string) (RecipeStep, string) {
	t.Helper()
	packDir := t.TempDir()
	formulasDir := filepath.Join(packDir, "formulas")
	promptFile := filepath.Join(packDir, "assets", filepath.FromSlash(strings.TrimPrefix(rawPath, "../assets/")))
	writePackRootFile(t, promptFile, assetContent)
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
	writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"), wrapper)
	if wrapper2 != "" {
		writePackRootFile(t, filepath.Join(formulasDir, "wrapper2.toml"), wrapper2)
	}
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
	return recipeStepByID(t, recipe, stepSuffix), promptFile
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

const literalLineWrapperFormula = `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.wrap"
title = "Wrap"
description = """
pack_root="/example"
{target.description}"""
`

func TestCompilePackRoot_ForwardedStubRebindsOnlyGeneratedVariable(t *testing.T) {
	step, _ := compileForwardedAsset(t, "../assets/forwarded.md",
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		literalLineWrapperFormula, "", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	assertStubPackRootVariable(t, step, "/inner", "/chosen")
	if !strings.HasPrefix(step.Description, "pack_root=\"/example\"\n") {
		t.Errorf("wrapper's literal pack_root line changed:\n%.200s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/inner\""); got != 1 {
		t.Errorf("pack_root=\"/inner\" appears %d times, want 1:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_ForwardedPlainAssetKeepsWrapperLiteralLine(t *testing.T) {
	step, _ := compileForwardedAsset(t, "../assets/plain.md",
		strings.Repeat("p", descriptionFileInlineMaxBytes+1),
		literalLineWrapperFormula, "", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	if !strings.Contains(step.Description, "# External Prompt Required") {
		t.Fatalf("step is not a description_file stub:\n%.300s", step.Description)
	}
	if !strings.HasPrefix(step.Description, "pack_root=\"/example\"\n") {
		t.Errorf("wrapper's literal pack_root line changed:\n%.200s", step.Description)
	}
	if strings.Contains(step.Description, "/inner") || strings.Contains(step.Description, "/chosen") {
		t.Errorf("a pack_root line was generated for an asset with no variables:\n%s", step.Description)
	}
}

const lastWrapperFormula = `
formula = "wrapper2"
type = "expansion"
version = 1

[[template]]
id = "{target}.last"
title = "Last"
description = "{target.description}"
`

func firstWrapperFormula(description string) string {
	return `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.wrap"
title = "Wrap"
expand = "wrapper2"
description = """
` + description + `"""

[template.expand_vars]
pack_root = "/w"
`
}

func compileTwiceForwardedStub(t *testing.T, firstDescription string) RecipeStep {
	t.Helper()
	step, _ := compileForwardedChain(t, "../assets/forwarded.md",
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		firstWrapperFormula(firstDescription), lastWrapperFormula, ".last",
		"", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	return step
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLiteralLineAfterBlock(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}\npack_root=\"/example\"")
	assertStubPackRootVariable(t, step, "/w", "/chosen")
	if strings.Contains(step.Description, "/inner") {
		t.Errorf("a stale /inner root remains:\n%s", step.Description)
	}
	if !strings.HasSuffix(strings.TrimRight(step.Description, "\n"), "\npack_root=\"/example\"") {
		t.Errorf("literal pack_root line after the block changed:\n%s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/w\""); got != 1 {
		t.Errorf("pack_root=\"/w\" appears %d times, want 1:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLiteralLineBeforeBlock(t *testing.T) {
	step := compileTwiceForwardedStub(t, "pack_root=\"/example\"\n{target.description}")
	assertStubPackRootVariable(t, step, "/w", "/chosen")
	if strings.Contains(step.Description, "/inner") {
		t.Errorf("a stale /inner root remains:\n%s", step.Description)
	}
	if !strings.HasPrefix(step.Description, "pack_root=\"/example\"\n") {
		t.Errorf("literal pack_root line before the block changed:\n%.200s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/w\""); got != 1 {
		t.Errorf("pack_root=\"/w\" appears %d times, want 1:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsTrailingLiteralLineWithNewline(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}\npack_root=\"/example\"\n")
	assertStubPackRootVariable(t, step, "/w", "/chosen")
	if strings.Contains(step.Description, "/inner") {
		t.Errorf("a stale /inner root remains:\n%s", step.Description)
	}
	if !strings.HasSuffix(step.Description, "\npack_root=\"/example\"\n") {
		t.Errorf("literal pack_root line after the block changed:\n%s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/w\""); got != 1 {
		t.Errorf("pack_root=\"/w\" appears %d times, want 1:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubRebindsEveryCopy(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}\n{target.description}")
	if strings.Contains(step.Description, "/inner") || strings.Contains(step.Description, "/chosen") {
		t.Errorf("a stale root remains:\n%s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/w\""); got != 2 {
		t.Errorf("pack_root=\"/w\" appears %d times, want 2:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubRebindsEveryCopyAroundLiteralLine(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}\npack_root=\"/example\"\n{target.description}")
	if strings.Contains(step.Description, "/inner") || strings.Contains(step.Description, "/chosen") {
		t.Errorf("a stale root remains:\n%s", step.Description)
	}
	if got := strings.Count(step.Description, "pack_root=\"/w\""); got != 2 {
		t.Errorf("pack_root=\"/w\" appears %d times, want 2:\n%s", got, step.Description)
	}
	if got := strings.Count(step.Description, "\npack_root=\"/example\"\n"); got != 1 {
		t.Errorf("literal pack_root line appears %d times, want 1:\n%s", got, step.Description)
	}
}

const (
	generatedIntroLiteral = "Use these resolved formula values when interpreting `{{...}}` placeholders in the prompt file:\n\n"
	literalExampleBlock   = "\n## Formula Variables\n\n```bash\npack_root=\"/example\"\n```\n"
)

var packRootAssignmentLine = regexp.MustCompile(`(?m)^pack_root="([^"]*)"\r?$`)

func packRootAssignments(description string) []string {
	var roots []string
	for _, m := range packRootAssignmentLine.FindAllStringSubmatch(description, -1) {
		roots = append(roots, m[1])
	}
	return roots
}

func assertPackRootAssignments(t *testing.T, step RecipeStep, want ...string) {
	t.Helper()
	if got := packRootAssignments(step.Description); !slices.Equal(got, want) {
		t.Errorf("pack_root assignments = %q, want %q:\n%s", got, want, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLiteralVariablesExampleAfterBlock(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}"+literalExampleBlock)
	assertPackRootAssignments(t, step, "/w", "/example")
	if !strings.HasSuffix(step.Description, literalExampleBlock) {
		t.Errorf("literal Formula Variables example changed:\n%s", step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLiteralVariablesExampleBetweenCopies(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}"+literalExampleBlock+"{target.description}")
	assertPackRootAssignments(t, step, "/w", "/example", "/w")
	if !strings.Contains(step.Description, literalExampleBlock) {
		t.Errorf("literal Formula Variables example changed:\n%s", step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLiteralVariablesExampleBeforeBlock(t *testing.T) {
	step := compileTwiceForwardedStub(t, strings.TrimPrefix(literalExampleBlock, "\n")+"{target.description}")
	assertPackRootAssignments(t, step, "/example", "/w")
	if !strings.HasPrefix(step.Description, "## Formula Variables\n\n```bash\npack_root=\"/example\"\n```\n") {
		t.Errorf("literal Formula Variables example changed:\n%.200s", step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsLookalikeVariablesBlocks(t *testing.T) {
	cases := []struct {
		name    string
		example string
	}{
		{"real sentence with a sh fence", "\n## Formula Variables\n\n" + generatedIntroLiteral + "```sh\npack_root=\"/example\"\n```\n"},
		{"real sentence without a fence", "\n## Formula Variables\n\n" + generatedIntroLiteral + "pack_root=\"/example\"\n"},
		{"changed sentence", "\n## Formula Variables\n\nValues in effect:\n\n```bash\npack_root=\"/example\"\n```\n"},
		{"heading with trailing text", "\n## Formula Variables (example)\n\n```bash\npack_root=\"/example\"\n```\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			step := compileTwiceForwardedStub(t, "{target.description}"+tc.example)
			assertPackRootAssignments(t, step, "/w", "/example")
			if !strings.HasSuffix(step.Description, tc.example) {
				t.Errorf("lookalike block changed:\n%s", step.Description)
			}
		})
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsCRLFVariablesExampleAndRebindsRealBlock(t *testing.T) {
	const crlfExample = "## Formula Variables\\r\\n\\r\\n```bash\\r\\npack_root=\\\"/example\\\"\\r\\n```\\r\\n"
	step := compileTwiceForwardedStub(t, crlfExample+"{target.description}")
	if got := packRootAssignments(step.Description); !slices.Equal(got, []string{"/example", "/w"}) {
		t.Errorf("pack_root assignments = %q, want [/example /w]:\n%q", got, step.Description)
	}
	if !strings.HasPrefix(step.Description, "## Formula Variables\r\n\r\n```bash\r\npack_root=\"/example\"\r\n```\r\n") {
		t.Errorf("CRLF example changed:\n%q", step.Description)
	}
}

const completeGeneratedOpeningExample = "\n## Formula Variables\n\n" + generatedIntroLiteral + "```bash\npack_root=\"/example\"\n```\n"

func TestCompilePackRoot_TwiceForwardedStubKeepsCompleteOpeningExampleBetweenCopies(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}"+completeGeneratedOpeningExample+"{target.description}")
	assertPackRootAssignments(t, step, "/w", "/example", "/w")
	if got := strings.Count(step.Description, completeGeneratedOpeningExample); got != 1 {
		t.Errorf("complete opening example appears %d times byte-identical, want 1:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsCompleteOpeningExampleAsSuffix(t *testing.T) {
	step := compileTwiceForwardedStub(t, "{target.description}"+completeGeneratedOpeningExample)
	assertPackRootAssignments(t, step, "/w", "/example")
	if !strings.HasSuffix(step.Description, completeGeneratedOpeningExample) {
		t.Errorf("complete opening example changed:\n%s", step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsCompleteOpeningExampleAsPrefix(t *testing.T) {
	example := strings.TrimPrefix(completeGeneratedOpeningExample, "\n")
	step := compileTwiceForwardedStub(t, example+"{target.description}")
	assertPackRootAssignments(t, step, "/example", "/w")
	if !strings.HasPrefix(step.Description, example) {
		t.Errorf("complete opening example changed:\n%.300s", step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsSuffixAfterEveryRealBlockIdentical(t *testing.T) {
	suffix := completeGeneratedOpeningExample + "tail text\n"
	step := compileTwiceForwardedStub(t, "{target.description}"+suffix+"{target.description}"+suffix)
	assertPackRootAssignments(t, step, "/w", "/example", "/w", "/example")
	if got := strings.Count(step.Description, suffix); got != 2 {
		t.Errorf("suffix appears %d times byte-identical, want 2:\n%s", got, step.Description)
	}
}

func TestCompilePackRoot_TwiceForwardedStubKeepsUnterminatedCompleteOpeningExample(t *testing.T) {
	example := "\n## Formula Variables\n\n" + generatedIntroLiteral + "```bash\npack_root=\"/example\"\n"
	step := compileTwiceForwardedStub(t, "{target.description}"+example)
	assertPackRootAssignments(t, step, "/w", "/example")
	if !strings.HasSuffix(step.Description, example) {
		t.Errorf("unterminated example changed:\n%s", step.Description)
	}
}
