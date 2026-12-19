package formula

import (
	"path/filepath"
	"strings"
	"testing"
)

func packRootExpansionFixture(t *testing.T, prompt string) (pack, city string) {
	t.Helper()
	tmp := t.TempDir()
	pack = filepath.Join(tmp, "pack")
	city = filepath.Join(tmp, "city")
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "t.md"), prompt)
	writePackRootFile(t, filepath.Join(pack, "formulas", "tmpl.toml"), `
formula = "tmpl"
type = "expansion"
version = 1

[[template]]
id = "{target}.run"
title = "Run"
description_file = "../assets/prompts/t.md"
`)
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "build"
title = "Build"
expand = "tmpl"
[steps.expand_vars]
env = "prod"

[[steps]]
id = "test"
title = "Test"
expand = "tmpl"
[steps.expand_vars]
env = "dev"
`)
	writePackRootFile(t, filepath.Join(city, "formulas", "keep"), "")
	return pack, city
}

func TestPackRootRefs_ExpansionPlaceholdersInReference(t *testing.T) {
	cases := map[string]struct {
		prompt string
		asset  func(id, env string) string
	}{
		"target id":     {"run {{pack_root}}/assets/run-{target.id}.sh", func(id, _ string) string { return "run-" + id + ".sh" }},
		"expansion var": {"run {{pack_root}}/assets/run-{env}.sh", func(_, env string) string { return "run-" + env + ".sh" }},
	}
	for caseName, tc := range cases {
		for sizeName, size := range packRootDeliverySizes {
			t.Run(caseName+"/"+sizeName, func(t *testing.T) {
				pack, city := packRootExpansionFixture(t, packRootPaddedBody(tc.prompt, size))
				for _, asset := range []string{tc.asset("build", "prod"), tc.asset("test", "dev")} {
					writePackRootFile(t, filepath.Join(pack, "assets", asset), "pack")
				}
				writePackRootFile(t, filepath.Join(city, "assets", tc.asset("test", "dev")), "city")
				recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
				if len(recipe.Warnings) != 0 {
					t.Fatalf("Warnings = %v, want none", recipe.Warnings)
				}
				wants := map[string]string{
					"build.run": filepath.Join(pack, "assets", tc.asset("build", "prod")),
					"test.run":  filepath.Join(city, "assets", tc.asset("test", "dev")),
				}
				for id, want := range wants {
					got := recipeStepByID(t, recipe, id).Description
					if !strings.Contains(got, want) {
						t.Errorf("%s description lacks %q: %q", id, want, got)
					}
					if strings.Contains(got, "{target") || strings.Contains(got, "{env}") {
						t.Errorf("%s description keeps a placeholder: %q", id, got)
					}
				}
			})
		}
	}
}
