// Package server exposes an index over HTTP: a JSON search API and a
// single-page UI.
package server

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/Striv11/inkdex/internal/index"
	"github.com/Striv11/inkdex/internal/query"
	"github.com/Striv11/inkdex/internal/snippet"
)

//go:embed ui.html
var uiHTML []byte

// Highlight markers wrapped around matches in the "snippet" field. They are
// control characters so clients can split on them and never need to trust the
// text as HTML.
const (
	MarkStart = "\x01"
	MarkEnd   = "\x02"
)

// Hit is one search result in the JSON response.
type Hit struct {
	Name    string  `json:"name"`
	Score   float64 `json:"score"`
	Snippet string  `json:"snippet,omitempty"`
}

// Response is the body of /search.
type Response struct {
	Query string `json:"query"`
	Docs  int    `json:"docs"`
	Hits  []Hit  `json:"hits"`
}

// Handler serves the UI at / and the API at /search?q=...&k=N. texts maps
// document name to its text, used for snippets.
func Handler(ix *index.Index, texts map[string]string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		qs := strings.TrimSpace(r.URL.Query().Get("q"))
		if qs == "" {
			http.Error(w, `missing query parameter "q"`, http.StatusBadRequest)
			return
		}
		k := 10
		if v := r.URL.Query().Get("k"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 100 {
				http.Error(w, `"k" must be an integer from 1 to 100`, http.StatusBadRequest)
				return
			}
			k = n
		}
		q, err := query.Parse(qs)
		if err != nil { // unterminated quote: plain terms, like the CLI
			q, _ = query.Parse(strings.ReplaceAll(qs, `"`, " "))
		}
		resp := Response{Query: qs, Docs: ix.NumDocs(), Hits: []Hit{}}
		for _, h := range ix.SearchQuery(q, k) {
			resp.Hits = append(resp.Hits, Hit{
				Name:  h.Name,
				Score: h.Score,
				Snippet: snippet.Make(texts[h.Name], q,
					snippet.Options{Pre: MarkStart, Post: MarkEnd}),
			})
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(uiHTML)
	})
	return mux
}
