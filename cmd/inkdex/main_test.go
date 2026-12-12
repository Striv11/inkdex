package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/Striv11/inkdex/internal/server"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearchCLI(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("rust and go are languages"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.md"), []byte("go go go gophers"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.bin"), []byte("go"), 0o644)
	outf, _ := os.Create(filepath.Join(t.TempDir(), "out"))
	if err := run([]string{"search", dir, "go"}, outf); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(outf.Name())
	s := string(b)
	if !strings.Contains(s, "2 docs indexed, 2 hits") || strings.Index(s, "b.md") > strings.Index(s, "a.txt") {
		t.Fatalf("bad output:\n%s", s)
	}
}

func TestUsage(t *testing.T) {
	if err := run(nil, os.Stdout); err == nil {
		t.Fatal("expected usage error")
	}
}

func TestSearchCLISnippets(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("the president of the united states\nspoke"), 0o644)
	run1 := func(args ...string) string {
		outf, _ := os.Create(filepath.Join(t.TempDir(), "out"))
		if err := run(append([]string{"search"}, args...), outf); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(outf.Name())
		return string(b)
	}
	if got := run1(dir, `"president of the united"`); !strings.Contains(got, "the [president of the united] states spoke") {
		t.Fatalf("missing snippet:\n%s", got)
	}
	if got := run1("-snippets=false", dir, "president"); strings.Contains(got, "[president]") {
		t.Fatalf("snippet shown despite flag:\n%s", got)
	}
}

func TestServeUsageAndEndToEnd(t *testing.T) {
	if err := run([]string{"serve"}, os.Stdout); err == nil {
		t.Fatal("expected usage error without dir")
	}
	ix, texts, err := buildIndex("../../examples/corpus")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server.Handler(ix, texts))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/search?q=ranking+documents")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r server.Response
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if len(r.Hits) == 0 || r.Hits[0].Name != "search.txt" {
		t.Fatalf("unexpected hits %+v", r)
	}
}

func TestBenchCLI(t *testing.T) {
	outf, _ := os.Create(filepath.Join(t.TempDir(), "out"))
	if err := run([]string{"bench", "-docs", "200", "-queries", "20"}, outf); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(outf.Name())
	if !strings.Contains(string(b), "indexed 200 docs") || !strings.Contains(string(b), "p99") {
		t.Fatalf("bad output:\n%s", b)
	}
	if run([]string{"bench", "-docs", "0"}, outf) == nil {
		t.Fatal("expected error for -docs 0")
	}
}
