package index

import (
	"math"
	"testing"
)

func build() *Index {
	ix := New()
	ix.Add("a", "the cat sat on the mat")
	ix.Add("b", "the dog chased the cat and the cat ran")
	ix.Add("c", "dogs and birds")
	return ix
}

func TestSearchRanksByTermFrequency(t *testing.T) {
	hits := build().Search("cat", 0)
	if len(hits) != 2 || hits[0].Name != "b" || hits[1].Name != "a" {
		t.Fatalf("unexpected hits %+v", hits)
	}
}

func TestSearchStemmedMultiTerm(t *testing.T) {
	hits := build().Search("dogs cat", 0)
	if len(hits) != 3 || hits[0].Name != "b" {
		t.Fatalf("unexpected hits %+v", hits)
	}
}

func TestSearchTopKAndEmpty(t *testing.T) {
	ix := build()
	if got := ix.Search("cat", 1); len(got) != 1 {
		t.Fatalf("top-k failed: %+v", got)
	}
	if got := ix.Search("zebra", 0); len(got) != 0 {
		t.Fatalf("expected no hits: %+v", got)
	}
	if got := New().Search("x", 0); got != nil {
		t.Fatalf("empty index: %+v", got)
	}
}

func TestBM25KnownValue(t *testing.T) {
	ix := New()
	ix.Add("d0", "apple banana")
	ix.Add("d1", "cherry")
	hits := ix.Search("apple", 0)
	// n=2, df=1, idf=ln(1+1.5/1.5)=ln2; tf=1, len=2, avg=1.5
	idf := math.Log(2)
	want := idf * (1 * 2.2) / (1 + 1.2*(0.25+0.75*2/1.5))
	if len(hits) != 1 || math.Abs(hits[0].Score-want) > 1e-12 {
		t.Fatalf("score %v want %v", hits, want)
	}
}

func TestPositions(t *testing.T) {
	ix := New()
	ix.Add("x", "go is fun and go is fast")
	p := ix.Postings("go")
	if len(p) != 1 || len(p[0].Positions) != 2 || p[0].Positions[1] != 4 {
		t.Fatalf("positions %+v", p)
	}
}

func phraseIndex() *Index {
	ix := New()
	ix.Add("adj", "the quick brown fox")
	ix.Add("swap", "brown quick fox")
	ix.Add("gap", "quick red brown fox")
	ix.Add("stop", "the president of the united states")
	ix.Add("nostop", "president united states")
	return ix
}

func names(hits []Hit) []string {
	var out []string
	for _, h := range hits {
		out = append(out, h.Name)
	}
	return out
}

func TestPhraseRequiresAdjacencyAndOrder(t *testing.T) {
	got := names(phraseIndex().Search(`"quick brown"`, 0))
	if len(got) != 1 || got[0] != "adj" {
		t.Fatalf("got %v", got)
	}
}

func TestPhraseRespectsStopwordGaps(t *testing.T) {
	// "president of the united" has two stopwords between; the phrase
	// "president united" must not match "the president of the united states".
	got := names(phraseIndex().Search(`"president united"`, 0))
	if len(got) != 1 || got[0] != "nostop" {
		t.Fatalf("got %v", got)
	}
	// Same stopword gap in the query matches the same gap in the document.
	got = names(phraseIndex().Search(`"president of the united"`, 0))
	if len(got) != 1 || got[0] != "stop" {
		t.Fatalf("got %v", got)
	}
}

func TestExclusion(t *testing.T) {
	got := names(phraseIndex().Search(`fox -red`, 0))
	if len(got) != 2 || got[0] == "gap" || got[1] == "gap" {
		t.Fatalf("got %v", got)
	}
	if hits := phraseIndex().Search(`-fox`, 0); len(hits) != 0 {
		t.Fatalf("exclusion-only query matched %v", hits)
	}
	got = names(phraseIndex().Search(`fox -"quick brown"`, 0))
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestPhraseFrequencyBoostsScore(t *testing.T) {
	ix := New()
	ix.Add("once", "red fox here and other words")
	ix.Add("twice", "red fox and red fox again")
	hits := ix.Search(`"red fox"`, 0)
	if len(hits) != 2 || hits[0].Name != "twice" {
		t.Fatalf("got %+v", hits)
	}
}

func TestUnterminatedQuoteIsLenient(t *testing.T) {
	if hits := phraseIndex().Search(`"quick brown`, 0); len(hits) == 0 {
		t.Fatal("expected fallback to plain terms")
	}
}
