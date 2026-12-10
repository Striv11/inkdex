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

// Span is a Token together with the byte range [Start, End) of the source word.
type Span struct {
	Token
	Start, End int
}

// Analyze splits text on non-alphanumeric runes, lowercases, drops stopwords
// and applies a light suffix stemmer. Positions count every word, including
// removed stopwords, so later phrase queries can respect distances.
func Analyze(text string) []Token {
	spans := AnalyzeSpans(text)
	out := make([]Token, len(spans))
	for i, sp := range spans {
		out[i] = sp.Token
	}
	return out
}

// AnalyzeSpans is Analyze that also reports where each kept token sits in text,
// which is what snippet highlighting needs.
func AnalyzeSpans(text string) []Span {
	var out []Span
	pos := 0
	start := -1
	emit := func(end int) {
		w := strings.ToLower(text[start:end])
		p := pos
		pos++
		if _, stop := stopwords[w]; !stop {
			out = append(out, Span{Token{Term: Stem(w), Pos: p}, start, end})
		}
		start = -1
	}
	for i, r := range text {
		word := unicode.IsLetter(r) || unicode.IsDigit(r)
		switch {
		case word && start < 0:
			start = i
		case !word && start >= 0:
			emit(i)
		}
	}
	if start >= 0 {
		emit(len(text))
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
