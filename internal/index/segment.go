package index

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// On-disk segment layout (all integers are unsigned varints unless noted):
//
//	magic    "INKSEG01"                      (8 bytes)
//	numDocs
//	numDocs x { len(name), name, docLen }
//	numTerms
//	numTerms x {                             (terms sorted ascending)
//	    len(term), term, df,
//	    df x { docDelta, freq, freq x posDelta }
//	}
//	crc32    IEEE checksum of all preceding bytes (4 bytes, big endian)
//
// Doc ids and positions are delta-encoded: the first doc id and first position
// are stored as-is, later ones as the gap from their predecessor.
const segMagic = "INKSEG01"

// ErrCorrupt is returned (wrapped) when a segment fails validation.
var ErrCorrupt = errors.New("index: corrupt segment")

// Encode serializes the index as an immutable segment.
// Tombstoned documents are not written.
func (ix *Index) Encode() []byte {
	if len(ix.dead) > 0 {
		return Merge(ix).Encode()
	}
	var buf bytes.Buffer
	buf.WriteString(segMagic)
	putUvarint(&buf, uint64(len(ix.names)))
	for i, n := range ix.names {
		putUvarint(&buf, uint64(len(n)))
		buf.WriteString(n)
		putUvarint(&buf, uint64(ix.docLen[i]))
	}
	terms := make([]string, 0, len(ix.postings))
	for t := range ix.postings {
		terms = append(terms, t)
	}
	sort.Strings(terms)
	putUvarint(&buf, uint64(len(terms)))
	for _, t := range terms {
		pl := ix.postings[t]
		putUvarint(&buf, uint64(len(t)))
		buf.WriteString(t)
		putUvarint(&buf, uint64(len(pl)))
		prevDoc := 0
		for _, p := range pl {
			putUvarint(&buf, uint64(p.Doc-prevDoc))
			prevDoc = p.Doc
			putUvarint(&buf, uint64(len(p.Positions)))
			prevPos := 0
			for _, pos := range p.Positions {
				putUvarint(&buf, uint64(pos-prevPos))
				prevPos = pos
			}
		}
	}
	var sum [4]byte
	binary.BigEndian.PutUint32(sum[:], crc32.ChecksumIEEE(buf.Bytes()))
	buf.Write(sum[:])
	return buf.Bytes()
}

// WriteTo writes the encoded segment to w.
func (ix *Index) WriteTo(w io.Writer) (int64, error) {
	n, err := w.Write(ix.Encode())
	return int64(n), err
}

// WriteFile writes the segment to path atomically (temp file, fsync, rename),
// so a crash never leaves a partial segment under the final name.
func (ix *Index) WriteFile(path string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(ix.Encode()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ReadFile loads a segment written by WriteFile.
func ReadFile(path string) (*Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Decode(data)
}

// Decode parses a segment. Any truncation, bit flip or structural
// inconsistency yields an error wrapping ErrCorrupt.
func Decode(data []byte) (*Index, error) {
	if len(data) < len(segMagic)+4 || string(data[:len(segMagic)]) != segMagic {
		return nil, fmt.Errorf("%w: bad magic or too short", ErrCorrupt)
	}
	body, tail := data[:len(data)-4], data[len(data)-4:]
	if crc32.ChecksumIEEE(body) != binary.BigEndian.Uint32(tail) {
		return nil, fmt.Errorf("%w: checksum mismatch", ErrCorrupt)
	}
	r := &reader{b: body[len(segMagic):]}
	ix := New()
	nd := r.count(2) // each doc takes at least 2 bytes
	for i := 0; i < nd && r.err == nil; i++ {
		name := string(r.bytes())
		dl := r.int()
		ix.names = append(ix.names, name)
		ix.docLen = append(ix.docLen, dl)
		ix.totalLen += dl
	}
	nt := r.count(3)
	prevTerm := ""
	for i := 0; i < nt && r.err == nil; i++ {
		term := string(r.bytes())
		if i > 0 && term <= prevTerm {
			r.fail("terms not strictly sorted")
			break
		}
		prevTerm = term
		df := r.count(2)
		pl := make([]Posting, 0, df)
		doc := 0
		for j := 0; j < df && r.err == nil; j++ {
			doc += r.int()
			if doc >= nd || (j > 0 && doc == pl[j-1].Doc) {
				r.fail("bad doc id in postings")
				break
			}
			freq := r.count(1)
			pos := make([]int, 0, freq)
			p := 0
			for k := 0; k < freq && r.err == nil; k++ {
				p += r.int()
				pos = append(pos, p)
			}
			pl = append(pl, Posting{Doc: doc, Positions: pos})
		}
		ix.postings[term] = pl
	}
	if r.err == nil && len(r.b) != 0 {
		r.fail("trailing bytes")
	}
	if r.err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, r.err)
	}
	return ix, nil
}

func putUvarint(buf *bytes.Buffer, v uint64) {
	var tmp [binary.MaxVarintLen64]byte
	buf.Write(tmp[:binary.PutUvarint(tmp[:], v)])
}

// reader is a sticky-error cursor over a byte slice.
type reader struct {
	b   []byte
	err error
}

func (r *reader) fail(msg string) {
	if r.err == nil {
		r.err = errors.New(msg)
	}
}

func (r *reader) uvarint() uint64 {
	if r.err != nil {
		return 0
	}
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		r.fail("truncated or overlong varint")
		return 0
	}
	r.b = r.b[n:]
	return v
}

func (r *reader) int() int {
	v := r.uvarint()
	if v > 1<<31 {
		r.fail("value out of range")
		return 0
	}
	return int(v)
}

// count reads an element count, rejecting counts that cannot fit in the
// remaining bytes (minBytes per element) to avoid huge allocations.
func (r *reader) count(minBytes int) int {
	n := r.int()
	if r.err == nil && n*minBytes > len(r.b) {
		r.fail("count exceeds remaining data")
		return 0
	}
	return n
}

func (r *reader) bytes() []byte {
	n := r.int()
	if r.err != nil {
		return nil
	}
	if n > len(r.b) {
		r.fail("string exceeds remaining data")
		return nil
	}
	s := r.b[:n]
	r.b = r.b[n:]
	return s
}
