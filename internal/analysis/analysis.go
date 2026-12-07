// Package analysis turns raw text into normalized index terms.
package analysis

import (
	"strings"
	"unicode"
)

// Token is a normalized term with its ordinal position in the source text.
type Token struct {
	Term string
	Pos  int // position counted in tokens, stopwords included, so phrase gaps stay honest
}

var stopwords = map[string]struct{}{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be but by for if in into is it no not of on or such that the their then there these they this to was will with`) {
		stopwords[w] = struct{}{}
	}
}

// Analyze splits text on non-alphanumeric runes, lowercases, drops stopwords
// and applies a light suffix stemmer. Positions count every word, including
// removed stopwords, so later phrase queries can respect distances.
func Analyze(text string) []Token {
	var out []Token
	pos := 0
	words := strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, w := range words {
		w = strings.ToLower(w)
		p := pos
		pos++
		if _, stop := stopwords[w]; stop {
			continue
		}
		out = append(out, Token{Term: Stem(w), Pos: p})
	}
	return out
}

// Terms returns only the term strings of Analyze.
func Terms(text string) []string {
	toks := Analyze(text)
	out := make([]string, len(toks))
	for i, t := range toks {
		out[i] = t.Term
	}
	return out
}

// Stem strips common English inflectional suffixes (a conservative
// "S-stemmer" plus -ing/-ed), keeping at least a 3-letter stem.
func Stem(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 4 && strings.HasSuffix(w, "sses"):
		return w[:len(w)-2]
	case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
		w = w[:len(w)-1]
	}
	for _, suf := range []string{"ing", "ed"} {
		if len(w) >= len(suf)+3 && strings.HasSuffix(w, suf) {
			return w[:len(w)-len(suf)]
		}
	}
	return w
}
