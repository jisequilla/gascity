package formula

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gastownhall/gascity/internal/pathutil"
)

func writePackRootFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func assertSamePath(t *testing.T, what, got, want string) {
	t.Helper()
	if got == "" {
		t.Fatalf("%s is empty, want %s", what, want)
	}
	if pathutil.NormalizePathForCompare(got) != pathutil.NormalizePathForCompare(want) {
		t.Fatalf("%s = %q, want %q", what, got, want)
	}
}

func findStep(t *testing.T, steps []*Step, id string) *Step {
	t.Helper()
	for _, s := range steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("step %q not found", id)
	return nil
}

func TestPackRootStamp_BaseFormulaInlineAndFile(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	writePackRootFile(t, filepath.Join(pack, "formulas", "base.toml"), `
formula = "base"

[[steps]]
id = "inline"
title = "Inline"
description = "run {{pack_root}}/assets/scripts/a.sh"

[[steps]]
id = "file"
title = "File"
description_file = "../assets/prompts/file.md"

[[steps]]
id = "child-parent"
title = "Parent"

[[steps.children]]
id = "child"
title = "Child"
description = "child text"
`)
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "file.md"), "use {{pack_root}}/assets/scripts/b.sh")

	f, err := NewParser(filepath.Join(pack, "formulas")).LoadByName("base")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	for _, id := range []string{"inline", "file"} {
		assertSamePath(t, id+".PackRoot", findStep(t, f.Steps, id).PackRoot, pack)
	}
	parent := findStep(t, f.Steps, "child-parent")
	assertSamePath(t, "child.PackRoot", findStep(t, parent.Children, "child").PackRoot, pack)
}

func TestPackRootStamp_ExtendsInheritedVersusOverridden(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "base")
	ext := filepath.Join(tmp, "ext")
	writePackRootFile(t, filepath.Join(base, "formulas", "parent.toml"), `
formula = "parent"

[[steps]]
id = "prepare"
title = "Prepare"
description_file = "../assets/prompts/prepare.md"

[[steps]]
id = "shared"
title = "Shared"
description = "from parent"
`)
	writePackRootFile(t, filepath.Join(base, "assets", "prompts", "prepare.md"), "prepare")
	writePackRootFile(t, filepath.Join(ext, "formulas", "child.toml"), `
formula = "child"
extends = ["parent"]

[[steps]]
id = "shared"
title = "Shared"
description = "from child"
`)

	f, err := NewParser(filepath.Join(base, "formulas"), filepath.Join(ext, "formulas")).LoadByName("child")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	resolved, err := NewParser(filepath.Join(base, "formulas"), filepath.Join(ext, "formulas")).Resolve(f)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	assertSamePath(t, "inherited prepare.PackRoot", findStep(t, resolved.Steps, "prepare").PackRoot, base)
	assertSamePath(t, "overridden shared.PackRoot", findStep(t, resolved.Steps, "shared").PackRoot, ext)
}

func TestPackRootStamp_CityShadowedPromptReportsCity(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	city := filepath.Join(tmp, "city")
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/prompts/work.md"
`)
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "work.md"), "pack prompt")
	writePackRootFile(t, filepath.Join(city, "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(city, "assets", "prompts", "work.md"), "city prompt")

	f, err := NewParser(filepath.Join(pack, "formulas"), filepath.Join(city, "formulas")).LoadByName("wf")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	assertSamePath(t, "PackRoot", findStep(t, f.Steps, "work").PackRoot, city)
}

func TestPackRootStamp_CustomNamedLayerDirUsesParent(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	city := filepath.Join(tmp, "city")
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"

[[steps]]
id = "work"
title = "Work"
description_file = "../assets/prompts/work.md"
`)
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "work.md"), "pack prompt")
	writePackRootFile(t, filepath.Join(city, "wf", "keep"), "")
	writePackRootFile(t, filepath.Join(city, "assets", "prompts", "work.md"), "city prompt")

	f, err := NewParser(filepath.Join(pack, "formulas"), filepath.Join(city, "wf")).LoadByName("wf")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	assertSamePath(t, "PackRoot", findStep(t, f.Steps, "work").PackRoot, city)
}

func TestPackRootStamp_SymlinkedPackFormulaReportsRealPack(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	city := filepath.Join(tmp, "city")
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"

[[steps]]
id = "inline"
title = "Inline"
description = "x {{pack_root}}/assets/scripts/a.sh"
`)
	if err := os.MkdirAll(filepath.Join(city, "formulas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(pack, "formulas", "wf.toml"), filepath.Join(city, "formulas", "wf.toml")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	f, err := NewParser(filepath.Join(city, "formulas")).LoadByName("wf")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	assertSamePath(t, "PackRoot", findStep(t, f.Steps, "inline").PackRoot, pack)
}

func TestPackRootStamp_StubRecordsAssetRefs(t *testing.T) {
	tmp := t.TempDir()
	pack := filepath.Join(tmp, "pack")
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"

[[steps]]
id = "big"
title = "Big"
description_file = "../assets/prompts/big.md"
`)
	body := "run `{{pack_root}}/assets/scripts/a.sh`, then {{pack_root}}/assets/scripts/b.sh. again {{pack_root}}/assets/scripts/a.sh\n" +
		strings.Repeat("padding line\n", 400)
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "big.md"), body)

	f, err := NewParser(filepath.Join(pack, "formulas")).LoadByName("wf")
	if err != nil {
		t.Fatalf("LoadByName: %v", err)
	}
	step := findStep(t, f.Steps, "big")
	if step.DescriptionFileResolvedPath == "" {
		t.Fatalf("expected stub for oversized prompt")
	}
	assertSamePath(t, "PackRoot", step.PackRoot, pack)
	want := []string{"scripts/a.sh", "scripts/b.sh"}
	if !reflect.DeepEqual(step.PackRootRefs, want) {
		t.Fatalf("PackRootRefs = %v, want %v", step.PackRootRefs, want)
	}
}

func TestPackRootStamp_CloneSitesCarryFields(t *testing.T) {
	src := &Step{ID: "s", Title: "S", PackRoot: "/pack", PackRootRefs: []string{"scripts/a.sh"}}

	clones := map[string]*Step{
		"cloneStep":     cloneStep(src),
		"cloneStepDeep": cloneStepDeep(src),
	}
	retryRun := &Step{ID: "r", Title: "R", PackRoot: "/pack", PackRootRefs: []string{"scripts/a.sh"}, Retry: &RetrySpec{MaxAttempts: 2}}
	if steps, err := ApplyRetries([]*Step{retryRun}); err == nil {
		clones["retry"] = steps[len(steps)-1]
		for _, s := range steps {
			if s.ID == "r.run.1" || strings.HasSuffix(s.ID, "run.1") {
				clones["retry"] = s
			}
		}
	}
	for name, clone := range clones {
		if clone.PackRoot != "/pack" {
			t.Errorf("%s: PackRoot = %q, want /pack", name, clone.PackRoot)
		}
		if !reflect.DeepEqual(clone.PackRootRefs, []string{"scripts/a.sh"}) {
			t.Errorf("%s: PackRootRefs = %v", name, clone.PackRootRefs)
		}
	}
}
