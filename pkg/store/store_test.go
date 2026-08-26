package store

import (
	"path/filepath"
	"testing"
)

func TestOpenDirAndSize(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.Dir() != dir {
		t.Errorf("Dir: %s", s.Dir())
	}
	if sz, err := s.Size(); err != nil || sz < 0 {
		t.Errorf("Size: %d %v", sz, err)
	}
}
