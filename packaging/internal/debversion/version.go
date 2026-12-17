package debversion

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Ordering is the dpkg comparison result.
type Ordering int

const (
	OrderingLess    Ordering = -1
	OrderingEqual   Ordering = 0
	OrderingGreater Ordering = 1
)

// DebVersionParts is a parsed Debian version.
type DebVersionParts struct {
	Epoch    string
	Upstream string
	Revision string
}

func orderAt(s string, i int) int {
	if i >= len(s) {
		return 0
	}
	c := s[i]
	if c >= '0' && c <= '9' {
		return 0
	}
	if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
		return int(c)
	}
	if c == '~' {
		return -1
	}
	if c == 0 {
		return 0
	}
	return int(c) + 256
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func compareParts(a, b string) Ordering {
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		firstDiff := 0
		for (i < len(a) && !isDigit(a[i])) || (j < len(b) && !isDigit(b[j])) {
			ac := orderAt(a, i)
			bc := orderAt(b, j)
			if ac != bc {
				if ac < bc {
					return OrderingLess
				}
				return OrderingGreater
			}
			i++
			j++
		}
		for i < len(a) && a[i] == '0' {
			i++
		}
		for j < len(b) && b[j] == '0' {
			j++
		}
		for i < len(a) && j < len(b) && isDigit(a[i]) && isDigit(b[j]) {
			if firstDiff == 0 {
				firstDiff = int(a[i]) - int(b[j])
			}
			i++
			j++
		}
		if i < len(a) && isDigit(a[i]) {
			return OrderingGreater
		}
		if j < len(b) && isDigit(b[j]) {
			return OrderingLess
		}
		if firstDiff != 0 {
			if firstDiff < 0 {
				return OrderingLess
			}
			return OrderingGreater
		}
	}
	return OrderingEqual
}

var (
	epochPattern    = regexp.MustCompile("^([0-9]+):(.*)$")
	upstreamPattern = regexp.MustCompile("^[0-9][0-9A-Za-z.+~-]*$")
	revisionPattern = regexp.MustCompile("^[0-9A-Za-z.+~]*$")
)

func ParseDebVersion(version string) (DebVersionParts, error) {
	rest := version
	epoch := "0"
	if match := epochPattern.FindStringSubmatch(version); match != nil {
		epoch = match[1]
		rest = match[2]
	}
	if rest == "" {
		return DebVersionParts{}, fmt.Errorf("Invalid package version: %s", version)
	}
	separator := strings.LastIndex(rest, "-")
	upstream := rest
	revision := ""
	if separator != -1 {
		upstream = rest[:separator]
		revision = rest[separator+1:]
	}
	if !upstreamPattern.MatchString(upstream) {
		return DebVersionParts{}, fmt.Errorf("Invalid package version: %s", version)
	}
	if revision != "" && !revisionPattern.MatchString(revision) {
		return DebVersionParts{}, fmt.Errorf("Invalid package version: %s", version)
	}
	return DebVersionParts{Epoch: epoch, Upstream: upstream, Revision: revision}, nil
}

func compareEpochs(a, b string) Ordering {
	trim := func(value string) string {
		i := 0
		for i < len(value)-1 && value[i] == '0' {
			i++
		}
		return value[i:]
	}
	na, nb := trim(a), trim(b)
	if len(na) != len(nb) {
		if len(na) < len(nb) {
			return OrderingLess
		}
		return OrderingGreater
	}
	if na == nb {
		return OrderingEqual
	}
	if na < nb {
		return OrderingLess
	}
	return OrderingGreater
}

func CompareDebVersions(a, b string) (Ordering, error) {
	pa, err := ParseDebVersion(a)
	if err != nil {
		return 0, err
	}
	pb, err := ParseDebVersion(b)
	if err != nil {
		return 0, err
	}
	return compareParsed(pa, pb), nil
}

func compareParsed(pa, pb DebVersionParts) Ordering {
	if order := compareEpochs(pa.Epoch, pb.Epoch); order != OrderingEqual {
		return order
	}
	if order := compareParts(pa.Upstream, pb.Upstream); order != OrderingEqual {
		return order
	}
	return compareParts(pa.Revision, pb.Revision)
}

// SortDebVersions returns a sorted copy in ascending dpkg order.
func SortDebVersions(versions []string) ([]string, error) {
	parsed := make([]DebVersionParts, len(versions))
	for index, version := range versions {
		parts, err := ParseDebVersion(version)
		if err != nil {
			return nil, err
		}
		parsed[index] = parts
	}
	indexes := make([]int, len(versions))
	for index := range indexes {
		indexes[index] = index
	}
	slices.SortStableFunc(indexes, func(i, j int) int {
		return cmp.Compare(compareParsed(parsed[i], parsed[j]), OrderingEqual)
	})
	out := make([]string, len(versions))
	for position, index := range indexes {
		out[position] = versions[index]
	}
	return out, nil
}
