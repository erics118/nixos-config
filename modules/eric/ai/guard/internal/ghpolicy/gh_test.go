package ghpolicy

import (
	"strings"
	"testing"

	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
)

// every command the gh spec knows has a classification, and every classification names a known command
func TestGHComplete(t *testing.T) {
	known := map[string]bool{}
	var walk func(path []string, s *cli.Spec)
	walk = func(path []string, s *cli.Spec) {
		if len(path) > 0 {
			known[strings.Join(path, " ")] = true
		}
		if len(s.Sub) == 0 && len(path) > 0 && !classified(strings.Join(path, " ")) {
			t.Errorf("gh %s has no classification", strings.Join(path, " "))
		}
		for name, c := range s.Sub {
			walk(append(append([]string{}, path...), name), c)
		}
	}
	walk(nil, specs.GH)
	for k := range ghKinds {
		if !known[k] {
			t.Errorf("ghKinds lists gh %s, which the gh spec does not know", k)
		}
	}
	for k := range ghWhen {
		if !known[k] {
			t.Errorf("ghWhen lists gh %s, which the gh spec does not know", k)
		}
	}
}

func TestGHReads(t *testing.T) {
	reads := []string{
		"gh pr view 1", "gh pr ls", "gh issue ls", "gh repo ls o", "gh run ls", "gh cs ls", "gh rs ls", "gh ext ls",
		"gh browse 12", "gh browse -n", "gh completion -s zsh", "gh codespace logs", "gh codespace ports -c x",
		"gh issue artifact list 1", "gh event subscription view 1", "gh repo set-default --view",
		"gh issue develop 1 --list", "gh event listen --subscription abc", "gh notify -s", "gh actions-lock --no-fix",
		"gh skyline --art-only", "gh skyline", "gh markdown-preview", "gh pr checkout 1", "gh repo clone o/r",
		"gh pr comment --help", "gh --version", "gh version", "gh help pr", "gh -R o/r pr view 5",
		"gh api repos/o/r/pulls", "gh api -X GET search/code -f q=x", "gh api --method=get search/code -F q=x",
		"gh api -XGET search/code -fq=x", "gh api graphql -f query={a}", "gh auth status", "gh status",
		"gh search code x", "gh skills show o/r", "gh attestation verify f", "gh agent list",
		"gh api markdown -f text=x", "gh api -X POST markdown --input -", "gh api /markdown/raw --input f",
	}
	writes := []string{
		"gh pr merge 1", "gh pr comment 1 --body --help", "gh --body api pr merge 5", "gh event listen --resource x",
		"gh issue develop 1", "gh repo set-default o/r", "gh notify", "gh notify -s -r", "gh actions-lock",
		"gh api -X DELETE repos/o/r", "gh api repos/o/r/issues -f title=x", "gh api graphql -f query=mutation{x}",
		"gh api graphql -f query=$Q", "gh pr frob", "gh co 1", "gh codespace ports forward 80:80", "gh dash",
		"gh api -X DELETE markdown", "gh api -X $M markdown", "gh api $E -f text=x", "gh api repos/o/r/markdown -f text=x",
		"gh config clear-cache", "gh extension browse", "gh copilot", "gh pr --repo o/r merge 5",
	}
	for _, c := range reads {
		if got := Judge(Resolve(strings.Fields(c))); got != Reads {
			t.Errorf("%q: verdict %v, want a read", c, got)
		}
	}
	for _, c := range writes {
		if Judge(Resolve(strings.Fields(c))) == Reads {
			t.Errorf("%q reads, want a write", c)
		}
	}
}

func TestGHShowsToken(t *testing.T) {
	for c, want := range map[string]bool{
		"gh auth token": true, "gh auth status -t": true, "gh auth status -at": true, "gh -R o/r auth status --show-token=false": true,
		"gh auth status": false, "gh auth status -h github.com": false,
	} {
		if got := showsToken(cli.Resolve(specs.GH, strings.Fields(c))).Possible(); got != want {
			t.Errorf("%q shows token %v, want %v", c, got, want)
		}
	}
}
