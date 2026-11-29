package env

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/froeschke/serve/internal/state"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func Parse(data []byte) (map[string]string, error) {
	out := map[string]string{}
	content := strings.TrimPrefix(string(data), "\ufeff")
	lines := strings.Split(content, "\n")
	for i := 0; i < len(lines); i++ {
		lineNo := i + 1
		line := strings.TrimSuffix(lines[i], "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "export ")
		key, rest, ok := strings.Cut(trimmed, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", lineNo)
		}
		key = strings.TrimSpace(key)
		if !keyPattern.MatchString(key) {
			return nil, fmt.Errorf("line %d: invalid variable name %q", lineNo, key)
		}
		rest = strings.TrimSpace(rest)
		if rest == "" {
			out[key] = ""
			continue
		}
		switch rest[0] {
		case '"':
			value, consumed, err := parseDoubleQuoted(rest[1:], lines, i)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNo, err)
			}
			out[key] = value
			i = consumed
		case '\'':
			end := strings.IndexByte(rest[1:], '\'')
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated single-quoted value", lineNo)
			}
			out[key] = rest[1 : 1+end]
		default:
			out[key] = unquotedValue(rest)
		}
	}
	return out, nil
}

func parseDoubleQuoted(rest string, lines []string, startLine int) (string, int, error) {
	var b strings.Builder
	i, line := 0, startLine
	for {
		for ; i < len(rest); i++ {
			c := rest[i]
			if c == '\\' && i+1 < len(rest) {
				i++
				switch rest[i] {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				case '$':
					b.WriteByte('$')
				default:
					b.WriteByte('\\')
					b.WriteByte(rest[i])
				}
				continue
			}
			if c == '"' {
				return b.String(), line, nil
			}
			b.WriteByte(c)
		}
		line++
		if line >= len(lines) {
			return "", 0, fmt.Errorf("unterminated double-quoted value")
		}
		b.WriteByte('\n')
		rest = strings.TrimSuffix(lines[line], "\r")
		i = 0
	}
}

func unquotedValue(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return strings.TrimSpace(s[:i])
		}
	}
	return strings.TrimSpace(s)
}

func ParseFile(path string) (map[string]string, bool, error) {
	b, err := state.ReadFileIfExists(path)
	if err != nil {
		return nil, false, err
	}
	if b == nil {
		return map[string]string{}, false, nil
	}
	values, err := Parse(b)
	if err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	return values, true, nil
}

func CopyIfAbsent(source, dest string) (bool, error) {
	if _, err := os.Lstat(dest); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("inspect %s: %w", dest, err)
	}
	b, err := os.ReadFile(source)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", source, err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, err
	}
	if err := os.WriteFile(dest, b, 0o600); err != nil {
		return false, fmt.Errorf("write %s: %w", dest, err)
	}
	return true, nil
}

func IsSecretKey(key string) bool {
	upper := strings.ToUpper(key)
	for _, marker := range []string{"PASSWORD", "PASSWD", "SECRET", "TOKEN", "PRIVATE", "CREDENTIAL", "APP_KEY", "AUTH"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

func Redact(key, value string) string {
	if IsSecretKey(key) {
		if value == "" {
			return ""
		}
		return "********"
	}
	return RedactURLPassword(value)
}

func RedactURLPassword(value string) string {
	scheme := strings.Index(value, "://")
	if scheme < 0 {
		return value
	}
	rest := value[scheme+3:]
	at := strings.IndexByte(rest, '@')
	if at < 0 {
		return value
	}
	userinfo := rest[:at]
	colon := strings.IndexByte(userinfo, ':')
	if colon < 0 {
		return value
	}
	return value[:scheme+3] + userinfo[:colon] + ":********" + rest[at:]
}

func RedactedMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = Redact(k, v)
	}
	return out
}
