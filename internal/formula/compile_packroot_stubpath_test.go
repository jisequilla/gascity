package formula

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompilePackRoot_StubKeepsPlaceholderNamedPromptFile(t *testing.T) {
	const rawPath = "../assets/{{pack_root}}.md"
	cases := map[string]struct {
		files  func(formulasDir string)
		stepID string
	}{
		"derived mode": {
			stepID: "work",
			files: func(formulasDir string) {
				writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description_file = "`+rawPath+`"
`)
			},
		},
		"expansion-local explicit mode": {
			stepID: "work.run",
			files: func(formulasDir string) {
				writePackRootFile(t, filepath.Join(formulasDir, "child.toml"), `
formula = "child"
type = "expansion"
version = 1

[vars.pack_root]
description = "explicit pack root"
default = "/declared"

[[template]]
id = "{target}.run"
title = "Run"
description_file = "`+rawPath+`"
`)
				writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
expand = "child"
`)
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			packDir := t.TempDir()
			formulasDir := filepath.Join(packDir, "formulas")
			promptFile := filepath.Join(packDir, "assets", "{{pack_root}}.md")
			writePackRootFile(t, promptFile, paddedPrompt("run {{pack_root}}/bin/tool\n", descriptionFileInlineMaxBytes+1))
			tc.files(formulasDir)
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			step := recipeStepByID(t, recipe, "."+tc.stepID)
			wantResolved := "- Resolved prompt file: `" + promptFile + "`"
			wantResolvedReal := "- Resolved prompt file: `" + evalSymlinksOr(promptFile) + "`"
			if !strings.Contains(step.Description, wantResolved) && !strings.Contains(step.Description, wantResolvedReal) {
				t.Errorf("stub lacks %s:\n%s", wantResolved, step.Description)
			}
			wantOriginal := "- Original formula description_file: `" + rawPath + "`"
			if !strings.Contains(step.Description, wantOriginal) {
				t.Errorf("stub lacks %s:\n%s", wantOriginal, step.Description)
			}
		})
	}
}
