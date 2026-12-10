package index

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Striv11/inkdex/internal/query"
)

// Merge concatenates segments, in order, into one, dropping tombstoned
// documents. Surviving documents keep their relative order, and ids shift by
// the number of live documents in earlier segments, so tie-breaking is
// unchanged by merging adjacent segments.
func Merge(segs ...*Index) *Index {
	out := New()
	for _, s := range segs {
		remap := make([]int, len(s.names))
		for d, name := range s.names {
			if s.dead[d] {
				remap[d] = -1
				continue
			}
			remap[d] = len(out.names)
			out.names = append(out.names, name)
			out.docLen = append(out.docLen, s.docLen[d])
			out.totalLen += s.docLen[d]
		}
		for term, ps := range s.postings {
			dst := out.postings[term]
			for _, p := range ps {
				if nd := remap[p.Doc]; nd >= 0 {
					dst = append(dst, Posting{Doc: nd, Positions: p.Positions})
				}
			}
			if len(dst) > 0 {
				out.postings[term] = dst
			}
		}
	}
	return out
}

// Options configures a Store.
type Options struct {
	// FlushDocs flushes the in-memory buffer to a new segment once it holds
	// this many documents. Default 1000.
	FlushDocs int
	// MergeFactor is how many same-tier adjacent segments trigger a merge.
	// Default 4; values below 2 are treated as 2.
	MergeFactor int
}

func (o *Options) defaults() {
	if o.FlushDocs <= 0 {
		o.FlushDocs = 1000
	}
	if o.MergeFactor < 2 {
		o.MergeFactor = 4
	}
}

const manifestName = "MANIFEST"

type manifest struct {
	Version  int      `json:"version"`
	NextID   int      `json:"next_id"`
	Segments []string `json:"segments"` // oldest first
	// Deleted lists tombstoned doc ids per segment file (sorted). Segments are
	// immutable, so deletions live here and are dropped when segments merge.
	Deleted map[string][]int `json:"deleted,omitempty"`
}

// Store is a directory-backed index made of immutable segments plus an
// in-memory buffer. The MANIFEST file lists the live segments; it is replaced
// atomically, so a crash at any point leaves either the old or the new set of
// segments, never a mixture. Safe for concurrent use.
type Store struct {
	mu   sync.RWMutex
	dir  string
	opt  Options
	man  manifest
	segs []*Index // parallel to man.Segments
	buf  *Index
}

// Open opens (or creates) a store in dir. Segment files not referenced by the
// manifest (leftovers of an interrupted flush or merge) are removed.
func Open(dir string, opt Options) (*Store, error) {
	opt.defaults()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, opt: opt, buf: New()}
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.man = manifest{Version: 1}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, &s.man); err != nil {
			return nil, fmt.Errorf("index: bad manifest: %w", err)
		}
	}
	live := map[string]bool{manifestName: true}
	for _, name := range s.man.Segments {
		seg, err := ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("index: segment %s: %w", name, err)
		}
		for _, d := range s.man.Deleted[name] {
			if d < 0 || d >= seg.NumDocs() {
				return nil, fmt.Errorf("index: manifest: segment %s: %w: tombstone %d out of range", name, ErrCorrupt, d)
			}
			seg.markDead(d)
		}
		s.segs = append(s.segs, seg)
		live[name] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !live[e.Name()] && (strings.HasPrefix(e.Name(), "seg-") || strings.HasPrefix(e.Name(), manifestName+".tmp")) {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	return s, nil
}

// Add indexes a document, flushing and merging when thresholds are reached.
// The document is searchable immediately but only durable after Flush (or an
// automatic flush).
func (s *Store) Add(name, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf.Add(name, text)
	if s.buf.NumDocs() >= s.opt.FlushDocs {
		return s.flushLocked()
	}
	return nil
}

// Flush writes the buffered documents to a new segment and runs the merge policy.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flushLocked()
}

// NumSegments reports the number of on-disk segments.
func (s *Store) NumSegments() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.segs)
}

// NumDocs reports all live documents, including unflushed ones.
func (s *Store) NumDocs() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := s.buf.NumLive()
	for _, g := range s.segs {
		n += g.NumLive()
	}
	return n
}

// Delete removes every live document named name and reports how many there
// were. Deleting a document in a segment is durable on return (the tombstone
// is committed with the manifest); deleting an unflushed one is as durable as
// the Add it cancels.
func (s *Store) Delete(name string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, undo := s.deleteLocked(name)
	if err := s.commitTombstones(undo); err != nil {
		return 0, err
	}
	return n, nil
}

// Update replaces the document named name (or adds it if absent). The old
// version's tombstone and the new version's segment reach disk in a single
// manifest commit, so a crash never leaves both or neither.
func (s *Store) Update(name, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, undo := s.deleteLocked(name)
	s.buf.Add(name, text)
	if len(undo) > 0 || s.buf.NumDocs() >= s.opt.FlushDocs {
		if err := s.flushLocked(); err != nil {
			for _, u := range undo {
				u.seg.unmarkDead(u.doc)
			}
			return err
		}
	}
	return nil
}

type tombstone struct {
	seg *Index
	doc int
}

// deleteLocked tombstones live docs named name, returning the count and the
// ones that live in on-disk segments (which need a manifest commit).
func (s *Store) deleteLocked(name string) (int, []tombstone) {
	n := 0
	var undo []tombstone
	for _, g := range s.segs {
		for _, d := range g.liveDocs(name) {
			g.markDead(d)
			undo = append(undo, tombstone{g, d})
			n++
		}
	}
	for _, d := range s.buf.liveDocs(name) {
		s.buf.markDead(d)
		n++
	}
	return n, undo
}

func (s *Store) commitTombstones(undo []tombstone) error {
	if len(undo) == 0 {
		return nil
	}
	if err := s.commit(s.man); err != nil {
		for _, u := range undo {
			u.seg.unmarkDead(u.doc)
		}
		return err
	}
	return nil
}

// Search parses qs leniently (like Index.Search) and ranks across all segments.
func (s *Store) Search(qs string, k int) []Hit {
	q, err := query.Parse(qs)
	if err != nil {
		q, _ = query.Parse(strings.ReplaceAll(qs, `"`, " "))
	}
	return s.SearchQuery(q, k)
}

// SearchQuery ranks across all segments and the buffer with global statistics.
func (s *Store) SearchQuery(q query.Query, k int) []Hit {
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := append(append([]*Index{}, s.segs...), s.buf)
	return searchSegments(all, q, k)
}

func (s *Store) flushLocked() error {
	if s.buf.NumLive() == 0 {
		s.buf = New() // nothing live: drop any buffered tombstoned docs
		return nil
	}
	if len(s.buf.dead) > 0 {
		s.buf = Merge(s.buf) // flush only live documents
	}
	name := fmt.Sprintf("seg-%06d.inkseg", s.man.NextID)
	if err := s.buf.WriteFile(filepath.Join(s.dir, name)); err != nil {
		return err
	}
	next := s.man
	next.NextID++
	next.Segments = append(append([]string{}, s.man.Segments...), name)
	if err := s.commit(next); err != nil {
		os.Remove(filepath.Join(s.dir, name))
		return err
	}
	s.segs = append(s.segs, s.buf)
	s.buf = New()
	return s.mergeLocked()
}

// tier groups segments by size: tier t holds segments of fewer than
// FlushDocs*MergeFactor^t documents (so merging MergeFactor tier-t segments
// yields roughly one tier-(t+1) segment).
func (s *Store) tier(docs int) int {
	t, limit := 0, s.opt.FlushDocs
	for docs > limit {
		t++
		limit *= s.opt.MergeFactor
	}
	return t
}

// mergeLocked is a tiered policy: whenever MergeFactor adjacent segments share
// a tier, they are merged into one. Only adjacent runs are merged to keep
// document order (and hence tie-breaking) stable. Repeats until no run remains.
func (s *Store) mergeLocked() error {
	for {
		start, end := s.findRun()
		if start < 0 {
			return nil
		}
		merged := Merge(s.segs[start:end]...)
		name := fmt.Sprintf("seg-%06d.inkseg", s.man.NextID)
		if err := merged.WriteFile(filepath.Join(s.dir, name)); err != nil {
			return err
		}
		removed := append([]string{}, s.man.Segments[start:end]...)
		next := s.man
		next.NextID++
		next.Segments = append(append(append([]string{}, s.man.Segments[:start]...), name), s.man.Segments[end:]...)
		if err := s.commit(next); err != nil {
			os.Remove(filepath.Join(s.dir, name))
			return err
		}
		for _, o := range removed {
			os.Remove(filepath.Join(s.dir, o))
		}
		s.segs = append(append(append([]*Index{}, s.segs[:start]...), merged), s.segs[end:]...)
	}
}

// findRun returns the first run of MergeFactor adjacent same-tier segments as
// [start,end), or -1 if there is none.
func (s *Store) findRun() (int, int) {
	f := s.opt.MergeFactor
	for i := 0; i+f <= len(s.segs); i++ {
		t := s.tier(s.segs[i].NumDocs())
		ok := true
		for j := i + 1; j < i+f; j++ {
			if s.tier(s.segs[j].NumDocs()) != t {
				ok = false
				break
			}
		}
		if ok {
			return i, i + f
		}
	}
	return -1, -1
}

// commit atomically replaces the manifest (temp file, fsync, rename, fsync of
// the directory) and, on success, adopts it as the current state.
func (s *Store) commit(m manifest) error {
	// Tombstones are derived from the in-memory segments, so every commit
	// persists all current deletions and forgets those of segments that left.
	m.Deleted = nil
	keep := map[string]bool{}
	for _, n := range m.Segments {
		keep[n] = true
	}
	for i, n := range s.man.Segments {
		if g := s.segs[i]; keep[n] && len(g.dead) > 0 {
			ids := make([]int, 0, len(g.dead))
			for d := range g.dead {
				ids = append(ids, d)
			}
			sort.Ints(ids)
			if m.Deleted == nil {
				m.Deleted = map[string][]int{}
			}
			m.Deleted[n] = ids
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, manifestName+".tmp*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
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
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, manifestName)); err != nil {
		return err
	}
	if d, err := os.Open(s.dir); err == nil {
		d.Sync()
		d.Close()
	}
	s.man = m
	return nil
}
