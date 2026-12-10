package index

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/Striv11/inkdex/internal/query"
)

func randomDocs(n int, seed int64) [][2]string {
	r := rand.New(rand.NewSource(seed))
	words := []string{"alpha", "beta", "gamma", "delta", "the", "of", "search", "index", "merge", "segment", "ranking", "quick", "fox"}
	docs := make([][2]string, n)
	for i := range docs {
		text := ""
		for j, l := 0, 3+r.Intn(30); j < l; j++ {
			text += words[r.Intn(len(words))] + " "
		}
		docs[i] = [2]string{fmt.Sprintf("doc%03d", i), text}
	}
	return docs
}

var storeQueries = []string{"alpha", "alpha beta", `"quick fox"`, `"index of the"`, "search -merge", "gamma OR delta -alpha", "missing", `ranking "segment merge"`}

func openStore(t *testing.T, dir string, flush, factor int) *Store {
	t.Helper()
	s, err := Open(dir, Options{FlushDocs: flush, MergeFactor: factor})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStoreMatchesSingleIndex(t *testing.T) {
	docs := randomDocs(137, 1)
	ref := New()
	s := openStore(t, t.TempDir(), 10, 3)
	for _, d := range docs {
		ref.Add(d[0], d[1])
		if err := s.Add(d[0], d[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range storeQueries {
		if got, want := s.Search(q, 0), ref.Search(q, 0); !reflect.DeepEqual(got, want) {
			t.Fatalf("query %q (unflushed tail): got %v want %v", q, got, want)
		}
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	for _, q := range storeQueries {
		if got, want := s.Search(q, 5), ref.Search(q, 5); !reflect.DeepEqual(got, want) {
			t.Fatalf("query %q: got %v want %v", q, got, want)
		}
	}
}

func TestMergeReducesSegmentsWithoutChangingResults(t *testing.T) {
	docs := randomDocs(80, 2)
	// No automatic merging: factor larger than the number of flushes.
	dir := t.TempDir()
	s := openStore(t, dir, 10, 100)
	for _, d := range docs {
		s.Add(d[0], d[1])
	}
	if got := s.NumSegments(); got != 8 {
		t.Fatalf("segments = %d, want 8", got)
	}
	// Reopen with an aggressive policy and trigger the policy via one more flush.
	s2 := openStore(t, dir, 10, 2)
	s2.Add("extra", "alpha")
	s2.Flush()
	if got := s2.NumSegments(); got >= 8 {
		t.Fatalf("merge did not reduce segments: %d", got)
	}
	ref := New()
	for _, d := range docs {
		ref.Add(d[0], d[1])
	}
	ref.Add("extra", "alpha")
	for _, q := range storeQueries {
		if got, want := s2.Search(q, 0), ref.Search(q, 0); !reflect.DeepEqual(got, want) {
			t.Fatalf("after merge %q: got %v want %v", q, got, want)
		}
	}
}

func TestMergeIdenticalBeforeAfter(t *testing.T) {
	docs := randomDocs(60, 3)
	var segs []*Index
	ref := New()
	for i := 0; i < len(docs); i += 15 {
		seg := New()
		for _, d := range docs[i : i+15] {
			seg.Add(d[0], d[1])
			ref.Add(d[0], d[1])
		}
		segs = append(segs, seg)
	}
	merged := Merge(segs...)
	if !reflect.DeepEqual(merged.postings, ref.postings) || !reflect.DeepEqual(merged.names, ref.names) {
		t.Fatal("merged index differs from a single index")
	}
	for _, q := range storeQueries {
		if got, want := searchSegments(segs, mustParse(t, q), 0), merged.Search(q, 0); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: before %v after %v", q, got, want)
		}
	}
}

func TestTieredPolicyBoundsSegmentCount(t *testing.T) {
	s := openStore(t, t.TempDir(), 5, 3)
	for i := 0; i < 5*81; i++ {
		s.Add(fmt.Sprint("d", i), "word")
	}
	// 81 flushes with factor 3 collapse to a single tier-4 segment.
	if got := s.NumSegments(); got > 4 {
		t.Fatalf("segments = %d, want <= 4", got)
	}
	if s.NumDocs() != 405 {
		t.Fatalf("docs = %d", s.NumDocs())
	}
}

func TestStoreReopenPersists(t *testing.T) {
	dir := t.TempDir()
	docs := randomDocs(45, 4)
	s := openStore(t, dir, 10, 3)
	ref := New()
	for _, d := range docs {
		s.Add(d[0], d[1])
		ref.Add(d[0], d[1])
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	s2 := openStore(t, dir, 10, 3)
	for _, q := range storeQueries {
		if got, want := s2.Search(q, 0), ref.Search(q, 0); !reflect.DeepEqual(got, want) {
			t.Fatalf("%q after reopen: got %v want %v", q, got, want)
		}
	}
}

func TestUnflushedDocsLostButStoreConsistent(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 10, 3)
	for i := 0; i < 13; i++ {
		s.Add(fmt.Sprint("d", i), "word")
	}
	s2 := openStore(t, dir, 10, 3)
	if s2.NumDocs() != 10 {
		t.Fatalf("docs after reopen = %d, want 10 (3 unflushed lost)", s2.NumDocs())
	}
}

func TestOpenRemovesOrphans(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 2, 10)
	s.Add("a", "one")
	s.Add("b", "two")
	// Simulate a crash after writing a merged segment but before the manifest commit.
	orphans := []string{"seg-000099.inkseg", "seg-000007.inkseg.tmp123", manifestName + ".tmp456"}
	for _, o := range orphans {
		if err := os.WriteFile(filepath.Join(dir, o), []byte("junk"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s2 := openStore(t, dir, 2, 10)
	for _, o := range orphans {
		if _, err := os.Stat(filepath.Join(dir, o)); !os.IsNotExist(err) {
			t.Fatalf("orphan %s not removed", o)
		}
	}
	if s2.NumDocs() != 2 || s2.NumSegments() != 1 {
		t.Fatalf("state changed: docs=%d segs=%d", s2.NumDocs(), s2.NumSegments())
	}
}

func TestMergedInputFilesRemoved(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 2, 2)
	for i := 0; i < 8; i++ {
		s.Add(fmt.Sprint("d", i), "word")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "seg-*"))
	if len(files) != s.NumSegments() {
		t.Fatalf("%d files on disk for %d segments", len(files), s.NumSegments())
	}
}

func TestOpenRejectsMissingOrCorruptSegment(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 2, 10)
	s.Add("a", "one")
	s.Add("b", "two")
	files, _ := filepath.Glob(filepath.Join(dir, "seg-*"))
	if err := os.WriteFile(files[0], []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, Options{}); err == nil {
		t.Fatal("expected error for corrupt segment")
	}
	os.Remove(files[0])
	if _, err := Open(dir, Options{}); err == nil {
		t.Fatal("expected error for missing segment")
	}
}

func TestStoreConcurrent(t *testing.T) {
	s := openStore(t, t.TempDir(), 5, 2)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(2)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := s.Add(fmt.Sprintf("w%d-%d", w, i), "concurrent word"); err != nil {
					t.Error(err)
				}
			}
		}(w)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				s.Search("concurrent", 3)
			}
		}()
	}
	wg.Wait()
	if s.NumDocs() != 200 {
		t.Fatalf("docs = %d", s.NumDocs())
	}
}

func mustParse(t *testing.T, qs string) query.Query {
	t.Helper()
	q, err := query.Parse(qs)
	if err != nil {
		t.Fatal(err)
	}
	return q
}
