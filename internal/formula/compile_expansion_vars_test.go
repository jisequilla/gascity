package formula

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCompileExpansion_SingleBraceVarsStayUnshieldedWithoutPackRoot(t *testing.T) {
	cases := map[string]struct {
		childVars   string
		description string
		expandVars  string
		want        string
	}{
		"expand_vars value": {
			description: "stage {{env}}",
			expandVars:  "[steps.expand_vars]\nenv = \"prod\"\n",
			want:        "stage {prod}",
		},
		"declared default": {
			childVars:   "[vars.flavor]\ndescription = \"flavor\"\ndefault = \"debug\"\n",
			description: "build {{flavor}}",
			want:        "build {debug}",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			formulasDir := filepath.Join(t.TempDir(), "formulas")
			writePackRootFile(t, filepath.Join(formulasDir, "child.toml"), `
formula = "child"
type = "expansion"
version = 1
`+tc.childVars+`
[[template]]
id = "{target}.run"
title = "Run"
description = "`+tc.description+`"
`)
			writePackRootFile(t, filepath.Join(formulasDir, "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
expand = "child"
`+tc.expandVars)
			recipe, err := Compile(context.Background(), "wf", []string{formulasDir}, nil)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got := recipeStepByID(t, recipe, "work.run").Description; got != tc.want {
				t.Errorf("Description = %q, want %q", got, tc.want)
			}
		})
	}
}
