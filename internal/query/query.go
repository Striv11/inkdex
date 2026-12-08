// Package query parses the inkdex query language.
//
// Syntax:
//
//	a b        optional terms, ranked together (a doc needs at least one)
//	a OR b     explicit spelling of the same thing; OR is case-sensitive
//	"a b"      phrase: terms must appear adjacent, in order (stopword gaps count)
//	-c  -"a b" exclusion: documents matching c are dropped
//
// A query must contain at least one positive clause; a query made only of
// exclusions matches nothing.
package query

import (
	"errors"
	"strings"
	"unicode"
)

// Query is a parsed query.
type Query struct {
	Should  []Clause // scored clauses; a doc must match at least one
	MustNot []Clause // a doc matching any of these is excluded
}

// Clause is a single term or phrase, as raw (unanalyzed) text.
type Clause struct {
	Text   string
	Phrase bool
}

// ErrUnterminated is returned for a phrase with no closing quote.
var ErrUnterminated = errors.New("query: unterminated quote")

// Parse parses s. Empty input yields an empty Query and no error.
func Parse(s string) (Query, error) {
	var q Query
	rs := []rune(s)
	i := 0
	for i < len(rs) {
		if unicode.IsSpace(rs[i]) {
			i++
			continue
		}
		neg := false
		if rs[i] == '-' && i+1 < len(rs) && !unicode.IsSpace(rs[i+1]) {
			neg = true
			i++
		}
		var c Clause
		if rs[i] == '"' {
			end := i + 1
			for end < len(rs) && rs[end] != '"' {
				end++
			}
			if end >= len(rs) {
				return Query{}, ErrUnterminated
			}
			c = Clause{Text: string(rs[i+1 : end]), Phrase: true}
			i = end + 1
		} else {
			start := i
			for i < len(rs) && !unicode.IsSpace(rs[i]) && rs[i] != '"' {
				i++
			}
			word := string(rs[start:i])
			if word == "OR" && !neg {
				continue
			}
			c = Clause{Text: word}
		}
		if strings.TrimFunc(c.Text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) == "" {
			continue // punctuation only: nothing to match
		}
		if neg {
			q.MustNot = append(q.MustNot, c)
		} else {
			q.Should = append(q.Should, c)
		}
	}
	return q, nil
}
