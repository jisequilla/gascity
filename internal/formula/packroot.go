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

// packRootRelPattern matches the <rel> of a {{pack_root}}/assets/<rel>
// reference. A single-brace {var} token belongs to <rel>, so a loop variable
// survives until iteration substitution; a double brace never does, so <rel>
// ends before the next {{placeholder}}.
const packRootRelPattern = "(?:[^\\s\"'`)\\]}<>{]|\\{[^{}\\s\"'`]+\\})+"

// packRootAssetRef matches {{pack_root}}/assets/<rel> and captures <rel>.
var packRootAssetRef = regexp.MustCompile("\\{\\{pack_root\\}\\}/assets/(" + packRootRelPattern + ")")

// packRootRelPrefix matches the leading run of a substituted reference that
// packRootAssetRef would read as <rel>.
var packRootRelPrefix = regexp.MustCompile("^" + packRootRelPattern)

// endPackRootRef returns the <rel> a reference names once its placeholders are
// substituted: it ends where packRootAssetRef would end it in the substituted
// text, so a value holding whitespace or a delimiter moves the end of the
// reference the same way in inline and stub delivery. ok is false when no <rel>
// is left. A match that is only sentence punctuation is ok with an empty rel:
// it is an unresolved reference, which inline delivery warns about, so stub
// delivery records it too.
func endPackRootRef(rel string) (string, bool) {
	prefix := packRootRelPrefix.FindString(rel)
	if prefix == "" {
		return "", false
	}
	return strings.TrimRight(prefix, ".,;:"), true
}

// substitutePackRootRefs applies sub to recorded references and to the
// terminal reference. Each reference ends where the substituted text would end
// it. The terminal reference stays terminal while the substituted text is
// still all <rel>; otherwise it ends inside the text and becomes a plain
// reference.
func substitutePackRootRefs(refs []string, tail *string, sub func(string) string) ([]string, *string) {
	var out []string
	for _, ref := range refs {
		if rel, ok := endPackRootRef(sub(ref)); ok && !slices.Contains(out, rel) {
			out = append(out, rel)
		}
	}
	if tail == nil {
		return out, nil
	}
	raw := sub(*tail)
	if packRootRelPrefix.FindString(raw) == raw {
		return out, &raw
	}
	if rel, ok := endPackRootRef(raw); ok && !slices.Contains(out, rel) {
		out = append(out, rel)
	}
	return out, nil
}

// packRootRefList returns every reference recorded for the step, the terminal
// one last.
func (s *Step) packRootRefList() []string {
	refs := slices.Clone(s.PackRootRefs)
	if s.PackRootTail != nil {
		if rel, ok := endPackRootRef(*s.PackRootTail); ok && !slices.Contains(refs, rel) {
			refs = append(refs, rel)
		}
	}
	return refs
}

// packRootReference matches a {{pack_root}} placeholder and, when it is
// followed by /assets/<rel>, captures <rel>.
var packRootReference = regexp.MustCompile("\\{\\{pack_root\\}\\}(?:/assets/(" + packRootRelPattern + "))?")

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
// bash fence. It is only written, never matched.
const stubVariablesOpening = stubVariablesHeader + stubVariablesIntro + stubVariablesFenceOpen

// packRootAssetRefs returns the distinct <rel> values of every
// {{pack_root}}/assets/<rel> reference in text, in first-seen order, with
// trailing sentence punctuation trimmed.
func packRootAssetRefs(text []byte) []string {
	refs, tail := scanPackRootRefs(text)
	if tail != nil {
		if rel, ok := endPackRootRef(*tail); ok && !slices.Contains(refs, rel) {
			refs = append(refs, rel)
		}
	}
	return refs
}

// scanPackRootRefs returns the distinct <rel> values of the references in
// text, and separately the untrimmed <rel> of a reference that ends exactly at
// the end of text. Text appended after that reference can extend it, so its
// end is decided only once the text around it is known.
func scanPackRootRefs(text []byte) (refs []string, tail *string) {
	matches := packRootAssetRef.FindAllSubmatchIndex(text, -1)
	if n := len(matches); n > 0 && matches[n-1][1] == len(text) {
		raw := string(text[matches[n-1][2]:matches[n-1][3]])
		tail = &raw
		matches = matches[:n-1]
	}
	for _, m := range matches {
		rel := strings.TrimRight(string(text[m[2]:m[3]]), ".,;:")
		if !slices.Contains(refs, rel) {
			refs = append(refs, rel)
		}
	}
	return refs, tail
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

// pathLineRanges returns the [start, end) ranges of the recorded generated
// prompt file lines, ascending and within text. They echo file names, which a
// render pass must not read as {{pack_root}} references. Ranges of another
// kind, out of bounds or out of order are ignored.
func pathLineRanges(spans []descriptionSpan, textLen int) [][]int {
	var ranges [][]int
	last := 0
	for _, span := range spans {
		if span.kind != spanPathLine || span.start < last || span.end < span.start || span.end > textLen {
			continue
		}
		ranges = append(ranges, []int{span.start, span.end})
		last = span.end
	}
	return ranges
}

// keepPackRootInStubPathLines applies substitute while leaving {{pack_root}}
// untouched inside the recorded generated prompt file lines, so a file named
// after the placeholder keeps its name for the render pass to protect. Text
// outside those ranges, whatever it says, takes the substitution.
func keepPackRootInStubPathLines(value spanText, substitute func(spanText) spanText) spanText {
	const token = "\x00gc-stub-path-pack-root\x00"
	matches := pathLineRanges(value.spans, len(value.text))
	protected := value.splice(matches, func(i int) spanText {
		line := value.text[matches[i][0]:matches[i][1]]
		return spanText{text: strings.ReplaceAll(line, packRootPlaceholder, token)}
	})
	return substitute(protected).replaceAllString(token, packRootPlaceholder)
}

// maskPathInStubPathLines replaces resolvedPath with token inside the recorded
// generated prompt file lines only. The same bytes in authored text are a
// different reference and stay visible to a later substitution. A text with
// no recorded prompt file line has no known generated text, so the path is
// masked wherever it appears.
func maskPathInStubPathLines(value spanText, resolvedPath, token string) spanText {
	if resolvedPath == "" {
		return value
	}
	ranges := pathLineRanges(value.spans, len(value.text))
	if len(ranges) == 0 {
		return value.replaceAllString(resolvedPath, token)
	}
	var matches [][]int
	for _, r := range ranges {
		for from := r[0]; ; {
			at := strings.Index(value.text[from:r[1]], resolvedPath)
			if at < 0 {
				break
			}
			matches = append(matches, []int{from + at, from + at + len(resolvedPath)})
			from += at + len(resolvedPath)
		}
	}
	return value.splice(matches, func(int) spanText { return spanText{text: token} })
}

// substituteOutsideStubPaths applies substitute to a description while
// leaving the recorded generated prompt file lines untouched. A description
// with no recorded prompt file line keeps resolvedPath untouched wherever it
// appears; authored text is substituted whatever it says.
func substituteOutsideStubPaths(description spanText, resolvedPath string, substitute func(string) string) string {
	ranges := pathLineRanges(description.spans, len(description.text))
	if len(ranges) == 0 {
		return substituteSpanTextPreservingPath(description, resolvedPath, func(v spanText) spanText {
			return spanText{text: substitute(v.text)}
		}).text
	}
	var out strings.Builder
	last := 0
	for _, r := range ranges {
		out.WriteString(substitute(description.text[last:r[0]]))
		out.WriteString(description.text[r[0]:r[1]])
		last = r[1]
	}
	out.WriteString(substitute(description.text[last:]))
	return out.String()
}

func renderExplicitPackRootSteps(steps []*Step) {
	for _, step := range steps {
		if step == nil {
			continue
		}
		if step.ExplicitPackRoot != nil {
			root := *step.ExplicitPackRoot
			step.Description = substituteOutsideStubPaths(spanText{text: step.Description, spans: step.StubVariableSpans}, step.DescriptionFileResolvedPath, func(value string) string {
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
		step.Description = substituteOutsideStubPaths(spanText{text: step.Description, spans: step.StubVariableSpans}, step.DescriptionFileResolvedPath, func(value string) string {
			return strings.ReplaceAll(value, packRootPlaceholder, root)
		})
		step.StubVariableSpans = nil
		return
	}
	isStub := step.DescriptionFileResolvedPath != ""
	recordedRefs := step.packRootRefList()
	listRefs := isStub && len(recordedRefs) > 0
	if !strings.Contains(step.Description, packRootPlaceholder) && !listRefs {
		return
	}
	warned := map[string]bool{}
	warnUnresolved := func(ref, reason string) {
		if warned[ref] {
			return
		}
		warned[ref] = true
		warn(fmt.Sprintf("formula %q step %q: unresolved {{pack_root}} reference %q (%s); placeholder kept", formulaName, step.ID, ref, reason))
	}
	const noLayer = "no formula layer ships it"

	step.Description = substituteOutsideStubPaths(spanText{text: step.Description, spans: step.StubVariableSpans}, step.DescriptionFileResolvedPath, func(value string) string {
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

	step.StubVariableSpans = nil

	if listRefs {
		step.PackRootRefs, step.PackRootTail = nil, nil
		step.Description = appendResolvedPackAssets(step.Description, recordedRefs, func(rel string) (string, bool) {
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

// spanKind says what generated text a descriptionSpan covers.
type spanKind uint8

const (
	// spanPackRootAssignment covers the generated pack_root="..." assignment
	// of a stub's Formula Variables block. It is the zero value.
	spanPackRootAssignment spanKind = iota
	// spanPathLine covers a generated prompt file line of a stub.
	spanPathLine
)

// descriptionSpan is a half-open byte range of a step description holding
// generated stub text of the given kind.
type descriptionSpan struct {
	start, end int
	kind       spanKind
}

// spanText is a description with the byte ranges of its recorded generated
// stub text. Every edit goes through splice, which moves the ranges by
// the output length at each insertion point, so no marker text is inserted
// into the description and the description is never scanned for a block.
type spanText struct {
	text  string
	spans []descriptionSpan
}

// splice replaces each match, given as ascending non-overlapping [start, end)
// byte ranges of t.text, with the text piece(i) returns. A recorded range
// moves with the text around it and grows or shrinks with an edit inside it;
// the ranges a piece carries are shifted to its place in the output. A
// carried range that overlaps one already kept is dropped.
func (t spanText) splice(matches [][]int, piece func(i int) spanText) spanText {
	if len(matches) == 0 {
		return t
	}
	pieces := make([]spanText, len(matches))
	var out strings.Builder
	var inserted []descriptionSpan
	last := 0
	for i, m := range matches {
		out.WriteString(t.text[last:m[0]])
		pieces[i] = piece(i)
		for _, span := range pieces[i].spans {
			inserted = append(inserted, descriptionSpan{start: out.Len() + span.start, end: out.Len() + span.end, kind: span.kind})
		}
		out.WriteString(pieces[i].text)
		last = m[1]
	}
	out.WriteString(t.text[last:])

	move := func(point int, isEnd bool) int {
		delta := 0
		for i, m := range matches {
			if point <= m[0] {
				break
			}
			shift := len(pieces[i].text) - (m[1] - m[0])
			if point < m[1] {
				if isEnd {
					return m[1] + delta + shift
				}
				return m[0] + delta
			}
			delta += shift
		}
		return point + delta
	}
	spans := make([]descriptionSpan, 0, len(t.spans)+len(inserted))
	for _, span := range t.spans {
		spans = append(spans, descriptionSpan{start: move(span.start, false), end: move(span.end, true), kind: span.kind})
	}
	spans = append(spans, inserted...)
	slices.SortStableFunc(spans, func(a, b descriptionSpan) int { return a.start - b.start })
	kept := spans[:0]
	end := 0
	for _, span := range spans {
		if span.start < end || span.end < span.start {
			continue
		}
		kept = append(kept, span)
		end = span.end
	}
	if len(kept) == 0 {
		kept = nil
	}
	return spanText{text: out.String(), spans: kept}
}

// replaceAll is strings.ReplaceAll that carries the ranges.
func (t spanText) replaceAll(old string, with spanText) spanText {
	if old == "" {
		return t
	}
	var matches [][]int
	for from := 0; ; {
		at := strings.Index(t.text[from:], old)
		if at < 0 {
			break
		}
		matches = append(matches, []int{from + at, from + at + len(old)})
		from += at + len(old)
	}
	return t.splice(matches, func(int) spanText { return with })
}

// replaceAllString is replaceAll with a replacement that carries no ranges.
func (t spanText) replaceAllString(old, replacement string) spanText {
	return t.replaceAll(old, spanText{text: replacement})
}

// replaceFunc is regexp.ReplaceAllStringFunc that carries the ranges.
func (t spanText) replaceFunc(re *regexp.Regexp, replace func(match string) string) spanText {
	matches := re.FindAllStringIndex(t.text, -1)
	return t.splice(matches, func(i int) spanText {
		return spanText{text: replace(t.text[matches[i][0]:matches[i][1]])}
	})
}
