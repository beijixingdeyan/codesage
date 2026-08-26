package version

import "testing"

func TestString(t *testing.T) {
	s := String()
	if s == "" {
		t.Fatal("empty version string")
	}
	if Version == "" {
		t.Error("Version must be non-empty")
	}
	if got := VersionNumber(); got != Version {
		t.Errorf("VersionNumber() = %q, want %q", got, Version)
	}
}
