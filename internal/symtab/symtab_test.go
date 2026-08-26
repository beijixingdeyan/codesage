package symtab

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestKindStringAndParse(t *testing.T) {
	round := []Kind{KindPackage, KindImport, KindType, KindStruct, KindInterface,
		KindEnum, KindClass, KindFunc, KindMethod, KindVar, KindConst,
		KindField, KindMacro, KindUnknown}
	want := map[Kind]string{
		KindPackage: "package", KindImport: "import", KindType: "type",
		KindStruct: "struct", KindInterface: "interface", KindEnum: "enum",
		KindClass: "class", KindFunc: "func", KindMethod: "method",
		KindVar: "var", KindConst: "const", KindField: "field",
		KindMacro: "macro", KindUnknown: "unknown",
	}
	for _, k := range round {
		if got := k.String(); got != want[k] {
			t.Errorf("%d.String() = %q, want %q", k, got, want[k])
		}
		if back := ParseKind(want[k]); back != k {
			t.Errorf("ParseKind(%q) = %d, want %d", want[k], back, k)
		}
	}
	if ParseKind("bogus") != KindUnknown {
		t.Error("ParseKind(bogus) should be Unknown")
	}
}

func TestKindJSON(t *testing.T) {
	// structs embed Kind into JSON output — must be strings, not numbers
	s := Symbol{Name: "x", Kind: KindFunc}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, `"Kind":"func"`) {
		t.Errorf("kind must be a string: %s", got)
	}
	if strings.Contains(got, `"Kind":`) && strings.Contains(got, `"Name"`) && !strings.Contains(got, `"Kind":"`) {
		t.Errorf("kind serialized as number: %s", got)
	}
	// Unmarshal accepts both string and number forms
	var back Symbol
	if err := json.Unmarshal([]byte(`{"Kind":"struct"}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.Kind != KindStruct {
		t.Errorf("string kind round-trip: %d", back.Kind)
	}
	if err := json.Unmarshal([]byte(`{"Kind":7}`), &back); err != nil {
		t.Fatal(err)
	}
	if back.Kind != KindClass {
		t.Errorf("numeric kind round-trip: %d", back.Kind)
	}
}

func TestNewID(t *testing.T) {
	id := NewID("internal/a/b.go", 42, "Render")
	want := "internal/a/b.go|42|Render"
	if id != want {
		t.Errorf("NewID = %q, want %q", id, want)
	}
	// IDs with other positions differ
	if NewID("internal/a/b.go", 43, "Render") == id {
		t.Error("line must be part of the identity")
	}
}

func TestRefKindString(t *testing.T) {
	if RefCall.String() != "call" || RefUse.String() != "use" {
		t.Error("ref kind strings")
	}
}

func TestResultLanguage(t *testing.T) {
	r := &Result{Lang: "go"}
	if r.language() != "go" {
		t.Error("language() accessor")
	}
}

func TestFileInfoDefaults(t *testing.T) {
	fi := &FileInfo{Path: "x.go", Lang: "go", Symbols: 3}
	if fi.Lines != 0 || fi.Bytes != 0 {
		t.Error("zero values preserved")
	}
	if len(fi.Imports) != 0 || len(fi.Errors) != 0 {
		t.Error("nil slices")
	}
	_ = fi.Imports
}
