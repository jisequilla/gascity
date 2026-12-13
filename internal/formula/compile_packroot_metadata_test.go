package formula

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/gastownhall/gascity/internal/beadmeta"
)

const packRootMetaFormula = `
formula = "meta"

[vars.pack_root]
description = "explicit pack root"
default = "/explicit/root"

[[steps]]
id = "only"
title = "Only"
description = "run {{pack_root}}/assets/scripts/a.sh"
`

func recipeStepMetadata(t *testing.T, recipe *Recipe, suffix string) map[string]string {
	t.Helper()
	for _, step := range recipe.Steps {
		if filepath.Ext(step.ID) == "."+suffix || step.ID == suffix {
			return step.Metadata
		}
	}
	t.Fatalf("recipe has no step %q", suffix)
	return nil
}

func TestCompilePackRootMetadata_StepsCarryTheirPackRoot(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	writePackRootFile(t, filepath.Join(pack, "formulas", "meta.toml"), `
formula = "meta"

[[steps]]
id = "inline"
title = "Inline"
description = "plain text"

[[steps]]
id = "parent"
title = "Parent"

[[steps.children]]
id = "child"
title = "Child"
`)
	recipe, err := Compile(context.Background(), "meta", []string{filepath.Join(pack, "formulas")}, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	for _, id := range []string{"inline", "parent", "child"} {
		got := recipeStepMetadata(t, recipe, id)[beadmeta.PackRootMetadataKey]
		assertSamePath(t, id+" gc.pack_root", got, pack)
	}
	if _, ok := recipe.Steps[0].Metadata[beadmeta.PackRootMetadataKey]; ok {
		t.Fatalf("root step must not carry gc.pack_root: %v", recipe.Steps[0].Metadata)
	}
}

func TestCompilePackRootMetadata_InheritedStepKeepsBasePack(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "base")
	ext := filepath.Join(tmp, "ext")
	writePackRootFile(t, filepath.Join(base, "formulas", "base.toml"), `
formula = "base"

[[steps]]
id = "prepare"
title = "Prepare"
description = "prepare"
`)
	writePackRootFile(t, filepath.Join(ext, "formulas", "ext.toml"), `
formula = "ext"
extends = ["base"]

[[steps]]
id = "own"
title = "Own"
description = "own"
`)
	recipe, err := Compile(context.Background(), "ext", []string{filepath.Join(base, "formulas"), filepath.Join(ext, "formulas")}, nil)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	assertSamePath(t, "inherited gc.pack_root", recipeStepMetadata(t, recipe, "prepare")[beadmeta.PackRootMetadataKey], base)
	assertSamePath(t, "own gc.pack_root", recipeStepMetadata(t, recipe, "own")[beadmeta.PackRootMetadataKey], ext)
}

func TestCompilePackRootMetadata_ExplicitPackRootVarWins(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "pack", "formulas")
	writePackRootFile(t, filepath.Join(dir, "meta.toml"), packRootMetaFormula)

	for name, vars := range map[string]map[string]string{
		"declared default": nil,
		"caller var":       {"pack_root": "/caller/root"},
	} {
		t.Run(name, func(t *testing.T) {
			recipe, err := Compile(context.Background(), "meta", []string{dir}, vars)
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if got, ok := recipeStepMetadata(t, recipe, "only")[beadmeta.PackRootMetadataKey]; ok {
				t.Fatalf("gc.pack_root = %q, want absent when pack_root is an explicit var", got)
			}
		})
	}
}

func TestCompilePackRootMetadata_AbsentWhenUndeterminable(t *testing.T) {
	step := &Step{ID: "s", Title: "S"}
	steps := []RecipeStep{}
	flattenSteps([]*Step{step}, "f", map[string]string{}, &steps, &[]RecipeDep{}, false, true)
	if _, ok := steps[0].Metadata[beadmeta.PackRootMetadataKey]; ok {
		t.Fatalf("empty PackRoot must not write gc.pack_root: %v", steps[0].Metadata)
	}
}

func TestCompilePackRootMetadata_DoesNotMutateSharedStepMetadata(t *testing.T) {
	shared := map[string]string{"k": "v"}
	step := &Step{ID: "s", Title: "S", Metadata: shared, PackRoot: "/pack"}
	steps := []RecipeStep{}
	flattenSteps([]*Step{step}, "f", map[string]string{}, &steps, &[]RecipeDep{}, false, true)
	if _, leaked := shared[beadmeta.PackRootMetadataKey]; leaked {
		t.Fatalf("flattenSteps mutated the step's own Metadata map: %v", shared)
	}
	if steps[0].Metadata[beadmeta.PackRootMetadataKey] != "/pack" || steps[0].Metadata["k"] != "v" {
		t.Fatalf("recipe metadata = %v", steps[0].Metadata)
	}
}
