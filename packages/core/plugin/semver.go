package plugin

import (
	"fmt"
	"strconv"
	"strings"
)

// version is a semantic version. A missing minor or patch is zero.
type version struct {
	major, minor, patch int
	pre                 string
}

func parseVersion(s string) (version, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return version{}, fmt.Errorf("empty version")
	}
	main, pre, hasPre := strings.Cut(s, "-")
	if hasPre && (pre == "" || strings.ContainsAny(pre, " +")) {
		return version{}, fmt.Errorf("bad prerelease")
	}
	parts := strings.Split(main, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return version{}, fmt.Errorf("use major.minor.patch")
	}
	nums := [3]int{}
	for i, part := range parts {
		if part == "" || (len(part) > 1 && part[0] == '0') {
			return version{}, fmt.Errorf("bad number %q", part)
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return version{}, fmt.Errorf("bad number %q", part)
		}
		nums[i] = n
	}
	return version{major: nums[0], minor: nums[1], patch: nums[2], pre: pre}, nil
}

func (v version) cmp(o version) int {
	if v.major != o.major {
		return cmpInt(v.major, o.major)
	}
	if v.minor != o.minor {
		return cmpInt(v.minor, o.minor)
	}
	if v.patch != o.patch {
		return cmpInt(v.patch, o.patch)
	}
	if v.pre == o.pre {
		return 0
	}
	if v.pre == "" {
		return 1
	}
	if o.pre == "" {
		return -1
	}
	if v.pre < o.pre {
		return -1
	}
	return 1
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// versionSatisfies reports whether version matches a range such as
// ">=0.9", "^1.2.0", or ">=1.0.0 <2.0.0".
func versionSatisfies(v, expr string) (bool, error) {
	parsed, err := parseVersion(v)
	if err != nil {
		return false, err
	}
	expr = strings.TrimSpace(expr)
	if expr == "" || expr == "*" || expr == "x" {
		return true, nil
	}
	if strings.Contains(expr, "||") {
		return false, fmt.Errorf("or-ranges are outside this spec")
	}
	for _, part := range strings.Fields(expr) {
		ok, err := matchPart(part, parsed)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

func validRange(expr string) error {
	_, err := versionSatisfies("0.0.0", expr)
	if err != nil && strings.Contains(err.Error(), "empty version") {
		return err
	}
	// 0.0.0 may simply not satisfy the range. A syntax error is an error
	// from matchPart, which versionSatisfies returns only when a part is
	// malformed. Re-parse the parts directly.
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return fmt.Errorf("empty range")
	}
	if expr == "*" || expr == "x" {
		return nil
	}
	if strings.Contains(expr, "||") {
		return fmt.Errorf("or-ranges are outside this spec")
	}
	for _, part := range strings.Fields(expr) {
		if _, err := matchPart(part, version{}); err != nil {
			return err
		}
	}
	return nil
}

func matchPart(part string, v version) (bool, error) {
	op := "="
	rest := part
	switch {
	case strings.HasPrefix(part, ">="):
		op, rest = ">=", part[2:]
	case strings.HasPrefix(part, "<="):
		op, rest = "<=", part[2:]
	case strings.HasPrefix(part, ">"):
		op, rest = ">", part[1:]
	case strings.HasPrefix(part, "<"):
		op, rest = "<", part[1:]
	case strings.HasPrefix(part, "=="):
		op, rest = "=", part[2:]
	case strings.HasPrefix(part, "="):
		op, rest = "=", part[1:]
	case strings.HasPrefix(part, "^"):
		return matchCaret(part[1:], v)
	case strings.HasPrefix(part, "~"):
		return matchTilde(part[1:], v)
	}
	bound, err := parseVersion(rest)
	if err != nil {
		return false, fmt.Errorf("bad range %q", part)
	}
	c := v.cmp(bound)
	switch op {
	case "=":
		return c == 0, nil
	case ">":
		return c > 0, nil
	case ">=":
		return c >= 0, nil
	case "<":
		return c < 0, nil
	case "<=":
		return c <= 0, nil
	default:
		return false, fmt.Errorf("bad range %q", part)
	}
}

func matchCaret(rest string, v version) (bool, error) {
	floor, err := parseVersion(rest)
	if err != nil {
		return false, fmt.Errorf("bad range %q", "^"+rest)
	}
	if v.cmp(floor) < 0 {
		return false, nil
	}
	var ceil version
	switch {
	case floor.major > 0:
		ceil = version{major: floor.major + 1}
	case floor.minor > 0:
		ceil = version{minor: floor.minor + 1}
	default:
		ceil = version{patch: floor.patch + 1}
	}
	return v.cmp(ceil) < 0, nil
}

func matchTilde(rest string, v version) (bool, error) {
	floor, err := parseVersion(rest)
	if err != nil {
		return false, fmt.Errorf("bad range %q", "~"+rest)
	}
	if v.cmp(floor) < 0 {
		return false, nil
	}
	ceil := version{major: floor.major, minor: floor.minor + 1}
	return v.cmp(ceil) < 0, nil
}
