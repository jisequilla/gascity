package formula

import (
	"context"
	"fmt"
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
	wrappers := []string{wrapper}
	if wrapper2 != "" {
		wrappers = append(wrappers, wrapper2)
	}
	return compileForwardedWrappers(t, rawPath, assetContent, wrappers, stepSuffix, outerHeader, outerExtra, wfVars)
}

// compileForwardedWrappers is compileForwardedChain with any number of
// wrapper formulas, named wrapper, wrapper2, wrapper3 and so on.
func compileForwardedWrappers(t *testing.T, rawPath, assetContent string, wrappers []string, stepSuffix, outerHeader, outerExtra, wfVars string) (RecipeStep, string) {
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
	for i, wrapper := range wrappers {
		name := "wrapper"
		if i > 0 {
			name = fmt.Sprintf("wrapper%d", i+1)
		}
		writePackRootFile(t, filepath.Join(formulasDir, name+".toml"), wrapper)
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

func TestCompilePackRoot_TwiceForwardedStubIgnoresDelimiterAssembledBySubstitution(t *testing.T) {
	assembled := "\x00gc-var-span-0-begin\x00\npack_root=\"/example\"\n\x00gc-var-span-0-end\x00"
	step, _ := compileForwardedChain(t, "../assets/forwarded.md",
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		firstWrapperFormula(`{target.description}\u0000gc-var-{x}-0-begin\u0000
pack_root="/example"
\u0000gc-var-{x}-0-end\u0000`), lastWrapperFormula, ".last",
		"", `[template.expand_vars]
pack_root = "/inner"
x = "span"
`, chosenVars)
	assertPackRootAssignments(t, step, "/w", "/example")
	if !strings.HasSuffix(step.Description, assembled) {
		t.Errorf("substituted suffix changed:\n%q", step.Description)
	}
}

const (
	threeHopFirstWrapper = `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.wrap"
title = "Wrap"
expand = "wrapper2"
description = """
{target.description}` + "\n## Formula Variables\n\n" + generatedIntroLiteral + "```bash\npack_root=\\\"/example\\\"\n```\n" + `{target.description}"""

[template.expand_vars]
pack_root = "/w"
`
	threeHopSecondWrapper = `
formula = "wrapper2"
type = "expansion"
version = 1

[[template]]
id = "{target}.mid"
title = "Mid"
expand = "wrapper3"
description = "{target.description}{target.description}"

[template.expand_vars]
pack_root = "/z"
`
	threeHopLastWrapper = `
formula = "wrapper3"
type = "expansion"
version = 1

[[template]]
id = "{target}.last"
title = "Last"
description = "{target.description}"
`
)

func TestCompilePackRoot_ThreeHopStubCarriesSpansThroughRepeatedCopies(t *testing.T) {
	step, _ := compileForwardedWrappers(t, "../assets/forwarded.md",
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		[]string{threeHopFirstWrapper, threeHopSecondWrapper, threeHopLastWrapper}, ".last",
		"", `[template.expand_vars]
pack_root = "/inner"
`, chosenVars)
	assertPackRootAssignments(t, step, "/z", "/example", "/z", "/z", "/example", "/z")
}

func stubWithBody(prefix, body, suffix string) *Step {
	return &Step{
		ID:                          "stub",
		Title:                       "Stub",
		Description:                 prefix + body + suffix,
		DescriptionFileResolvedPath: "/p/prompt.md",
		StubVariableSpans:           []descriptionSpan{{start: len(prefix), end: len(prefix) + len(body)}},
	}
}

func spanTexts(description string, spans []descriptionSpan) []string {
	texts := make([]string, 0, len(spans))
	for _, span := range spans {
		texts = append(texts, description[span.start:span.end])
	}
	return texts
}

const (
	exampleBody = `pack_root="/example"`
	formerBegin = "\x00gc-var-span-0-begin\x00"
	formerEnd   = "\x00gc-var-span-0-end\x00"
)

func TestSubstituteExpandedDescription_TargetTitleHoldingFormerMarkersIsNotASpan(t *testing.T) {
	target := stubWithBody("head\n", exampleBody, "\ntail")
	target.Title = formerBegin + `pack_root="/title"` + formerEnd
	tmpl := &Step{Description: "{target.title}\n{target.description}"}
	got, _, spans := substituteExpandedDescription(tmpl, target, nil)
	if want := target.Title + "\n" + target.Description; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
	if texts := spanTexts(got, spans); !slices.Equal(texts, []string{exampleBody}) {
		t.Errorf("spans = %q, want only the real body", texts)
	}
}

func TestSubstituteExpandedDescription_TargetIDHoldingFormerMarkersIsNotASpan(t *testing.T) {
	target := stubWithBody("head\n", exampleBody, "\ntail")
	target.ID = formerBegin + "id" + formerEnd
	tmpl := &Step{Description: "{target}|{target.id}\n{target.description}"}
	got, _, spans := substituteExpandedDescription(tmpl, target, nil)
	if want := target.ID + "|" + target.ID + "\n" + target.Description; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
	if texts := spanTexts(got, spans); !slices.Equal(texts, []string{exampleBody}) {
		t.Errorf("spans = %q, want only the real body", texts)
	}
}

func TestSubstituteExpandedDescription_VarAssembledFormerMarkersIsNotASpan(t *testing.T) {
	target := stubWithBody("head\n", exampleBody, "\ntail")
	tmpl := &Step{Description: "{target.description}\n\x00gc-var-{a}-0-begin\x00x\x00gc-var-{a}{b}0-end\x00"}
	vars := map[string]string{"a": "span", "b": "-"}
	got, _, spans := substituteExpandedDescription(tmpl, target, vars)
	if want := target.Description + "\n" + formerBegin + "x" + formerEnd; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
	if texts := spanTexts(got, spans); !slices.Equal(texts, []string{exampleBody}) {
		t.Errorf("spans = %q, want only the real body", texts)
	}
}

func TestSubstituteExpandedDescription_SpansNextToPlaceholderBoundary(t *testing.T) {
	target := stubWithBody("head\n", exampleBody, "")
	for name, template := range map[string]string{
		"adjacent copies": "{target.description}{target.description}",
		"text before":     "A{target.description}",
		"text after":      "{target.description}B",
		"title between":   "{target.description}{target.title}{target.description}",
	} {
		t.Run(name, func(t *testing.T) {
			got, _, spans := substituteExpandedDescription(&Step{Description: template}, target, nil)
			want := strings.ReplaceAll(strings.ReplaceAll(template, "{target.description}", target.Description), "{target.title}", target.Title)
			if got != want {
				t.Fatalf("description = %q, want %q", got, want)
			}
			if texts := spanTexts(got, spans); len(texts) != strings.Count(template, "{target.description}") {
				t.Fatalf("spans = %q, want one body per copy", texts)
			} else {
				for _, text := range texts {
					if text != exampleBody {
						t.Errorf("span text = %q, want %q", text, exampleBody)
					}
				}
			}
		})
	}
}

func TestSubstituteExpandedDescription_MissingPackRootBindingKeepsBodiesAndSpans(t *testing.T) {
	target := stubWithBody("head\n", exampleBody, "\ntail")
	tmpl := &Step{Description: "{target.description}\n{y}\n{target.description}"}
	got, _, spans := substituteExpandedDescription(tmpl, target, map[string]string{"y": "a longer value"})
	if want := target.Description + "\na longer value\n" + target.Description; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
	if texts := spanTexts(got, spans); !slices.Equal(texts, []string{exampleBody, exampleBody}) {
		t.Errorf("spans = %q, want both bodies", texts)
	}
}

func TestSubstituteExpandedDescription_StubWithoutVariablesBlockHasNoSpans(t *testing.T) {
	target := stubWithBody("head\n", "", "\ntail")
	target.StubVariableSpans = nil
	tmpl := &Step{Description: "{target.description}{target.description}"}
	if _, _, spans := substituteExpandedDescription(tmpl, target, map[string]string{packRootVarName: "/r"}); len(spans) != 0 {
		t.Errorf("spans = %v, want none", spans)
	}
}

func TestSubstituteExpandedDescription_RebindsOnlyInsideCarriedSpansAfterLengthChange(t *testing.T) {
	target := stubWithBody("head\n", `pack_root="/old"`, "\ntail")
	tmpl := &Step{Description: "{k}{target.description}{k}\n" + exampleBody + "\n{target.description}"}
	got, _, spans := substituteExpandedDescription(tmpl, target, map[string]string{"k": "a much longer value", packRootVarName: "/new"})
	if texts := spanTexts(got, spans); !slices.Equal(texts, []string{`pack_root="/new"`, `pack_root="/new"`}) {
		t.Errorf("spans = %q", texts)
	}
	if !strings.Contains(got, "\n"+exampleBody+"\n") {
		t.Errorf("wrapper text changed: %q", got)
	}
}

func TestExpandLoopIteration_CarriesSpansThroughLengthChangingVars(t *testing.T) {
	body := stubWithBody("{item} head\n", `pack_root="/{item}"`, "\n{item} tail")
	step := &Step{ID: "loop", Loop: &LoopSpec{Body: []*Step{body}}}
	steps, err := expandLoopIteration(step, 0, map[string]string{"item": "a much longer value"})
	if err != nil {
		t.Fatal(err)
	}
	got := steps[0]
	if texts := spanTexts(got.Description, got.StubVariableSpans); !slices.Equal(texts, []string{`pack_root="/a much longer value"`}) {
		t.Errorf("spans = %q in %q", texts, got.Description)
	}
}

func TestExpandLoopIteration_IterVarAssemblingFormerMarkersIsNotASpan(t *testing.T) {
	body := stubWithBody("\x00gc-var-{a}-0-begin\x00 ", exampleBody, " \x00gc-var-{a}-0-end\x00")
	step := &Step{ID: "loop", Loop: &LoopSpec{Body: []*Step{body}}}
	steps, err := expandLoopIteration(step, 0, map[string]string{"a": "span"})
	if err != nil {
		t.Fatal(err)
	}
	got := steps[0]
	if want := formerBegin + " " + exampleBody + " " + formerEnd; got.Description != want {
		t.Fatalf("description = %q, want %q", got.Description, want)
	}
	if texts := spanTexts(got.Description, got.StubVariableSpans); !slices.Equal(texts, []string{exampleBody}) {
		t.Errorf("spans = %q", texts)
	}
}

func TestSubstituteExpandedDescription_SpansSurviveALoopPassBetweenForwardings(t *testing.T) {
	first, _, spans := substituteExpandedDescription(
		&Step{Description: "W {target.description} /W"},
		stubWithBody("head\n", `pack_root="/a"`, "\ntail"), map[string]string{packRootVarName: "/b"})
	middle := &Step{
		ID: "mid", Description: "{item}\n" + first, DescriptionFileResolvedPath: "/p/prompt.md",
		StubVariableSpans: shiftSpans(spans, len("{item}\n")),
	}
	steps, err := expandLoopIteration(&Step{ID: "loop", Loop: &LoopSpec{Body: []*Step{middle}}}, 0, map[string]string{"item": "much longer"})
	if err != nil {
		t.Fatal(err)
	}
	got, _, finalSpans := substituteExpandedDescription(
		&Step{Description: "{target.description}\n{target.description}"}, steps[0], map[string]string{packRootVarName: "/c"})
	if got := packRootAssignments(got); !slices.Equal(got, []string{"/c", "/c"}) {
		t.Errorf("assignments = %q", got)
	}
	if texts := spanTexts(got, finalSpans); !slices.Equal(texts, []string{`pack_root="/c"`, `pack_root="/c"`}) {
		t.Errorf("spans = %q", texts)
	}
}

func shiftSpans(spans []descriptionSpan, by int) []descriptionSpan {
	shifted := make([]descriptionSpan, 0, len(spans))
	for _, span := range spans {
		shifted = append(shifted, descriptionSpan{start: span.start + by, end: span.end + by})
	}
	return shifted
}

func TestCloneStep_CarriesIndependentSpans(t *testing.T) {
	original := stubWithBody("head\n", exampleBody, "")
	clone := cloneStep(original)
	clone.StubVariableSpans[0].start = 99
	if original.StubVariableSpans[0].start == 99 {
		t.Error("clone shares its span slice with the original")
	}
}

func TestRenderExplicitPackRoot_ClearsSpans(t *testing.T) {
	root := "/r"
	step := stubWithBody("head\n", exampleBody, "")
	step.ExplicitPackRoot = &root
	renderExplicitPackRootSteps([]*Step{step})
	if step.StubVariableSpans != nil {
		t.Errorf("spans = %v, want none after a render pass", step.StubVariableSpans)
	}
}
