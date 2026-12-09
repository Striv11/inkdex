package index

import (
	"errors"
	"fmt"
	"hash/crc32"
	"math/rand"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sameResults(t *testing.T, a, b *Index, queries []string) {
	t.Helper()
	for _, q := range queries {
		if ha, hb := a.Search(q, 0), b.Search(q, 0); !reflect.DeepEqual(ha, hb) {
			t.Errorf("query %q: in-memory %v != decoded %v", q, ha, hb)
		}
	}
}

func TestSegmentRoundTripFixture(t *testing.T) {
	ix := phraseIndex()
	got, err := Decode(ix.Encode())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ix, got) {
		t.Fatalf("decoded index differs:\n%+v\n%+v", ix, got)
	}
	sameResults(t, ix, got, []string{"president", `"president united"`, "united -states", "a OR b"})
}

func TestSegmentRoundTripRandom(t *testing.T) {
	vocab := strings.Fields("alpha beta gamma delta the of and search index ranking über 東京 fox dog")
	for seed := int64(0); seed < 20; seed++ {
		rng := rand.New(rand.NewSource(seed))
		ix := New()
		for d := 0; d < rng.Intn(40); d++ {
			var w []string
			for i := 0; i < rng.Intn(60); i++ {
				w = append(w, vocab[rng.Intn(len(vocab))])
			}
			ix.Add(fmt.Sprintf("doc-%d.txt", d), strings.Join(w, " "))
		}
		got, err := Decode(ix.Encode())
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		sameResults(t, ix, got, []string{"alpha", "alpha beta", `"fox dog"`, `"the index"`, "gamma -delta", "東京 OR über"})
		if ix.NumDocs() != got.NumDocs() || ix.totalLen != got.totalLen {
			t.Fatalf("seed %d: stats differ", seed)
		}
	}
}

func TestSegmentEmpty(t *testing.T) {
	got, err := Decode(New().Encode())
	if err != nil || got.NumDocs() != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestSegmentCorruptionDetected(t *testing.T) {
	data := phraseIndex().Encode()
	for i := range data {
		bad := append([]byte(nil), data...)
		bad[i] ^= 0x40
		if _, err := Decode(bad); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("flip at byte %d: err = %v", i, err)
		}
	}
	for n := 0; n < len(data); n++ {
		if _, err := Decode(data[:n]); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("truncated to %d: err = %v", n, err)
		}
	}
	if _, err := Decode(nil); !errors.Is(err, ErrCorrupt) {
		t.Fatal("nil input accepted")
	}
}

func TestSegmentStructuralCorruptionWithValidChecksum(t *testing.T) {
	// Re-seal a malformed body with a correct checksum: the decoder must still
	// reject it rather than panic or allocate wildly.
	huge := append([]byte(segMagic), 0xff, 0xff, 0xff, 0xff, 0x0f) // numDocs = 2^32-1
	if _, err := Decode(seal(huge)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("err = %v", err)
	}
	trailing := append(New().Encode()[:len(segMagic)+2], 0x00) // docs=0, terms=0, junk
	if _, err := Decode(seal(trailing)); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("trailing junk: err = %v", err)
	}
}

func seal(body []byte) []byte {
	sum := crc32.ChecksumIEEE(body)
	return append(append([]byte(nil), body...), byte(sum>>24), byte(sum>>16), byte(sum>>8), byte(sum))
}

func TestWriteReadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "seg-0001.ink")
	ix := phraseIndex()
	if err := ix.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	got, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ix, got) {
		t.Fatal("file round trip differs")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "*.tmp*")); len(m) != 0 {
		t.Fatalf("temp files left behind: %v", m)
	}
}

func TestSegmentSmallerThanNaiveForDenseTerms(t *testing.T) {
	ix := New()
	ix.Add("a", strings.Repeat("word ", 1000))
	// 1000 positions with delta 1 each take one byte.
	if n := len(ix.Encode()); n > 1100 {
		t.Fatalf("segment is %d bytes; delta encoding not effective", n)
	}
}
