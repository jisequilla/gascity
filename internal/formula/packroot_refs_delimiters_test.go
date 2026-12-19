package formula

import (
	"path/filepath"
	"strings"
	"testing"
)

// packRootDeliverySizes are the exact prompt sizes on either side of the
// inline limit: descriptionFileInlineMaxBytes arrives inline, one byte more as
// a stub.
var packRootDeliverySizes = map[string]int{
	"inline": descriptionFileInlineMaxBytes,
	"stub":   descriptionFileInlineMaxBytes + 1,
}

// packRootPaddedBody returns body behind leading spaces, size bytes in all, so
// the prompt still ends exactly where body ends.
func packRootPaddedBody(body string, size int) string {
	if len(body) > size {
		panic("pack_root test body exceeds its delivery size")
	}
	return strings.Repeat(" ", size-len(body)) + body
}

func packRootDelimiterFixture(t *testing.T, prompt string) (pack, city string) {
	t.Helper()
	tmp := t.TempDir()
	pack = filepath.Join(tmp, "pack")
	city = filepath.Join(tmp, "city")
	writePackRootFile(t, filepath.Join(pack, "assets", "prompts", "p.md"), prompt)
	writePackRootFile(t, filepath.Join(pack, "formulas", "wf.toml"), `
formula = "wf"
version = 1

[[steps]]
id = "loop"
title = "Loop"

[steps.loop]
range = "1..2"
var = "i"

[[steps.loop.body]]
id = "work"
title = "Work {i}"
description_file = "../assets/prompts/p.md"
`)
	writePackRootFile(t, filepath.Join(city, "formulas", "keep"), "")
	return pack, city
}

func TestPackRootRefs_RangeLoopVariableInReference(t *testing.T) {
	for name, size := range packRootDeliverySizes {
		t.Run(name, func(t *testing.T) {
			pack, city := packRootDelimiterFixture(t, packRootPaddedBody("run {{pack_root}}/assets/run-{i}.sh", size))
			writePackRootFile(t, filepath.Join(pack, "assets", "run-1.sh"), "p1")
			writePackRootFile(t, filepath.Join(pack, "assets", "run-2.sh"), "p2")
			writePackRootFile(t, filepath.Join(city, "assets", "run-2.sh"), "c2")
			recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
			if len(recipe.Warnings) != 0 {
				t.Fatalf("Warnings = %v, want none", recipe.Warnings)
			}
			one := filepath.Join(pack, "assets", "run-1.sh")
			two := filepath.Join(city, "assets", "run-2.sh")
			d1 := recipeStepByID(t, recipe, "iter1.work").Description
			d2 := recipeStepByID(t, recipe, "iter2.work").Description
			if !strings.Contains(d1, one) || strings.Contains(d1, "{i") {
				t.Fatalf("iteration 1 description lacks %q: %q", one, d1)
			}
			if !strings.Contains(d2, two) || strings.Contains(d2, "{i") {
				t.Fatalf("iteration 2 description lacks %q: %q", two, d2)
			}
		})
	}
}

func TestPackRootRefs_CommaSeparatedReferences(t *testing.T) {
	for name, size := range packRootDeliverySizes {
		t.Run(name+"/both resolve", func(t *testing.T) {
			pack, city := packRootDelimiterFixture(t, packRootPaddedBody("--files={{pack_root}}/assets/a,{{pack_root}}/assets/b", size))
			writePackRootFile(t, filepath.Join(pack, "assets", "a"), "pa")
			writePackRootFile(t, filepath.Join(pack, "assets", "b"), "pb")
			writePackRootFile(t, filepath.Join(city, "assets", "a"), "ca")
			recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
			if len(recipe.Warnings) != 0 {
				t.Fatalf("Warnings = %v, want none", recipe.Warnings)
			}
			a, b := filepath.Join(city, "assets", "a"), filepath.Join(pack, "assets", "b")
			wants := []string{"--files=" + a + "," + b}
			if size > descriptionFileInlineMaxBytes {
				wants = []string{"`{{pack_root}}/assets/a` -> `" + a + "`", "`{{pack_root}}/assets/b` -> `" + b + "`"}
			}
			got := recipeStepByID(t, recipe, "iter1.work").Description
			for _, want := range wants {
				if !strings.Contains(got, want) {
					t.Fatalf("description lacks %q: %q", want, got)
				}
			}
		})
		t.Run(name+"/second missing", func(t *testing.T) {
			pack, city := packRootDelimiterFixture(t, packRootPaddedBody("--files={{pack_root}}/assets/a,{{pack_root}}/assets/b", size))
			writePackRootFile(t, filepath.Join(pack, "assets", "a"), "pa")
			recipe := compilePackRoot(t, "wf", filepath.Join(pack, "formulas"), filepath.Join(city, "formulas"))
			var named bool
			for _, w := range recipe.Warnings {
				if strings.Contains(w, "{{pack_root}}/assets/a,") || strings.Contains(w, "pack_root}}/assets/a,{{") {
					t.Fatalf("warning names a composite reference: %q", w)
				}
				if strings.Contains(w, `"{{pack_root}}/assets/b"`) {
					named = true
				}
			}
			if !named {
				t.Fatalf("no warning names b: %v", recipe.Warnings)
			}
		})
	}
}
