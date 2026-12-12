# inkdex

> A full-text search engine in Go: inverted index, BM25 ranking, phrase queries, on-disk segments with merging, and a web UI.

![CI](https://github.com/Striv11/inkdex/actions/workflows/ci.yml/badge.svg)

## Problem
Grepping a growing pile of notes or docs gets slow and returns matches in no useful order. People need ranked, typo-tolerant-ish, instant search over their own files without running Elasticsearch.

## Motivation
Build the core of a search engine from scratch with only the standard library: text analysis, positional postings, Okapi BM25, a segment-based on-disk format with background merging (the Lucene design), and an HTTP API plus small web UI.

## Architecture
```
files -> analysis (tokenize, stopwords, stem) -> in-memory segment (postings + positions)
      -> flush -> immutable on-disk segment -> merge policy -> fewer, larger segments
query -> parse (terms, "phrases", -not) -> per-segment postings -> BM25 -> top-k heap -> HTTP/CLI
```
Invariants: postings are sorted by doc id; positions count stopwords so phrase distances stay correct; segments are immutable once written.

Packages: `internal/bench` (corpus generator and benchmark), `internal/analysis` (tokenizer, stemmer, token spans), `internal/query` (query parser), `internal/index` (index, phrase matching, BM25, segments), `internal/snippet` (highlighted excerpts), `internal/server` (HTTP API and web UI), `cmd/inkdex` (CLI).

## Setup
Requires Go 1.22+.
```
bash check.sh                      # format, vet, race-enabled tests
go run ./cmd/inkdex search examples/corpus "ranking documents"
```

## Demo
Status: **complete; CLI, web UI and benchmark work** (in-memory index, BM25, highlighted snippets):
```
$ go run ./cmd/inkdex search examples/corpus "ranking documents"
3 docs indexed, 1 hits
 1. search.txt                               2.171
      Inverted indexes map terms to the [documents] containing them. BM25 [ranks] [documents] by term frequency and rarity.
```
`-snippets=false` turns the excerpt off.

Web UI and API: `go run ./cmd/inkdex serve [-addr 127.0.0.1:8080] examples/corpus`, then open http://127.0.0.1:8080/.

## Benchmarks
`go run ./cmd/inkdex bench [-docs 100000] [-queries 2000] [-seed 1]` generates a deterministic Zipf-distributed corpus (60 words per doc, 20k-word vocabulary), indexes it in memory and times a mix of 1-3 term queries and quoted phrases (top 10). `go test -bench . ./internal/bench` has the Go benchmarks.

Sample run, 100k docs, 2 vCPU CI-class Linux machine (single-threaded, in-memory `Index`):
```
indexed 100000 docs in 2.554s (39153 docs/s)
2000 queries: p50 5.672ms  p99 110.369ms  max 183.633ms  (74 q/s)
```
The p99 is dominated by queries containing the most frequent words, whose postings cover most of the corpus; every matching doc is scored, so cost is linear in postings length. Block-max WAND (see PLAN.md stretch) targets exactly this. Numbers vary by machine.

## Query syntax
| Query | Meaning |
|-------|---------|
| `a b` / `a OR b` | ranked; a doc needs at least one term |
| `"a b"` | exact phrase, adjacent and in order; stopword gaps count (`"president united"` does not match "president of the united") |
| `-c`, `-"a b"` | exclude docs matching the term/phrase |

Phrases are scored like terms using their phrase frequency. An unterminated quote falls back to plain terms.

## Segment format
`Index.Encode/Decode` and `WriteFile/ReadFile` (see `internal/index/segment.go`): magic `INKSEG01`, doc table (name, length), terms sorted with delta+varint postings and positions, and a trailing CRC32. `WriteFile` writes a temp file, fsyncs and renames. `Decode` rejects bad magic, checksum mismatches, truncation and structurally invalid data (wrapping `ErrCorrupt`) without panicking or over-allocating.

## Segments, flush and merge
`index.Open(dir, Options{FlushDocs, MergeFactor})` returns a `Store`: an in-memory buffer plus immutable segment files (`seg-NNNNNN.inkseg`) listed in a `MANIFEST` (JSON, replaced via temp file + fsync + rename + directory fsync). The buffer flushes to a new segment at `FlushDocs` documents; a tiered policy then merges any `MergeFactor` adjacent segments of the same size tier. Only adjacent segments merge, so global doc order (and tie-breaking) never changes. Search uses global statistics (doc count, average length, document frequency) across segments, so ranking is identical before and after a merge and identical to one big index. Crash safety: new segment files are written before the manifest commit and old ones deleted after; `Open` removes any file the manifest does not reference. Unflushed documents are not durable until `Flush`.

## Deletes, updates and snippets
`Store.Delete(name)` and `Store.Update(name, text)` use tombstones. A deleted document in a segment is recorded in the manifest (`deleted`: segment file -> doc ids), so segments stay immutable; deletions in the unflushed buffer are simply dropped at flush. Tombstoned documents are invisible to matching **and** to ranking statistics (doc count, average length, document frequency), so scores equal those of an index that never held them. Merging physically drops them and removes their manifest entries. `Update` commits the old version's tombstone and the new version's segment in one manifest write, so a crash leaves the old or the new document, never neither. Names are keys: deleting removes every live document with that name.

`snippet.Make(text, query, Options{Width, Pre, Post})` cuts the window (about `Width` bytes, default 160) holding the most matches, wraps each in `Pre`/`Post` (default `[` `]`), collapses whitespace and marks truncation with `…`. It reuses the analyzer's token spans, so stemmed terms and stopword-gapped phrases highlight exactly as they match; excluded clauses are not highlighted. The index does not store text, so the caller supplies it (the CLI keeps file contents in memory).

## HTTP API and web UI
`inkdex serve <dir>` indexes the `.txt`/`.md` files once at startup (re-read files to refresh by restarting) and serves:
- `GET /search?q=<query>&k=<1..100, default 10>` -> `{"query", "docs", "hits":[{"name","score","snippet"}]}`. Same query syntax as the CLI. Missing `q` or a bad `k` returns 400. `hits` is always an array.
- `GET /` -> a single-page UI with search-as-you-type, an empty-state prompt and a no-results message.

Snippet matches are wrapped in the control characters `\u0001` and `\u0002` rather than HTML, so the UI builds `<mark>` nodes via the DOM and document text is never interpreted as markup. The server binds to localhost by default and has no authentication.

## Design decisions & trade-offs
- Segments are decoded fully into memory on open; a lazily-read term dictionary is a possible later optimization.
- Light suffix stemmer instead of full Porter: predictable, easy to test, occasional odd stems (`foxes` -> `foxe`) that are consistent between index and query time.
- Stopword positions are preserved to make phrase queries exact.
- BM25 with k1=1.2, b=0.75; IDF uses the non-negative `ln(1 + ...)` variant.

## Roadmap
See [PLAN.md](PLAN.md).
- [x] Analyzer, in-memory index, BM25, CLI
- [x] Query parser and phrase queries
- [x] On-disk segment format
- [x] Multi-segment store, flush, tiered merge, atomic manifest
- [x] Deletes, updates, snippets
- [x] HTTP API and web UI
- [x] Benchmarks and docs

## License
MIT. See [LICENSE](LICENSE).
