package formula

import (
	"regexp"
	"slices"
	"strings"
)

// packRootAssetRef matches {{pack_root}}/assets/<rel> and captures <rel>.
var packRootAssetRef = regexp.MustCompile("\\{\\{pack_root\\}\\}/assets/([^\\s\"'`)\\]}<>]+)")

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
