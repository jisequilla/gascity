package molecule

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/gastownhall/gascity/internal/beadmeta"
	"github.com/gastownhall/gascity/internal/beads"
	"github.com/gastownhall/gascity/internal/beads/beadstest"
	"github.com/gastownhall/gascity/internal/formula"
)

const (
	packRootGraphFormula = `
formula = "packroot-flow"
version = 2

[requires]
formula_compiler = ">=2.0.0"

[[steps]]
id = "first"
title = "First"
description = "do the first thing"

[[steps]]
id = "second"
title = "Second"
needs = ["first"]
`
	packRootLegacyFormula = `
formula = "packroot-flow"

[[steps]]
id = "first"
title = "First"
description = "do the first thing"

[[steps]]
id = "second"
title = "Second"
needs = ["first"]
`
)

func compilePackRootFixture(t *testing.T, body string, vars map[string]string) (*formula.Recipe, string) {
	t.Helper()
	pack := t.TempDir()
	dir := filepath.Join(pack, "formulas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "packroot-flow.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	recipe, err := formula.Compile(context.Background(), "packroot-flow", []string{dir}, vars)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return recipe, pack
}

func samePackRoot(t *testing.T, got, want string) {
	t.Helper()
	gotReal, gotErr := filepath.EvalSymlinks(got)
	wantReal, wantErr := filepath.EvalSymlinks(want)
	if gotErr != nil || wantErr != nil || gotReal != wantReal {
		t.Fatalf("gc.pack_root = %q, want %q", got, want)
	}
}

func TestStepBead_PackRootMetadata_GraphApply(t *testing.T) {
	for name, body := range map[string]string{"graph.v2": packRootGraphFormula, "legacy": packRootLegacyFormula} {
		t.Run(name, func(t *testing.T) {
			recipe, pack := compilePackRootFixture(t, body, nil)
			plan, _, _, err := buildRecipeApplyPlan(recipe, Options{})
			if err != nil {
				t.Fatalf("buildRecipeApplyPlan: %v", err)
			}
			stepNodes := 0
			for _, node := range plan.Nodes {
				if node.Key == recipe.Steps[0].ID {
					if _, ok := node.Metadata[beadmeta.PackRootMetadataKey]; ok {
						t.Fatalf("root node carries gc.pack_root: %v", node.Metadata)
					}
					continue
				}
				if filepath.Ext(node.Key) != ".first" && filepath.Ext(node.Key) != ".second" {
					continue
				}
				stepNodes++
				samePackRoot(t, node.Metadata[beadmeta.PackRootMetadataKey], pack)
			}
			if stepNodes != 2 {
				t.Fatalf("found %d step nodes with gc.pack_root, want 2", stepNodes)
			}
		})
	}
}

func TestStepBead_PackRootMetadata_MoleculePath(t *testing.T) {
	recipe, pack := compilePackRootFixture(t, packRootLegacyFormula, nil)
	store := beads.NewMemStore()
	result, err := Instantiate(context.Background(), beadstest.WorkMolecule(store), recipe, Options{})
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	all, err := store.List(beads.ListQuery{AllowScan: true})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	stepBeads := 0
	for _, b := range all {
		if b.ID == result.RootID {
			if _, ok := b.Metadata[beadmeta.PackRootMetadataKey]; ok {
				t.Fatalf("root bead carries gc.pack_root: %v", b.Metadata)
			}
			continue
		}
		stepBeads++
		samePackRoot(t, b.Metadata[beadmeta.PackRootMetadataKey], pack)
	}
	if stepBeads != 2 {
		t.Fatalf("step beads = %d, want 2", stepBeads)
	}
}

func TestStepBead_PackRootMetadata_AbsentWhenExplicitVar(t *testing.T) {
	body := `
formula = "packroot-flow"

[vars.pack_root]
description = "explicit"
default = "/explicit/root"

[[steps]]
id = "first"
title = "First"
`
	recipe, _ := compilePackRootFixture(t, body, nil)
	plan, _, _, err := buildRecipeApplyPlan(recipe, Options{})
	if err != nil {
		t.Fatalf("buildRecipeApplyPlan: %v", err)
	}
	for _, node := range plan.Nodes {
		if got, ok := node.Metadata[beadmeta.PackRootMetadataKey]; ok {
			t.Fatalf("node %q gc.pack_root = %q, want absent for an explicit pack_root var", node.Key, got)
		}
	}
}
