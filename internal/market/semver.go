package market

import (
	"strconv"
	"strings"
)

type parsedSemver struct {
	nums  [3]int
	pre   string
	valid bool
}

func parseSemver(raw string) parsedSemver {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return parsedSemver{}
	}
	var nums [3]int
	for i, p := range parts {
		if p == "" {
			return parsedSemver{}
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return parsedSemver{}
		}
		nums[i] = n
	}
	return parsedSemver{nums: nums, pre: pre, valid: true}
}

// CompareVersion compares two version strings using semantic versioning semantics (with optional leading "v"),
// returning -1 if a < b, 0 if equal, and +1 if a > b.
func CompareVersion(a, b string) int {
	pa, pb := parseSemver(a), parseSemver(b)
	if !pa.valid || !pb.valid {
		ta, tb := strings.TrimSpace(a), strings.TrimSpace(b)
		if ta < tb {
			return -1
		}
		if ta > tb {
			return 1
		}
		return 0
	}
	for i := range 3 {
		if pa.nums[i] < pb.nums[i] {
			return -1
		}
		if pa.nums[i] > pb.nums[i] {
			return 1
		}
	}
	switch {
	case pa.pre == "" && pb.pre == "":
		return 0
	case pa.pre == "":
		return 1
	case pb.pre == "":
		return -1
	default:
		return comparePrerelease(pa.pre, pb.pre)
	}
}

func comparePrerelease(a, b string) int {
	ap := strings.Split(a, ".")
	bp := strings.Split(b, ".")
	limit := min(len(ap), len(bp))
	for i := range limit {
		if ap[i] == bp[i] {
			continue
		}
		an, aErr := strconv.Atoi(ap[i])
		bn, bErr := strconv.Atoi(bp[i])
		switch {
		case aErr == nil && bErr == nil:
			if an < bn {
				return -1
			}
			return 1
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		case ap[i] < bp[i]:
			return -1
		default:
			return 1
		}
	}
	if len(ap) < len(bp) {
		return -1
	}
	if len(ap) > len(bp) {
		return 1
	}
	return 0
}
