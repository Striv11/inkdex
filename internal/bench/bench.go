// Package bench generates a deterministic synthetic corpus and measures
// indexing throughput and query latency.
package bench

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"time"

	"github.com/Striv11/inkdex/internal/index"
)

// Config controls a benchmark run.
type Config struct {
	Docs     int   // documents to generate
	WordsPer int   // words per document
	Vocab    int   // distinct words
	Queries  int   // timed queries
	K        int   // top-k per query
	Seed     int64 // generator seed
}

// Defaults fills zero fields.
func (c *Config) Defaults() {
	if c.Docs == 0 {
		c.Docs = 100000
	}
	if c.WordsPer == 0 {
		c.WordsPer = 60
	}
	if c.Vocab == 0 {
		c.Vocab = 20000
	}
	if c.Queries == 0 {
		c.Queries = 2000
	}
	if c.K == 0 {
		c.K = 10
	}
}

// Generator produces documents whose word frequencies follow a Zipf law, so
// postings lists have the long-tailed shape of real text.
type Generator struct {
	r     *rand.Rand
	zipf  *rand.Zipf
	words []string
}

// NewGenerator returns a deterministic generator for the config.
func NewGenerator(c Config) *Generator {
	c.Defaults()
	r := rand.New(rand.NewSource(c.Seed))
	g := &Generator{r: r, zipf: rand.NewZipf(r, 1.1, 8, uint64(c.Vocab-1))}
	g.words = make([]string, c.Vocab)
	for i := range g.words {
		g.words[i] = word(i)
	}
	return g
}

// word maps a rank to a pronounceable, letters-only token (the analyzer
// would split digits), distinct for every rank.
func word(i int) string {
	const letters = "bcdfghklmnprstvz"
	var b strings.Builder
	b.WriteString("w")
	for n := i + 1; n > 0; n /= len(letters) {
		b.WriteByte(letters[n%len(letters)])
	}
	return b.String()
}

// Word returns the vocabulary word of the given rank (0 is the most common).
func (g *Generator) Word(rank int) string { return g.words[rank] }

// Doc returns the next document text.
func (g *Generator) Doc(words int) string {
	var b strings.Builder
	for i := 0; i < words; i++ {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(g.words[g.zipf.Uint64()])
	}
	return b.String()
}

// Query returns a query of one to three terms, a quoted two-word phrase
// every fifth time, mixing common and rare words.
func (g *Generator) Query() string {
	pick := func() string { return g.words[g.zipf.Uint64()] }
	switch n := g.r.Intn(10); {
	case n < 2:
		return pick()
	case n < 4:
		return fmt.Sprintf("%q", pick()+" "+pick())
	case n < 7:
		return pick() + " " + pick()
	default:
		return pick() + " " + pick() + " " + pick()
	}
}

// Result summarises a run.
type Result struct {
	Docs        int
	IndexTime   time.Duration
	DocsPerSec  float64
	Queries     int
	P50, P99    time.Duration
	Max         time.Duration
	QueriesPerS float64
}

// Percentile returns the p-th percentile (0..100, nearest rank) of sorted d.
func Percentile(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(p/100*float64(len(sorted))+0.999999999) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(sorted) {
		rank = len(sorted) - 1
	}
	return sorted[rank]
}

// Run builds an index from a generated corpus and times queries against it.
func Run(c Config) Result {
	c.Defaults()
	g := NewGenerator(c)
	texts := make([]string, c.Docs)
	for i := range texts { // generation is excluded from the timing
		texts[i] = g.Doc(c.WordsPer)
	}
	ix := index.New()
	start := time.Now()
	for i, t := range texts {
		ix.Add(fmt.Sprintf("doc-%d", i), t)
	}
	res := Result{Docs: c.Docs, IndexTime: time.Since(start)}
	res.DocsPerSec = float64(c.Docs) / res.IndexTime.Seconds()

	lat := make([]time.Duration, c.Queries)
	qs := make([]string, c.Queries)
	for i := range qs {
		qs[i] = g.Query()
	}
	begin := time.Now()
	for i, q := range qs {
		t := time.Now()
		ix.Search(q, c.K)
		lat[i] = time.Since(t)
	}
	total := time.Since(begin)
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	res.Queries = c.Queries
	res.P50, res.P99, res.Max = Percentile(lat, 50), Percentile(lat, 99), lat[len(lat)-1]
	res.QueriesPerS = float64(c.Queries) / total.Seconds()
	return res
}

// String formats the result for the CLI and README.
func (r Result) String() string {
	return fmt.Sprintf("indexed %d docs in %s (%.0f docs/s)\n%d queries: p50 %s  p99 %s  max %s  (%.0f q/s)",
		r.Docs, r.IndexTime.Round(time.Millisecond), r.DocsPerSec,
		r.Queries, r.P50.Round(time.Microsecond), r.P99.Round(time.Microsecond), r.Max.Round(time.Microsecond), r.QueriesPerS)
}
