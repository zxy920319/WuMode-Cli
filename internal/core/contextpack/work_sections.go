package contextpack

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A section owns its heading and all following prose up to the next
// heading. Keep byte offsets, never reconstruct the text from tokens.
type section struct {
	start  int
	title  string
	parent int
}

var heading = regexp.MustCompile(`^ {0,3}(#{1,6})[ \t]+(.+)$`)
var fenceStart = regexp.MustCompile("^[ ]{0,3}(`{3,}|~{3,})")
var ambiguousMarkdown = regexp.MustCompile(`^ {0,3}(?:<!--|<[/!a-zA-Z]|={2,}\s*$|\[[^]]+\]:|>.*#|[-*+]\s+#)`)

// Only split unambiguous ATX outlines. In particular a code sample cannot
// introduce a new scope. Preserve the preamble and document title together.
func outline(s string) []section {
	parts := []section{{parent: -1}}
	levels := [7]int{}
	depth, offset := 0, 0
	var fence string
	for line := range strings.SplitAfterSeq(s, "\n") {
		start := offset
		offset += len(line)
		line = strings.TrimRight(line, "\r\n")
		if fence != "" {
			t := strings.TrimSpace(line)
			if len(t) >= len(fence) && strings.Trim(t, fence[:1]) == "" && len(line)-len(strings.TrimLeft(line, " ")) <= 3 {
				fence = ""
			}
			continue
		}
		if f := fenceStart.FindStringSubmatch(line); f != nil {
			fence = f[1]
			continue
		}
		if ambiguousMarkdown.MatchString(line) || (depth > 0 && strings.TrimSpace(line) == "---") {
			return nil
		}
		h := heading.FindStringSubmatch(line)
		if h == nil {
			continue
		}
		level := len(h[1])
		title := strings.TrimSpace(strings.TrimRight(h[2], "#"))
		if title == "" || (depth != 0 && level > depth+1) || len(parts) > 512 {
			return nil
		}
		if level == 1 {
			if depth != 0 {
				return nil
			}
			depth = 1
			continue
		}
		if depth == 0 && level != 2 {
			return nil
		}
		parts = append(parts, section{start, title, levels[level-1]})
		levels[level] = len(parts) - 1
		depth = level
	}
	if fence != "" || len(parts) < 3 {
		return nil
	}
	return parts
}

// Short Han runs are words in their own right. Longer runs contribute
// overlapping pairs and triples. Terms from tags and neighbouring
// evidence can add context but cannot justify
// dropping anything by themselves.
type terms map[string]bool

func words(s string) terms {
	out := terms{}
	var run []rune
	han := false
	flush := func() {
		if han {
			for n := 2; n <= 3; n++ {
				for i := n; i <= len(run); i++ {
					out[string(run[i-n:i])] = true
				}
			}
		} else if len(run) >= 3 && strings.IndexFunc(string(run), unicode.IsLetter) >= 0 {
			out[string(run)] = true
		}
		run = run[:0]
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		next := unicode.Is(unicode.Han, r)
		if han != next {
			flush()
			han = next
		}
		run = append(run, unicode.ToLower(r))
	}
	flush()
	return out
}

func (q terms) matches(title, body string) bool {
	for token := range words(title) {
		if q[token] && (utf8.RuneCountInString(token) >= 3 || slug(title) == token) {
			return true
		}
	}
	// Incidental two-character overlaps in long paragraphs are frequent.
	// Use a stronger match for prose than for headings.
	hits := 0
	for token := range words(body) {
		if !q[token] || utf8.RuneCountInString(token) < 3 {
			continue
		}
		hits++
	}
	return hits >= 2
}

// These are grammatical cues for restrictions and exceptions, not topic
// names. An uncertain boundary costs a longer read, never a partial clause.
var safeguard = regexp.MustCompile(`(?im)^[ \t>*+-]*[a-z]{1,6}[-_]?[0-9]+\b|` +
	`\b(?:must|shall|never|not|cannot|only|always|unless|except\w*|prohibit\w*|forbid\w*|require[ds]?|mandatory|global|universal|all|override\w*|instead|if|before|without|\w+n['’]t)\b|` +
	`\b(?:no|denied|deny|blocked|unconditional|regardless|prerequisite|supersedes|stop|failed|failure)\b|` +
	`必须|必需|须|不得|禁止|不能|不可|不允许|切勿|严禁|仅限|只允许|只有|例外|除非|前提|更正|修正为|改为|变更为|撤销|否决|豁免|冲突|全局|通用|所有|一律|无论|均需|始终|适用于|若|否则|权限|授权|先决|失败|不再|取消|暂停|暂缓|拒绝|不准|请勿|越权`)
var universal = regexp.MustCompile(`(?i)\b(?:common|global|general|shared|universal|constraints?|requirements?|exceptions?|rules?|restrictions?|defaults?|overview|safety|permissions?|prerequisites?)\b|全局|通用|共用|共同|例外|约束|原则|总则|前提|必读|默认|注意事项|适用范围|安全|权限|授权`)
var forceFull = regexp.MustCompile(`(?i)全部规则|完整规则|完整宪章|所有规则|规则冲突|例外条款|另有规定|全文核对|full rules|all policies|policy conflict`)

type workQuery struct{ leaf, context terms }

func queryFor(r Result) workQuery {
	if r.unclearLabels {
		return workQuery{}
	}
	var leaf, extra strings.Builder
	for _, b := range r.selected {
		if reusableRule(b) {
			continue
		}
		switch {
		case b.Kind == "out_of_scope":
			if safeguard.MatchString(b.Text) || strings.Contains(b.Text, "但") {
				return workQuery{}
			}
			continue
		case b.Authority == "requirement" && !strings.HasPrefix(b.ID, "ancestor/"):
			s := b.Text
			if b.Kind == "ticket" || b.Kind == "acceptance" {
				if _, tail, ok := strings.Cut(s, " · "); ok {
					s = tail
				}
			}
			leaf.WriteString(s + "\n")
		case b.Authority == "requirement" || b.Authority == "policy" || b.Kind == "idea" || b.Kind == "progress" || b.Kind == "dependency":
			extra.WriteString(b.Text + "\n")
		}
	}
	extra.WriteString(strings.Join(r.labels, "\n"))
	if forceFull.MatchString(leaf.String()) || forceFull.MatchString(extra.String()) {
		return workQuery{}
	}
	return workQuery{words(leaf.String()), words(extra.String())}
}

var fragment = regexp.MustCompile(`\]\(#[^)]*\)`)

func slug(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return unicode.ToLower(r)
		default:
			return -1
		}
	}, s)
}

// Follow local references transitively. External links are never fetched.
// Unresolved or ambiguous local links require the whole source.
type outlineDoc struct {
	sections []section
	texts    []string
	links    [][]int
}

func parseDoc(text string) *outlineDoc {
	sections := outline(text)
	if len(sections) == 0 {
		return nil
	}
	d := &outlineDoc{sections: sections, links: make([][]int, len(sections))}
	targets := map[string]int{}
	for i, sec := range sections {
		end := len(text)
		if i+1 < len(sections) {
			end = sections[i+1].start
		}
		d.texts = append(d.texts, text[sec.start:end])
		if i == 0 {
			continue
		}
		name := slug(sec.title)
		if name == "" || targets[name] != 0 {
			return nil
		}
		targets[name] = i
	}
	for i, s := range d.texts {
		lower := strings.ToLower(s)
		for _, link := range fragment.FindAllString(s, -1) {
			ref, err := url.PathUnescape(link[3 : len(link)-1])
			j := targets[slug(ref)]
			if err != nil || j == 0 {
				return nil
			}
			d.links[i] = append(d.links[i], j)
		}
		// Also recognize references to a heading by its literal title.
		for j, sec := range sections {
			if j != 0 && i != j && utf8.RuneCountInString(sec.title) >= 2 && strings.Contains(lower, strings.ToLower(sec.title)) {
				d.links[i] = append(d.links[i], j)
			}
		}
	}
	return d
}

// A match can promote a complete subtree. Walking a parent for context
// keeps its own prose without pulling in unrelated siblings.
func (d *outlineDoc) selectFor(q workQuery) []bool {
	if len(q.leaf) == 0 {
		return nil
	}
	keep := make([]bool, len(d.sections))
	deep := make([]bool, len(keep))
	anchored := false
	var queue []int
	mark := func(i int, subtree bool) {
		if keep[i] && (!subtree || deep[i]) {
			return
		}
		keep[i] = true
		deep[i] = subtree
		queue = append(queue, i)
	}
	mark(0, false)
	for i, sec := range d.sections[1:] {
		idx := i + 1
		_, body, _ := strings.Cut(d.texts[idx], "\n")
		direct := q.leaf.matches(sec.title, body)
		anchored = anchored || direct
		if direct || universal.MatchString(sec.title) || q.context.matches(sec.title, body) {
			mark(idx, true)
		} else if safeguard.MatchString(d.texts[idx]) || len(words(sec.title)) == 0 || strings.TrimSpace(body) == "" {
			mark(idx, false)
		}
	}
	if !anchored {
		return nil
	}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		if i > 0 {
			mark(d.sections[i].parent, false)
		}
		for _, target := range d.links[i] {
			mark(target, true)
		}
		if deep[i] {
			for j := i + 1; j < len(keep) && d.sections[j].parent >= i; j++ {
				if d.sections[j].parent == i {
					mark(j, true)
				}
			}
		}
	}
	// A broad match leaves no shorter representation to emit.
	return keep
}

// Only split a publication at changes of audience. The common text remains
// shareable in batches even when different tickets need different sections.
type projection struct {
	doc      *outlineDoc
	audience []uint64
}

// Do not attempt to resolve external documents or split linked rules
// across files. The full authorized set is already available here.
var linkedDocument = regexp.MustCompile(`\]\(<?[^#)\s][^)]*#|\]\([^)]*\.md(?:\s|\))`)

func focusSections(results []Result, displays [][]Block) bool {
	if len(results) > 64 {
		return false
	}
	type source struct {
		ref                 SourceRef
		id, kind, authority string
	}
	key := func(b Block) source { return source{b.Refs[0], b.ID, b.Kind, b.Authority} }
	plans := map[source]*projection{}
	trimmed := false
	for i, r := range results {
		q := queryFor(r)
		for _, b := range displays[i] {
			if !reusableRule(b) {
				continue
			}
			if linkedDocument.MatchString(b.Text) {
				return false
			}
			ref := key(b)
			p, seen := plans[ref]
			if !seen {
				if doc := parseDoc(b.Text); doc != nil {
					p = &projection{doc, make([]uint64, len(doc.sections))}
				}
				plans[ref] = p
			}
			if p == nil {
				continue
			}
			selected := p.doc.selectFor(q)
			for j := range p.audience {
				if selected == nil || selected[j] {
					p.audience[j] |= 1 << i
				} else {
					trimmed = true
				}
			}
		}
	}
	if !trimmed {
		return false
	}
	for i, blocks := range displays {
		var out []Block
		for _, b := range blocks {
			if !reusableRule(b) || plans[key(b)] == nil {
				out = append(out, b)
				continue
			}
			p := plans[key(b)]
			var audience uint64
			var part strings.Builder
			flush := func() {
				if s := strings.TrimSpace(part.String()); s != "" {
					block := b
					block.Text = s
					out = append(out, block)
				}
				part.Reset()
			}
			for j, mask := range p.audience {
				if mask == 0 {
					continue
				}
				if audience != mask {
					flush()
					audience = mask
				}
				if mask&(1<<i) != 0 {
					part.WriteString(p.doc.texts[j])
				}
			}
			flush()
		}
		displays[i] = out
	}
	return true
}
