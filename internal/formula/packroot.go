package formula

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	packRootPlaceholder      = "{{pack_root}}"
	packRootAssetsListHeader = "## Resolved pack assets"
)

// packRootAssetRef matches {{pack_root}}/assets/<rel> and captures <rel>.
var packRootAssetRef = regexp.MustCompile("\\{\\{pack_root\\}\\}/assets/([^\\s\"'`)\\]}<>]+)")

// packRootReference matches a {{pack_root}} placeholder and, when it is
// followed by /assets/<rel>, captures <rel>.
var packRootReference = regexp.MustCompile("\\{\\{pack_root\\}\\}(?:/assets/([^\\s\"'`)\\]}<>]+))?")

// stubVariablesHeader opens the Formula Variables block a description_file
// stub generates (see descriptionFileReferenceDescription).
const stubVariablesHeader = "\n## Formula Variables\n\n"

// stubVariablesIntro is the sentence the stub emits between the Formula
// Variables heading and the fence.
const stubVariablesIntro = "Use these resolved formula values when interpreting `{{...}}` placeholders in the prompt file:\n\n"

// stubVariablesFenceOpen and stubVariablesFenceClose delimit the bash fence
// holding the generated assignments in a stub's Formula Variables block.
const (
	stubVariablesFenceOpen  = "```bash\n"
	stubVariablesFenceClose = "```\n"
)

// stubVariablesOpening is the complete contiguous text the parser writes to
// open a generated Formula Variables block: heading, explanatory sentence and
// bash fence. It is only written, never matched; descriptionSpan records where
// the generated body sits.
const stubVariablesOpening = stubVariablesHeader + stubVariablesIntro + stubVariablesFenceOpen

// stubPackRootVariable matches the pack_root entry of a stub's Formula
// Variables block.
var stubPackRootVariable = regexp.MustCompile(`(?m)^pack_root=".*"$`)

// stubPathLine matches the two stub lines that name the prompt file. They echo
// file names, which a render pass must not read as {{pack_root}} references.
var stubPathLine = regexp.MustCompile("(?m)^- (?:Resolved prompt file|Original formula description_file): .*$")

// packRootAssetRefs returns the distinct <rel> values of every
// {{pack_root}}/assets/<rel> reference in text, in first-seen order, with
// trailing sentence punctuation trimmed.
func packRootAssetRefs(text []byte) []string {
	var refs []string
	for _, match := range packRootAssetRef.FindAllSubmatch(text, -1) {
		rel := strings.TrimRight(string(match[1]), ".,;:")
		if rel != "" && !slices.Contains(refs, rel) {
			refs = append(refs, rel)
		}
	}
	return refs
}

// resolvePackRootAsset returns the absolute path of assets/<rel> in the
// highest-priority formula layer that ships it, the same per-asset order check
// scripts use. When no layer ships it, it falls back to startRoot/assets/<rel>
// if that file exists, so a formula parsed outside its layer set still
// resolves its own pack. Only searchPaths layers and startRoot are consulted.
// A rel that is empty or escapes assets/ is unresolved.
func (p *Parser) resolvePackRootAsset(startRoot, rel string) (string, bool) {
	assetPath := "../assets/" + rel
	cleanRel, ok := descriptionAssetRelPath(assetPath)
	if !ok {
		return "", false
	}
	if winner, ok := p.winningAssetPath(assetPath); ok {
		return winner, true
	}
	if startRoot == "" {
		return "", false
	}
	candidate := filepath.Join(startRoot, "assets", filepath.FromSlash(cleanRel))
	if p.source.Stat(candidate) {
		return candidate, true
	}
	return "", false
}

// renderPackRoot renders {{pack_root}} in the description of every step, its
// children and its loop body. Each {{pack_root}}/assets/<rel> becomes the
// resolved asset path; any other {{pack_root}} becomes the step's own PackRoot.
// A file-delivered stub also gets a "Resolved pack assets" list for the
// references recorded in PackRootRefs. A reference that cannot be resolved
// keeps its placeholder and is reported once per step through warn. When vars
// holds an explicit pack_root the pass leaves plain steps untouched and renders
// only the steps bound to an expansion-local pack_root, which take that value
// in place of the parent's.
func (p *Parser) renderPackRoot(steps []*Step, formulaName string, vars map[string]string, warn func(string)) {
	if _, explicit := vars["pack_root"]; explicit {
		renderExplicitPackRootSteps(steps)
		return
	}
	if warn == nil {
		warn = func(string) {}
	}
	p.renderPackRootSteps(steps, formulaName, warn)
}

// renderPackRootWarned runs renderPackRoot, logs every warning and returns
// them so the caller can attach them to the compiled recipe.
func (p *Parser) renderPackRootWarned(steps []*Step, formulaName string, vars map[string]string) []string {
	var warnings []string
	p.renderPackRoot(steps, formulaName, vars, func(w string) {
		slog.Warn(w)
		warnings = append(warnings, w)
	})
	return warnings
}

// keepPackRootInStubPathLines applies substitute while leaving {{pack_root}}
// untouched on the stub's prompt file lines, so a file named after the
// placeholder keeps its name for the render pass to protect.
func keepPackRootInStubPathLines(value string, substitute func(string) string) string {
	const token = "\x00gc-stub-path-pack-root\x00"
	protected := stubPathLine.ReplaceAllStringFunc(value, func(line string) string {
		return strings.ReplaceAll(line, packRootPlaceholder, token)
	})
	return strings.ReplaceAll(substitute(protected), token, packRootPlaceholder)
}

// substituteOutsideStubPaths applies substitute to a description while
// leaving the stub's prompt file lines and the resolved path untouched. A
// description with no resolved path is no stub and is substituted whole.
func substituteOutsideStubPaths(description, resolvedPath string, substitute func(string) string) string {
	if resolvedPath == "" {
		return substitute(description)
	}
	const tokenFormat = "\x00gc-stub-path-line-%d\x00"
	var lines []string
	protected := stubPathLine.ReplaceAllStringFunc(description, func(line string) string {
		lines = append(lines, line)
		return fmt.Sprintf(tokenFormat, len(lines)-1)
	})
	result := substituteDescriptionPreservingPath(protected, resolvedPath, substitute)
	for i, line := range lines {
		result = strings.ReplaceAll(result, fmt.Sprintf(tokenFormat, i), line)
	}
	return result
}

func renderExplicitPackRootSteps(steps []*Step) {
	for _, step := range steps {
		if step == nil {
			continue
		}
		if step.ExplicitPackRoot != nil {
			root := *step.ExplicitPackRoot
			step.Description = substituteOutsideStubPaths(step.Description, step.DescriptionFileResolvedPath, func(value string) string {
				return strings.ReplaceAll(value, packRootPlaceholder, root)
			})
			step.StubVariableSpans = nil
		}
		renderExplicitPackRootSteps(step.Children)
		if step.Loop != nil {
			renderExplicitPackRootSteps(step.Loop.Body)
		}
	}
}

func (p *Parser) renderPackRootSteps(steps []*Step, formulaName string, warn func(string)) {
	for _, step := range steps {
		if step == nil {
			continue
		}
		p.renderPackRootStep(step, formulaName, warn)
		p.renderPackRootSteps(step.Children, formulaName, warn)
		if step.Loop != nil {
			p.renderPackRootSteps(step.Loop.Body, formulaName, warn)
		}
	}
}

func (p *Parser) renderPackRootStep(step *Step, formulaName string, warn func(string)) {
	if step.ExplicitPackRoot != nil {
		root := *step.ExplicitPackRoot
		step.Description = substituteOutsideStubPaths(step.Description, step.DescriptionFileResolvedPath, func(value string) string {
			return strings.ReplaceAll(value, packRootPlaceholder, root)
		})
		step.StubVariableSpans = nil
		return
	}
	isStub := step.DescriptionFileResolvedPath != ""
	listRefs := isStub && len(step.PackRootRefs) > 0 && !strings.Contains(step.Description, packRootAssetsListHeader)
	if !strings.Contains(step.Description, packRootPlaceholder) && !listRefs {
		return
	}
	step.StubVariableSpans = nil
	warned := map[string]bool{}
	warnUnresolved := func(ref, reason string) {
		if warned[ref] {
			return
		}
		warned[ref] = true
		warn(fmt.Sprintf("formula %q step %q: unresolved {{pack_root}} reference %q (%s); placeholder kept", formulaName, step.ID, ref, reason))
	}
	const noLayer = "no formula layer ships it"

	step.Description = substituteOutsideStubPaths(step.Description, step.DescriptionFileResolvedPath, func(value string) string {
		return packRootReference.ReplaceAllStringFunc(value, func(match string) string {
			sub := packRootReference.FindStringSubmatch(match)
			if sub[1] == "" {
				if step.PackRoot == "" {
					warnUnresolved(packRootPlaceholder, "step has no determinable pack root")
					return match
				}
				return step.PackRoot
			}
			rel := strings.TrimRight(sub[1], ".,;:")
			suffix := sub[1][len(rel):]
			if path, ok := p.resolvePackRootAsset(step.PackRoot, rel); ok {
				if strings.HasSuffix(rel, "/") {
					suffix = "/" + suffix
				}
				return path + suffix
			}
			warnUnresolved(packRootPlaceholder+"/assets/"+rel, noLayer)
			return match
		})
	})

	if listRefs {
		step.Description = appendResolvedPackAssets(step.Description, step.PackRootRefs, func(rel string) (string, bool) {
			path, ok := p.resolvePackRootAsset(step.PackRoot, rel)
			if !ok {
				warnUnresolved(packRootPlaceholder+"/assets/"+rel, noLayer)
			}
			return path, ok
		})
	}
}

func appendResolvedPackAssets(description string, refs []string, resolve func(rel string) (string, bool)) string {
	var b strings.Builder
	b.WriteString(description)
	if !strings.HasSuffix(description, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("\n" + packRootAssetsListHeader + "\n\n")
	for _, rel := range refs {
		ref := packRootPlaceholder + "/assets/" + rel
		if path, ok := resolve(rel); ok {
			fmt.Fprintf(&b, "- `%s` -> `%s`\n", ref, path)
		} else {
			fmt.Fprintf(&b, "- `%s` -> unresolved\n", ref)
		}
	}
	return b.String()
}

// descriptionSpan is a half-open byte range of a step description.
type descriptionSpan struct {
	start, end int
}

// spanMarkers returns a begin and an end marker that occur in none of texts.
// They carry spans through substitution passes as inserted text, so a pass
// that changes lengths cannot move a span off its bytes.
func spanMarkers(texts ...string) (begin, end string) {
	for n := 0; ; n++ {
		begin = fmt.Sprintf("\x00gc-var-span-%d-begin\x00", n)
		end = fmt.Sprintf("\x00gc-var-span-%d-end\x00", n)
		clean := true
		for _, text := range texts {
			if strings.Contains(text, begin) || strings.Contains(text, end) {
				clean = false
				break
			}
		}
		if clean {
			return begin, end
		}
	}
}

// markSpans inserts begin and end around every valid span of text.
func markSpans(text string, spans []descriptionSpan, begin, end string) string {
	if len(spans) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, span := range spans {
		if span.start < last || span.end < span.start || span.end > len(text) {
			continue
		}
		b.WriteString(text[last:span.start])
		b.WriteString(begin)
		b.WriteString(text[span.start:span.end])
		b.WriteString(end)
		last = span.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// extractSpans removes the markers markSpans inserted and returns the text
// with the spans of the bytes they enclosed.
func extractSpans(text, begin, end string) (string, []descriptionSpan) {
	if !strings.Contains(text, begin) {
		return text, nil
	}
	var b strings.Builder
	var spans []descriptionSpan
	rest := text
	for {
		open := strings.Index(rest, begin)
		if open < 0 {
			break
		}
		closeAt := strings.Index(rest[open+len(begin):], end)
		if closeAt < 0 {
			break
		}
		closeAt += open + len(begin)
		b.WriteString(rest[:open])
		start := b.Len()
		b.WriteString(rest[open+len(begin) : closeAt])
		spans = append(spans, descriptionSpan{start: start, end: b.Len()})
		rest = rest[closeAt+len(end):]
	}
	b.WriteString(rest)
	return b.String(), spans
}
