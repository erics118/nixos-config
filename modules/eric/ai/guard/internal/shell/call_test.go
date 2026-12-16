package shell

import (
	"strings"
	"testing"
	"time"
)

// each level of nesting costs a pass over the text, so a deep program must not take one per level
func TestMaskAwkParensIsCapped(t *testing.T) {
	if got := maskAwkParens(`print ((a > b) > c) > "f"`); strings.Count(got, ">") != 1 {
		t.Errorf("got %q, want only the redirect's > left", got)
	}
	n := 20000
	start := time.Now()
	maskAwkParens("print " + strings.Repeat("(", n) + "a > b" + strings.Repeat(")", n))
	if took := time.Since(start); took > time.Second {
		t.Errorf("%d nested parentheses took %v", n, took)
	}
}
