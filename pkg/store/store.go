// Package store exposes the persistence layer as a public API: versioned
// snapshots (gzip+gob) and an append-only journal for incremental updates.
package store

import "github.com/codesage/codesage/internal/store"

// Store is the public persistence handle.
type Store struct {
	impl *store.Store
}

// Open opens (creating if needed) a store directory.
func Open(dir string) (*Store, error) {
	s, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	return &Store{impl: s}, nil
}

// Dir returns the storage directory.
func (s *Store) Dir() string { return s.impl.Dir() }

// Size returns total bytes used by snapshot + journal.
func (s *Store) Size() (int64, error) { return s.impl.Size() }
