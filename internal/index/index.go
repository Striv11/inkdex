// Package index implements an in-memory positional inverted index with BM25 ranking.
package index

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Striv11/inkdex/internal/analysis"
	"github.com/Striv11/inkdex/internal/query"
)

// Posting records one term's occurrences in one document.
type Posting struct {
	Doc       int
	Positions []int
}

// Index is an in-memory inverted index. It is not safe for concurrent writes.
type Index struct {
	postings map[string][]Posting // postings lists sorted by Doc
	docLen   []int
	names    []string
	totalLen int // total length of live documents

	dead   map[int]bool     // tombstoned doc ids; never serialized (see Store)
	byName map[string][]int // lazily built name -> doc ids
}

// New returns an empty index.
func New() *Index { return &Index{postings: map[string][]Posting{}} }

// NumDocs reports the number of documents, including tombstoned ones.
func (ix *Index) NumDocs() int { return len(ix.names) }

// NumLive reports the number of documents that are not tombstoned.
func (ix *Index) NumLive() int { return len(ix.names) - len(ix.dead) }

// markDead tombstones a document. It reports whether the doc was live.
// Dead documents are invisible to search and to ranking statistics, so results
// are exactly those of an index that never contained them.
func (ix *Index) markDead(doc int) bool {
	if ix.dead[doc] {
		return false
	}
	if ix.dead == nil {
		ix.dead = map[int]bool{}
	}
	ix.dead[doc] = true
	ix.totalLen -= ix.docLen[doc]
	return true
}

// unmarkDead reverses markDead.
func (ix *Index) unmarkDead(doc int) {
	if ix.dead[doc] {
		delete(ix.dead, doc)
		ix.totalLen += ix.docLen[doc]
	}
}

// liveDocs returns the live doc ids carrying name.
func (ix *Index) liveDocs(name string) []int {
	if ix.byName == nil {
		ix.byName = make(map[string][]int, len(ix.names))
		for d, n := range ix.names {
			ix.byName[n] = append(ix.byName[n], d)
		}
	}
	var out []int
	for _, d := range ix.byName[name] {
		if !ix.dead[d] {
			out = append(out, d)
		}
	}
	return out
}

// Name returns the external name of a document.
func (ix *Index) Name(doc int) string { return ix.names[doc] }

// Add indexes text under name and returns its document id.
func (ix *Index) Add(name, text string) int {
	doc := len(ix.names)
	toks := analysis.Analyze(text)
	byTerm := map[string][]int{}
	for _, t := range toks {
		byTerm[t.Term] = append(byTerm[t.Term], t.Pos)
	}
	for term, pos := range byTerm {
		ix.postings[term] = append(ix.postings[term], Posting{Doc: doc, Positions: pos})
	}
	ix.names = append(ix.names, name)
	if ix.byName != nil {
		ix.byName[name] = append(ix.byName[name], doc)
	}
	ix.docLen = append(ix.docLen, len(toks))
	ix.totalLen += len(toks)
	return doc
}

// Postings returns the postings list for an already-analyzed term.
func (ix *Index) Postings(term string) []Posting { return ix.postings[term] }

// Hit is a ranked search result.
type Hit struct {
	Doc   int
	Name  string
	Score float64
}

// BM25 parameters.
const (
	k1 = 1.2
	b  = 0.75
)

// Search runs a query string (see package query) and returns the top k hits
// (all if k <= 0). A malformed query, such as an unterminated quote, is
// retried with the quotes dropped; use SearchQuery to get the parse error.
func (ix *Index) Search(qs string, k int) []Hit {
	q, err := query.Parse(qs)
	if err != nil {
		q, _ = query.Parse(strings.ReplaceAll(qs, `"`, " "))
	}
	return ix.SearchQuery(q, k)
}

// SearchQuery ranks documents matching at least one Should clause by Okapi
// BM25, skipping documents matched by any MustNot clause. A phrase is scored
// like a term whose frequency is its number of exact occurrences. Ties break
// by lower doc id.
func (ix *Index) SearchQuery(q query.Query, k int) []Hit {
	return searchSegments([]*Index{ix}, q, k)
}

// searchSegments ranks across segments as if they were one index: document
// count, average length and document frequencies are global, so scores do not
// depend on how documents are split into segments. Doc ids in hits are global:
// the segment's base offset (sum of earlier segments' sizes) plus the local id.
func searchSegments(segs []*Index, q query.Query, k int) []Hit {
	var n, totalLen float64
	for _, s := range segs {
		n += float64(s.NumLive())
		totalLen += float64(s.totalLen)
	}
	if n == 0 {
		return nil
	}
	avg := totalLen / n
	if avg == 0 {
		avg = 1
	}

	// Distinct scoring clauses, keyed by their analyzed form.
	type scoring struct {
		c      query.Clause
		perSeg []map[int]int
		df     int
	}
	var clauses []*scoring
	seen := map[string]bool{}
	for _, c := range q.Should {
		key := fmt.Sprintf("%t:%s", c.Phrase, strings.Join(analysis.Terms(c.Text), " "))
		if seen[key] {
			continue
		}
		seen[key] = true
		clauses = append(clauses, &scoring{c: c, perSeg: make([]map[int]int, len(segs))})
	}

	scores := make([]map[int]float64, len(segs))
	excluded := make([]map[int]bool, len(segs))
	for i, s := range segs {
		scores[i] = map[int]float64{}
		excluded[i] = map[int]bool{}
		for _, c := range q.MustNot {
			for d := range s.matches(c) {
				excluded[i][d] = true
			}
		}
		for _, sc := range clauses {
			m := s.matches(sc.c)
			sc.perSeg[i] = m
			sc.df += len(m)
		}
	}
	for _, sc := range clauses {
		if sc.df == 0 {
			continue
		}
		df := float64(sc.df)
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		for i, s := range segs {
			for d, freq := range sc.perSeg[i] {
				tf := float64(freq)
				norm := tf * (k1 + 1) / (tf + k1*(1-b+b*float64(s.docLen[d])/avg))
				scores[i][d] += idf * norm
			}
		}
	}

	var hits []Hit
	base := 0
	for i, s := range segs {
		for d, sc := range scores[i] {
			if excluded[i][d] {
				continue
			}
			hits = append(hits, Hit{Doc: base + d, Name: s.names[d], Score: sc})
		}
		base += len(s.names)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Doc < hits[j].Doc
	})
	if k > 0 && len(hits) > k {
		hits = hits[:k]
	}
	return hits
}

// matches returns doc -> frequency for a clause. A plain clause that analyzes
// to several terms (e.g. "well-known") is treated as a phrase.
func (ix *Index) matches(c query.Clause) map[int]int {
	out := ix.rawMatches(c)
	for d := range ix.dead {
		delete(out, d)
	}
	return out
}

func (ix *Index) rawMatches(c query.Clause) map[int]int {
	toks := analysis.Analyze(c.Text)
	out := map[int]int{}
	switch len(toks) {
	case 0:
		return out
	case 1:
		for _, p := range ix.postings[toks[0].Term] {
			out[p.Doc] = len(p.Positions)
		}
		return out
	}
	return ix.phrase(toks)
}

// phrase finds documents where toks occur at their relative offsets
// (stopword gaps preserved by the analyzer's positions).
func (ix *Index) phrase(toks []analysis.Token) map[int]int {
	lists := make([][]Posting, len(toks))
	for i, t := range toks {
		lists[i] = ix.postings[t.Term]
		if len(lists[i]) == 0 {
			return nil
		}
	}
	out := map[int]int{}
	for _, p0 := range lists[0] {
		others := make([][]int, len(toks))
		ok := true
		for i := 1; i < len(toks) && ok; i++ {
			j := sort.Search(len(lists[i]), func(x int) bool { return lists[i][x].Doc >= p0.Doc })
			if j == len(lists[i]) || lists[i][j].Doc != p0.Doc {
				ok = false
				break
			}
			others[i] = lists[i][j].Positions
		}
		if !ok {
			continue
		}
		count := 0
		for _, start := range p0.Positions {
			good := true
			for i := 1; i < len(toks); i++ {
				want := start + toks[i].Pos - toks[0].Pos
				if x := sort.SearchInts(others[i], want); x == len(others[i]) || others[i][x] != want {
					good = false
					break
				}
			}
			if good {
				count++
			}
		}
		if count > 0 {
			out[p0.Doc] = count
		}
	}
	return out
}
