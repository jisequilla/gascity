package formula

import (
	"path/filepath"
	"strings"
	"testing"
)

type packRootLayers struct {
	pack, city string
	parser     *Parser
}

func newPackRootLayers(t *testing.T, cityDir string) packRootLayers {
	t.Helper()
	tmp := t.TempDir()
	l := packRootLayers{pack: filepath.Join(tmp, "pack"), city: filepath.Join(tmp, "city")}
	writePackRootFile(t, filepath.Join(l.pack, "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(l.city, cityDir, "keep"), "")
	writePackRootFile(t, filepath.Join(l.pack, "assets", "scripts", "x.py"), "pack x")
	l.parser = NewParser(filepath.Join(l.pack, "formulas"), filepath.Join(l.city, cityDir))
	return l
}

func renderOne(t *testing.T, p *Parser, step *Step, vars map[string]string) []string {
	t.Helper()
	var warnings []string
	p.renderPackRoot([]*Step{step}, "wf", vars, func(w string) { warnings = append(warnings, w) })
	return warnings
}

func TestPackRoot_ResolveAssetPrefersHighestLayer(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	got, ok := l.parser.resolvePackRootAsset(l.city, "scripts/x.py")
	if !ok {
		t.Fatal("scripts/x.py not resolved")
	}
	assertSamePath(t, "pack script", got, filepath.Join(l.pack, "assets", "scripts", "x.py"))

	writePackRootFile(t, filepath.Join(l.city, "assets", "scripts", "x.py"), "city x")
	got, ok = l.parser.resolvePackRootAsset(l.pack, "scripts/x.py")
	if !ok {
		t.Fatal("scripts/x.py not resolved after city shadow")
	}
	assertSamePath(t, "city script", got, filepath.Join(l.city, "assets", "scripts", "x.py"))
}

func TestPackRoot_CustomNamedLayerDir(t *testing.T) {
	l := newPackRootLayers(t, "wf")
	writePackRootFile(t, filepath.Join(l.city, "assets", "scripts", "only-city.py"), "c")
	got, ok := l.parser.resolvePackRootAsset(l.pack, "scripts/only-city.py")
	if !ok {
		t.Fatal("asset under Dir(custom layer) not resolved")
	}
	assertSamePath(t, "custom layer script", got, filepath.Join(l.city, "assets", "scripts", "only-city.py"))
}

func TestPackRoot_ResolveFallsBackToStartRoot(t *testing.T) {
	tmp := t.TempDir()
	writePackRootFile(t, filepath.Join(tmp, "out", "assets", "s.sh"), "s")
	p := NewParser(filepath.Join(tmp, "elsewhere"))
	got, ok := p.resolvePackRootAsset(filepath.Join(tmp, "out"), "s.sh")
	if !ok {
		t.Fatal("startRoot fallback not used")
	}
	assertSamePath(t, "fallback", got, filepath.Join(tmp, "out", "assets", "s.sh"))
}

func TestPackRoot_ResolveRejectsEscapeAndMissing(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	writePackRootFile(t, filepath.Join(l.pack, "secret.txt"), "s")
	for _, rel := range []string{"../secret.txt", "scripts/../../secret.txt", "", ".", "scripts/missing.py"} {
		if got, ok := l.parser.resolvePackRootAsset(l.pack, rel); ok {
			t.Errorf("resolvePackRootAsset(%q) = %q, want unresolved", rel, got)
		}
	}
}

func TestPackRoot_RenderInlineAssetAndBare(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.pack, Description: "run {{pack_root}}/assets/scripts/x.py in {{pack_root}}."}
	if w := renderOne(t, l.parser, step, map[string]string{}); len(w) != 0 {
		t.Fatalf("unexpected warnings: %v", w)
	}
	want := "run " + filepath.Join(l.pack, "assets", "scripts", "x.py") + " in " + l.pack + "."
	if step.Description != want {
		t.Fatalf("Description = %q, want %q", step.Description, want)
	}
}

func TestPackRoot_CityShadowsPromptOnly(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.city, Description: "{{pack_root}}/assets/scripts/x.py"}
	renderOne(t, l.parser, step, nil)
	if want := filepath.Join(l.pack, "assets", "scripts", "x.py"); step.Description != want {
		t.Fatalf("Description = %q, want pack script %q", step.Description, want)
	}
}

func TestPackRoot_UnresolvedWarnsAndKeepsPlaceholder(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.pack, Description: "{{pack_root}}/assets/scripts/missing.py and again {{pack_root}}/assets/scripts/missing.py"}
	orig := step.Description
	w := renderOne(t, l.parser, step, nil)
	if step.Description != orig {
		t.Fatalf("Description changed to %q", step.Description)
	}
	if len(w) != 1 {
		t.Fatalf("warnings = %v, want exactly one for the distinct reference", w)
	}
	for _, want := range []string{`"wf"`, `"s"`, "{{pack_root}}/assets/scripts/missing.py"} {
		if !strings.Contains(w[0], want) {
			t.Errorf("warning %q lacks %s", w[0], want)
		}
	}
}

func TestPackRoot_NoRootKeepsBarePlaceholderAndWarns(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", Description: "root {{pack_root}}"}
	w := renderOne(t, l.parser, step, nil)
	if step.Description != "root {{pack_root}}" || len(w) != 1 {
		t.Fatalf("Description = %q, warnings = %v", step.Description, w)
	}
}

func TestPackRoot_ExplicitVarWins(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.pack, Description: "{{pack_root}}/assets/scripts/x.py"}
	w := renderOne(t, l.parser, step, map[string]string{"pack_root": "/tmp/workflows"})
	if step.Description != "{{pack_root}}/assets/scripts/x.py" || len(w) != 0 {
		t.Fatalf("Description = %q, warnings = %v; want untouched", step.Description, w)
	}
}

func TestPackRoot_NoReferenceUntouched(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.pack, Description: "plain {{other}} text"}
	if w := renderOne(t, l.parser, step, nil); len(w) != 0 || step.Description != "plain {{other}} text" {
		t.Fatalf("Description = %q, warnings = %v", step.Description, w)
	}
}

func TestPackRoot_RendersChildrenAndLoopBody(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	child := &Step{ID: "c", PackRoot: l.pack, Description: "{{pack_root}}"}
	body := &Step{ID: "b", PackRoot: l.pack, Description: "{{pack_root}}"}
	parent := &Step{ID: "p", Children: []*Step{child}, Loop: &LoopSpec{Body: []*Step{body}}}
	renderOne(t, l.parser, parent, nil)
	if child.Description != l.pack || body.Description != l.pack {
		t.Fatalf("child = %q, body = %q, want %q", child.Description, body.Description, l.pack)
	}
}

func TestPackRoot_StubListsResolvedAssetsAndKeepsResolvedPath(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	stub := descriptionFileReferenceDescription("../assets/p.md", "/x/p.md", 5000, nil,
		[]byte("{{pack_root}}/assets/scripts/x.py {{pack_root}}/assets/scripts/missing.py"))
	step := &Step{
		ID: "s", PackRoot: l.pack, Description: stub, DescriptionFileResolvedPath: "/x/p.md",
		PackRootRefs: []string{"scripts/x.py", "scripts/missing.py"},
	}
	w := renderOne(t, l.parser, step, nil)
	if step.DescriptionFileResolvedPath != "/x/p.md" || !strings.Contains(step.Description, "Resolved prompt file: `/x/p.md`") {
		t.Fatalf("stub identity lost: %q / %q", step.DescriptionFileResolvedPath, step.Description)
	}
	if !strings.Contains(step.Description, `pack_root="`+l.pack+`"`) {
		t.Errorf("pack_root line not rendered:\n%s", step.Description)
	}
	if !strings.Contains(step.Description, "`{{pack_root}}/assets/scripts/x.py` -> `"+filepath.Join(l.pack, "assets", "scripts", "x.py")+"`") {
		t.Errorf("resolved list entry missing:\n%s", step.Description)
	}
	if !strings.Contains(step.Description, "`{{pack_root}}/assets/scripts/missing.py` -> unresolved") {
		t.Errorf("unresolved list entry missing:\n%s", step.Description)
	}
	if len(w) != 1 || !strings.Contains(w[0], "scripts/missing.py") {
		t.Errorf("warnings = %v, want one for missing.py", w)
	}
}

func TestPackRoot_SizeIndependent(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	small := &Step{ID: "s", PackRoot: l.pack, Description: "{{pack_root}}/assets/scripts/x.py"}
	renderOne(t, l.parser, small, nil)

	content := "{{pack_root}}/assets/scripts/x.py\n" + strings.Repeat("padding\n", 600)
	if len(content) <= descriptionFileInlineMaxBytes {
		t.Fatal("fixture not over the inline limit")
	}
	big := &Step{
		ID: "s", PackRoot: l.pack, DescriptionFileResolvedPath: "/x/p.md",
		Description:  descriptionFileReferenceDescription("../assets/p.md", "/x/p.md", len(content), nil, []byte(content)),
		PackRootRefs: packRootAssetRefs([]byte(content)),
	}
	renderOne(t, l.parser, big, nil)
	if !strings.Contains(big.Description, "-> `"+small.Description+"`") {
		t.Errorf("stub did not resolve to inline value %q:\n%s", small.Description, big.Description)
	}
}

func TestPackRoot_DirectoryReferenceKeepsSeparator(t *testing.T) {
	pack := filepath.Join(t.TempDir(), "pack")
	dir := filepath.Join(pack, "assets", "scripts")
	p := NewParser(filepath.Join(pack, "formulas")).SetSource(stubSource{stat: map[string]bool{dir: true}})
	step := &Step{ID: "s", PackRoot: pack, Description: "ls {{pack_root}}/assets/scripts/<script>"}
	renderOne(t, p, step, nil)
	if want := "ls " + dir + "/<script>"; step.Description != want {
		t.Fatalf("Description = %q, want %q", step.Description, want)
	}
}

func TestPackRoot_DirectoryReferenceIsUnresolvedOnFilesystem(t *testing.T) {
	l := newPackRootLayers(t, "formulas")
	step := &Step{ID: "s", PackRoot: l.pack, Description: "ls {{pack_root}}/assets/scripts/<script>"}
	w := renderOne(t, l.parser, step, nil)
	if step.Description != "ls {{pack_root}}/assets/scripts/<script>" || len(w) != 1 {
		t.Fatalf("Description = %q, warnings = %v, want placeholder kept with one warning", step.Description, w)
	}
}

func TestPackRoot_RelativeAndTrailingSlashLayersYieldAbsoluteRoots(t *testing.T) {
	tmp := t.TempDir()
	writePackRootFile(t, filepath.Join(tmp, "pack", "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(tmp, "pack", "assets", "scripts", "x.py"), "x")
	t.Chdir(tmp)
	for name, layer := range map[string]string{
		"relative":       filepath.Join("pack", "formulas"),
		"dot-relative":   "./pack/formulas",
		"trailing-slash": filepath.Join(tmp, "pack", "formulas") + string(filepath.Separator),
	} {
		t.Run(name, func(t *testing.T) {
			p := NewParser(layer)
			root, path, ok := p.winningAssetLayer("../assets/scripts/x.py")
			if !ok {
				t.Fatal("asset not resolved")
			}
			if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
				t.Fatalf("root = %q, path = %q, want absolute", root, path)
			}
			assertSamePath(t, "root", root, filepath.Join(tmp, "pack"))
			assertSamePath(t, "path", path, filepath.Join(tmp, "pack", "assets", "scripts", "x.py"))
		})
	}
}

func TestPackRoot_ExpansionForwardsTargetPackRootAndRefs(t *testing.T) {
	packA := filepath.Join(t.TempDir(), "a")
	packB := filepath.Join(t.TempDir(), "b")
	writePackRootFile(t, filepath.Join(packA, "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(packB, "formulas", "keep"), "")
	writePackRootFile(t, filepath.Join(packA, "assets", "scripts", "x.py"), "a")
	p := NewParser(filepath.Join(packA, "formulas"), filepath.Join(packB, "formulas"))

	inline := &Step{ID: "t", PackRoot: packA, Description: "run {{pack_root}}/assets/scripts/x.py"}
	tmpl := []*Step{{ID: "{target}.w", PackRoot: packB, Description: "{target.description}"}}
	out, err := expandStep(inline, tmpl, 0, nil)
	if err != nil {
		t.Fatalf("expandStep: %v", err)
	}
	if out[0].PackRoot != packA {
		t.Fatalf("PackRoot = %q, want target's %q", out[0].PackRoot, packA)
	}

	content := "{{pack_root}}/assets/scripts/x.py {{pack_root}}/assets/scripts/missing.py\n" + strings.Repeat("padding\n", 600)
	stub := &Step{
		ID: "t", PackRoot: packA, DescriptionFileResolvedPath: "/x/p.md",
		Description:  descriptionFileReferenceDescription("../assets/p.md", "/x/p.md", len(content), nil, []byte(content)),
		PackRootRefs: packRootAssetRefs([]byte(content)),
	}
	out, err = expandStep(stub, tmpl, 0, nil)
	if err != nil {
		t.Fatalf("expandStep stub: %v", err)
	}
	w := renderOne(t, p, out[0], nil)
	if !strings.Contains(out[0].Description, `pack_root="`+packA+`"`) {
		t.Errorf("stub pack_root is not the target's:\n%s", out[0].Description)
	}
	if !strings.Contains(out[0].Description, "-> `"+filepath.Join(packA, "assets", "scripts", "x.py")+"`") {
		t.Errorf("resolved list missing the winning script:\n%s", out[0].Description)
	}
	if len(w) != 1 || !strings.Contains(w[0], "scripts/missing.py") {
		t.Errorf("warnings = %v, want one for missing.py", w)
	}
}
