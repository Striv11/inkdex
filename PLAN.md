# Plan

Seven-day arc. Every milestone has acceptance criteria that can be checked by a test or a command.

| Day | Milestone | Acceptance criteria | Status |
|-----|-----------|---------------------|--------|
| 1 | Analyzer, in-memory positional index, BM25, CLI | `go test` covers tokenizer, stemmer, a hand-computed BM25 score, top-k and empty cases; `inkdex search <dir> <q>` ranks files; `bash check.sh` passes | [x] |
| 2 | Query language and phrase queries | Parser handles `a b`, `"a b"`, `-c`, `a OR b`; phrase matches use positions (stopword gaps correct); table-driven parser tests and phrase tests incl. adjacency across stopwords | [x] |
| 3 | On-disk segment format | Write/read a segment (term dictionary, delta+varint postings, positions, doc table) with a checksum; round-trip property test equals the in-memory index results; corrupted file returns an error | [x] |
| 4 | Multi-segment index, flush and merge | Writer flushes at a memory threshold; tiered merge policy reduces segment count; search results identical before and after merge (test); crash-safe manifest via atomic rename | [x] |
| 5 | Deletes, updates, snippets | Delete/update by doc key via tombstones honoured in search and dropped on merge; highlighted snippets returned for hits; tests for each | [x] |
| 6 | HTTP API and web UI | `inkdex serve <dir>` exposes `/search?q=` JSON and a single-page UI with highlights; httptest-based tests; an empty-state message in the UI | [x] |
| 7 | Benchmarks, polish, docs | `go test -bench` on a generated 100k-doc corpus reports index throughput and p50/p99 query latency, recorded in README; final README with demo output | [x] |

## Stretch
- Fuzzy matching via edit-distance automaton over the term dictionary.
- Block-max WAND for faster top-k (benchmark p99 is dominated by common-term queries).
- Serve from `Store` (needs document text storage) so the server persists the index.
