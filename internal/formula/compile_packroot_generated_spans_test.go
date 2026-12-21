package formula

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const authoredPathLineWrapper = `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.wrap"
title = "Wrap"
description = """
%s
{target.description}"""
`

func authoredLineWrapper(line string) string {
	return strings.Replace(authoredPathLineWrapper, "%s", line, 1)
}

const innerPackRoot = `[template.expand_vars]
pack_root = "/inner"
`

func linesWithPrefix(description, prefix string) []string {
	var lines []string
	for _, line := range strings.Split(description, "\n") {
		if strings.HasPrefix(line, prefix) {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestGeneratedSpans_AuthoredResolvedPromptLineIsRendered(t *testing.T) {
	const prefix = "- Resolved prompt file: "
	step, promptFile := compileForwardedAsset(t, "../assets/forwarded.md",
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		authoredLineWrapper(prefix+"{{pack_root}}/assets/forwarded.md"), "", innerPackRoot, chosenVars)
	lines := linesWithPrefix(step.Description, prefix)
	if len(lines) != 2 {
		t.Fatalf("want the authored and the generated resolved-prompt line, got %q:\n%s", lines, step.Description)
	}
	if want := prefix + "/inner/assets/forwarded.md"; lines[0] != want {
		t.Errorf("authored line = %q, want %q", lines[0], want)
	}
	if !strings.Contains(lines[1], promptFile) && !strings.Contains(lines[1], evalSymlinksOr(promptFile)) {
		t.Errorf("generated line = %q, want the resolved prompt file %q", lines[1], promptFile)
	}
}

func TestGeneratedSpans_AuthoredOriginalDescriptionFileLookalikeIsRendered(t *testing.T) {
	const prefix = "- Original formula description_file: "
	const rawPath = "../assets/{{pack_root}}.md"
	step, _ := compileForwardedAsset(t, rawPath,
		paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1),
		authoredLineWrapper(prefix+"{{pack_root}}/a.md"), "", innerPackRoot, chosenVars)
	lines := linesWithPrefix(step.Description, prefix)
	if len(lines) != 2 {
		t.Fatalf("want the authored and the generated original-path line, got %q:\n%s", lines, step.Description)
	}
	if want := prefix + "/inner/a.md"; lines[0] != want {
		t.Errorf("authored line = %q, want %q", lines[0], want)
	}
	if want := prefix + "`" + rawPath + "`"; lines[1] != want {
		t.Errorf("generated line = %q, want %q", lines[1], want)
	}
}

const noteVars = `[steps.expand_vars]
pack_root = "/chosen"
note = "sample\npack_root=\"/example\"\nend"
`

const noteValue = "note=\"sample\npack_root=\"/example\"\nend\"\n"

func TestGeneratedSpans_OtherVariableValueIsNeverRebound(t *testing.T) {
	cases := map[string]struct {
		prompt string
		want   []string
	}{
		"stub without a pack_root assignment": {
			prompt: "use {{note}}\n",
			want:   []string{"/example"},
		},
		"stub with a pack_root assignment": {
			prompt: "use {{note}} under {{pack_root}}/bin\n",
			want:   []string{"/example", "/inner"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			step, _ := compileForwardedAsset(t, "../assets/forwarded.md",
				paddedPrompt(tc.prompt, descriptionFileInlineMaxBytes+1),
				nestedWrapperFormula, "", innerPackRoot, noteVars)
			if !strings.Contains(step.Description, noteValue) {
				t.Errorf("note value changed, want it to contain %q:\n%s", noteValue, step.Description)
			}
			assertPackRootAssignments(t, step, tc.want...)
		})
	}
}

func TestGeneratedSpans_VariableInAssetNameRendersAsStepRoot(t *testing.T) {
	for _, contract := range []string{"", "graph.v2"} {
		t.Run("contract="+contract, func(t *testing.T) {
			enableV2ForTest(t)
			formulasDir, packDir := packRootCompileFixture(t, contract, "run {{pack_root}}/assets/{{name}}.sh")
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			want := "run " + filepath.Join(packDir, "assets") + "/{{name}}.sh"
			assertDescriptionWithPack(t, recipeStepByID(t, recipe, "work").Description, want, packDir)
		})
	}
}

func TestGeneratedSpans_StubBuilderRecordsGeneratedLines(t *testing.T) {
	vars := map[string]*VarDef{"note": {}}
	cases := map[string]struct {
		content string
		want    []string
	}{
		"with a pack_root key": {
			content: "{{pack_root}}",
			want: []string{
				"- Resolved prompt file: `/p/prompt.md`",
				"- Original formula description_file: `../assets/prompt.md`",
				`pack_root="{{pack_root}}"`,
			},
		},
		"without a pack_root key": {
			want: []string{
				"- Resolved prompt file: `/p/prompt.md`",
				"- Original formula description_file: `../assets/prompt.md`",
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			stub, spans := descriptionFileReferenceStub("../assets/prompt.md", "/p/prompt.md", 9, vars, []byte(tc.content))
			if got := spanTexts(stub, spans); !slices.Equal(got, tc.want) {
				t.Errorf("recorded ranges = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGeneratedSpans_StubWithoutVariablesRecordsPathLines(t *testing.T) {
	stub, spans := descriptionFileReferenceStub("../assets/prompt.md", "/p/prompt.md", 9, nil, nil)
	want := []string{
		"- Resolved prompt file: `/p/prompt.md`",
		"- Original formula description_file: `../assets/prompt.md`",
	}
	if got := spanTexts(stub, spans); !slices.Equal(got, want) {
		t.Errorf("recorded ranges = %q, want %q", got, want)
	}
}

func generatedStubStep() *Step {
	description, spans := descriptionFileReferenceStub("../assets/prompt.md", "/p/prompt.md", 9,
		map[string]*VarDef{"note": {}, packRootVarName: {}}, nil)
	return &Step{
		ID: "stub", Title: "Stub", Description: description,
		DescriptionFileResolvedPath: "/p/prompt.md", StubVariableSpans: spans,
	}
}

func TestGeneratedSpans_RangesStayExactThroughRepeatedForwarding(t *testing.T) {
	target := generatedStubStep()
	tmpl := &Step{Description: "{k} {target.description}\nmid {{note}}\n{target.description}"}
	vars := map[string]string{"k": "a much longer value", "note": "one\ntwo", packRootVarName: "/new"}
	got, _, spans := substituteExpandedDescription(tmpl, target, vars)
	want := []string{
		"- Resolved prompt file: `/p/prompt.md`",
		"- Original formula description_file: `../assets/prompt.md`",
		`pack_root="/new"`,
		"- Resolved prompt file: `/p/prompt.md`",
		"- Original formula description_file: `../assets/prompt.md`",
		`pack_root="/new"`,
	}
	if texts := spanTexts(got, spans); !slices.Equal(texts, want) {
		t.Errorf("ranges = %q, want %q", texts, want)
	}
}

func TestGeneratedSpans_RangesStayExactThroughLoopIteration(t *testing.T) {
	body := generatedStubStep()
	body.Description = "{item} head\n" + body.Description
	body.StubVariableSpans = shiftSpans(body.StubVariableSpans, len("{item} head\n"))
	steps, err := expandLoopIteration(&Step{ID: "loop", Loop: &LoopSpec{Body: []*Step{body}}}, 0,
		map[string]string{"item": "a much longer value"})
	if err != nil {
		t.Fatal(err)
	}
	got := steps[0]
	want := []string{
		"- Resolved prompt file: `/p/prompt.md`",
		"- Original formula description_file: `../assets/prompt.md`",
		`pack_root="{{pack_root}}"`,
	}
	if texts := spanTexts(got.Description, got.StubVariableSpans); !slices.Equal(texts, want) {
		t.Errorf("ranges = %q, want %q", texts, want)
	}
}

func TestGeneratedSpans_ClonedRangesAreIndependent(t *testing.T) {
	original := generatedStubStep()
	clone := cloneStep(original)
	if !slices.Equal(clone.StubVariableSpans, original.StubVariableSpans) {
		t.Fatalf("clone ranges = %v, want %v", clone.StubVariableSpans, original.StubVariableSpans)
	}
	clone.StubVariableSpans[0].start = 99
	if original.StubVariableSpans[0].start == 99 {
		t.Error("clone shares its range slice with the original")
	}
}

const (
	lookalikeResolvedPath = "/p/assets/{{pack_root}}.md"
	lookalikeGeneratedLn  = "- Resolved prompt file: `" + lookalikeResolvedPath + "`"
	lookalikeAuthoredLn   = "Example: " + lookalikeResolvedPath + ".bak {{pack_root}}"
)

func lookalikeStub() spanText {
	text := lookalikeAuthoredLn + "\n" + lookalikeGeneratedLn + "\n"
	start := len(lookalikeAuthoredLn) + 1
	return spanText{text: text, spans: []descriptionSpan{{start: start, end: start + len(lookalikeGeneratedLn), kind: spanPathLine}}}
}

func TestGeneratedSpans_RenderRendersAuthoredTextMatchingResolvedPath(t *testing.T) {
	got := substituteOutsideStubPaths(lookalikeStub(), func(v string) string {
		return strings.ReplaceAll(v, packRootPlaceholder, "/p")
	})
	want := "Example: /p/assets//p.md.bak /p\n" + lookalikeGeneratedLn + "\n"
	if got != want {
		t.Errorf("rendered description = %q, want %q", got, want)
	}
}

func TestGeneratedSpans_ExpansionSubstitutesAuthoredTextMatchingResolvedPath(t *testing.T) {
	got := substituteSpanTextPreservingPath(lookalikeStub(), lookalikeResolvedPath, func(v spanText) spanText {
		return v.replaceAllString(packRootPlaceholder, "/inner")
	})
	want := "Example: /p/assets//inner.md.bak /inner\n" + lookalikeGeneratedLn + "\n"
	if got.text != want {
		t.Errorf("expanded description = %q, want %q", got.text, want)
	}
	if len(got.spans) != 1 || got.text[got.spans[0].start:got.spans[0].end] != lookalikeGeneratedLn {
		t.Errorf("generated line span = %+v, want it to cover %q in %q", got.spans, lookalikeGeneratedLn, got.text)
	}
}

func TestGeneratedSpans_TargetDescriptionKeepsGeneratedPathAndExpandsAuthoredLookalike(t *testing.T) {
	target := &Step{
		ID:                          "t",
		Description:                 lookalikeStub().text,
		StubVariableSpans:           lookalikeStub().spans,
		DescriptionFileResolvedPath: lookalikeResolvedPath,
	}
	tmpl := &Step{Description: "{target.description}"}
	got, _, _ := substituteExpandedDescription(tmpl, target, map[string]string{"pack_root": "/inner"})
	if !strings.Contains(got, lookalikeGeneratedLn+"\n") {
		t.Errorf("generated line changed in %q", got)
	}
	if want := "Example: /p/assets//inner.md.bak /inner\n"; !strings.HasPrefix(got, want) {
		t.Errorf("authored line = %q, want prefix %q", got, want)
	}
}

func TestGeneratedSpans_RenderWithoutRecordedRangesSubstitutesWholeDescription(t *testing.T) {
	stub := lookalikeStub()
	stub.spans = nil
	got := substituteOutsideStubPaths(stub, func(v string) string {
		return strings.ReplaceAll(v, packRootPlaceholder, "/p")
	})
	want := "Example: /p/assets//p.md.bak /p\n- Resolved prompt file: `/p/assets//p.md`\n"
	if got != want {
		t.Errorf("rendered description = %q, want %q", got, want)
	}
}

func TestGeneratedSpans_ExpansionWithoutRecordedRangesLeavesTextUnmasked(t *testing.T) {
	stub := lookalikeStub()
	stub.spans = nil
	got := substituteSpanTextPreservingPath(stub, lookalikeResolvedPath, func(v spanText) spanText {
		return v.replaceAllString(packRootPlaceholder, "/inner")
	})
	want := "Example: /p/assets//inner.md.bak /inner\n- Resolved prompt file: `/p/assets//inner.md`\n"
	if got.text != want {
		t.Errorf("expanded description = %q, want %q", got.text, want)
	}
}

const lookalikeWrapperTemplate = `
formula = "wrapper"
type = "expansion"
version = 1

[[template]]
id = "{target}.%s"
title = "Wrap"
%sdescription = """
Example: %s.bak
{target.description}"""
%s`

func compileLookalikeStub(t *testing.T, nested bool, wfVars string) (RecipeStep, string) {
	t.Helper()
	packDir := evalSymlinksOr(t.TempDir())
	formulasDir := filepath.Join(packDir, "formulas")
	promptFile := filepath.Join(packDir, "assets", "{{pack_root}}.md")
	writePackRootFile(t, promptFile, paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1))
	writePackRootFile(t, filepath.Join(formulasDir, "outer.toml"), `
formula = "outer"
type = "expansion"
version = 1

[[template]]
id = "{target}.run"
title = "Run"
expand = "wrapper"
description_file = "../assets/{{pack_root}}.md"
`)
	suffix := ".wrap"
	if nested {
		suffix = ".last"
		writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"),
			fmt.Sprintf(lookalikeWrapperTemplate, "wrap", "expand = \"wrapper2\"\n", promptFile, "\n[template.expand_vars]\npack_root = \"/w\"\n"))
		writePackRootFile(t, filepath.Join(formulasDir, "wrapper2.toml"), `
formula = "wrapper2"
type = "expansion"
version = 1

[[template]]
id = "{target}.last"
title = "Last"
description = "{target.description}"
`)
	} else {
		writePackRootFile(t, filepath.Join(formulasDir, "wrapper.toml"),
			fmt.Sprintf(lookalikeWrapperTemplate, "wrap", "", promptFile, ""))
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
	return recipeStepByID(t, recipe, suffix), promptFile
}

func assertLookalikeRendered(t *testing.T, step RecipeStep, promptFile, wantAuthoredBinding string) {
	t.Helper()
	resolvedLine := "- Resolved prompt file: `" + promptFile + "`"
	if !strings.Contains(step.Description, resolvedLine) {
		t.Errorf("generated resolved-path line changed, want %s in:\n%s", resolvedLine, step.Description)
	}
	originalLine := "- Original formula description_file: `../assets/{{pack_root}}.md`"
	if !strings.Contains(step.Description, originalLine) {
		t.Errorf("generated original-path line changed, want %s in:\n%s", originalLine, step.Description)
	}
	authored := "Example: " + strings.TrimSuffix(promptFile, "{{pack_root}}.md") + wantAuthoredBinding + ".md.bak"
	if !strings.Contains(step.Description, authored) {
		t.Errorf("authored example not rendered as %q in:\n%s", authored, step.Description)
	}
}

func TestCompilePackRoot_AuthoredTextRepeatingResolvedPathRendersWithAutomaticRoot(t *testing.T) {
	step, promptFile := compileLookalikeStub(t, false, "")
	root := filepath.Dir(filepath.Dir(promptFile))
	assertLookalikeRendered(t, step, promptFile, root)
}

func TestCompilePackRoot_AuthoredTextRepeatingResolvedPathRendersWithExplicitBinding(t *testing.T) {
	step, promptFile := compileLookalikeStub(t, false, chosenVars)
	assertLookalikeRendered(t, step, promptFile, "/chosen")
}

func TestCompilePackRoot_AuthoredTextRepeatingResolvedPathRendersThroughSecondWrapper(t *testing.T) {
	step, promptFile := compileLookalikeStub(t, true, chosenVars)
	assertLookalikeRendered(t, step, promptFile, "/w")
}
