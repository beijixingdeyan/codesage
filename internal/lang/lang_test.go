package lang

import "testing"

func TestDetect(t *testing.T) {
	tests := []struct {
		path string
		head []byte
		want Lang
	}{
		{"main.go", nil, Go},
		{"a/b/types.ts", nil, TypeScript},
		{"x.js", nil, JavaScript},
		{"app.py", []byte("#!/usr/bin/env python3\n"), Python},
		{"tool", []byte("#!/usr/bin/env ruby\n"), Ruby},
		{"tool", []byte("#!/bin/sh\n"), Unknown},
		{"noext", nil, Unknown},
		{"data.json", nil, Unknown},
		{"notes.md", nil, Unknown},
		{"archive.tar.gz", nil, Unknown},
		{"Makefile", nil, Unknown},
		{"main.cpp", nil, Cpp},
		{"main.cxx", nil, Cpp},
		{"main.h", nil, C},
		{"main.hpp", nil, Cpp},
		{"Program.cs", nil, CSharp},
		{"lib.rs", nil, Rust},
		{"script.rb", nil, Ruby},
		{"page.php", nil, PHP},
		{"App.kt", nil, Kotlin},
		{"thing.swift", nil, Swift},
		{"app.java", nil, Java},
		{"App.tsx", nil, TypeScript},
		{"mod.kts", nil, Kotlin},
	}
	for _, tt := range tests {
		if got := Detect(tt.path, tt.head); got != tt.want {
			t.Errorf("Detect(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestDetectionByHash(t *testing.T) {
	// extension wins for known extensions even with a conflicting shebang
	if got := Detect("tool.py", []byte("#!/bin/bash\n")); got != Python {
		t.Errorf("expected extension to win over shebang: %q", got)
	}
	// shebang wins for extension-less files
	if got := Detect("tool", []byte("#!/usr/bin/env node\n")); got != JavaScript {
		t.Errorf("expected shebang detection: %q", got)
	}
}

func TestIsKnown(t *testing.T) {
	if !IsKnown(Go) || !IsKnown(Python) || !IsKnown(Swift) {
		t.Error("common languages must be known")
	}
	if IsKnown(Unknown) {
		t.Error("Unknown must not be known")
	}
}

func TestDisplayName(t *testing.T) {
	if DisplayName(Go) != "go" {
		t.Error("DisplayName(go)")
	}
	if DisplayName(Unknown) != "unknown" {
		t.Error("DisplayName(unknown)")
	}
}
