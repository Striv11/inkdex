package index

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type nameScore struct {
	Name  string
	Score float64
}

// view strips doc ids, which legitimately change when tombstones are dropped.
func view(h []Hit) []nameScore {
	out := make([]nameScore, len(h))
	for i, x := range h {
		out[i] = nameScore{x.Name, x.Score}
	}
	return out
}

// reference builds a plain index of docs minus the dropped names, replacing
// updated names by their new text at the end.
func reference(docs [][2]string, drop map[string]bool) *Index {
	ref := New()
	for _, d := range docs {
		if !drop[d[0]] {
			ref.Add(d[0], d[1])
		}
	}
	return ref
}

func checkAgainst(t *testing.T, label string, s *Store, ref *Index) {
	t.Helper()
	for _, q := range storeQueries {
		if got, want := view(s.Search(q, 0)), view(ref.Search(q, 0)); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: query %q:\n got %v\nwant %v", label, q, got, want)
		}
	}
	if s.NumDocs() != ref.NumDocs() {
		t.Fatalf("%s: NumDocs = %d, want %d", label, s.NumDocs(), ref.NumDocs())
	}
}

func TestDeleteHonouredAndStatsExact(t *testing.T) {
	docs := randomDocs(60, 7)
	dir := t.TempDir()
	s := openStore(t, dir, 10, 100) // 6 segments, no merging
	for _, d := range docs {
		s.Add(d[0], d[1])
	}
	s.Flush()
	s.Add("tail1", "alpha beta quick fox")
	extra := [2]string{"tail1", "alpha beta quick fox"}
	docs = append(docs, extra)

	drop := map[string]bool{}
	for _, name := range []string{"doc003", "doc017", "doc042", "tail1"} { // segments and buffer
		n, err := s.Delete(name)
		if err != nil || n != 1 {
			t.Fatalf("Delete(%s) = %d, %v", name, n, err)
		}
		drop[name] = true
	}
	checkAgainst(t, "after delete", s, reference(docs, drop))

	if n, err := s.Delete("nope"); err != nil || n != 0 {
		t.Fatalf("Delete(missing) = %d, %v", n, err)
	}
	if n, _ := s.Delete("doc003"); n != 0 {
		t.Fatalf("double delete removed %d", n)
	}

	// Tombstones survive a reopen.
	s2 := openStore(t, dir, 10, 100)
	checkAgainst(t, "after reopen", s2, reference(docs[:60], map[string]bool{"doc003": true, "doc017": true, "doc042": true}))
}

func TestDeleteDropsDocsOnMerge(t *testing.T) {
	docs := randomDocs(40, 8)
	dir := t.TempDir()
	s := openStore(t, dir, 10, 100)
	for _, d := range docs {
		s.Add(d[0], d[1])
	}
	drop := map[string]bool{}
	for i := 0; i < 40; i += 3 {
		s.Delete(docs[i][0])
		drop[docs[i][0]] = true
	}
	if !manifestHasTombstones(t, dir) {
		t.Fatal("manifest should record tombstones")
	}
	// Aggressive policy: merging must physically drop dead docs and keep results.
	s2 := openStore(t, dir, 10, 2)
	s2.Add("trigger", "zzz")
	s2.Flush()
	docs = append(docs, [2]string{"trigger", "zzz"})
	checkAgainst(t, "after merge", s2, reference(docs, drop))
	if manifestHasTombstones(t, dir) {
		t.Fatal("tombstones should be gone once all segments merged")
	}
	total := 0
	for _, g := range s2.segs {
		total += g.NumDocs()
	}
	if total != s2.NumDocs() {
		t.Fatalf("segments still hold %d docs, live %d", total, s2.NumDocs())
	}
	// And the merged index is byte-for-byte a clean index of the survivors.
	merged := Merge(s2.segs...)
	if !reflect.DeepEqual(merged.postings, reference(docs, drop).postings) {
		t.Fatal("merged postings differ from a clean index")
	}
}

func manifestHasTombstones(t *testing.T, dir string) bool {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return len(m.Deleted) > 0
}

func TestUpdateReplacesDocument(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 3, 100)
	s.Add("a", "apple banana")
	s.Add("b", "banana cherry")
	s.Add("c", "cherry date")
	s.Add("d", "elder fig") // buffer
	if got := view(s.Search("apple", 0)); len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("setup: %v", got)
	}
	if err := s.Update("a", "grape melon"); err != nil { // in a segment
		t.Fatal(err)
	}
	if err := s.Update("d", "kiwi"); err != nil { // in the buffer
		t.Fatal(err)
	}
	if err := s.Update("new", "plum"); err != nil { // absent: acts as Add
		t.Fatal(err)
	}
	for q, want := range map[string]string{"apple": "", "grape": "a", "elder": "", "kiwi": "d", "plum": "new"} {
		got := s.Search(q, 0)
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].Name != want) {
			t.Fatalf("Search(%q) = %v, want %q", q, got, want)
		}
	}
	if s.NumDocs() != 5 {
		t.Fatalf("NumDocs = %d, want 5", s.NumDocs())
	}
	// The segment-side update was committed atomically: reopen without Flush.
	s2 := openStore(t, dir, 3, 100)
	if got := s2.Search("apple", 0); len(got) != 0 {
		t.Fatalf("old version resurrected: %v", got)
	}
	if got := s2.Search("grape", 0); len(got) != 1 {
		t.Fatalf("new version lost: %v", got)
	}
}

func TestDeleteAllBufferedLeavesNoSegment(t *testing.T) {
	s := openStore(t, t.TempDir(), 10, 4)
	s.Add("x", "hello world")
	s.Delete("x")
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	if s.NumSegments() != 0 || s.NumDocs() != 0 {
		t.Fatalf("segments=%d docs=%d", s.NumSegments(), s.NumDocs())
	}
	if got := s.Search("hello", 0); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestBadTombstoneRejected(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 2, 100)
	s.Add("a", "one")
	s.Add("b", "two")
	data, _ := os.ReadFile(filepath.Join(dir, manifestName))
	var m manifest
	json.Unmarshal(data, &m)
	m.Deleted = map[string][]int{m.Segments[0]: {5}}
	data, _ = json.Marshal(m)
	os.WriteFile(filepath.Join(dir, manifestName), data, 0o644)
	if _, err := Open(dir, Options{}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v, want ErrCorrupt", err)
	}
}

func TestEncodeSkipsTombstones(t *testing.T) {
	ix := New()
	ix.Add("a", "alpha")
	ix.Add("b", "beta")
	ix.markDead(0)
	back, err := Decode(ix.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if back.NumDocs() != 1 || back.Name(0) != "b" || len(back.Search("alpha", 0)) != 0 {
		t.Fatalf("decoded %d docs", back.NumDocs())
	}
}
