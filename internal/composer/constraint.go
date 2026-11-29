package composer

import (
	"fmt"
	"strconv"
	"strings"
)

type Version struct {
	Parts []int
	Pre   string
	Raw   string
}

func parseVersion(s string) (Version, error) {
	raw := s
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Version{}, fmt.Errorf("empty version")
	}
	if strings.HasPrefix(s, "dev-") {
		return Version{}, fmt.Errorf("branch version %q is not supported", raw)
	}

	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '@'); i >= 0 {
		s = s[:i]
	}
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	if s == "" {
		return Version{}, fmt.Errorf("invalid version %q", raw)
	}
	fields := strings.Split(s, ".")
	parts := make([]int, 0, 4)
	for _, f := range fields {
		if f == "" {
			return Version{}, fmt.Errorf("invalid version %q", raw)
		}
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid version %q", raw)
		}
		parts = append(parts, n)
	}
	for len(parts) < 4 {
		parts = append(parts, 0)
	}
	return Version{Parts: parts[:4], Pre: pre, Raw: raw}, nil
}

func (v Version) String() string {
	parts := make([]string, len(v.Parts))
	for i, p := range v.Parts {
		parts[i] = strconv.Itoa(p)
	}
	s := strings.Join(parts, ".")
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

func (v Version) compare(o Version) int {
	for i := 0; i < 4; i++ {
		if v.Parts[i] < o.Parts[i] {
			return -1
		}
		if v.Parts[i] > o.Parts[i] {
			return 1
		}
	}
	return comparePre(v.Pre, o.Pre)
}

func comparePre(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return 1
	}
	if b == "" {
		return -1
	}
	rank := func(p string) (int, int) {
		lower := strings.ToLower(p)
		switch {
		case strings.HasPrefix(lower, "dev"):
			return 0, 0
		case strings.HasPrefix(lower, "alpha"), strings.HasPrefix(lower, "a"):
			return 1, numericSuffix(lower)
		case strings.HasPrefix(lower, "beta"), strings.HasPrefix(lower, "b"):
			return 2, numericSuffix(lower)
		case strings.HasPrefix(lower, "rc"):
			return 3, numericSuffix(lower)
		default:
			return 4, 0
		}
	}
	ra, na := rank(a)
	rb, nb := rank(b)
	if ra != rb {
		if ra < rb {
			return -1
		}
		return 1
	}
	if na < nb {
		return -1
	}
	if na > nb {
		return 1
	}
	return strings.Compare(a, b)
}

func numericSuffix(s string) int {
	digits := ""
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits += string(r)
		} else if digits != "" {
			break
		}
	}
	n, _ := strconv.Atoi(digits)
	return n
}

type bound struct {
	op      string
	version Version
}

func (b bound) match(v Version) bool {
	c := v.compare(b.version)
	switch b.op {
	case ">=":
		return c >= 0
	case ">":
		return c > 0
	case "<=":
		return c <= 0
	case "<":
		return c < 0
	case "=":
		return c == 0
	case "!=":
		return c != 0
	}
	return false
}

type Constraint struct {
	groups [][]bound
	raw    string
}

func Any() Constraint { return Constraint{raw: "*"} }

func ParseConstraint(s string) (Constraint, error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return Constraint{}, fmt.Errorf("empty constraint")
	}
	if strings.HasPrefix(raw, "dev-") {
		return Constraint{}, fmt.Errorf("branch constraint %q is not supported", raw)
	}

	raw = stripStability(raw)
	if raw == "" || raw == "*" {
		return Constraint{groups: [][]bound{{}}, raw: "*"}, nil
	}
	parts := splitOR(raw)
	c := Constraint{raw: strings.TrimSpace(s)}
	for _, part := range parts {
		bounds, err := parseAnd(part)
		if err != nil {
			return Constraint{}, err
		}
		c.groups = append(c.groups, bounds)
	}
	if len(c.groups) == 0 {
		return Constraint{}, fmt.Errorf("invalid constraint %q", s)
	}
	return c, nil
}

func stripStability(s string) string {
	for {
		at := strings.LastIndex(s, "@")
		if at < 0 {
			return s
		}
		end := at + 1
		for end < len(s) && (isAlphaNum(s[end]) || s[end] == '-') {
			end++
		}
		s = strings.TrimSpace(s[:at] + s[end:])
	}
}

func isAlphaNum(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func splitOR(s string) []string {
	s = strings.ReplaceAll(s, "||", "\x00")
	s = strings.ReplaceAll(s, "|", "\x00")
	var out []string
	for _, p := range strings.Split(s, "\x00") {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseAnd(s string) ([]bound, error) {
	fields := strings.Fields(strings.ReplaceAll(s, ",", " "))

	var joined []string
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if isOperator(f) && i+1 < len(fields) {
			joined = append(joined, f+fields[i+1])
			i++
			continue
		}
		joined = append(joined, f)
	}
	var bounds []bound
	for i := 0; i < len(joined); i++ {
		tok := joined[i]
		if tok == "-" {
			if len(bounds) == 0 || i+1 >= len(joined) {
				return nil, fmt.Errorf("invalid hyphen range in %q", s)
			}
			lower := bounds[len(bounds)-1]
			bounds = bounds[:len(bounds)-1]
			upper, err := parseVersion(joined[i+1])
			if err != nil {
				return nil, err
			}
			if !strings.Contains(joined[i+1], ".") {

				bounds = append(bounds, bound{op: ">=", version: lower.version}, bound{op: "<", version: bumpMajor(upper)})
			} else {
				bounds = append(bounds, bound{op: ">=", version: lower.version}, bound{op: "<=", version: upper})
			}
			i++
			continue
		}
		bs, err := parseToken(tok)
		if err != nil {
			return nil, err
		}
		bounds = append(bounds, bs...)
	}
	return bounds, nil
}

func isOperator(s string) bool {
	switch s {
	case ">=", "<=", ">", "<", "=", "==", "!=", "<>", "^", "~":
		return true
	}
	return false
}

func parseToken(tok string) ([]bound, error) {
	tok = stripStability(tok)
	if tok == "" {
		return nil, nil
	}
	if tok == "*" || tok == "x" || tok == "X" {
		return nil, nil
	}
	op := ""
	for _, candidate := range []string{">=", "<=", "!=", "==", ">", "<", "=", "<>"} {
		if strings.HasPrefix(tok, candidate) {
			op = candidate
			tok = strings.TrimSpace(strings.TrimPrefix(tok, candidate))
			break
		}
	}
	if op == "<>" {
		op = "!="
	}
	if op == "==" {
		op = "="
	}
	if strings.HasPrefix(tok, "^") {
		v, err := parseVersion(strings.TrimPrefix(tok, "^"))
		if err != nil {
			return nil, err
		}
		return []bound{{op: ">=", version: v}, {op: "<", version: caretUpper(v)}}, nil
	}
	if strings.HasPrefix(tok, "~") {
		v, err := parseVersion(strings.TrimPrefix(tok, "~"))
		if err != nil {
			return nil, err
		}
		return []bound{{op: ">=", version: v}, {op: "<", version: tildeUpper(strings.TrimPrefix(tok, "~"), v)}}, nil
	}
	if hasWildcard(tok) {
		lo, hi, err := wildcardRange(tok)
		if err != nil {
			return nil, err
		}
		return []bound{{op: ">=", version: lo}, {op: "<", version: hi}}, nil
	}
	v, err := parseVersion(tok)
	if err != nil {
		return nil, err
	}
	if op == "" {
		op = "="
	}
	return []bound{{op: op, version: v}}, nil
}

func hasWildcard(s string) bool {
	for _, part := range strings.Split(s, ".") {
		if part == "*" || strings.EqualFold(part, "x") {
			return true
		}
	}
	return false
}

func wildcardRange(s string) (Version, Version, error) {
	fields := strings.Split(s, ".")
	var nums []int
	wildcardAt := -1
	for i, f := range fields {
		if f == "*" || strings.EqualFold(f, "x") {
			wildcardAt = i
			break
		}
		n, err := strconv.Atoi(strings.TrimPrefix(f, "v"))
		if err != nil {
			return Version{}, Version{}, fmt.Errorf("invalid wildcard version %q", s)
		}
		nums = append(nums, n)
	}
	if wildcardAt == 0 {
		return Version{Parts: []int{0, 0, 0, 0}}, Version{Parts: []int{999999, 0, 0, 0}}, nil
	}
	lo := make([]int, 4)
	copy(lo, nums)
	hi := make([]int, 4)
	copy(hi, nums)
	hi[wildcardAt-1]++
	for i := wildcardAt; i < 4; i++ {
		hi[i] = 0
	}
	return Version{Parts: lo}, Version{Parts: hi}, nil
}

func caretUpper(v Version) Version {
	up := append([]int(nil), v.Parts...)
	for i := 0; i < 3; i++ {
		if up[i] != 0 {
			up[i]++
			for j := i + 1; j < 4; j++ {
				up[j] = 0
			}
			return Version{Parts: up}
		}
	}
	up[3]++
	return Version{Parts: up}
}

func tildeUpper(raw string, v Version) Version {
	count := len(strings.Split(raw, "."))
	if count >= 3 {
		up := append([]int(nil), v.Parts...)
		up[1]++
		up[2], up[3] = 0, 0
		return Version{Parts: up}
	}
	return bumpMajor(v)
}

func bumpMajor(v Version) Version {
	up := append([]int(nil), v.Parts...)
	up[0]++
	up[1], up[2], up[3] = 0, 0, 0
	return Version{Parts: up}
}

func (c Constraint) Match(version string) bool {
	v, err := parseVersion(version)
	if err != nil {
		return false
	}
	return c.MatchVersion(v)
}

func (c Constraint) MatchVersion(v Version) bool {
	if len(c.groups) == 0 {
		return true
	}
	for _, group := range c.groups {
		ok := true
		for _, b := range group {
			if !b.match(v) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (c Constraint) String() string { return c.raw }

func ResolvePHP(candidates []string, constraints []Constraint) (string, error) {
	var matching []string
	for _, minor := range candidates {
		ok := true
		for _, c := range constraints {
			if !c.Match(minor + ".0") {
				ok = false
				break
			}
		}
		if ok {
			matching = append(matching, minor)
		}
	}
	if len(matching) == 0 {
		var parts []string
		for _, c := range constraints {
			parts = append(parts, c.String())
		}
		return "", fmt.Errorf("no supported PHP minor satisfies %s (supported: %s); set php.version in serve.yaml",
			strings.Join(parts, " AND "), strings.Join(candidates, ", "))
	}
	return matching[0], nil
}
