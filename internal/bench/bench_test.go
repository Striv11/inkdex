package bench

import (
	"testing"
	"time"

	"github.com/Striv11/inkdex/internal/analysis"
	"github.com/Striv11/inkdex/internal/index"
)

func TestPercentile(t *testing.T) {
	var d []time.Duration
	for i := 1; i <= 100; i++ {
		d = append(d, time.Duration(i))
	}
	for p, want := range map[float64]time.Duration{0: 1, 50: 50, 99: 99, 100: 100} {
		if got := Percentile(d, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("empty input should give 0")
	}
}

func TestGeneratorDeterministic(t *testing.T) {
	a, b := NewGenerator(Config{Seed: 7, Vocab: 500}), NewGenerator(Config{Seed: 7, Vocab: 500})
	for i := 0; i < 20; i++ {
		if a.Doc(30) != b.Doc(30) || a.Query() != b.Query() {
			t.Fatal("same seed must give the same corpus")
		}
	}
	if NewGenerator(Config{Seed: 8, Vocab: 500}).Doc(30) == NewGenerator(Config{Seed: 7, Vocab: 500}).Doc(30) {
		t.Error("different seeds should differ")
	}
}

func TestWordsSurviveAnalysis(t *testing.T) {
	// Every vocabulary word must stay a single, distinct token after analysis,
	// otherwise the corpus statistics would not be what the generator intends.
	g := NewGenerator(Config{Vocab: 3000})
	seen := map[string]int{}
	for i := 0; i < 3000; i++ {
		toks := analysis.Analyze(g.Word(i))
		if len(toks) != 1 {
			t.Fatalf("word %q analyses to %d tokens", g.Word(i), len(toks))
		}
		if j, dup := seen[toks[0].Term]; dup {
			t.Fatalf("words %d and %d collide as %q", j, i, toks[0].Term)
		}
		seen[toks[0].Term] = i
	}
}

func TestZipfSkew(t *testing.T) {
	g := NewGenerator(Config{Vocab: 1000, Seed: 1})
	ix := index.New()
	for i := 0; i < 2000; i++ {
		ix.Add("d", g.Doc(40))
	}
	common := len(ix.Postings(analysis.Analyze(g.Word(0))[0].Term))
	rare := len(ix.Postings(analysis.Analyze(g.Word(900))[0].Term))
	if common < 10*rare+1 {
		t.Errorf("expected a skewed distribution, got common=%d rare=%d", common, rare)
	}
}

func TestRunSmall(t *testing.T) {
	r := Run(Config{Docs: 500, WordsPer: 30, Vocab: 300, Queries: 100, Seed: 3})
	if r.Docs != 500 || r.Queries != 100 {
		t.Fatalf("bad counts: %+v", r)
	}
	if r.DocsPerSec <= 0 || r.QueriesPerS <= 0 || r.P50 > r.P99 || r.P99 > r.Max {
		t.Errorf("inconsistent result: %+v", r)
	}
	if r.String() == "" {
		t.Error("empty report")
	}
}

func BenchmarkIndex(b *testing.B) {
	g := NewGenerator(Config{})
	texts := make([]string, 1000)
	for i := range texts {
		texts[i] = g.Doc(60)
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		ix := index.New()
		for i, t := range texts {
			ix.Add(string(rune('a'+i%26)), t)
		}
	}
	b.ReportMetric(float64(b.N*len(texts))/b.Elapsed().Seconds(), "docs/s")
}

func BenchmarkSearch(b *testing.B) {
	c := Config{Docs: 20000}
	c.Defaults()
	g := NewGenerator(c)
	ix := index.New()
	for i := 0; i < c.Docs; i++ {
		ix.Add("d", g.Doc(c.WordsPer))
	}
	qs := make([]string, 256)
	for i := range qs {
		qs[i] = g.Query()
	}
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		ix.Search(qs[n%len(qs)], 10)
	}
}
