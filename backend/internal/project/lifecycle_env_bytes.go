// Source: docklet-next/issues/844
// Revision: 4085e2fc9bea02a0bf98188b63b37a79547579d1
// Retrieved: 2026-12-12
// License: Apache-2.0
// Deviations: Original byte-span dotenv assignment editor and descriptor identity checks.

package project

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

func rewriteEnvAssignment(content []byte, variable, value string) ([]byte, error) {
	lines := bytes.SplitAfter(content, []byte("\n"))
	index, start, end := -1, 0, 0
	quote := byte(0)
	for i, line := range lines {
		raw := strings.TrimRight(string(line), "\r\n")
		offset := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if strings.HasPrefix(raw[offset:], "export ") || strings.HasPrefix(raw[offset:], "export\t") {
			offset += len("export ")
		}
		eq := strings.IndexByte(raw[offset:], '=')
		if eq < 0 || strings.TrimSpace(raw[offset:offset+eq]) != variable {
			continue
		}
		begin := offset + eq + 1
		for begin < len(raw) && (raw[begin] == ' ' || raw[begin] == '\t') {
			begin++
		}
		finish := len(raw)
		q := byte(0)
		if begin < finish && (raw[begin] == '\'' || raw[begin] == '"') {
			q = raw[begin]
			close := begin + 1
			for close < finish {
				if raw[close] == '\\' {
					close += 2
					continue
				}
				if raw[close] == q {
					break
				}
				close++
			}
			if close >= finish {
				return nil, bindingFailure("", "variable-shape")
			}
			finish = close + 1
		} else {
			for j := begin; j < len(raw); j++ {
				if raw[j] == '#' && j > begin && (raw[j-1] == ' ' || raw[j-1] == '\t') {
					finish = j
					break
				}
			}
			for finish > begin && (raw[finish-1] == ' ' || raw[finish-1] == '\t') {
				finish--
			}
		}
		if begin < len(raw) && raw[begin] == '#' && begin > offset+eq+1 {
			begin, finish = offset+eq+1, offset+eq+1
		}
		index, start, end, quote = i, begin, finish, q
	}
	encode := func(q byte) string {
		if q == '\'' {
			return "'" + strings.ReplaceAll(value, "'", "\\'") + "'"
		}
		if q == '"' {
			return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$").Replace(value) + "\""
		}
		return value
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return nil, bindingFailure("", "variable-shape")
	}
	if quote == 0 && strings.ContainsAny(value, " \t#'\"$\\") {
		quote = '"'
	}
	if index >= 0 {
		line := lines[index]
		lines[index] = append(append(append([]byte{}, line[:start]...), []byte(encode(quote))...), line[end:]...)
		return bytes.Join(lines, nil), nil
	}
	ending := "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		ending = "\r\n"
	}
	result := bytes.Clone(content)
	if len(result) > 0 && result[len(result)-1] != '\n' {
		result = append(result, ending...)
	}
	return append(result, []byte(variable+"="+encode(quote)+ending)...), nil
}

// Open every directory without following links and compare the descriptors with
// the path immediately before effects. The lifecycle writer itself stays in place.
type envPathGuardKey struct{}

// envPathBeforeVerify lets tests change the path between opening and the final check.
var envPathBeforeVerify func(*envPathGuard)

type envPathGuard struct {
	missing string
	files   []*os.File
	paths   []string
}

func (g *envPathGuard) close() {
	for _, file := range g.files {
		_ = file.Close()
	}
}
func (g *envPathGuard) verify() error {
	if g.missing != "" {
		if _, err := os.Lstat(g.missing); !os.IsNotExist(err) {
			return bindingFailure("", "variable-external")
		}
	}
	for i, file := range g.files {
		held, err := file.Stat()
		if err != nil {
			return bindingFailure("", "variable-external")
		}
		current, err := os.Lstat(g.paths[i])
		if err != nil || !os.SameFile(held, current) || current.Mode()&os.ModeSymlink != 0 {
			return bindingFailure("", "variable-external")
		}
	}
	return nil
}
func openEnvPath(root string, missing bool) (*envPathGuard, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return nil, bindingFailure("", "variable-external")
	}
	g := &envPathGuard{}
	fail := func() (*envPathGuard, error) { g.close(); return nil, bindingFailure("", "variable-external") }
	// A guard is returned only after its final identity check; a failed check closes what it opened.
	done := func() (*envPathGuard, error) {
		if envPathBeforeVerify != nil {
			envPathBeforeVerify(g)
		}
		if err := g.verify(); err != nil {
			g.close()
			return nil, err
		}
		return g, nil
	}
	path := string(filepath.Separator)
	parts := append(strings.Split(strings.TrimPrefix(absolute, path), path), ".env")
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if i == len(parts)-1 && missing && os.IsNotExist(err) {
			g.missing = path
			return done()
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 || i < len(parts)-1 && !info.IsDir() || i == len(parts)-1 && !info.Mode().IsRegular() {
			return fail()
		}
		file, err := os.Open(path)
		if err != nil {
			return fail()
		}
		g.files = append(g.files, file)
		g.paths = append(g.paths, path)
		actual, err := file.Stat()
		if err != nil || !os.SameFile(info, actual) {
			return fail()
		}
	}
	return done()
}
func checkEnvPath(root string, missing bool) error {
	g, err := openEnvPath(root, missing)
	if g != nil {
		defer g.close()
	}
	return err
}

func (g *envPathGuard) created() error {
	if g.missing == "" {
		return nil
	}
	path := g.missing
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return bindingFailure("", "variable-external")
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	g.files = append(g.files, file)
	g.paths = append(g.paths, path)
	g.missing = ""
	return g.verify()
}
