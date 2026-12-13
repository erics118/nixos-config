package shell

import (
	"regexp"
	"slices"
	"strings"
)

func LineMatch(re *regexp.Regexp, s string) bool {
	return slices.ContainsFunc(strings.Split(s, "\n"), re.MatchString)
}

func lineSubmatches(re *regexp.Regexp, s string) []string {
	var out []string
	for line := range strings.SplitSeq(s, "\n") {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			out = append(out, m[1])
		}
	}
	return out
}
