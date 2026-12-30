// Package desktopoverrides reads opt-in, user-owned appimaged launcher overrides.
// This package has no dependencies outside the Go standard library.
package desktopoverrides

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"unicode/utf8"
)

// Image holds stable information used to select an override.
type Image struct {
	Path              string
	UpdateInformation string
}

// Override contains one validated override file. Desktop values apply only to
// [Desktop Entry], not to appimaged-owned fields or Desktop Actions.
type Override struct {
	Filename        string
	Checksum        string
	DesktopValues   map[string]string
	Environment     map[string]string
	AppendArguments string
	matchField      string
	matchValue      string
}

const maxOverrideSize = 1 << 20

var desktopKeyRE = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Read parses a single INI-like override, intentionally without variable
// interpolation. Values are literal and semicolons are never comments.
func Read(filename string) (*Override, error) {
	// A FIFO must not block the integration loop while waiting for a writer.
	// Inspect the opened file so symlinks to regular files still work.
	f, err := os.OpenFile(filename, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: expected a regular file", filename)
	}
	if info.Size() > maxOverrideSize {
		return nil, fmt.Errorf("%s: override exceeds 1 MiB", filename)
	}
	// The file may grow between Stat and Read. Read one extra byte to
	// distinguish an exact fit from truncated input.
	data, err := io.ReadAll(io.LimitReader(f, maxOverrideSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxOverrideSize {
		return nil, fmt.Errorf("%s: override exceeds 1 MiB", filename)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%s: expected UTF-8 text without NUL bytes", filename)
	}
	o := &Override{Filename: filename, Checksum: fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
		DesktopValues: make(map[string]string), Environment: make(map[string]string)}
	seen := make(map[string]bool)
	section := ""
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(nil, maxOverrideSize+1)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			switch section {
			case "Match", "Desktop Entry", "Environment", "Launch":
			default:
				return nil, fmt.Errorf("%s:%d: unsupported section %q", filename, lineNo, section)
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return nil, fmt.Errorf("%s:%d: expected section and KEY=value", filename, lineNo)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || strings.ContainsAny(key, "\r\n[]") {
			return nil, fmt.Errorf("%s:%d: invalid key", filename, lineNo)
		}
		unique := section + "/" + key
		if seen[unique] {
			return nil, fmt.Errorf("%s:%d: duplicate key %q", filename, lineNo, key)
		}
		seen[unique] = true
		switch section {
		case "Match":
			if key != "Path" && key != "PathGlob" && key != "UpdateInformation" {
				return nil, fmt.Errorf("%s:%d: unsupported match key %q", filename, lineNo, key)
			}
			if o.matchField != "" || value == "" {
				return nil, fmt.Errorf("%s:%d: exactly one non-empty match key is required", filename, lineNo)
			}
			o.matchField, o.matchValue = key, value
		case "Desktop Entry":
			if !desktopKeyRE.MatchString(key) || strings.ContainsRune(value, '\r') {
				return nil, fmt.Errorf("%s:%d: invalid desktop entry", filename, lineNo)
			}
			if reservedDesktopKey(key) {
				return nil, fmt.Errorf("%s:%d: appimaged owns desktop key %q", filename, lineNo, key)
			}
			o.DesktopValues[key] = value
		case "Environment":
			if !envNameRE.MatchString(key) || strings.ContainsAny(value, "\x00\r\n") {
				return nil, fmt.Errorf("%s:%d: invalid environment assignment", filename, lineNo)
			}
			o.Environment[key] = value
		case "Launch":
			if key != "AppendArguments" {
				return nil, fmt.Errorf("%s:%d: unsupported launch key %q", filename, lineNo, key)
			}
			if strings.ContainsAny(value, "\x00\r\n") {
				return nil, fmt.Errorf("%s:%d: invalid launch arguments", filename, lineNo)
			}
			o.AppendArguments = value
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	if o.matchField == "" {
		return nil, fmt.Errorf("%s: missing [Match]", filename)
	}
	if o.matchField == "PathGlob" {
		if _, err := filepath.Match(expandHome(o.matchValue), ""); err != nil {
			return nil, fmt.Errorf("%s: invalid PathGlob: %w", filename, err)
		}
	}
	if _, err := ComposeExec("/appimaged wrap /app.AppImage", o.Environment, o.AppendArguments); err != nil {
		return nil, fmt.Errorf("%s: invalid Exec override: %w", filename, err)
	}
	return o, nil
}

func reservedDesktopKey(key string) bool {
	if strings.HasPrefix(key, "X-AppImage-") {
		return true
	}
	switch key {
	case "Exec", "TryExec", "Actions", "X-ExecLocation":
		return true
	}
	return false
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	return path
}

func (o *Override) match(img Image) int {
	switch o.matchField {
	case "Path":
		if filepath.Clean(expandHome(o.matchValue)) == filepath.Clean(img.Path) {
			return 3
		}
	case "UpdateInformation":
		if img.UpdateInformation != "" && o.matchValue == img.UpdateInformation {
			return 2
		}
	case "PathGlob":
		ok, _ := filepath.Match(expandHome(o.matchValue), img.Path)
		if ok {
			return 1
		}
	}
	return 0
}

// Resolve finds a single matching override. Most-specific matches win:
// Path > UpdateInformation > PathGlob. Ambiguous same-priority matches are
// rejected. Invalid files are reported but do not prevent valid overrides.
func Resolve(dir string, img Image) (*Override, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	bestRank := 0
	var winners []*Override
	var warnings []error
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".conf" {
			continue
		}
		o, err := Read(filepath.Join(dir, entry.Name()))
		if err != nil {
			warnings = append(warnings, err)
			continue
		}
		rank := o.match(img)
		if rank > bestRank {
			bestRank = rank
			winners = []*Override{o}
		} else if rank != 0 && rank == bestRank {
			winners = append(winners, o)
		}
	}
	if len(winners) > 1 {
		names := make([]string, 0, len(winners))
		for _, o := range winners {
			names = append(names, o.Filename)
		}
		warnings = append(warnings, fmt.Errorf("ambiguous desktop overrides: %s", strings.Join(names, ", ")))
		return nil, errors.Join(warnings...)
	}
	if len(winners) == 1 {
		return winners[0], errors.Join(warnings...)
	}
	return nil, errors.Join(warnings...)
}

// execWords locates tokens without losing their original quoting.
func execWords(s string) ([][2]int, error) {
	words := make([][2]int, 0)
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i == len(s) {
			break
		}
		start := i
		quoted := false
		for i < len(s) && (quoted || (s[i] != ' ' && s[i] != '\t')) {
			switch s[i] {
			case '"':
				quoted = !quoted
			case '\\':
				if i+1 < len(s) {
					i++
				}
			}
			i++
		}
		if quoted {
			return nil, errors.New("unmatched double quote")
		}
		words = append(words, [2]int{start, i})
	}
	return words, nil
}

func isAssignment(word string) bool {
	word = strings.TrimPrefix(word, `"`)
	name, _, ok := strings.Cut(word, "=")
	return ok && envNameRE.MatchString(name)
}

// quoteExecLiteral quotes an argv token for Desktop Entry Exec syntax. Percent
// characters are doubled to prevent substitution of desktop field codes.
func quoteExecLiteral(s string) string {
	s = strings.ReplaceAll(s, "%", "%%")
	s = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)
	// Desktop Entry string unescaping happens before Exec tokenization.
	// Encode the backslashes generated by the quoting step a second time.
	s = strings.ReplaceAll(s, `\`, `\\`)
	return `"` + s + `"`
}

// ComposeExec adds environment variables and an argument fragment to a
// generated Exec line. AppImage-provided environment assignments are kept;
// user assignments are inserted after them so overrides win.
// AppendArguments is interpreted as Desktop Entry Exec syntax (not as a shell).
func ComposeExec(exec string, env map[string]string, appendArguments string) (string, error) {
	if strings.ContainsAny(exec, "\x00\r\n") || strings.ContainsAny(appendArguments, "\x00\r\n") {
		return "", errors.New("Exec contains control characters")
	}
	if _, err := execWords(appendArguments); err != nil {
		return "", err
	}
	if len(env) > 0 {
		keys := make([]string, 0, len(env))
		for key := range env {
			if !envNameRE.MatchString(key) || strings.ContainsAny(env[key], "\x00\r\n") {
				return "", fmt.Errorf("invalid environment variable %q", key)
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		assignments := make([]string, 0, len(keys))
		for _, key := range keys {
			assignments = append(assignments, quoteExecLiteral(key+"="+env[key]))
		}
		injected := strings.Join(assignments, " ")
		words, err := execWords(exec)
		if err != nil {
			return "", err
		}
		if len(words) == 0 {
			return "", errors.New("empty Exec")
		}
		start := 0
		prefixEnv := exec[words[0][0]:words[0][1]] == "env"
		if prefixEnv {
			start = 1
		}
		for start < len(words) && isAssignment(exec[words[start][0]:words[start][1]]) {
			start++
		}
		if prefixEnv {
			if start == len(words) {
				return "", errors.New("Exec env prefix lacks a command")
			}
			idx := words[start][0]
			exec = exec[:idx] + injected + " " + exec[idx:]
		} else if start > 0 {
			// Preserve assignments from the AppImage and place the user's
			// assignments last, so the user values take precedence.
			if start == len(words) {
				return "", errors.New("Exec assignments lack a command")
			}
			idx := words[start][0]
			exec = "env " + exec[:idx] + injected + " " + exec[idx:]
		} else {
			exec = "env " + injected + " " + exec
		}
	}
	if appendArguments != "" {
		exec += " " + appendArguments
	}
	return exec, nil
}
