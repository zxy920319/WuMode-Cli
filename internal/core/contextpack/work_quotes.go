package contextpack

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Factor only byte-identical standalone prose after selection. Each original
// position keeps its heading, authority, document ID and revision. Never let
// an anchor depend on a source that is absent from another ticket's view.
func shareProse(displays [][]Block) {
	if len(displays) > 64 {
		return
	}
	type source struct {
		ref  SourceRef
		body string
	}
	type quote struct {
		audience        uint64
		authority, text string
	}
	type anchor struct {
		ref      SourceRef
		position *string
		label    string
	}
	audiences := map[source]uint64{}
	for i, blocks := range displays {
		for _, b := range blocks {
			if strings.Contains(b.Text, "【同文") {
				return
			}
			if reusableRule(b) {
				audiences[source{b.Refs[0], b.Text}] |= 1 << i
			}
		}
	}
	labels := map[quote]string{}
	for _, blocks := range displays {
		seen := map[quote]*anchor{}
		parts := make([][]string, len(blocks))
		for i, b := range blocks {
			if !reusableRule(b) || strings.Contains(b.Text, "```") || strings.Contains(b.Text, "~~~") ||
				strings.Contains(b.Text, "<") || linkedDocument.MatchString(b.Text) {
				continue
			}
			ref := b.Refs[0]
			mask := audiences[source{ref, b.Text}]
			parts[i] = strings.Split(b.Text, "\n\n")
			for j, text := range parts[i] {
				if utf8.RuneCountInString(text) < 48 || strings.ContainsAny(text, "\n\r\t[]`|") ||
					strings.TrimSpace(text) != text || strings.ContainsAny(text[:1], "#>*+-") {
					continue
				}
				k := quote{mask, b.Authority, text}
				first := seen[k]
				if first == nil {
					seen[k] = &anchor{ref: ref, position: &parts[i][j]}
					continue
				}
				if first.ref.ObjectID == ref.ObjectID {
					continue
				}
				if first.label == "" {
					if labels[k] == "" {
						labels[k] = fmt.Sprintf("【同文%d】", len(labels)+1)
					}
					first.label = labels[k]
					*first.position = first.label + text
				}
				parts[i][j] = first.label
			}
		}
		for i, paragraphs := range parts {
			if paragraphs != nil {
				blocks[i].Text = strings.Join(paragraphs, "\n\n")
			}
		}
	}
}
