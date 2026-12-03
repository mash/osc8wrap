package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type LinkerOptions struct {
	Output          io.Writer
	Cwd             string
	Hostname        string
	WSLDistro       string // WSL_DISTRO_NAME; file links then point at Windows paths
	Scheme          string
	GitHubOrg       string // default owner for repo#number references
	Domains         []string
	ResolveBasename bool
	ExcludeDirs     []string
	MaxWatches      int    // 0 means defaultMaxWatches
	Terminator      string // "st" (default, ESC \) or "bel" (0x07)
	SymbolLinks     bool
	DebugWrites     bool
	Scratchpad      *sessionScratchpad
}

type Linker struct {
	output          io.Writer
	cwd             string
	hostname        string
	wslDistro       string
	scheme          string
	githubOrg       string
	domains         []string
	urlPattern      *regexp.Regexp
	resolveBasename bool
	index           *FileIndex
	terminator      string
	symbolLinks     bool
	repo            *githubRepo
	scratchpad      *sessionScratchpad
	debugFile       *os.File
	writeSeq        int
	tokenizer       *AnsiTokenizer
	styled          bool   // true when inside SGR-styled text; enables symbol linking
	inOSC8          bool   // true when inside OSC8 hyperlink; disables all processing
	strippingOSC8   bool   // true when inside a malformed OSC8 we're stripping for re-processing
	pendingWord     []byte // trailing styled token chars from previous Write, awaiting continuation
}

func NewLinker(opts LinkerOptions) *Linker {
	scheme := opts.Scheme
	if scheme == "" {
		scheme = "file"
	}
	terminator := opts.Terminator
	if terminator == "" {
		terminator = "st"
	}
	l := &Linker{
		output:          opts.Output,
		cwd:             opts.Cwd,
		hostname:        opts.Hostname,
		wslDistro:       opts.WSLDistro,
		scheme:          scheme,
		domains:         opts.Domains,
		githubOrg:       opts.GitHubOrg,
		resolveBasename: opts.ResolveBasename,
		index:           NewFileIndex(opts.Cwd, opts.ExcludeDirs, opts.MaxWatches),
		terminator:      terminator,
		symbolLinks:     opts.SymbolLinks,
		tokenizer:       NewAnsiTokenizer(),
		scratchpad:      opts.Scratchpad,
	}
	l.repo = newGitHubRepo(opts.Cwd)
	l.urlPattern = l.buildPattern()
	if opts.DebugWrites {
		dir := filepath.Base(opts.Cwd)
		ts := time.Now().Format("20060102-150405")
		name := fmt.Sprintf("/tmp/osc8wrap-debug-%s-%s.log", dir, ts)
		f, err := os.Create(name)
		if err == nil {
			l.debugFile = f
			fmt.Fprintf(os.Stderr, "osc8wrap: debug writes log: %s\n", f.Name())
		}
	}
	return l
}

func (l *Linker) buildPattern() *regexp.Regexp {
	// group 1: http(s) URL
	pattern := `(https?://[^\s<>"'\x60\x00-\x1f\x7f]+)`

	// group 2: bare domain URL with boundary (github.com/..., etc.)
	// boundary is included to prevent file path pattern from matching domain names
	if len(l.domains) > 0 {
		escaped := make([]string, len(l.domains))
		for i, d := range l.domains {
			escaped[i] = regexp.QuoteMeta(d)
		}
		pattern += `|(?:^|[^/\w.-]|\x1b\[[0-9;]*m)((?:` + strings.Join(escaped, "|") + `)/[^\s<>"'\x60\x00-\x1f\x7f]+)`
	} else {
		pattern += `|(\b\B)` // impossible match, retaining group numbers
	}

	// Match references before file paths so dotted repo names are not
	// consumed as filenames. Exclude slug characters from the boundary to
	// avoid matching only the suffix of an invalid or nested repository name.
	pattern += `|(?:^|[^\w&/.@-]|\x1b\[[0-9;]*m)` +
		`((?:[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)?)?)` + // group 3: optional repo or owner/repo
		`#(\d{1,9})\b` // group 4: issue/PR number

	// file path pattern
	pattern += `|` +
		`(?:^|[^/\w.%+@\x{0080}-\x{10FFFF}-]|\x1b\[[0-9;]*m)` + // boundary: start of line, non-path char, or ANSI SGR
		`(` + // group 5: path
		`(?:~|\.{0,2})/[\w./%+@\x{0080}-\x{10FFFF}-]+(?:\.\w+)?` + // starts with ~/, /, ./, or ../: extension optional
		`|` +
		`[\w./%+@\x{0080}-\x{10FFFF}-]+\.\w+` + // no path prefix: extension required
		`|` +
		`\w+file` + // files ending with "file" (Makefile, Dockerfile, etc.)
		`)` +
		`(:\d+(?:[-:]\d+)?)?` // group 6: optional :line, :line:col, or :line-line

	return regexp.MustCompile(pattern)
}

func (l *Linker) Write(p []byte) (n int, err error) {
	l.writeSeq++
	if l.debugFile != nil {
		_, _ = fmt.Fprintf(l.debugFile, "=== Write #%d (%d bytes) ===\n", l.writeSeq, len(p))
		_, _ = fmt.Fprintf(l.debugFile, "Input:  %q\n", p)
	}

	tokens := l.tokenizer.Feed(p)
	var result bytes.Buffer

	for _, tok := range tokens {
		switch tok.Kind {
		case TokenText:
			data := tok.Data
			if len(l.pendingWord) > 0 {
				data = append(l.pendingWord, data...)
				l.pendingWord = nil
			}
			if l.symbolLinks && l.styled && !l.inOSC8 {
				head, tail := splitTrailingStyledToken(data)
				if len(tail) > 0 {
					l.pendingWord = make([]byte, len(tail))
					copy(l.pendingWord, tail)
				}
				data = head
			}
			if len(data) > 0 {
				result.Write(l.processTextWithState(data, l.styled, l.inOSC8))
			}
		case TokenSGR:
			l.flushPendingWord(&result)
			result.Write(tok.Data)
			l.styled = tok.Styled
		case TokenOSC8:
			l.flushPendingWord(&result)
			if tok.IsEnd {
				if l.strippingOSC8 {
					l.strippingOSC8 = false
					continue
				}
				result.Write(tok.Data)
				l.inOSC8 = false
				continue
			}
			if hasURIScheme(tok.URI) {
				result.Write(l.rewriteWSLFileLink(tok.Data, tok.URI))
				l.inOSC8 = true
			} else {
				l.strippingOSC8 = true
			}
		default:
			l.flushPendingWord(&result)
			result.Write(tok.Data)
		}
	}

	if l.debugFile != nil {
		_, _ = fmt.Fprintf(l.debugFile, "Output: %q\n\n", result.Bytes())
		_ = l.debugFile.Sync()
	}

	_, err = l.output.Write(result.Bytes())
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (l *Linker) flushPendingWord(buf *bytes.Buffer) {
	if len(l.pendingWord) == 0 {
		return
	}
	buf.Write(l.processTextWithState(l.pendingWord, l.styled, l.inOSC8))
	l.pendingWord = nil
}

// hasURIScheme reports whether uri begins with a valid RFC 3986 scheme
// followed by ':'. A well-formed OSC 8 hyperlink requires an absolute URI,
// so any link lacking a scheme is treated as malformed and stripped.
func hasURIScheme(uri []byte) bool {
	if len(uri) == 0 {
		return false
	}
	c := uri[0]
	if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
		return false
	}
	for i := 1; i < len(uri); i++ {
		c = uri[i]
		if c == ':' {
			return i > 0
		}
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '+' || c == '-' || c == '.' {
			continue
		}
		return false
	}
	return false
}

func splitTrailingStyledToken(data []byte) (head, tail []byte) {
	end := len(data)
	for end > 0 {
		b := data[end-1]
		if isStyledTrailingTokenChar(b) {
			end--
		} else {
			break
		}
	}
	return data[:end], data[end:]
}

func isStyledTrailingTokenChar(b byte) bool {
	// Keep UTF-8 bytes in the pending token so styled non-ASCII file paths
	// remain intact for file-path matching before symbol fallback.
	if b >= 0x80 {
		return true
	}
	if isWordChar(b) {
		return true
	}
	// '#' keeps an issue reference such as "#354" in one piece: without it
	// the head ends in a lone '#' and the flushed "354" becomes a symbol link.
	switch b {
	case '.', '/', '-', '%', '+', '@', ':', '~', '#':
		return true
	default:
		return false
	}
}

func (l *Linker) Flush() error {
	var buf bytes.Buffer
	l.flushPendingWord(&buf)

	for _, tok := range l.tokenizer.Flush() {
		buf.Write(tok.Data)
	}
	if buf.Len() > 0 {
		_, err := l.output.Write(buf.Bytes())
		return err
	}
	return nil
}

func (l *Linker) Close() error {
	if err := l.Flush(); err != nil {
		return err
	}
	if l.debugFile != nil {
		return l.debugFile.Close()
	}
	return nil
}

func (l *Linker) processTextWithState(data []byte, styled, inOSC8 bool) []byte {
	if inOSC8 {
		return data
	}

	matches := l.urlPattern.FindAllSubmatchIndex(data, -1)
	if len(matches) == 0 {
		if l.symbolLinks && styled {
			return l.replaceSymbolsStyledSegment(data)
		}
		return data
	}

	var result bytes.Buffer
	last := 0
	for _, m := range matches {
		fullStart, fullEnd := m[0], m[1]
		if fullStart > last {
			segment := data[last:fullStart]
			if l.symbolLinks && styled {
				result.Write(l.replaceSymbolsStyledSegment(segment))
			} else {
				result.Write(segment)
			}
		}

		if start, end, ok := submatch(m, 1); ok {
			wrapped, suffix := l.wrapURL(data[start:end])
			result.Write(wrapped)
			result.Write(suffix)
			last = fullEnd
			continue
		}

		if start, end, ok := submatch(m, 2); ok {
			prefix := data[fullStart:start]
			domainPart := data[start:end]
			result.Write(l.wrapBareDomain(prefix, domainPart))
			last = fullEnd
			continue
		}

		if numStart, numEnd, ok := submatch(m, 4); ok {
			// Group 3 (repo or owner/repo) always participates in this alternative,
			// even when it matches empty, so its start is the boundary between
			// the consumed prefix char and the reference text itself.
			refStart := m[2*3]
			var repoSlug []byte
			if start, end, ok := submatch(m, 3); ok {
				repoSlug = data[start:end]
			}
			prefix := data[fullStart:refStart]
			display := data[refStart:numEnd]
			result.Write(l.wrapIssueRef(prefix, repoSlug, data[numStart:numEnd], display))
			last = fullEnd
			continue
		}

		pathStart, pathEnd, ok := submatch(m, 5)
		if !ok {
			result.Write(data[fullStart:fullEnd])
			last = fullEnd
			continue
		}

		pathPart := data[pathStart:pathEnd]
		var locSuffix []byte
		if start, end, ok := submatch(m, 6); ok {
			locSuffix = data[start:end]
		}

		prefix := data[fullStart:pathStart]
		displayText := append(pathPart, locSuffix...)

		if replacement, ok := l.wrapFilePath(prefix, pathPart, locSuffix, displayText); ok {
			result.Write(replacement)
		} else {
			segment := data[fullStart:fullEnd]
			if l.symbolLinks && styled {
				result.Write(l.replaceSymbolsStyledSegment(segment))
			} else {
				result.Write(segment)
			}
		}
		last = fullEnd
	}

	if last < len(data) {
		segment := data[last:]
		if l.symbolLinks && styled {
			result.Write(l.replaceSymbolsStyledSegment(segment))
		} else {
			result.Write(segment)
		}
	}

	return result.Bytes()
}

func (l *Linker) resolvePath(path string) string {
	var absPath string
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		absPath = filepath.Join(home, path[2:])
	} else if filepath.IsAbs(path) {
		absPath = path
	} else {
		absPath = filepath.Join(l.cwd, path)
	}

	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return absPath
	}
	return resolved
}

func (l *Linker) pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (l *Linker) st() string {
	if l.terminator == "bel" {
		return "\x07"
	}
	return "\x1b\\"
}

func (l *Linker) osc8Link(url string, display []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x1b]8;;")
	buf.WriteString(url)
	buf.WriteString(l.st())
	buf.Write(display)
	buf.WriteString("\x1b]8;;")
	buf.WriteString(l.st())
	return buf.Bytes()
}

func (l *Linker) wrapFile(prefix []byte, absPath, locSuffix string, displayText []byte) []byte {
	var buf bytes.Buffer
	buf.Write(prefix)
	buf.Write(l.osc8Link(l.formatFileURL(absPath, locSuffix), displayText))
	return buf.Bytes()
}

func (l *Linker) formatFileURL(absPath, locSuffix string) string {
	if l.scheme == "file" {
		if l.wslDistro != "" {
			return wslFileURL(l.wslDistro, absPath)
		}
		return "file://" + l.hostname + absPath
	}
	return l.scheme + "://file" + absPath + normalizeLocSuffix(locSuffix)
}

// wslFileURL returns a file URL that Windows can open for a path inside a WSL distro.
// The Linux hostname means nothing to Windows, so a file:// link built from it opens
// nothing when the terminal runs on the Windows side (Windows Terminal, for instance).
// Windows reaches the distro's files through \\wsl.localhost\<distro>, and a drive
// mounted at /mnt/<letter> is a Windows drive, so it is linked directly.
func wslFileURL(distro, absPath string) string {
	if rest, ok := strings.CutPrefix(absPath, "/mnt/"); ok && len(rest) >= 1 &&
		rest[0] >= 'a' && rest[0] <= 'z' && (len(rest) == 1 || rest[1] == '/') {
		drivePath := rest[1:]
		if drivePath == "" {
			drivePath = "/"
		}
		return "file:///" + strings.ToUpper(rest[:1]) + ":" + drivePath
	}
	return "file://wsl.localhost/" + distro + absPath
}

// rewriteWSLFileLink points a file:// hyperlink that the wrapped program wrote
// itself (Claude Code links file paths, for instance) at the path Windows uses,
// as the links osc8wrap makes are under WSL. Other hyperlinks pass unchanged.
func (l *Linker) rewriteWSLFileLink(data, uri []byte) []byte {
	if l.wslDistro == "" || l.scheme != "file" {
		return data
	}
	rest, ok := bytes.CutPrefix(uri, []byte("file://"))
	if !ok {
		return data
	}
	slash := bytes.IndexByte(rest, '/')
	if slash < 0 {
		return data
	}
	if host := string(rest[:slash]); host != "" && host != "localhost" && host != l.hostname {
		return data
	}
	newURI := wslFileURL(l.wslDistro, string(rest[slash:]))
	return bytes.Replace(data, uri, []byte(newURI), 1)
}

func normalizeLocSuffix(s string) string {
	if len(s) == 0 {
		return s
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '-' {
			return s[:i] + ":1"
		}
	}
	return s
}

func (l *Linker) wrapURL(url []byte) ([]byte, []byte) {
	url, suffix := trimURLSuffix(url)
	return l.osc8Link(string(url), url), suffix
}

func trimURLSuffix(url []byte) ([]byte, []byte) {
	if len(url) == 0 || url[len(url)-1] != ')' {
		return url, nil
	}
	if bytes.IndexByte(url, '(') != -1 {
		return url, nil
	}
	return url[:len(url)-1], url[len(url)-1:]
}

func (l *Linker) wrapBareDomain(prefix, domain []byte) []byte {
	var buf bytes.Buffer
	buf.Write(prefix)
	buf.Write(l.osc8Link("https://"+string(domain), domain))
	return buf.Bytes()
}

// wrapIssueRef links #number via the current origin, repo#number via the
// configured organization, and owner/repo#number via its explicit owner.
// /pull/<n> serves both issues and PRs through GitHub's redirect.
func (l *Linker) wrapIssueRef(prefix, repoSlug, num, display []byte) []byte {
	var buf bytes.Buffer
	buf.Write(prefix)

	slug := string(repoSlug)
	if slug == "" && l.repo != nil {
		slug = l.repo.Slug()
	}
	if slug != "" && !strings.Contains(slug, "/") {
		if githubOrgPattern.MatchString(l.githubOrg) {
			slug = l.githubOrg + "/" + slug
		} else {
			slug = ""
		}
	}
	if slug == "" {
		buf.Write(display)
		return buf.Bytes()
	}

	url := "https://github.com/" + slug + "/pull/" + string(num)
	buf.Write(l.osc8Link(url, display))
	return buf.Bytes()
}

func (l *Linker) wrapFilePath(prefix, pathPart, locSuffix, displayText []byte) ([]byte, bool) {
	pathStr := string(pathPart)
	absPath := l.resolvePath(pathStr)
	if absPath == "" {
		return nil, false
	}

	if l.pathExists(absPath) {
		return l.wrapFile(prefix, absPath, string(locSuffix), displayText), true
	}

	// Try stripping git diff a/ or b/ prefix
	if stripped, ok := stripGitDiffPrefix(pathStr); ok {
		strippedAbs := l.resolvePath(stripped)
		if strippedAbs != "" && l.pathExists(strippedAbs) {
			return l.wrapFile(prefix, strippedAbs, string(locSuffix), displayText), true
		}
	}

	// Claude Code writes into its per-session scratchpad outside the working
	// tree and prints the result as a bare relative path, which the checks
	// above never resolve because the file does not exist under cwd.
	if l.scratchpad != nil {
		if p := l.scratchpad.Resolve(pathStr); p != "" {
			return l.wrapFile(prefix, p, string(locSuffix), displayText), true
		}
	}

	if !l.resolveBasename {
		return nil, false
	}
	absPath = l.index.Resolve(pathStr)
	if absPath == "" {
		return nil, false
	}
	return l.wrapFile(prefix, absPath, string(locSuffix), displayText), true
}

// stripGitDiffPrefix removes the "a/" or "b/" prefix that git diff adds to file paths.
func stripGitDiffPrefix(path string) (string, bool) {
	if len(path) > 2 && (path[0] == 'a' || path[0] == 'b') && path[1] == '/' {
		return path[2:], true
	}
	return "", false
}

func (l *Linker) StartIndexer(ctx context.Context) {
	if !l.resolveBasename {
		return
	}
	l.index.Start(ctx)
}

func (l *Linker) WaitForIndex(ctx context.Context) error {
	if !l.resolveBasename {
		return nil
	}
	return l.index.Wait(ctx)
}

// replaceSymbolsStyledSegment links identifiers in a styled text segment.
// It tracks dot-separated chains (e.g. "vscode.window.showMessage") so that
// each word's link carries the full qualified name up to that point, helping
// symbol-opener disambiguate common names like "Window".
func (l *Linker) replaceSymbolsStyledSegment(data []byte) []byte {
	var result bytes.Buffer
	// qualifiedName accumulates the dot-separated chain seen so far,
	// e.g. "ProgressLocation" → "ProgressLocation.Window"
	var qualifiedName []byte
	for i := 0; i < len(data); {
		if !isWordChar(data[i]) {
			// A dot between two words continues the qualified chain
			// rather than resetting it, so "Foo.Bar" links Bar as "Foo.Bar".
			if data[i] == '.' && len(qualifiedName) > 0 && i+1 < len(data) && isWordChar(data[i+1]) {
				result.WriteByte('.')
				qualifiedName = append(qualifiedName, '.')
				i++
				continue
			}
			qualifiedName = qualifiedName[:0]
			result.WriteByte(data[i])
			i++
			continue
		}

		start := i
		for i < len(data) && isWordChar(data[i]) {
			i++
		}
		word := data[start:i]
		qualifiedName = append(qualifiedName, word...)

		if len(word) >= 3 {
			isFunction := i < len(data) && data[i] == '('
			// word is the display text; qualifiedName is used in the URL
			result.Write(l.wrapSymbol(nil, word, qualifiedName, isFunction))
		} else {
			result.Write(word)
		}
	}

	return result.Bytes()
}

func isWordChar(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func submatch(match []int, group int) (start, end int, ok bool) {
	// submatch indices are 2 slots per group: [start, end].
	idx := group * 2
	if idx+1 >= len(match) {
		return 0, 0, false
	}
	start, end = match[idx], match[idx+1]
	// Treat empty or missing groups as not present.
	if start == -1 || end == -1 || start == end {
		return start, end, false
	}
	return start, end, true
}

// wrapSymbol wraps display text in an OSC 8 hyperlink pointing to symbol-opener.
// display is the visible text and symbol is used in the URL query parameter.
// They differ for qualified names: for "ProgressLocation.Window", the second
// word is wrapped with display="Window" and symbol="ProgressLocation.Window".
//
// Returns: {prefix}ESC]8;;{scheme}://maaashjp.symbol-opener?symbol={symbol}&cwd={cwd}[&kind=Function]ST{display}ESC]8;;ST
func (l *Linker) wrapSymbol(prefix, display, symbol []byte, isFunction bool) []byte {
	var urlBuf bytes.Buffer
	urlBuf.WriteString(l.scheme)
	urlBuf.WriteString("://maaashjp.symbol-opener?symbol=")
	urlBuf.Write(symbol)
	urlBuf.WriteString("&cwd=")
	urlBuf.WriteString(l.cwd)
	if isFunction {
		urlBuf.WriteString("&kind=Function")
	}

	var buf bytes.Buffer
	buf.Write(prefix)
	buf.Write(l.osc8Link(urlBuf.String(), display))
	return buf.Bytes()
}
