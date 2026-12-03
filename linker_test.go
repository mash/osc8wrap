package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func assertWrite(t *testing.T, linker *Linker, input, expected string) {
	t.Helper()
	buf := linker.output.(*bytes.Buffer)
	_, err := linker.Write([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if err := linker.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != expected {
		t.Errorf("got %q, want %q", got, expected)
	}
}

func writeTestFileAndResolvePath(t *testing.T, path string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func TestLinker_Write(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	if err := os.WriteFile(testFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	makefile := filepath.Join(tmpDir, "Makefile")
	if err := os.WriteFile(makefile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	percentFile := filepath.Join(tmpDir, "2009-06-13-%e3%81%8a%e3%81%99%e3%81%99%e3%82%81.md")
	if err := os.WriteFile(percentFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	atFile := filepath.Join(tmpDir, "@scope", "package.json")
	if err := os.MkdirAll(filepath.Join(tmpDir, "@scope"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(atFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	plusFile := filepath.Join(tmpDir, "c++.txt")
	if err := os.WriteFile(plusFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	japaneseFile := filepath.Join(tmpDir, "【Nature様】重要情報の取扱いに伴うチェック票_記入済み.xlsx")
	if err := os.WriteFile(japaneseFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}

	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	testFile, _ = filepath.EvalSymlinks(testFile)
	makefile, _ = filepath.EvalSymlinks(makefile)
	percentFile, _ = filepath.EvalSymlinks(percentFile)
	atFile, _ = filepath.EvalSymlinks(atFile)
	plusFile, _ = filepath.EvalSymlinks(plusFile)
	japaneseFile, _ = filepath.EvalSymlinks(japaneseFile)

	hostname := "testhost"

	tests := []struct {
		name     string
		input    string
		cwd      string
		expected string
	}{
		{
			name:     "absolute path",
			input:    "error in " + testFile + "\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:     "absolute path with line number",
			input:    "error in " + testFile + ":42\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + ":42\x1b]8;;\x1b\\\n",
		},
		{
			name:     "absolute path with line and column",
			input:    "error in " + testFile + ":42:10\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + ":42:10\x1b]8;;\x1b\\\n",
		},
		{
			name:     "relative path",
			input:    "error in ./test.go:10\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\./test.go:10\x1b]8;;\x1b\\\n",
		},
		{
			name:     "non-existent file not linked",
			input:    "error in /nonexistent/file.go:10\n",
			cwd:      tmpDir,
			expected: "error in /nonexistent/file.go:10\n",
		},
		{
			name:     "multiple paths on same line",
			input:    testFile + " and " + testFile + "\n",
			cwd:      tmpDir,
			expected: "\x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\ and \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:     "no paths",
			input:    "just some text\n",
			cwd:      tmpDir,
			expected: "just some text\n",
		},
		{
			name:     "colored path with ANSI escape",
			input:    "file: \x1b[32m" + testFile + "\x1b[0m\n",
			cwd:      tmpDir,
			expected: "file: \x1b[32m\x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\x1b[0m\n",
		},
		{
			name:     "already has OSC-8 link",
			input:    "file: \x1b]8;;file://testhost" + testFile + "\x1b\\test.go\x1b]8;;\x1b\\\n",
			cwd:      tmpDir,
			expected: "file: \x1b]8;;file://testhost" + testFile + "\x1b\\test.go\x1b]8;;\x1b\\\n",
		},
		{
			name:     "https URL",
			input:    "see https://example.com/path for details\n",
			cwd:      tmpDir,
			expected: "see \x1b]8;;https://example.com/path\x1b\\https://example.com/path\x1b]8;;\x1b\\ for details\n",
		},
		{
			name:     "http URL",
			input:    "server at http://localhost:4966\n",
			cwd:      tmpDir,
			expected: "server at \x1b]8;;http://localhost:4966\x1b\\http://localhost:4966\x1b]8;;\x1b\\\n",
		},
		{
			name:     "https URL with query params",
			input:    "see https://example.com/path?foo=bar&baz=qux for details\n",
			cwd:      tmpDir,
			expected: "see \x1b]8;;https://example.com/path?foo=bar&baz=qux\x1b\\https://example.com/path?foo=bar&baz=qux\x1b]8;;\x1b\\ for details\n",
		},
		{
			name:     "https URL in parentheses excludes trailing paren",
			input:    "Fetch(https://example.com/path)\n",
			cwd:      tmpDir,
			expected: "Fetch(\x1b]8;;https://example.com/path\x1b\\https://example.com/path\x1b]8;;\x1b\\)\n",
		},
		{
			name:     "https URL with balanced parens includes them",
			input:    "see https://en.wikipedia.org/wiki/Foo_(bar) for details\n",
			cwd:      tmpDir,
			expected: "see \x1b]8;;https://en.wikipedia.org/wiki/Foo_(bar)\x1b\\https://en.wikipedia.org/wiki/Foo_(bar)\x1b]8;;\x1b\\ for details\n",
		},
		{
			name:     "mixed file path and URL on same line",
			input:    testFile + " see https://example.com/docs\n",
			cwd:      tmpDir,
			expected: "\x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\ see \x1b]8;;https://example.com/docs\x1b\\https://example.com/docs\x1b]8;;\x1b\\\n",
		},
		{
			name:     "extensionless file with absolute path",
			input:    "error in " + makefile + "\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + makefile + "\x1b\\" + makefile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:     "extensionless file with relative path",
			input:    "error in ./Makefile\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + makefile + "\x1b\\./Makefile\x1b]8;;\x1b\\\n",
		},
		{
			name:     "known extensionless file without path prefix",
			input:    "edit Makefile please\n",
			cwd:      tmpDir,
			expected: "edit \x1b]8;;file://testhost" + makefile + "\x1b\\Makefile\x1b]8;;\x1b\\ please\n",
		},
		{
			name:     "unknown extensionless file without path prefix not linked",
			input:    "edit UNKNOWN please\n",
			cwd:      tmpDir,
			expected: "edit UNKNOWN please\n",
		},
		{
			name:     "git diff a/ prefix stripped",
			input:    "--- a/test.go\n",
			cwd:      tmpDir,
			expected: "--- \x1b]8;;file://testhost" + testFile + "\x1b\\a/test.go\x1b]8;;\x1b\\\n",
		},
		{
			name:     "git diff b/ prefix stripped",
			input:    "+++ b/test.go\n",
			cwd:      tmpDir,
			expected: "+++ \x1b]8;;file://testhost" + testFile + "\x1b\\b/test.go\x1b]8;;\x1b\\\n",
		},
		{
			name:     "non-existent git diff path not linked",
			input:    "--- a/nonexistent.go\n",
			cwd:      tmpDir,
			expected: "--- a/nonexistent.go\n",
		},
		{
			name:     "path with percent-encoded characters",
			input:    "│ file: 2009-06-13-%e3%81%8a%e3%81%99%e3%81%99%e3%82%81.md\n",
			cwd:      tmpDir,
			expected: "│ file: \x1b]8;;file://testhost" + percentFile + "\x1b\\2009-06-13-%e3%81%8a%e3%81%99%e3%81%99%e3%82%81.md\x1b]8;;\x1b\\\n",
		},
		{
			name:     "path with @ character",
			input:    "error in @scope/package.json\n",
			cwd:      tmpDir,
			expected: "error in \x1b]8;;file://testhost" + atFile + "\x1b\\@scope/package.json\x1b]8;;\x1b\\\n",
		},
		{
			name:     "path with + character",
			input:    "found c++.txt\n",
			cwd:      tmpDir,
			expected: "found \x1b]8;;file://testhost" + plusFile + "\x1b\\c++.txt\x1b]8;;\x1b\\\n",
		},
		{
			name:     "Japanese filename absolute path",
			input:    "open " + japaneseFile + "\n",
			cwd:      tmpDir,
			expected: "open \x1b]8;;file://testhost" + japaneseFile + "\x1b\\" + japaneseFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:     "Japanese filename with line number",
			input:    "open " + japaneseFile + ":10\n",
			cwd:      tmpDir,
			expected: "open \x1b]8;;file://testhost" + japaneseFile + "\x1b\\" + japaneseFile + ":10\x1b]8;;\x1b\\\n",
		},
		{
			name:     "non-existent Japanese path not linked",
			input:    "open " + tmpDir + "/存在しないファイル.xlsx\n",
			cwd:      tmpDir,
			expected: "open " + tmpDir + "/存在しないファイル.xlsx\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tt.cwd,
				Hostname: hostname,
				Scheme:   "file",
				Domains:  []string{"github.com"},
			})
			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestLinker_OutputsImmediately(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:   &buf,
		Cwd:      tmpDir,
		Hostname: hostname,
		Scheme:   "file",
		Domains:  []string{"github.com"},
	})

	_, _ = linker.Write([]byte("first line\nsecond "))
	if got := buf.String(); got != "first line\nsecond " {
		t.Errorf("after first write: got %q, want %q", got, "first line\nsecond ")
	}

	buf.Reset()
	_, _ = linker.Write([]byte("line\n"))
	if got := buf.String(); got != "line\n" {
		t.Errorf("after second write: got %q, want %q", got, "line\n")
	}
}

func TestLinker_OutputsWithoutNewline(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:   &buf,
		Cwd:      tmpDir,
		Hostname: hostname,
		Scheme:   "file",
		Domains:  []string{"github.com"},
	})

	_, _ = linker.Write([]byte("no newline"))
	if got := buf.String(); got != "no newline" {
		t.Errorf("got %q, want %q", got, "no newline")
	}
}

func TestLinker_Schemes(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	if err := os.WriteFile(testFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	testFile, _ = filepath.EvalSymlinks(testFile)

	hostname := "testhost"

	tests := []struct {
		name     string
		scheme   string
		input    string
		expected string
	}{
		{
			name:     "vscode scheme with line and column",
			scheme:   "vscode",
			input:    testFile + ":42:10\n",
			expected: "\x1b]8;;vscode://file" + testFile + ":42:10\x1b\\" + testFile + ":42:10\x1b]8;;\x1b\\\n",
		},
		{
			name:     "vscode scheme with line only",
			scheme:   "vscode",
			input:    testFile + ":42\n",
			expected: "\x1b]8;;vscode://file" + testFile + ":42\x1b\\" + testFile + ":42\x1b]8;;\x1b\\\n",
		},
		{
			name:     "vscode scheme without line",
			scheme:   "vscode",
			input:    testFile + "\n",
			expected: "\x1b]8;;vscode://file" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:     "cursor scheme",
			scheme:   "cursor",
			input:    testFile + ":10:5\n",
			expected: "\x1b]8;;cursor://file" + testFile + ":10:5\x1b\\" + testFile + ":10:5\x1b]8;;\x1b\\\n",
		},
		{
			name:     "custom scheme",
			scheme:   "myeditor",
			input:    testFile + ":1\n",
			expected: "\x1b]8;;myeditor://file" + testFile + ":1\x1b\\" + testFile + ":1\x1b]8;;\x1b\\\n",
		},
		{
			name:     "cursor scheme with range format converts to line:col",
			scheme:   "cursor",
			input:    testFile + ":12-12\n",
			expected: "\x1b]8;;cursor://file" + testFile + ":12:1\x1b\\" + testFile + ":12-12\x1b]8;;\x1b\\\n",
		},
		{
			name:     "cursor scheme with line range converts to start line",
			scheme:   "cursor",
			input:    testFile + ":12-24\n",
			expected: "\x1b]8;;cursor://file" + testFile + ":12:1\x1b\\" + testFile + ":12-24\x1b]8;;\x1b\\\n",
		},
		{
			name:     "empty scheme defaults to file",
			scheme:   "",
			input:    testFile + ":42\n",
			expected: "\x1b]8;;file://" + hostname + testFile + "\x1b\\" + testFile + ":42\x1b]8;;\x1b\\\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tmpDir,
				Hostname: hostname,
				Scheme:   tt.scheme,
				Domains:  []string{"github.com"},
			})

			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestLinker_BareDomains(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	tests := []struct {
		name     string
		domains  []string
		input    string
		expected string
	}{
		{
			name:     "https github.com unchanged",
			domains:  []string{"github.com"},
			input:    "https://github.com/mash/osc8wrap",
			expected: "\x1b]8;;https://github.com/mash/osc8wrap\x1b\\https://github.com/mash/osc8wrap\x1b]8;;\x1b\\",
		},
		{
			name:     "bare github.com",
			domains:  []string{"github.com"},
			input:    "github.com/mash/osc8wrap",
			expected: "\x1b]8;;https://github.com/mash/osc8wrap\x1b\\github.com/mash/osc8wrap\x1b]8;;\x1b\\",
		},
		{
			name:     "bare github.com with path",
			domains:  []string{"github.com"},
			input:    "see github.com/user/repo/issues/123",
			expected: "see \x1b]8;;https://github.com/user/repo/issues/123\x1b\\github.com/user/repo/issues/123\x1b]8;;\x1b\\",
		},
		{
			name:     "mixed https and bare",
			domains:  []string{"github.com"},
			input:    "https://github.com/a and github.com/b",
			expected: "\x1b]8;;https://github.com/a\x1b\\https://github.com/a\x1b]8;;\x1b\\ and \x1b]8;;https://github.com/b\x1b\\github.com/b\x1b]8;;\x1b\\",
		},
		{
			name:     "custom domain gitlab.com",
			domains:  []string{"gitlab.com"},
			input:    "gitlab.com/user/repo",
			expected: "\x1b]8;;https://gitlab.com/user/repo\x1b\\gitlab.com/user/repo\x1b]8;;\x1b\\",
		},
		{
			name:     "multiple domains",
			domains:  []string{"github.com", "gitlab.com"},
			input:    "github.com/a and gitlab.com/b",
			expected: "\x1b]8;;https://github.com/a\x1b\\github.com/a\x1b]8;;\x1b\\ and \x1b]8;;https://gitlab.com/b\x1b\\gitlab.com/b\x1b]8;;\x1b\\",
		},
		{
			name:     "unlisted domain not linked",
			domains:  []string{"github.com"},
			input:    "gitlab.com/user/repo",
			expected: "gitlab.com/user/repo",
		},
		{
			name:     "empty domains disables bare linking",
			domains:  nil,
			input:    "github.com/user/repo",
			expected: "github.com/user/repo",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tmpDir,
				Hostname: hostname,
				Scheme:   "file",
				Domains:  tt.domains,
			})

			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestLinker_BasenameResolution(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	srcDir := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(testFile, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	testFile, _ = filepath.EvalSymlinks(testFile)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "basename only resolves via index",
			input:    "error in main.go:10\n",
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\main.go:10\x1b]8;;\x1b\\\n",
		},
		{
			name:     "relative path still works",
			input:    "error in ./src/main.go:10\n",
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\./src/main.go:10\x1b]8;;\x1b\\\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:          &buf,
				Cwd:             tmpDir,
				Hostname:        hostname,
				Scheme:          "file",
				Domains:         []string{"github.com"},
				ResolveBasename: true,
				ExcludeDirs:     []string{},
			})

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			go linker.StartIndexer(ctx)
			if err := linker.WaitForIndex(ctx); err != nil {
				t.Fatal(err)
			}

			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestLinker_SuffixMatch(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	deepDir := filepath.Join(tmpDir, "path", "to")
	if err := os.MkdirAll(deepDir, 0755); err != nil {
		t.Fatal(err)
	}
	testFile := filepath.Join(deepDir, "file.go")
	if err := os.WriteFile(testFile, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: true,
		ExcludeDirs:     []string{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go linker.StartIndexer(ctx)
	if err := linker.WaitForIndex(ctx); err != nil {
		t.Fatal(err)
	}

	assertWrite(t, linker,
		"error in to/file.go:10\n",
		"error in \x1b]8;;file://testhost"+testFile+"\x1b\\to/file.go:10\x1b]8;;\x1b\\\n")
}

func TestLinker_MtimePriority(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	dirA := filepath.Join(tmpDir, "a")
	dirB := filepath.Join(tmpDir, "b")
	if err := os.MkdirAll(dirA, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0755); err != nil {
		t.Fatal(err)
	}

	oldFile := filepath.Join(dirA, "file.go")
	newFile := filepath.Join(dirB, "file.go")
	if err := os.WriteFile(oldFile, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-1 * time.Hour)
	if err := os.Chtimes(oldFile, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: true,
		ExcludeDirs:     []string{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go linker.StartIndexer(ctx)
	if err := linker.WaitForIndex(ctx); err != nil {
		t.Fatal(err)
	}

	assertWrite(t, linker,
		"error in file.go:10\n",
		"error in \x1b]8;;file://testhost"+newFile+"\x1b\\file.go:10\x1b]8;;\x1b\\\n")
}

func TestLinker_IndexNotReady(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	srcDir := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: true,
		ExcludeDirs:     []string{},
	})

	assertWrite(t, linker, "error in main.go:10\n", "error in main.go:10\n")
}

func TestLinker_ResolveBasenameDisabled(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	srcDir := filepath.Join(tmpDir, "src")
	if err := os.MkdirAll(srcDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: false,
		ExcludeDirs:     []string{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go linker.StartIndexer(ctx)
	if err := linker.WaitForIndex(ctx); err != nil {
		t.Fatal(err)
	}

	assertWrite(t, linker, "error in main.go:10\n", "error in main.go:10\n")
}

func TestLinker_TildePath(t *testing.T) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}

	testDir := filepath.Join(homeDir, ".osc8wrap-test")
	if err := os.MkdirAll(testDir, 0755); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(testDir) //nolint:errcheck

	testFile := filepath.Join(testDir, "test.go")
	if err := os.WriteFile(testFile, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	hostname := "testhost"
	tmpDir := t.TempDir()

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "tilde path basic",
			input:    "error in ~/.osc8wrap-test/test.go\n",
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\~/.osc8wrap-test/test.go\x1b]8;;\x1b\\\n",
		},
		{
			name:     "tilde path with line number",
			input:    "error in ~/.osc8wrap-test/test.go:42\n",
			expected: "error in \x1b]8;;file://testhost" + testFile + "\x1b\\~/.osc8wrap-test/test.go:42\x1b]8;;\x1b\\\n",
		},
		{
			name:     "non-existent tilde path not linked",
			input:    "error in ~/.osc8wrap-test/nonexistent.go:10\n",
			expected: "error in ~/.osc8wrap-test/nonexistent.go:10\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tmpDir,
				Hostname: hostname,
				Scheme:   "file",
				Domains:  []string{"github.com"},
			})

			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestLinker_FsnotifyNewFile(t *testing.T) {
	tmpDir := t.TempDir()
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	hostname := "testhost"

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: true,
		ExcludeDirs:     []string{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go linker.StartIndexer(ctx)
	if err := linker.WaitForIndex(ctx); err != nil {
		t.Fatal(err)
	}

	newFile := filepath.Join(tmpDir, "newfile.go")
	if err := os.WriteFile(newFile, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	time.Sleep(100 * time.Millisecond)

	assertWrite(t, linker,
		"error in newfile.go:10\n",
		"error in \x1b]8;;file://testhost"+newFile+"\x1b\\newfile.go:10\x1b]8;;\x1b\\\n")
}

func TestLinker_Terminator(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	if err := os.WriteFile(testFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	testFile, _ = filepath.EvalSymlinks(testFile)

	hostname := "testhost"

	tests := []struct {
		name       string
		terminator string
		expected   string
	}{
		{
			name:       "default (st) uses ESC backslash",
			terminator: "",
			expected:   "error in \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:       "explicit st uses ESC backslash",
			terminator: "st",
			expected:   "error in \x1b]8;;file://testhost" + testFile + "\x1b\\" + testFile + "\x1b]8;;\x1b\\\n",
		},
		{
			name:       "bel uses BEL character",
			terminator: "bel",
			expected:   "error in \x1b]8;;file://testhost" + testFile + "\x07" + testFile + "\x1b]8;;\x07\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:     &buf,
				Cwd:        tmpDir,
				Hostname:   hostname,
				Scheme:     "file",
				Domains:    []string{"github.com"},
				Terminator: tt.terminator,
			})

			assertWrite(t, linker, "error in "+testFile+"\n", tt.expected)
		})
	}
}

func TestLinker_SymbolLinks(t *testing.T) {
	tmpDir := t.TempDir()
	hostname := "testhost"

	type testCase struct {
		name        string
		input       string
		symbolLinks bool
		expected    string
	}

	run := func(t *testing.T, tests []testCase) {
		t.Helper()
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				var buf bytes.Buffer
				linker := NewLinker(LinkerOptions{
					Output:      &buf,
					Cwd:         tmpDir,
					Hostname:    hostname,
					Scheme:      "cursor",
					Domains:     []string{"github.com"},
					SymbolLinks: tt.symbolLinks,
				})
				assertWrite(t, linker, tt.input, tt.expected)
			})
		}
	}

	t.Run("identifier_patterns", func(t *testing.T) {
		run(t, []testCase{
			{
				name:        "PascalCase symbol",
				input:       "undefined: \x1b[31mNewLinker\x1b[0m\n",
				symbolLinks: true,
				expected:    "undefined: \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "\x1b\\NewLinker\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "camelCase symbol",
				input:       "undefined: \x1b[31mgetUserName\x1b[0m\n",
				symbolLinks: true,
				expected:    "undefined: \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=getUserName&cwd=" + tmpDir + "\x1b\\getUserName\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "ALL_CAPS linked",
				input:       "\x1b[31mERROR\x1b[0m and \x1b[31mHTTP_STATUS\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=ERROR&cwd=" + tmpDir + "\x1b\\ERROR\x1b]8;;\x1b\\\x1b[0m and \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=HTTP_STATUS&cwd=" + tmpDir + "\x1b\\HTTP_STATUS\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "snake_case linked",
				input:       "\x1b[31mget_user_name\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=get_user_name&cwd=" + tmpDir + "\x1b\\get_user_name\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "symbol with numbers",
				input:       "\x1b[31mHandler2\x1b[0m and \x1b[31mV2Client\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=Handler2&cwd=" + tmpDir + "\x1b\\Handler2\x1b]8;;\x1b\\\x1b[0m and \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=V2Client&cwd=" + tmpDir + "\x1b\\V2Client\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "acronym in PascalCase",
				input:       "\x1b[31mHTTPClient\x1b[0m and \x1b[31mXMLParser\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=HTTPClient&cwd=" + tmpDir + "\x1b\\HTTPClient\x1b]8;;\x1b\\\x1b[0m and \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=XMLParser&cwd=" + tmpDir + "\x1b\\XMLParser\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "lowercase words linked",
				input:       "\x1b[31merror\x1b[0m in \x1b[31mfunction\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=error&cwd=" + tmpDir + "\x1b\\error\x1b]8;;\x1b\\\x1b[0m in \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=function&cwd=" + tmpDir + "\x1b\\function\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "multiple symbols",
				input:       "\x1b[31mNewLinker\x1b[0m calls \x1b[32mGetUser\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "\x1b\\NewLinker\x1b]8;;\x1b\\\x1b[0m calls \x1b[32m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=GetUser&cwd=" + tmpDir + "\x1b\\GetUser\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "dotted identifier",
				input:       "\x1b[31mProgressLocation.Window\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=ProgressLocation&cwd=" + tmpDir + "\x1b\\ProgressLocation\x1b]8;;\x1b\\.\x1b]8;;cursor://maaashjp.symbol-opener?symbol=ProgressLocation.Window&cwd=" + tmpDir + "\x1b\\Window\x1b]8;;\x1b\\\x1b[0m\n",
			},
		})
	})

	t.Run("function_calls", func(t *testing.T) {
		run(t, []testCase{
			{
				name:        "empty parens",
				input:       "undefined: \x1b[31mNewLinker()\x1b[0m\n",
				symbolLinks: true,
				expected:    "undefined: \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "&kind=Function\x1b\\NewLinker\x1b]8;;\x1b\\()\x1b[0m\n",
			},
			{
				name:        "with args",
				input:       "\x1b[31mNewLinker(arg)\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "&kind=Function\x1b\\NewLinker\x1b]8;;\x1b\\(\x1b]8;;cursor://maaashjp.symbol-opener?symbol=arg&cwd=" + tmpDir + "\x1b\\arg\x1b]8;;\x1b\\)\x1b[0m\n",
			},
			{
				name:        "symbol in parentheses without call",
				input:       "(\x1b[31mNewLinker\x1b[0m)\n",
				symbolLinks: true,
				expected:    "(\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "\x1b\\NewLinker\x1b]8;;\x1b\\\x1b[0m)\n",
			},
		})
	})

	t.Run("styling_behavior", func(t *testing.T) {
		run(t, []testCase{
			{
				name:        "ANSI color",
				input:       "\x1b[31mNewLinker\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd=" + tmpDir + "\x1b\\NewLinker\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "nested SGR sequences",
				input:       "\x1b[31m\x1b[1mFoo\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b[1m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=Foo&cwd=" + tmpDir + "\x1b\\Foo\x1b]8;;\x1b\\\x1b[0m\n",
			},
			{
				name:        "mid-word reset links colored part only",
				input:       "\x1b[31mFoo\x1b[0mBar\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=Foo&cwd=" + tmpDir + "\x1b\\Foo\x1b]8;;\x1b\\\x1b[0mBar\n",
			},
			{
				name:        "partial coloring links only colored part",
				input:       "Foo\x1b[31mBar\x1b[0mBaz\n",
				symbolLinks: true,
				expected:    "Foo\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=Bar&cwd=" + tmpDir + "\x1b\\Bar\x1b]8;;\x1b\\\x1b[0mBaz\n",
			},
			{
				name:        "reset then space separates words",
				input:       "\x1b[31mFoo\x1b[0m Bar\n",
				symbolLinks: true,
				expected:    "\x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=Foo&cwd=" + tmpDir + "\x1b\\Foo\x1b]8;;\x1b\\\x1b[0m Bar\n",
			},
			{
				name:        "mixed fg color and bg reset still links",
				input:       "\x1b[38;5;6;49mGREEN\x1b[39;49m\n",
				symbolLinks: true,
				expected:    "\x1b[38;5;6;49m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=GREEN&cwd=" + tmpDir + "\x1b\\GREEN\x1b]8;;\x1b\\\x1b[39;49m\n",
			},
			{
				name:        "mixed fg color and bg reset links second token",
				input:       "\x1b[38;5;6;49mREFACTOR\x1b[39;49m\n",
				symbolLinks: true,
				expected:    "\x1b[38;5;6;49m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=REFACTOR&cwd=" + tmpDir + "\x1b\\REFACTOR\x1b]8;;\x1b\\\x1b[39;49m\n",
			},
			{
				name:        "foreground reset in same sgr stops linking",
				input:       "\x1b[38;5;6;49;39mGREEN\x1b[49m\n",
				symbolLinks: true,
				expected:    "\x1b[38;5;6;49;39mGREEN\x1b[49m\n",
			},
		})
	})

	styledPathRel := "docs/plans/20260213-fix-pr-23705-feedback-evaluation.md"
	styledPathAbs := filepath.Join(tmpDir, styledPathRel)
	if err := os.MkdirAll(filepath.Dir(styledPathAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	styledPathAbs = writeTestFileAndResolvePath(t, styledPathAbs)
	styledFilenameWithLine := "report-2026-02-13.md:10"
	styledFilenameAbs := filepath.Join(tmpDir, "report-2026-02-13.md")
	styledFilenameAbs = writeTestFileAndResolvePath(t, styledFilenameAbs)
	styledUnicodePathRel := "docs/レポート.md"
	styledUnicodePathAbs := filepath.Join(tmpDir, styledUnicodePathRel)
	styledUnicodePathAbs = writeTestFileAndResolvePath(t, styledUnicodePathAbs)

	t.Run("boundaries", func(t *testing.T) {
		run(t, []testCase{
			{
				name:        "short identifiers not linked",
				input:       "\x1b[31mID\x1b[0m and \x1b[31mDB\x1b[0m\n",
				symbolLinks: true,
				expected:    "\x1b[31mID\x1b[0m and \x1b[31mDB\x1b[0m\n",
			},
			{
				name:        "plain text not linked",
				input:       "plain NewLinker text\n",
				symbolLinks: true,
				expected:    "plain NewLinker text\n",
			},
			{
				name:        "disabled",
				input:       "undefined: \x1b[31mNewLinker\x1b[0m\n",
				symbolLinks: false,
				expected:    "undefined: \x1b[31mNewLinker\x1b[0m\n",
			},
			{
				name:        "cursor control sequences skip",
				input:       "\x1b[sStatus Line Display\x1b[u",
				symbolLinks: true,
				expected:    "\x1b[sStatus Line Display\x1b[u",
			},
			{
				name:        "SGR terminator does not create m-prefixed symbol",
				input:       "\x1b[36m@@ -1,1 +1,1 @@\x1b[mINSERT INTO\n",
				symbolLinks: true,
				expected:    "\x1b[36m@@ -1,1 +1,1 @@\x1b[mINSERT INTO\n",
			},
			{
				name:        "CSI bracket not used as boundary",
				input:       "\x1b[mTestFunc and more\n",
				symbolLinks: true,
				expected:    "\x1b[mTestFunc and more\n",
			},
			{
				name:        "styled existing path remains single file link across CSI",
				input:       "\x1b[38;2;177;185;249m" + styledPathRel + "\x1b[1C\x1b[39m\n",
				symbolLinks: true,
				expected:    "\x1b[38;2;177;185;249m\x1b]8;;cursor://file" + styledPathAbs + "\x1b\\" + styledPathRel + "\x1b]8;;\x1b\\\x1b[1C\x1b[39m\n",
			},
			{
				name:        "styled hyphenated basename with line stays file link",
				input:       "\x1b[38;2;177;185;249m" + styledFilenameWithLine + "\x1b[39m\n",
				symbolLinks: true,
				expected:    "\x1b[38;2;177;185;249m\x1b]8;;cursor://file" + styledFilenameAbs + ":10\x1b\\" + styledFilenameWithLine + "\x1b]8;;\x1b\\\x1b[39m\n",
			},
			{
				name:        "styled unicode path stays single file link",
				input:       "\x1b[38;2;177;185;249m" + styledUnicodePathRel + "\x1b[39m\n",
				symbolLinks: true,
				expected:    "\x1b[38;2;177;185;249m\x1b]8;;cursor://file" + styledUnicodePathAbs + "\x1b\\" + styledUnicodePathRel + "\x1b]8;;\x1b\\\x1b[39m\n",
			},
		})
	})
}

func TestLinker_SymbolLinksSplitAcrossWrites(t *testing.T) {
	tmpDir := t.TempDir()

	symLink := func(symbol string) string {
		return "\x1b]8;;cursor://maaashjp.symbol-opener?symbol=" + symbol + "&cwd=" + tmpDir + "\x1b\\" + symbol + "\x1b]8;;\x1b\\"
	}

	tests := []struct {
		name     string
		writes   []string
		expected string
	}{
		{
			name:     "word split across two writes",
			writes:   []string{"\x1b[31mchunkSlotResu", "ltsForUpdating\x1b[0m\n"},
			expected: "\x1b[31m" + symLink("chunkSlotResultsForUpdating") + "\x1b[0m\n",
		},
		{
			name:     "word not split stays the same",
			writes:   []string{"\x1b[31mchunkSlotResultsForUpdating\x1b[0m\n"},
			expected: "\x1b[31m" + symLink("chunkSlotResultsForUpdating") + "\x1b[0m\n",
		},
		{
			name:     "word at end of write followed by space in next write",
			writes:   []string{"\x1b[31mFoo", " Bar\x1b[0m\n"},
			expected: "\x1b[31m" + symLink("Foo") + " " + symLink("Bar") + "\x1b[0m\n",
		},
		{
			name:     "mixed fg/bg sgr across writes keeps linking",
			writes:   []string{"\x1b[38;5;6;49mGREE", "N\x1b[39;49m\n"},
			expected: "\x1b[38;5;6;49m" + symLink("GREEN") + "\x1b[39;49m\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:      &buf,
				Cwd:         tmpDir,
				Hostname:    "testhost",
				Scheme:      "cursor",
				Domains:     []string{"github.com"},
				SymbolLinks: true,
			})
			for _, w := range tt.writes {
				if _, err := linker.Write([]byte(w)); err != nil {
					t.Fatal(err)
				}
			}
			if err := linker.Flush(); err != nil {
				t.Fatal(err)
			}
			if got := buf.String(); got != tt.expected {
				t.Errorf("got  %q\nwant %q", got, tt.expected)
			}
		})
	}
}

func TestLinker_SymlinkDirResolution(t *testing.T) {
	tmpDir := t.TempDir()
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	hostname := "testhost"

	realDir := filepath.Join(tmpDir, "realdir")
	if err := os.MkdirAll(realDir, 0755); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(realDir, "target.go")
	if err := os.WriteFile(targetFile, []byte("package main"), 0644); err != nil {
		t.Fatal(err)
	}

	linkDir := filepath.Join(tmpDir, "linkdir")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatal(err)
	}

	linkedFile := filepath.Join(linkDir, "target.go")

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:          &buf,
		Cwd:             tmpDir,
		Hostname:        hostname,
		Scheme:          "file",
		Domains:         []string{"github.com"},
		ResolveBasename: true,
		ExcludeDirs:     []string{},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go linker.StartIndexer(ctx)
	if err := linker.WaitForIndex(ctx); err != nil {
		t.Fatal(err)
	}

	t.Run("basename resolves file inside symlinked dir", func(t *testing.T) {
		// "linkdir" < "realdir" lexically, so linkdir/target.go is walked
		// first and wins the same-mtime tie in Resolve.
		buf.Reset()
		assertWrite(t, linker,
			"error in target.go:10\n",
			"error in \x1b]8;;file://testhost"+linkedFile+"\x1b\\target.go:10\x1b]8;;\x1b\\\n")
	})

	t.Run("relative path through symlinked dir resolves to real path", func(t *testing.T) {
		buf.Reset()
		assertWrite(t, linker,
			"error in linkdir/target.go:10\n",
			"error in \x1b]8;;file://testhost"+targetFile+"\x1b\\linkdir/target.go:10\x1b]8;;\x1b\\\n")
	})
}

func TestLinker_SymbolLinksWithFilePaths(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "main.go")
	if err := os.WriteFile(testFile, []byte("test"), 0644); err != nil {
		t.Fatal(err)
	}
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	testFile, _ = filepath.EvalSymlinks(testFile)

	hostname := "testhost"

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:      &buf,
		Cwd:         tmpDir,
		Hostname:    hostname,
		Scheme:      "cursor",
		Domains:     []string{"github.com"},
		SymbolLinks: true,
	})

	assertWrite(t, linker,
		testFile+":10: undefined: \x1b[31mNewLinker\x1b[0m\n",
		"\x1b]8;;cursor://file"+testFile+":10\x1b\\"+testFile+":10\x1b]8;;\x1b\\: undefined: \x1b[31m\x1b]8;;cursor://maaashjp.symbol-opener?symbol=NewLinker&cwd="+tmpDir+"\x1b\\NewLinker\x1b]8;;\x1b\\\x1b[0m\n")
}

func TestLinker_MalformedOSC8Stripped(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmpDir, "models", "dr"), 0o755); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(tmpDir, "models", "dr", "dr_users.go")
	if err := os.WriteFile(userFile, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	tmpDir, _ = filepath.EvalSymlinks(tmpDir)
	userFile, _ = filepath.EvalSymlinks(userFile)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "schemeless relative URI is stripped and re-linked",
			input:    "see \x1b]8;;models/dr/dr_users.go\x1b\\models/dr/dr_users.go:1108\x1b]8;;\x1b\\ for details\n",
			expected: "see \x1b]8;;cursor://file" + userFile + ":1108\x1b\\models/dr/dr_users.go:1108\x1b]8;;\x1b\\ for details\n",
		},
		{
			name:     "schemeless with id param is stripped and re-linked",
			input:    "see \x1b]8;id=abc;models/dr/dr_users.go\x1b\\models/dr/dr_users.go:1108\x1b]8;;\x1b\\\n",
			expected: "see \x1b]8;;cursor://file" + userFile + ":1108\x1b\\models/dr/dr_users.go:1108\x1b]8;;\x1b\\\n",
		},
		{
			name:     "valid file:// URI passes through untouched",
			input:    "see \x1b]8;;file:///tmp/existing\x1b\\shown\x1b]8;;\x1b\\\n",
			expected: "see \x1b]8;;file:///tmp/existing\x1b\\shown\x1b]8;;\x1b\\\n",
		},
		{
			name:     "valid https URI passes through untouched",
			input:    "see \x1b]8;;https://example.com\x1b\\shown\x1b]8;;\x1b\\\n",
			expected: "see \x1b]8;;https://example.com\x1b\\shown\x1b]8;;\x1b\\\n",
		},
		{
			name:     "schemeless with SGR inside is stripped, SGR preserved, path re-linked",
			input:    "\x1b]8;;models/dr/dr_users.go\x1b\\\x1b[34mmodels/dr/dr_users.go:1108\x1b[39m\x1b]8;;\x1b\\\n",
			expected: "\x1b[34m\x1b]8;;cursor://file" + userFile + ":1108\x1b\\models/dr/dr_users.go:1108\x1b]8;;\x1b\\\x1b[39m\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tmpDir,
				Hostname: "testhost",
				Scheme:   "cursor",
				Domains:  []string{"github.com"},
			})
			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

func TestHasURIScheme(t *testing.T) {
	tests := []struct {
		uri  string
		want bool
	}{
		{"file:///path", true},
		{"https://example.com", true},
		{"cursor://file/path", true},
		{"mailto:a@b", true},
		{"x+y-z.1:foo", true},
		{"models/dr/dr_users.go", false},
		{"/absolute/path", false},
		{"./relative", false},
		{"", false},
		{":missing-scheme", false},
		{"1http://no", false},
	}
	for _, tt := range tests {
		if got := hasURIScheme([]byte(tt.uri)); got != tt.want {
			t.Errorf("hasURIScheme(%q) = %v, want %v", tt.uri, got, tt.want)
		}
	}
}

func TestLinker_IssueRefs(t *testing.T) {
	// A fixture repo whose origin resolves to a known slug, for the bare
	// "#27081" form.
	repoDir := makeGitMainCheckout(t, filepath.Join(t.TempDir(), "repo"), "ref: refs/heads/main\n")
	gitTestWriteFile(t, filepath.Join(repoDir, ".git", "config"),
		"[remote \"origin\"]\n\turl = https://github.com/mash/osc8wrap.git\n")

	// A directory with no github origin at all.
	noOriginDir := t.TempDir()

	tests := []struct {
		name     string
		cwd      string
		input    string
		expected string
	}{
		{
			name:     "bare reference linked via repo origin",
			cwd:      repoDir,
			input:    "see #27081\n",
			expected: "see \x1b]8;;https://github.com/mash/osc8wrap/pull/27081\x1b\\#27081\x1b]8;;\x1b\\\n",
		},
		{
			name:     "owner/repo reference needs no remote",
			cwd:      noOriginDir,
			input:    "see owner/repo#12\n",
			expected: "see \x1b]8;;https://github.com/owner/repo/pull/12\x1b\\owner/repo#12\x1b]8;;\x1b\\\n",
		},
		{
			name:     "single digit",
			cwd:      repoDir,
			input:    "#0\n",
			expected: "\x1b]8;;https://github.com/mash/osc8wrap/pull/0\x1b\\#0\x1b]8;;\x1b\\\n",
		},
		{
			name:     "html entity not linked",
			cwd:      repoDir,
			input:    "a &#38; b\n",
			expected: "a &#38; b\n",
		},
		{
			name:     "word immediately before hash not linked",
			cwd:      repoDir,
			input:    "abc#1\n",
			expected: "abc#1\n",
		},
		{
			name:     "too many digits not linked",
			cwd:      repoDir,
			input:    "#12345678901\n",
			expected: "#12345678901\n",
		},
		{
			name:     "no github origin leaves it plain",
			cwd:      noOriginDir,
			input:    "see #27081\n",
			expected: "see #27081\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:   &buf,
				Cwd:      tt.cwd,
				Hostname: "testhost",
				Scheme:   "file",
				Domains:  []string{"github.com"},
			})
			assertWrite(t, linker, tt.input, tt.expected)
		})
	}
}

// Claude Code draws each word followed by a cursor-column move while an SGR
// style is active. The trailing word of a styled text token is held back as
// a pending word; that split must not separate "#" from its digits, or the
// digits alone become a symbol link instead of an issue reference.
func TestLinker_IssueRefStyledBeforeCursorMove(t *testing.T) {
	repoDir := makeGitMainCheckout(t, filepath.Join(t.TempDir(), "repo"), "ref: refs/heads/main\n")
	gitTestWriteFile(t, filepath.Join(repoDir, ".git", "config"),
		"[remote \"origin\"]\n\turl = https://github.com/mash/osc8wrap.git\n")

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:      &buf,
		Cwd:         repoDir,
		Hostname:    "testhost",
		Scheme:      "file",
		Domains:     []string{"github.com"},
		SymbolLinks: true,
	})
	input := "\x1b[2m残す。#354\x1b[20G→\x1b[22G#355\x1b[27Gを\x1b[22m\n"
	expected := "\x1b[2m残す。" +
		"\x1b]8;;https://github.com/mash/osc8wrap/pull/354\x1b\\#354\x1b]8;;\x1b\\" +
		"\x1b[20G→\x1b[22G" +
		"\x1b]8;;https://github.com/mash/osc8wrap/pull/355\x1b\\#355\x1b]8;;\x1b\\" +
		"\x1b[27Gを\x1b[22m\n"
	assertWrite(t, linker, input, expected)
}

func TestLinker_IssueRefInsideOSC8Untouched(t *testing.T) {
	repoDir := makeGitMainCheckout(t, filepath.Join(t.TempDir(), "repo"), "ref: refs/heads/main\n")
	gitTestWriteFile(t, filepath.Join(repoDir, ".git", "config"),
		"[remote \"origin\"]\n\turl = https://github.com/mash/osc8wrap.git\n")

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:   &buf,
		Cwd:      repoDir,
		Hostname: "testhost",
		Scheme:   "file",
		Domains:  []string{"github.com"},
	})
	input := "see \x1b]8;;https://example.com\x1b\\#27081\x1b]8;;\x1b\\\n"
	assertWrite(t, linker, input, input)
}

func TestLinker_RepoIssueRefs(t *testing.T) {
	repoDir := makeGitMainCheckout(t, filepath.Join(t.TempDir(), "repo"), "ref: refs/heads/main\n")
	gitTestWriteFile(t, filepath.Join(repoDir, ".git", "config"),
		"[remote \"origin\"]\n\turl = https://github.com/mash/osc8wrap.git\n")
	for _, tt := range []struct {
		name, org, input, slug, display string
	}{
		{"repo reference", "example", "cloud#1436", "example/cloud", "cloud#1436"},
		{"markdown bold", "example", "**cloud#1436**", "example/cloud", "cloud#1436"},
		{"dotted repo", "example", "cloud.api#1436", "example/cloud.api", "cloud.api#1436"},
		{"hyphen and underscore", "example-org", "cloud_api-v2#1436", "example-org/cloud_api-v2", "cloud_api-v2#1436"},
		{"explicit owner wins", "example", "other/cloud.api#1436", "other/cloud.api", "other/cloud.api#1436"},
		{"bare reference retains origin", "example", "#1436", "mash/osc8wrap", "#1436"},
		{"unset leaves repo plain", "", "cloud#1436", "", ""},
		{"invalid org", "example/other", "cloud#1436", "", ""},
		{"invalid repo path", "example", "a/b/cloud#1436", "", ""},
		{"email-like text", "example", "user@cloud#1436", "", ""},
		{"html entity", "example", "&#38;", "", ""},
		{"too many digits", "example", "cloud#1234567890", "", ""},
		{"trailing letter", "example", "cloud#1436abc", "", ""},
		{"existing hyperlink", "example", "\x1b]8;;https://example.com\x1b\\cloud#1436\x1b]8;;\x1b\\", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{Output: &buf, Cwd: repoDir, GitHubOrg: tt.org})
			want := tt.input
			if tt.slug != "" {
				link := "\x1b]8;;https://github.com/" + tt.slug + "/pull/1436\x1b\\" + tt.display + "\x1b]8;;\x1b\\"
				want = strings.Replace(tt.input, tt.display, link, 1)
			}
			assertWrite(t, linker, tt.input, want)
		})
	}

	// Styled tokens split across writes must retain the entire reference.
	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{Output: &buf, Cwd: t.TempDir(), GitHubOrg: "example", SymbolLinks: true})
	for _, chunk := range []string{"\x1b[1mcl", "oud#14", "36\x1b[0m"} {
		if _, err := linker.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	want := "\x1b[1m\x1b]8;;https://github.com/example/cloud/pull/1436\x1b\\cloud#1436\x1b]8;;\x1b\\\x1b[0m"
	if buf.String() != want {
		t.Errorf("split styled reference = %q, want %q", buf.String(), want)
	}
}

func TestWSLFileURL(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"/home/user/report.txt", "file://wsl.localhost/Ubuntu/home/user/report.txt"},
		{"/tmp", "file://wsl.localhost/Ubuntu/tmp"},
		{"/mnt/c/Users/me/doc.txt", "file:///C:/Users/me/doc.txt"},
		{"/mnt/d", "file:///D:/"},
		{"/mnt/wsl/shared", "file://wsl.localhost/Ubuntu/mnt/wsl/shared"},
		{"/mnt/", "file://wsl.localhost/Ubuntu/mnt/"},
	}
	for _, tt := range tests {
		if got := wslFileURL("Ubuntu", tt.path); got != tt.want {
			t.Errorf("wslFileURL(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

func TestLinker_WSLDistroLinksWindowsPaths(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	if err := os.WriteFile(testFile, []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	testFile, _ = filepath.EvalSymlinks(testFile)

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:    &buf,
		Cwd:       tmpDir,
		Hostname:  "testhost",
		WSLDistro: "Ubuntu",
		Scheme:    "file",
	})
	assertWrite(t, linker, "see "+testFile+":3\n",
		"see \x1b]8;;file://wsl.localhost/Ubuntu"+testFile+"\x1b\\"+testFile+":3\x1b]8;;\x1b\\\n")
}

func TestLinker_WSLDistroIgnoredForEditorSchemes(t *testing.T) {
	tmpDir := t.TempDir()
	testFile := filepath.Join(tmpDir, "test.go")
	if err := os.WriteFile(testFile, []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	testFile, _ = filepath.EvalSymlinks(testFile)

	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{
		Output:    &buf,
		Cwd:       tmpDir,
		Hostname:  "testhost",
		WSLDistro: "Ubuntu",
		Scheme:    "vscode",
	})
	assertWrite(t, linker, "see "+testFile+"\n",
		"see \x1b]8;;vscode://file"+testFile+"\x1b\\"+testFile+"\x1b]8;;\x1b\\\n")
}

func TestLinker_WSLDistroRewritesExistingFileLinks(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "file link with an id and BEL terminator",
			input: "see \x1b]8;id=1;file:///tmp/a.png\x07a.png\x1b]8;;\x07\n",
			want:  "see \x1b]8;id=1;file://wsl.localhost/Ubuntu/tmp/a.png\x07a.png\x1b]8;;\x07\n",
		},
		{
			name:  "file link on a Windows drive",
			input: "\x1b]8;;file:///mnt/c/Users/me/a.txt\x1b\\a.txt\x1b]8;;\x1b\\\n",
			want:  "\x1b]8;;file:///C:/Users/me/a.txt\x1b\\a.txt\x1b]8;;\x1b\\\n",
		},
		{
			name:  "file link with the Linux hostname",
			input: "\x1b]8;;file://testhost/tmp/a.png\x1b\\a\x1b]8;;\x1b\\\n",
			want:  "\x1b]8;;file://wsl.localhost/Ubuntu/tmp/a.png\x1b\\a\x1b]8;;\x1b\\\n",
		},
		{
			name:  "file link to another host",
			input: "\x1b]8;;file://server/share/a.png\x1b\\a\x1b]8;;\x1b\\\n",
			want:  "\x1b]8;;file://server/share/a.png\x1b\\a\x1b]8;;\x1b\\\n",
		},
		{
			name:  "https link",
			input: "\x1b]8;;https://example.com/x\x1b\\x\x1b]8;;\x1b\\\n",
			want:  "\x1b]8;;https://example.com/x\x1b\\x\x1b]8;;\x1b\\\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			linker := NewLinker(LinkerOptions{
				Output:    &buf,
				Cwd:       t.TempDir(),
				Hostname:  "testhost",
				WSLDistro: "Ubuntu",
				Scheme:    "file",
			})
			assertWrite(t, linker, tt.input, tt.want)
		})
	}
}

func TestLinker_ExistingFileLinksUnchangedOutsideWSL(t *testing.T) {
	var buf bytes.Buffer
	linker := NewLinker(LinkerOptions{Output: &buf, Cwd: t.TempDir(), Hostname: "testhost", Scheme: "file"})
	in := "\x1b]8;;file:///tmp/a.png\x1b\\a\x1b]8;;\x1b\\\n"
	assertWrite(t, linker, in, in)
}
