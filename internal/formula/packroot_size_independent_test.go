package formula

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// packRootForwardedFixture compiles a workflow whose step "work" takes its
// prompt from pack a and expands through a template in pack b that holds only
// the wrapper text. assets are the files pack a ships.
func packRootForwardedFixture(t *testing.T, size int, targetPrompt, wrapper string, assets ...string) (*Recipe, string) {
	t.Helper()
	tmp := t.TempDir()
	packA := filepath.Join(tmp, "a")
	packB := filepath.Join(tmp, "b")
	writePackRootFile(t, filepath.Join(packA, "assets", "p.md"), packRootPaddedBody(targetPrompt, size))
	for _, asset := range assets {
		writePackRootFile(t, filepath.Join(packA, "assets", asset), "a")
	}
	writePackRootFile(t, filepath.Join(packA, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/p.md"
expand = "fwd"
`)
	writePackRootFile(t, filepath.Join(packB, "formulas", "fwd.toml"), fmt.Sprintf(`
formula = "fwd"
type = "expansion"
version = 1

[[template]]
id = "{target}.fwd"
title = "Forward"
description = %q
`, wrapper))
	recipe := compilePackRoot(t, "wf", filepath.Join(packA, "formulas"), filepath.Join(packB, "formulas"))
	return recipe, packA
}

func assertDescriptionNamesPath(t *testing.T, description, path string, want bool) {
	t.Helper()
	has := strings.Contains(description, path) || strings.Contains(description, evalSymlinksOr(path))
	if has != want {
		t.Errorf("description names %s = %v, want %v:\n%s", path, has, want, description)
	}
}

func assertOneWarningAbout(t *testing.T, warnings []string, ref string) {
	t.Helper()
	if len(warnings) != 1 || !strings.Contains(warnings[0], ref) {
		t.Errorf("Warnings = %q, want exactly one about %q", warnings, ref)
	}
}

func TestPackRootSizeIndependent_AuthoredAssetsHeadingKeepsStubList(t *testing.T) {
	const prompt = "x={{pack_root}}/assets/scripts/x.py missing={{pack_root}}/assets/scripts/missing.py\n"
	for name, size := range packRootDeliverySizes {
		t.Run(name, func(t *testing.T) {
			recipe, packA := packRootForwardedFixture(t, size, prompt, "## Resolved pack assets\n{target.description}", "scripts/x.py")
			description := recipeStepByID(t, recipe, "work.fwd").Description
			assertDescriptionNamesPath(t, description, filepath.Join(packA, "assets", "scripts", "x.py"), true)
			assertOneWarningAbout(t, recipe.Warnings, "{{pack_root}}/assets/scripts/missing.py")
		})
	}
}

func TestPackRootSizeIndependent_ForwardedTargetPlaceholderInReference(t *testing.T) {
	const prompt = "run {{pack_root}}/assets/run-{target.id}.sh\n"
	const literal = "run-{target.id}.sh"
	for name, size := range packRootDeliverySizes {
		t.Run(name+"/only the substituted file ships", func(t *testing.T) {
			recipe, packA := packRootForwardedFixture(t, size, prompt, "{target.description}", "run-work.sh")
			description := recipeStepByID(t, recipe, "work.fwd").Description
			assertDescriptionNamesPath(t, description, filepath.Join(packA, "assets", "run-work.sh"), false)
			assertOneWarningAbout(t, recipe.Warnings, "{{pack_root}}/assets/"+literal)
		})
		t.Run(name+"/both files ship", func(t *testing.T) {
			recipe, packA := packRootForwardedFixture(t, size, prompt, "{target.description}", "run-work.sh", literal)
			description := recipeStepByID(t, recipe, "work.fwd").Description
			assertDescriptionNamesPath(t, description, filepath.Join(packA, "assets", literal), true)
			assertDescriptionNamesPath(t, description, filepath.Join(packA, "assets", "run-work.sh"), false)
			if len(recipe.Warnings) != 0 {
				t.Errorf("Warnings = %q, want none", recipe.Warnings)
			}
		})
	}
}

func TestPackRootSizeIndependent_ExpansionValueWithWhitespaceEndsReference(t *testing.T) {
	for name, size := range packRootDeliverySizes {
		t.Run(name, func(t *testing.T) {
			pack, city := packRootExpansionFixture(t, packRootPaddedBody("run {{pack_root}}/assets/scripts/{env}\n", size))
			writePackRootFile(t, filepath.Join(pack, "assets", "scripts", "x.sh"), "pack")
			writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "build"
title = "Build"
expand = "tmpl"
[steps.expand_vars]
env = "x.sh --flag"
`)
			recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
			description := recipeStepByID(t, recipe, "build.run").Description
			assertDescriptionNamesPath(t, description, filepath.Join(pack, "assets", "scripts", "x.sh"), true)
			if len(recipe.Warnings) != 0 {
				t.Errorf("Warnings = %q, want none", recipe.Warnings)
			}
		})
	}
}
