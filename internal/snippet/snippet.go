// Package snippet builds short highlighted excerpts of a document for a query.
//
// Matching uses the same analyzer as the index, so a snippet highlights exactly
// what made the document match: terms compare by stem ("jumping" highlights
// for "jumped") and phrases keep their stopword gaps. Excluded (-x) clauses are
// never highlighted.
package snippet

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Striv11/inkdex/internal/analysis"
	"github.com/Striv11/inkdex/internal/query"
)

// Options controls snippet rendering. The zero value is usable.
type Options struct {
	Width int    // approximate window size in bytes of source text; default 160
	Pre   string // inserted before each highlight; default "["
	Post  string // inserted after each highlight; default "]"
}

func (o *Options) defaults() {
	if o.Width <= 0 {
		o.Width = 160
	}
	if o.Pre == "" && o.Post == "" {
		o.Pre, o.Post = "[", "]"
	}
}

const ellipsis = "…"

type rng struct{ start, end int }

// Matches returns the byte ranges of text matched by q's positive clauses,
// sorted and non-overlapping. A phrase match is one range from its first to
// its last word.
func Matches(text string, q query.Query) [][2]int {
	spans := analysis.AnalyzeSpans(text)
	byPos := make(map[int]int, len(spans)) // token position -> index in spans
	for i, sp := range spans {
		byPos[sp.Pos] = i
	}
	var found []rng
	for _, c := range q.Should {
		toks := analysis.Analyze(c.Text)
		switch len(toks) {
		case 0:
		case 1:
			for _, sp := range spans {
				if sp.Term == toks[0].Term {
					found = append(found, rng{sp.Start, sp.End})
				}
			}
		default: // phrase, or a compound word such as "well-known"
			for _, sp := range spans {
				if sp.Term != toks[0].Term {
					continue
				}
				last, ok := sp, true
				for _, t := range toks[1:] {
					j, has := byPos[sp.Pos+t.Pos-toks[0].Pos]
					if !has || spans[j].Term != t.Term {
						ok = false
						break
					}
					last = spans[j]
				}
				if ok {
					found = append(found, rng{sp.Start, last.End})
				}
			}
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].start != found[j].start {
			return found[i].start < found[j].start
		}
		return found[i].end > found[j].end
	})
	var out [][2]int
	for _, r := range found {
		if n := len(out); n > 0 && r.start < out[n-1][1] { // overlap: extend
			if r.end > out[n-1][1] {
				out[n-1][1] = r.end
			}
			continue
		}
		out = append(out, [2]int{r.start, r.end})
	}
	return out
}

// Make returns an excerpt of text of about opt.Width bytes that contains as
// many query matches as fit, with each match wrapped in opt.Pre/opt.Post.
// Whitespace is collapsed and "…" marks truncation. If nothing matches, the
// start of the document is returned unhighlighted.
func Make(text string, q query.Query, opt Options) string {
	opt.defaults()
	ms := Matches(text, q)

	ws := 0
	if len(ms) > 0 {
		// Choose the window that covers the most matches; ties go to the earliest.
		best, bestN := 0, -1
		for i, m := range ms {
			start := max(0, m[0]-opt.Width/4)
			n := 0
			for _, o := range ms[i:] {
				if o[1] > start+opt.Width {
					break
				}
				n++
			}
			if n > bestN {
				best, bestN = start, n
			}
		}
		ws = best
	}
	we := min(len(text), ws+opt.Width)
	ws = snapStart(text, ws)
	we = snapEnd(text, we)
	// Never cut a highlight in half: widen the window to contain any match it touches.
	for _, m := range ms {
		if m[0] < we && m[1] > we {
			we = m[1]
		}
		if m[0] < ws && m[1] > ws {
			ws = m[0]
		}
	}

	var b strings.Builder
	if ws > 0 {
		b.WriteString(ellipsis)
	}
	cur := ws
	for _, m := range ms {
		if m[1] <= ws || m[0] >= we {
			continue
		}
		b.WriteString(collapse(text[cur:m[0]]))
		b.WriteString(opt.Pre)
		b.WriteString(collapse(text[m[0]:m[1]]))
		b.WriteString(opt.Post)
		cur = m[1]
	}
	b.WriteString(collapse(text[cur:we]))
	if we < len(text) {
		b.WriteString(ellipsis)
	}
	return strings.TrimSpace(b.String())
}

// snapStart moves i back to the start of a word (at most 15 bytes), or to a
// rune boundary if the word is longer.
func snapStart(s string, i int) int {
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	for steps := 0; i > 0 && steps < 15; steps++ {
		r, size := utf8.DecodeLastRuneInString(s[:i])
		if unicode.IsSpace(r) {
			return i
		}
		i -= size
	}
	return i
}

// snapEnd moves i forward to the end of a word (at most 15 bytes).
func snapEnd(s string, i int) int {
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	for steps := 0; i < len(s) && steps < 15; steps++ {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			return i
		}
		i += size
	}
	return i
}

// collapse folds every whitespace run to one space so snippets stay on a line.
func collapse(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}
