// Package store persists the knowledge graph: a compressed snapshot plus an
// append-only journal for cheap incremental updates between snapshots.
//
// Format (all little-endian, versioned):
//
//	snapshot: "CSSNAP1\n" + gob(gzip(dump))
//	journal:  "CSJL01\n" + repeated [uvarint len][gob(Op)]
package store

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/codesage/codesage/internal/graph"
	"github.com/codesage/codesage/internal/symtab"
)

const (
	snapshotMagic = "CSSNAP1\n"
	journalMagic  = "CSJL01\n"
	formatVersion = 1
)

// Op is one append-only mutation.
type Op struct {
	Type   string           `json:"type"` // "symbol" | "file"
	Symbol *symtab.Symbol   `json:"symbol,omitempty"`
	File   *symtab.FileInfo `json:"file,omitempty"`
}

// Op types.
const (
	OpSymbol = "symbol"
	OpFile   = "file"
)

// Store owns the snapshot and journal files inside a directory.
type Store struct {
	dir      string
	snapPath string
	jrnlPath string
	mu       sync.Mutex
}

// Open creates the store directory if needed and returns a Store.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("store: create dir: %w", err)
	}
	return &Store{
		dir:      dir,
		snapPath: filepath.Join(dir, "graph.snapshot"),
		jrnlPath: filepath.Join(dir, "graph.journal"),
	}, nil
}

// Dir returns the storage directory.
func (s *Store) Dir() string { return s.dir }

// Paths returns the snapshot and journal paths (for CLI display).
func (s *Store) Paths() (snapshot, journal string) { return s.snapPath, s.jrnlPath }

// SaveSnapshot atomically writes the graph snapshot (temp file + rename).
func (s *Store) SaveSnapshot(g *graph.Graph) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	enc := gob.NewEncoder(gz)
	if err := enc.Encode(formatVersion); err != nil {
		return fmt.Errorf("store: encode version: %w", err)
	}
	if err := enc.Encode(g.Marshal()); err != nil {
		return fmt.Errorf("store: encode graph: %w", err)
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("store: gzip: %w", err)
	}

	tmp := s.snapPath + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("store: open temp: %w", err)
	}
	if _, err := f.WriteString(snapshotMagic); err != nil {
		f.Close()
		return fmt.Errorf("store: write magic: %w", err)
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Close()
		return fmt.Errorf("store: write snapshot: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("store: sync snapshot: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("store: close snapshot: %w", err)
	}
	if err := os.Rename(tmp, s.snapPath); err != nil {
		return fmt.Errorf("store: commit snapshot: %w", err)
	}
	return nil
}

// LoadSnapshot reads the snapshot, returning nil (no error) when it does not
// exist yet.
func (s *Store) LoadSnapshot() (*graph.Graph, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.Open(s.snapPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: open snapshot: %w", err)
	}
	defer f.Close()

	br := bufio.NewReader(f)
	magic := make([]byte, len(snapshotMagic))
	if _, err := io.ReadFull(br, magic); err != nil {
		return nil, fmt.Errorf("store: read snapshot magic: %w", err)
	}
	if string(magic) != snapshotMagic {
		return nil, errors.New("store: invalid snapshot magic (corrupt or foreign file)")
	}

	gz, err := gzip.NewReader(br)
	if err != nil {
		return nil, fmt.Errorf("store: open gzip: %w", err)
	}
	defer gz.Close()

	dec := gob.NewDecoder(gz)
	var ver int
	if err := dec.Decode(&ver); err != nil {
		return nil, fmt.Errorf("store: decode version: %w", err)
	}
	if ver != formatVersion {
		return nil, fmt.Errorf("store: unsupported snapshot version %d", ver)
	}
	var d graph.Dump
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("store: decode graph: %w", err)
	}
	return graph.Unmarshal(d), nil
}

// AppendSymbol journals one symbol insertion/replacement.
func (s *Store) AppendSymbol(sym *symtab.Symbol) error {
	return s.appendOp(Op{Type: OpSymbol, Symbol: sym})
}

// AppendFile journals one file entry.
func (s *Store) AppendFile(fi *symtab.FileInfo) error {
	return s.appendOp(Op{Type: OpFile, File: fi})
}

func (s *Store) appendOp(op Op) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.OpenFile(s.jrnlPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("store: open journal: %w", err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("store: stat journal: %w", err)
	}
	hdr := []byte(journalMagic)
	if info.Size() == 0 {
		if _, err := f.Write(hdr); err != nil {
			return fmt.Errorf("store: write journal magic: %w", err)
		}
	}

	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(op); err != nil {
		return fmt.Errorf("store: encode op: %w", err)
	}
	lenBuf := make([]byte, binary.MaxVarintLen64)
	n := binary.PutUvarint(lenBuf, uint64(buf.Len()))
	if _, err := f.Write(lenBuf[:n]); err != nil {
		return fmt.Errorf("store: write op length: %w", err)
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("store: write op: %w", err)
	}
	return nil
}

// Replay applies journal ops onto the graph (idempotent snapshot-first use).
// Returns the number of ops applied; a missing journal is not an error.
func (s *Store) Replay(g *graph.Graph) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	f, err := os.Open(s.jrnlPath)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: open journal: %w", err)
	}
	defer f.Close()

	br := bufio.NewReader(f)
	magic := make([]byte, len(journalMagic))
	if _, err := io.ReadFull(br, magic); err != nil {
		if err == io.EOF {
			return 0, nil // empty journal
		}
		return 0, fmt.Errorf("store: read journal magic: %w", err)
	}
	if string(magic) != journalMagic {
		return 0, errors.New("store: invalid journal magic (corrupt file)")
	}

	applied := 0
	for {
		sz, err := binary.ReadUvarint(br)
		if err == io.EOF {
			break
		}
		if err != nil {
			return applied, fmt.Errorf("store: read op length: %w", err)
		}
		payload := make([]byte, sz)
		if _, err := io.ReadFull(br, payload); err != nil {
			return applied, fmt.Errorf("store: read op payload: %w", err)
		}
		var op Op
		if err := gob.NewDecoder(bytes.NewReader(payload)).Decode(&op); err != nil {
			return applied, fmt.Errorf("store: decode op: %w", err)
		}
		switch op.Type {
		case OpSymbol:
			if op.Symbol != nil {
				g.AddSymbol(op.Symbol)
			}
		case OpFile:
			if op.File != nil {
				g.AddFile(op.File)
			}
		}
		applied++
	}
	return applied, nil
}

// Compact writes a fresh snapshot and truncates the journal.
func (s *Store) Compact(g *graph.Graph) error {
	if err := s.SaveSnapshot(g); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.jrnlPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("store: truncate journal: %w", err)
	}
	return nil
}

// Size reports the total bytes consumed by the store files.
func (s *Store) Size() (int64, error) {
	var total int64
	for _, p := range []string{s.snapPath, s.jrnlPath} {
		if fi, err := os.Stat(p); err == nil {
			total += fi.Size()
		}
	}
	return total, nil
}
