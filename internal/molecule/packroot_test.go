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

func TestInstantiateFragment_ExplicitPackRootIsDelivered(t *testing.T) {
	prev := formula.IsFormulaV2Enabled()
	formula.SetFormulaV2Enabled(true)
	t.Cleanup(func() { formula.SetFormulaV2Enabled(prev) })

	pack := t.TempDir()
	dir := filepath.Join(pack, "formulas")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	body := `
formula = "exp"
type = "expansion"
version = 1

[vars.pack_root]
description = "explicit pack root"
default = "/declared/root"

[[template]]
id = "{target}.step"
title = "Step"
description = "run {{pack_root}}/assets/scripts/x.py"
`
	if err := os.WriteFile(filepath.Join(dir, "exp.toml"), []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	for name, tc := range map[string]struct {
		vars map[string]string
		want string
	}{
		"declared default": {nil, "run /declared/root/assets/scripts/x.py"},
		"caller override":  {map[string]string{"pack_root": "/caller/root"}, "run /caller/root/assets/scripts/x.py"},
	} {
		t.Run(name, func(t *testing.T) {
			store := beads.NewMemStore()
			root, err := store.Create(beads.Bead{Title: "Workflow root", Type: "task", Metadata: map[string]string{"gc.kind": "workflow"}})
			if err != nil {
				t.Fatalf("create root: %v", err)
			}
			fragment, err := formula.CompileExpansionFragment(context.Background(), "exp", []string{dir}, &formula.Step{ID: "t", Title: "T"}, tc.vars)
			if err != nil {
				t.Fatalf("CompileExpansionFragment: %v", err)
			}
			result, err := InstantiateFragment(context.Background(), beadstest.GraphMolecule(store), fragment, FragmentOptions{RootID: root.ID, Vars: tc.vars})
			if err != nil {
				t.Fatalf("InstantiateFragment: %v", err)
			}
			if len(result.IDMapping) != 1 {
				t.Fatalf("created %d beads, want 1", len(result.IDMapping))
			}
			for _, id := range result.IDMapping {
				bead, err := store.Get(id)
				if err != nil {
					t.Fatalf("get %s: %v", id, err)
				}
				if bead.Description != tc.want {
					t.Errorf("Description = %q, want %q", bead.Description, tc.want)
				}
				if got, ok := bead.Metadata[beadmeta.PackRootMetadataKey]; ok {
					t.Errorf("gc.pack_root = %q, want absent", got)
				}
			}
		})
	}
}
