package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Striv11/inkdex/internal/index"
)

func newTestServer() http.Handler {
	ix := index.New()
	texts := map[string]string{
		"a.txt": "the president of the united states <script>spoke</script>",
		"b.txt": "go gophers love go",
	}
	for n, t := range texts {
		ix.Add(n, t)
	}
	return Handler(ix, texts)
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	return rec
}

func search(t *testing.T, h http.Handler, q string) Response {
	t.Helper()
	rec := get(h, "/search?q="+url.QueryEscape(q))
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("status %d type %q body %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	var r Response
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSearchJSON(t *testing.T) {
	r := search(t, newTestServer(), "go")
	if r.Docs != 2 || len(r.Hits) != 1 || r.Hits[0].Name != "b.txt" || r.Hits[0].Score <= 0 {
		t.Fatalf("bad response %+v", r)
	}
	if want := MarkStart + "go" + MarkEnd + " gophers love " + MarkStart + "go" + MarkEnd; r.Hits[0].Snippet != want {
		t.Fatalf("snippet %q want %q", r.Hits[0].Snippet, want)
	}
}

func TestPhraseAndExclusion(t *testing.T) {
	h := newTestServer()
	r := search(t, h, `"president of the united"`)
	if len(r.Hits) != 1 || !strings.Contains(r.Hits[0].Snippet, MarkStart+"president of the united"+MarkEnd) {
		t.Fatalf("%+v", r)
	}
	if r := search(t, h, "president go -gophers"); len(r.Hits) != 1 || r.Hits[0].Name != "a.txt" {
		t.Fatalf("%+v", r)
	}
	// Unterminated quote falls back to plain terms.
	if r := search(t, h, `"gophers`); len(r.Hits) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestNoHitsIsEmptyArray(t *testing.T) {
	rec := get(newTestServer(), "/search?q=zzzz")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"hits":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestLimitK(t *testing.T) {
	if r := search(t, newTestServer(), "go president"); len(r.Hits) != 2 {
		t.Fatalf("%+v", r)
	}
	rec := get(newTestServer(), "/search?q=go+president&k=1")
	var r Response
	json.Unmarshal(rec.Body.Bytes(), &r)
	if len(r.Hits) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestBadRequests(t *testing.T) {
	h := newTestServer()
	for _, target := range []string{"/search", "/search?q=%20", "/search?q=go&k=0", "/search?q=go&k=x", "/search?q=go&k=1000"} {
		if rec := get(h, target); rec.Code != 400 {
			t.Errorf("%s: status %d", target, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/search?q=go", nil))
	if rec.Code != 405 {
		t.Errorf("POST status %d", rec.Code)
	}
	if rec := get(h, "/nope"); rec.Code != 404 {
		t.Errorf("/nope status %d", rec.Code)
	}
}

func TestUI(t *testing.T) {
	rec := get(newTestServer(), "/")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("status %d", rec.Code)
	}
	// Empty state and no-results message, and no innerHTML (XSS-safe rendering).
	for _, want := range []string{"Type a query to search.", "No results for"} {
		if !strings.Contains(body, want) {
			t.Errorf("UI missing %q", want)
		}
	}
	if strings.Contains(body, "innerHTML") {
		t.Error("UI must not use innerHTML")
	}
}
