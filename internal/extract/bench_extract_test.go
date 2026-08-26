package extract

import (
	"strings"
	"testing"

	"github.com/codesage/codesage/internal/lang"
)

const benchGoSource = `package demo

import (
	"fmt"
	"strings"
)

// User holds account data.
type User struct {
	ID    int
	Name  string
	Email string
}

func NewUser(id int, name string) *User {
	return &User{ID: id, Name: name}
}

func (u *User) Display() string {
	return fmt.Sprintf("%s <%s>", u.Name, u.Email)
}

func (u *User) Validate() error {
	if u.Name == "" {
		return fmt.Errorf("empty name")
	}
	return nil
}

func Greet(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n != "" {
			out = append(out, "hi "+n)
		}
	}
	return out
}

// helper is unexported.
func helper(x int) int { return x * 2 }
`

var benchLongSource = strings.Repeat(benchGoSource+"\n", 20)

func BenchmarkExtractGo(b *testing.B) {
	sc, _ := NewRegistry().ScannerFor(lang.Go)
	for i := 0; i < b.N; i++ {
		if _, err := sc.Extract("bench.go", []byte(benchLongSource)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExtractGoSmall(b *testing.B) {
	sc, _ := NewRegistry().ScannerFor(lang.Go)
	for i := 0; i < b.N; i++ {
		if _, err := sc.Extract("bench.go", []byte(benchGoSource)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExtractGenericPython(b *testing.B) {
	src := `class Store:
    def __init__(self):
        self.items = []

    def add(self, item):
        self.items.append(item)

    def total(self):
        return len(self.items)


def helper(x):
    return x + 1
`
	sc, ok := NewRegistry().ScannerFor(lang.Python)
	if !ok {
		b.Fatal("no scanner for python")
	}
	for i := 0; i < b.N; i++ {
		if _, err := sc.Extract("bench.py", []byte(src)); err != nil {
			b.Fatal(err)
		}
	}
}
