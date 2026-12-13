package formula

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gastownhall/gascity/internal/beadmeta"
)

const packRootScriptRef = "{{pack_root}}/assets/scripts/x.py"

func compilePackRoot(t *testing.T, name string, formulasDirs ...string) *Recipe {
	t.Helper()
	enableV2ForTest(t)
	recipe, err := Compile(context.Background(), name, formulasDirs, nil)
	if err != nil {
		t.Fatalf("Compile(%s): %v", name, err)
	}
	return recipe
}

func writePackWithScript(t *testing.T, root, content string) {
	t.Helper()
	writePackRootFile(t, filepath.Join(root, "assets", "scripts", "x.py"), content)
}

func requireDescriptionContains(t *testing.T, step RecipeStep, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(step.Description, want) {
			t.Errorf("step %s description lacks %q:\n%s", step.ID, want, step.Description)
		}
	}
}

func requireNoPlaceholder(t *testing.T, step RecipeStep) {
	t.Helper()
	if strings.Contains(step.Description, packRootPlaceholder) {
		t.Errorf("step %s keeps a placeholder:\n%s", step.ID, step.Description)
	}
}

func largePrompt() string {
	return "use " + packRootScriptRef + "\n" + strings.Repeat("padding line\n", 400)
}

func TestPackRoot_BaseFormulaInlineAndFile(t *testing.T) {
	pack := t.TempDir()
	writePackWithScript(t, pack, "x")
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "file.md"), "file "+packRootScriptRef)
	writePackRootFile(t, filepath.Join(pack, "formulas", "base.toml"), `
formula = "base"
version = 1

[[steps]]
id = "inline"
title = "Inline"
description = "inline `+packRootScriptRef+`"

[[steps]]
id = "file"
title = "File"
description_file = "../assets/prompts/file.md"
`)
	recipe := compilePackRoot(t, "base", filepath.Join(pack, "formulas"))
	script := filepath.Join(pack, "assets", "scripts", "x.py")
	for _, id := range []string{"inline", "file"} {
		step := recipeStepByID(t, recipe, id)
		assertDescriptionWithPack(t, step.Description, id+" "+script, pack)
		assertSamePath(t, id+" gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], pack)
	}
}

func inheritanceFixture(t *testing.T, basePrompt string) (base, ext string) {
	t.Helper()
	tmp := t.TempDir()
	base = filepath.Join(tmp, "base")
	ext = filepath.Join(tmp, "ext")
	writePackWithScript(t, base, "base x")
	writePackRootFile(t, filepath.Join(base, "assets", "prompts", "prepare.md"), basePrompt)
	writePackRootFile(t, filepath.Join(base, "formulas", "base.toml"), `
formula = "base"
version = 1

[[steps]]
id = "prepare"
title = "Prepare"
description_file = "../assets/prompts/prepare.md"
`)
	writePackRootFile(t, filepath.Join(ext, "formulas", "ext.toml"), `
formula = "ext"
version = 1
extends = ["base"]

[[steps]]
id = "own"
title = "Own"
description = "own `+packRootScriptRef+`"
`)
	return base, ext
}

func TestPackRoot_InheritedStepInlined(t *testing.T) {
	base, ext := inheritanceFixture(t, "prepare "+packRootScriptRef)
	recipe := compilePackRoot(t, "ext", filepath.Join(base, "formulas"), filepath.Join(ext, "formulas"))
	step := recipeStepByID(t, recipe, "prepare")
	assertDescriptionWithPack(t, step.Description, "prepare "+filepath.Join(base, "assets", "scripts", "x.py"), base)
	assertSamePath(t, "gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], base)
}

func TestPackRoot_InheritedStepFileDeliveredStub(t *testing.T) {
	prompt := largePrompt()
	if len(prompt) <= descriptionFileInlineMaxBytes {
		t.Fatalf("fixture is %d bytes, want over %d", len(prompt), descriptionFileInlineMaxBytes)
	}
	base, ext := inheritanceFixture(t, prompt)
	recipe := compilePackRoot(t, "ext", filepath.Join(base, "formulas"), filepath.Join(ext, "formulas"))
	step := recipeStepByID(t, recipe, "prepare")
	if !strings.Contains(step.Description, "External Prompt Required") {
		t.Fatalf("prepare is not file-delivered:\n%s", step.Description)
	}
	requireNoPlaceholder(t, step)
	requireDescriptionContains(t, step, packRootAssetsListHeader)
	for _, want := range []string{
		`pack_root="` + base + `"`,
		"`" + packRootScriptRef + "` -> `" + filepath.Join(base, "assets", "scripts", "x.py") + "`",
	} {
		if !strings.Contains(step.Description, want) && !strings.Contains(step.Description, resolvedSymlinks(want, base)) {
			t.Errorf("stub lacks %q:\n%s", want, step.Description)
		}
	}
	if strings.Contains(step.Description, ext) {
		t.Errorf("stub names the extending pack %s:\n%s", ext, step.Description)
	}
}

// resolvedSymlinks spells want with the symlink-resolved form of dir, because
// macOS temp dirs are symlinks.
func resolvedSymlinks(want, dir string) string {
	realPack, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return want
	}
	return strings.ReplaceAll(want, dir, realPack)
}

func TestPackRoot_ExtendingFormulaOwnStepStartsFromOwnPack(t *testing.T) {
	base, ext := inheritanceFixture(t, "prepare")
	writePackWithScript(t, ext, "ext x")
	recipe := compilePackRoot(t, "ext", filepath.Join(base, "formulas"), filepath.Join(ext, "formulas"))
	step := recipeStepByID(t, recipe, "own")
	assertDescriptionWithPack(t, step.Description, "own "+filepath.Join(ext, "assets", "scripts", "x.py"), ext)
	assertSamePath(t, "gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], ext)
}

func cityShadowFixture(t *testing.T) (pack, city string) {
	t.Helper()
	tmp := t.TempDir()
	pack = filepath.Join(tmp, "pack")
	city = filepath.Join(tmp, "city")
	writePackWithScript(t, pack, "pack x")
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "p.md"), "pack prompt "+packRootScriptRef)
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/prompts/p.md"
`)
	writePackRootFile(t, filepath.Join(city, "assets", "prompts", "p.md"), "city prompt "+packRootScriptRef)
	writePackRootFile(t, filepath.Join(city, "formulas", "keep"), "")
	return pack, city
}

func TestPackRoot_CityShadowsPromptOnly_Compile(t *testing.T) {
	pack, city := cityShadowFixture(t)
	recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
	step := recipeStepByID(t, recipe, "work")
	assertDescriptionWithPack(t, step.Description, "city prompt "+filepath.Join(pack, "assets", "scripts", "x.py"), pack)
	assertSamePath(t, "gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], city)
}

func TestPackRoot_CityShadowsScriptToo(t *testing.T) {
	pack, city := cityShadowFixture(t)
	writePackWithScript(t, city, "city x")
	recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
	step := recipeStepByID(t, recipe, "work")
	assertDescriptionWithPack(t, step.Description, "city prompt "+filepath.Join(city, "assets", "scripts", "x.py"), city)
}

func TestPackRoot_SymlinkedPackFormulaReportsRealPack(t *testing.T) {
	tmp := t.TempDir()
	realPack := filepath.Join(tmp, "real")
	writePackWithScript(t, realPack, "x")
	writePackRootFile(t, filepath.Join(realPack, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "work"
title = "Work"
description = "run `+packRootScriptRef+`"
`)
	if err := os.Symlink(filepath.Join(realPack, "formulas"), filepath.Join(tmp, "linkformulas")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	recipe := compilePackRoot(t, "wf", filepath.Join(tmp, "linkformulas"))
	step := recipeStepByID(t, recipe, "work")
	assertDescriptionWithPack(t, step.Description, "run "+filepath.Join(realPack, "assets", "scripts", "x.py"), realPack)
	assertSamePath(t, "gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], realPack)
}

func TestPackRoot_SuperpowersShapedFixtureCompile(t *testing.T) {
	tmp := t.TempDir()
	gascity := filepath.Join(tmp, "gascity")
	superpowers := filepath.Join(tmp, "superpowers")
	writePackWithScript(t, gascity, "gascity x")
	writePackRootFile(t, filepath.Join(gascity, "assets", "workflows", "implement", "prepare.md"),
		"prepare with "+packRootScriptRef)
	writePackRootFile(t, filepath.Join(gascity, "formulas", "implement.toml"), `
formula = "implement"
version = 1
contract = "graph.v2"

[[steps]]
id = "prepare"
title = "Prepare"
description_file = "../assets/workflows/implement/prepare.md"

[[steps]]
id = "build"
title = "Build"
needs = ["prepare"]
description = "build"
`)
	writePackRootFile(t, filepath.Join(superpowers, "formulas", "superpowers-implementation.toml"), `
formula = "superpowers-implementation"
version = 1
contract = "graph.v2"
extends = ["implement"]

[[steps]]
id = "build"
title = "Build"
needs = ["prepare"]
description = "superpowers build `+packRootScriptRef+`"
`)
	recipe := compilePackRoot(t, "superpowers-implementation",
		filepath.Join(gascity, "formulas"), filepath.Join(superpowers, "formulas"))

	prepare := recipeStepByID(t, recipe, "prepare")
	assertDescriptionWithPack(t, prepare.Description, "prepare with "+filepath.Join(gascity, "assets", "scripts", "x.py"), gascity)
	assertSamePath(t, "prepare gc.pack_root", prepare.Metadata[beadmeta.PackRootMetadataKey], gascity)
	for _, step := range recipe.Steps {
		if strings.HasSuffix(step.ID, "build") {
			if strings.Contains(step.Description, filepath.Join(superpowers, "assets")) {
				t.Errorf("build resolved a script that superpowers does not ship: %s", step.Description)
			}
			assertSamePath(t, "build gc.pack_root", step.Metadata[beadmeta.PackRootMetadataKey], superpowers)
		}
	}
}
