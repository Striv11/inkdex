# Work log

Newest entries at the bottom. Each entry records what actually changed, what was learned, and what comes next.

## 2026-12-07 — Day 1
- Chose a Go full-text search engine (`inkdex`): new language and domain versus recent TypeScript/Rust projects.
- Built the analyzer (unicode tokenizer, stopwords, light stemmer; positions keep stopword gaps), an in-memory positional inverted index, Okapi BM25 ranking, and a `search` CLI over `.txt`/`.md` files.
- Tests include a hand-computed BM25 score; `check.sh` runs gofmt, go vet and `go test -race`.
- Learned: the simple S-stemmer yields `foxes` -> `foxe`; acceptable since it's applied consistently to documents and queries.
- Next: query parser with phrase queries (Day 2).
