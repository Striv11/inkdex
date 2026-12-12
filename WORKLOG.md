# Work log

Newest entries at the bottom. Each entry records what actually changed, what was learned, and what comes next.

## 2026-12-07 — Day 1
- Chose a Go full-text search engine (`inkdex`): new language and domain versus recent TypeScript/Rust projects.
- Built the analyzer (unicode tokenizer, stopwords, light stemmer; positions keep stopword gaps), an in-memory positional inverted index, Okapi BM25 ranking, and a `search` CLI over `.txt`/`.md` files.
- Tests include a hand-computed BM25 score; `check.sh` runs gofmt, go vet and `go test -race`.
- Learned: the simple S-stemmer yields `foxes` -> `foxe`; acceptable since it's applied consistently to documents and queries.
- Next: query parser with phrase queries (Day 2).

## 2026-12-08 — Day 2
- Added `internal/query`: parser for terms, `"phrases"`, `-exclusions` and `OR` (table-driven tests, unterminated-quote error).
- Index now has `SearchQuery`; phrases match via positional postings with offsets taken from analyzer positions, so stopword gaps are exact. Phrases are BM25-scored with phrase frequency; exclusions filter results. `Search(string)` parses leniently.
- Design call: implicit join stays OR (ranked) so Day 1 behavior is unchanged; `OR` is an explicit synonym. Compound tokens like `well-known` are treated as phrases.
- Next: on-disk segment format with checksum (Day 3).

## 2026-12-09 — Day 3
- Added the on-disk segment format (`internal/index/segment.go`): magic, doc table, sorted term dictionary, delta+varint postings and positions, CRC32 trailer; atomic `WriteFile` (temp + fsync + rename) and `ReadFile`.
- `Decode` validates everything (checksum, sorted terms, doc id bounds, counts vs. remaining bytes, trailing bytes) and wraps `ErrCorrupt`.
- Tests: fixture and seeded-random round trips (DeepEqual plus identical search results incl. phrases/exclusions), every single-byte flip and every truncation detected, malformed-but-correctly-checksummed bodies rejected, file round trip, delta-encoding size check.
- Learned: the CRC catches random damage, so structural checks need tests that re-seal a bad body; otherwise they go unexercised.
- Next: multi-segment writer with memory-threshold flush, tiered merge and atomic manifest (Day 4).

## 2026-12-10 — Day 4
- Refactored ranking into `searchSegments`, which computes N, average length and document frequency across all segments, so scores no longer depend on segment layout; `Index.SearchQuery` is now the one-segment case (Day 1-3 tests untouched and green).
- Added `Merge` (order-preserving concatenation with doc-id shift) and `Store` (`internal/index/store.go`): memory buffer, flush at a doc threshold, tiered merge of adjacent same-tier segments, MANIFEST replaced atomically, orphan cleanup on open, RWMutex for concurrent use.
- Tests: store results DeepEqual a single index (also with an unflushed tail), merge reduces segment count with identical results, merged postings equal a single index, tier policy bounds segment count, reopen persists, orphan/tmp cleanup, corrupt/missing segment rejected, race test.
- Learned: per-segment BM25 would silently change rankings after merges; global stats plus adjacent-only merges is what makes "identical before and after" hold exactly, even for float scores.
- Next: tombstone deletes/updates dropped on merge, and highlighted snippets (Day 5). The CLI does not use `Store` yet.

## 2026-12-11 — Day 5
- Deletes and updates via tombstones: `Store.Delete` / `Store.Update`. Segment deletions persist in the MANIFEST (`deleted` per segment), buffer deletions are dropped at flush, and `Merge` physically removes dead docs (remapping ids). `Update` commits the tombstone and the new segment in one manifest write.
- Dead documents are excluded from N, average length and document frequency, so results equal an index that never held them. Tests compare against a freshly built reference by (name, score), since doc ids shift once tombstones are dropped; also covered: reopen, merge cleanup, bad tombstone rejected, delete-everything-in-buffer, `Encode` skipping dead docs.
- New `internal/snippet` plus `analysis.AnalyzeSpans` (byte offsets): densest-window selection, phrase highlights across stopword gaps, no split highlights, unicode-safe; the CLI prints a snippet under each hit (`-snippets=false` to disable).
- Learned: ranking stats must ignore tombstones, otherwise merging would silently change scores (Lucene accepts that; I kept the "identical before/after" invariant instead).
- Next: Day 6, `inkdex serve` with a JSON `/search` API and web UI with highlights and an empty state. The server will need a place to get document text for snippets (store it alongside the index, or re-read files).

## 2026-12-12 — Day 6
- New `internal/server`: `/search?q=&k=` JSON API (400 on missing query or bad `k`, 405 on non-GET, unterminated quotes fall back to plain terms) and an embedded single-page UI with debounced search, an empty-state prompt, a no-results message and highlighted snippets.
- `inkdex serve [-addr] <dir>` builds the in-memory index and keeps file text in memory for snippets (the Day 5 open question: re-reading files on each query was not worth it at this scale).
- Highlights travel as `\x01`/`\x02` markers instead of HTML, and the UI builds DOM nodes with `textContent`; a test checks the UI avoids `innerHTML` and that a `<script>` in a document stays inert data.
- Tests use httptest for hits, phrases, exclusions, limits, error codes, UI states, plus an end-to-end test over `examples/corpus`; also smoke-tested the real binary with curl.
- Next: Day 7 — benchmarks on a generated 100k-doc corpus (index throughput, p50/p99 latency), record in README. The server still uses the in-memory `Index`, not `Store`; wiring `Store` in would need text storage.

## 2026-12-13 — Day 7
- New `internal/bench`: deterministic Zipf corpus generator, `Run` measuring index throughput and p50/p99/max query latency (nearest-rank percentiles), Go benchmarks, and `inkdex bench` CLI.
- Tests: percentile math, seeded determinism, every vocabulary word analyses to one distinct token (otherwise the corpus would silently differ from intent), Zipf skew, small end-to-end run, CLI output and bad flags.
- Result on 100k docs: ~39k docs/s indexing, p50 5.7ms, p99 110ms. The tail comes from queries with very common terms, since every posting is scored.
- Learned: the first vocabulary used digits, which the tokenizer splits; a test on analyzer output caught that class of bug.
- Plan complete. Added stretch items (WAND, serving from Store). Next: block-max WAND to cut the p99.
