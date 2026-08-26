// Package ignore implements gitignore-style path matching used to skip
// vendored/generated/binary files while indexing.
package ignore

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Defaults are the ignore patterns applied on top of user patterns.
var Defaults = []string{
	".git/",
	".gitignore",
	".codesage/",
	".tools/",
	".cache/",
	"bin/",
	"dist/",
	"build/",
	"out/",
	"target/",
	"node_modules/",
	"vendor/",
	"third_party/",
	"__pycache__/",
	".venv/",
	"venv/",
	".tox/",
	".mypy_cache/",
	".pytest_cache/",
	".idea/",
	".vscode/",
	".DS_Store",
	"Thumbs.db",
	"*.pyc",
	"*.pyo",
	"*.class",
	"*.o",
	"*.obj",
	"*.a",
	"*.lib",
	"*.so",
	"*.dylib",
	"*.dll",
	"*.exe",
	"*.png",
	"*.jpg",
	"*.jpeg",
	"*.gif",
	"*.ico",
	"*.woff",
	"*.woff2",
	"*.ttf",
	"*.eot",
	"*.zip",
	"*.tar",
	"*.gz",
	"*.xz",
	"*.snapshot",
	"*.journal",
	"coverage.out",
	"coverage.html",
	"*.egg-info/",
	".next/",
	".nuxt/",
	"*.lock",
}

// pattern is one parsed ignore line.
type pattern struct {
	raw      string // original line
	negate   bool   // leading '!'
	dirOnly  bool   // trailing '/'
	anchored bool   // contains a slash → anchored to root
	glob     string // cleaned glob
}

// Matcher evaluates ignore rules. Later patterns win over earlier ones, like
// gitignore semantics (a negation can re-include an ignored path).
type Matcher struct {
	patterns []pattern
}

// New builds a Matcher from the default rules plus any user rules.
// User rules have higher priority (they are appended).
func New(userRules []string) *Matcher {
	return NewWithDefaults(Defaults, userRules)
}

// NewWithDefaults builds a Matcher from explicit default and user rule lists.
func NewWithDefaults(defaults, user []string) *Matcher {
	m := &Matcher{}
	for _, line := range defaults {
		m.add(line)
	}
	for _, line := range user {
		m.add(line)
	}
	return m
}

// FromFile appends rules parsed from an ignore file path (gitignore syntax).
// Rules are interpreted relative to the indexed root (the file is expected to
// live there, like .gitignore). A missing file is not an error.
func (m *Matcher) FromFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		m.add(sc.Text())
	}
	return sc.Err()
}

// add parses a single rule line.
func (m *Matcher) add(line string) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	p := pattern{raw: line}
	if strings.HasPrefix(line, "!") {
		p.negate = true
		line = strings.TrimPrefix(line, "!")
	}
	if strings.HasSuffix(line, "/") {
		p.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	// gitignore anchoring: a pattern containing a slash (other than a
	// trailing one, already stripped) is relative to the ignore root.
	if strings.HasPrefix(line, "/") {
		p.anchored = true
		line = strings.TrimPrefix(line, "/")
	}
	if strings.Contains(line, "/") {
		p.anchored = true
	}
	p.glob = line
	m.patterns = append(m.patterns, p)
}

// Match reports whether relPath (slash-separated, relative to the root;
// isDir indicates a directory) should be ignored under gitignore semantics:
// the last matching pattern decides the outcome.
func (m *Matcher) Match(relPath string, isDir bool) bool {
	relPath = filepath.ToSlash(relPath)
	relPath = strings.TrimPrefix(relPath, "./")
	ignored := false
	for _, p := range m.patterns {
		if !matches(p, relPath, isDir) {
			continue
		}
		ignored = !p.negate
	}
	return ignored
}

// AnyMatch is a fast path for "is this entry and all ancestors ignored".
func (m *Matcher) AnyMatch(relPath string) bool {
	return m.Match(relPath, false)
}

func matches(p pattern, relPath string, isDir bool) bool {
	// dir-only patterns: match the directory itself, or anything beneath it
	if p.dirOnly {
		if strings.HasPrefix(relPath, p.glob+"/") {
			return true
		}
		return relPath == p.glob && isDir
	}
	if p.anchored {
		return matchAnchored(p, relPath)
	}
	// Unanchored: match against the basename or any path segment.
	base := path.Base(relPath)
	if matchGlob(p.glob, base) {
		return true
	}
	segments := strings.Split(relPath, "/")
	for _, seg := range segments {
		if matchGlob(p.glob, seg) {
			return true
		}
	}
	return false
}

func matchAnchored(p pattern, relPath string) bool {
	glob := strings.TrimSuffix(p.glob, "/")
	if matchGlob(glob, relPath) {
		return true
	}
	// a matched directory ignores everything under it
	if strings.HasPrefix(relPath, glob+"/") {
		return true
	}
	return strings.HasPrefix(relPath, strings.TrimSuffix(glob, "*")+"*")
}

// matchGlob matches a glob pattern against a path name with '**' spanning
// path separators and '*'/'?' constrained to a single segment, matching
// gitignore semantics without external dependencies.
func matchGlob(pat, name string) bool {
	if pat == name {
		return true
	}
	var sb strings.Builder
	sb.WriteString("^")
	i := 0
	for i < len(pat) {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				sb.WriteString(".*")
				i += 2
				continue
			}
			sb.WriteString("[^/]*")
		case '?':
			sb.WriteString("[^/]")
		default:
			if strings.ContainsRune(`\.[]{}()+-|^$`, rune(c)) {
				sb.WriteByte('\\')
			}
			sb.WriteByte(c)
		}
		i++
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	if err != nil {
		return false
	}
	return re.MatchString(name)
}
