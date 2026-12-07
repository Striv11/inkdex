// Package index implements an in-memory positional inverted index with BM25 ranking.
package index

import (
	"math"
	"sort"

	"github.com/Striv11/inkdex/internal/analysis"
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
	totalLen int
}

// New returns an empty index.
func New() *Index { return &Index{postings: map[string][]Posting{}} }

// NumDocs reports the number of indexed documents.
func (ix *Index) NumDocs() int { return len(ix.names) }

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

// Search ranks documents containing at least one query term by Okapi BM25
// and returns the top k (all if k <= 0). Ties break by lower doc id.
func (ix *Index) Search(query string, k int) []Hit {
	n := float64(len(ix.names))
	if n == 0 {
		return nil
	}
	avg := float64(ix.totalLen) / n
	if avg == 0 {
		avg = 1
	}
	scores := map[int]float64{}
	seen := map[string]bool{}
	for _, term := range analysis.Terms(query) {
		if seen[term] {
			continue
		}
		seen[term] = true
		plist := ix.postings[term]
		df := float64(len(plist))
		idf := math.Log(1 + (n-df+0.5)/(df+0.5))
		for _, p := range plist {
			tf := float64(len(p.Positions))
			norm := tf * (k1 + 1) / (tf + k1*(1-b+b*float64(ix.docLen[p.Doc])/avg))
			scores[p.Doc] += idf * norm
		}
	}
	hits := make([]Hit, 0, len(scores))
	for d, s := range scores {
		hits = append(hits, Hit{Doc: d, Name: ix.names[d], Score: s})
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
