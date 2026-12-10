package main

import (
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
