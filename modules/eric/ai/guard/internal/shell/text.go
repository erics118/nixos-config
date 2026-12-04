package shell

import (
	"regexp"
	"slices"
	"strings"
)

// LineMatch reports a match on any line of s, as rg and grep search
func LineMatch(re *regexp.Regexp, s string) bool {
	return slices.ContainsFunc(strings.Split(s, "\n"), re.MatchString)
}

// lineSubmatches is every match of re's first group, line by line, as rg -o -r '$1' prints them
func lineSubmatches(re *regexp.Regexp, s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		for _, m := range re.FindAllStringSubmatch(line, -1) {
			out = append(out, m[1])
		}
	}
	return out
}
