// Package ghpolicy decides which gh commands agents may run: every command gh has is classified,
// and Judge gives the verdict on one resolved command.
package ghpolicy

import (
	"regexp"
	"slices"
	"strings"

	"agent-guard/internal/cli"
	"agent-guard/internal/cli/specs"
)

// kind is what a gh command does: read GitHub, act only on this machine, or change something
type kind int

const (
	write kind = iota
	read
	local
)

// ghKinds classifies every gh command by its path after gh. a command missing here is a write,
// and a test fails when the gh spec has a command this table does not list
var ghKinds = map[string]kind{
	"agent-task create":          write,
	"agent-task list":            read,
	"agent-task view":            read,
	"alias delete":               write,
	"alias import":               write,
	"alias list":                 read,
	"alias set":                  write,
	"attestation download":       local,
	"attestation trusted-root":   read,
	"attestation verify":         read,
	"auth login":                 write,
	"auth logout":                write,
	"auth refresh":               write,
	"auth setup-git":             write,
	"auth status":                read,
	"auth switch":                write,
	"auth token":                 write,
	"browse":                     local,
	"cache delete":               write,
	"cache list":                 read,
	"codespace code":             write,
	"codespace cp":               write,
	"codespace create":           write,
	"codespace delete":           write,
	"codespace edit":             write,
	"codespace jupyter":          write,
	"codespace list":             read,
	"codespace logs":             read,
	"codespace ports":            read,
	"codespace ports forward":    write,
	"codespace ports visibility": write,
	"codespace rebuild":          write,
	"codespace ssh":              write,
	"codespace stop":             write,
	"codespace view":             read,
	"completion":                 local,
	"config clear-cache":         write,
	"config get":                 read,
	"config list":                read,
	"config set":                 write,
	"copilot":                    write,
	"dash":                       write,
	"discussion comment":         write,
	"discussion create":          write,
	"discussion edit":            write,
	"discussion list":            read,
	"discussion view":            read,
	"event subscription create":  write,
	"event subscription delete":  write,
	"event subscription list":    read,
	"event subscription view":    read,
	"extension browse":           write,
	"extension create":           write,
	"extension exec":             write,
	"extension install":          write,
	"extension list":             read,
	"extension remove":           write,
	"extension search":           read,
	"extension upgrade":          write,
	"gist clone":                 local,
	"gist create":                write,
	"gist delete":                write,
	"gist edit":                  write,
	"gist list":                  read,
	"gist rename":                write,
	"gist view":                  read,
	"gpg-key add":                write,
	"gpg-key delete":             write,
	"gpg-key list":               read,
	"help":                       read,
	"issue artifact create":      write,
	"issue artifact delete":      write,
	"issue artifact download":    local,
	"issue artifact edit":        write,
	"issue artifact list":        read,
	"issue artifact view":        read,
	"issue close":                write,
	"issue comment":              write,
	"issue create":               write,
	"issue delete":               write,
	"issue edit":                 write,
	"issue list":                 read,
	"issue lock":                 write,
	"issue pin":                  write,
	"issue reopen":               write,
	"issue status":               read,
	"issue transfer":             write,
	"issue unlock":               write,
	"issue unpin":                write,
	"issue view":                 read,
	"label clone":                write,
	"label create":               write,
	"label delete":               write,
	"label edit":                 write,
	"label list":                 read,
	"licenses":                   read,
	"markdown-preview":           local,
	"org list":                   read,
	"pr checkout":                local,
	"pr checks":                  read,
	"pr close":                   write,
	"pr comment":                 write,
	"pr create":                  write,
	"pr diff":                    read,
	"pr edit":                    write,
	"pr list":                    read,
	"pr lock":                    write,
	"pr merge":                   write,
	"pr ready":                   write,
	"pr reopen":                  write,
	"pr revert":                  write,
	"pr review":                  write,
	"pr status":                  read,
	"pr unlock":                  write,
	"pr update-branch":           write,
	"pr view":                    read,
	"preview prompter":           local,
	"project close":              write,
	"project copy":               write,
	"project create":             write,
	"project delete":             write,
	"project edit":               write,
	"project field-create":       write,
	"project field-delete":       write,
	"project field-list":         read,
	"project item-add":           write,
	"project item-archive":       write,
	"project item-create":        write,
	"project item-delete":        write,
	"project item-edit":          write,
	"project item-list":          read,
	"project link":               write,
	"project list":               read,
	"project mark-template":      write,
	"project unlink":             write,
	"project view":               read,
	"release create":             write,
	"release delete":             write,
	"release delete-asset":       write,
	"release download":           local,
	"release edit":               write,
	"release list":               read,
	"release upload":             write,
	"release verify":             read,
	"release verify-asset":       read,
	"release view":               read,
	"repo archive":               write,
	"repo autolink create":       write,
	"repo autolink delete":       write,
	"repo autolink list":         read,
	"repo autolink view":         read,
	"repo clone":                 local,
	"repo create":                write,
	"repo delete":                write,
	"repo deploy-key add":        write,
	"repo deploy-key delete":     write,
	"repo deploy-key list":       read,
	"repo edit":                  write,
	"repo fork":                  write,
	"repo gitignore list":        read,
	"repo gitignore view":        read,
	"repo license list":          read,
	"repo license view":          read,
	"repo list":                  read,
	"repo read-dir":              read,
	"repo read-file":             read,
	"repo rename":                write,
	"repo sync":                  write,
	"repo unarchive":             write,
	"repo view":                  read,
	"ruleset check":              read,
	"ruleset list":               read,
	"ruleset view":               read,
	"run cancel":                 write,
	"run delete":                 write,
	"run download":               local,
	"run list":                   read,
	"run rerun":                  write,
	"run view":                   read,
	"run watch":                  read,
	"search code":                read,
	"search commits":             read,
	"search issues":              read,
	"search prs":                 read,
	"search repos":               read,
	"secret delete":              write,
	"secret list":                read,
	"secret set":                 write,
	"skill install":              write,
	"skill list":                 read,
	"skill preview":              read,
	"skill publish":              write,
	"skill search":               read,
	"skill update":               write,
	"skyline":                    local,
	"ssh-key add":                write,
	"ssh-key delete":             write,
	"ssh-key list":               read,
	"status":                     read,
	"variable delete":            write,
	"variable get":               read,
	"variable list":              read,
	"variable set":               write,
	"version":                    read,
	"workflow disable":           write,
	"workflow enable":            write,
	"workflow list":              read,
	"workflow run":               write,
	"workflow view":              read,
}

// ghWhen lists the commands that read only with a flag. without it they change something, so they deny
var ghWhen = map[string]func(cli.Result) cli.Match{
	// a listen without --subscription creates a subscription
	"event listen": func(r cli.Result) cli.Match { return r.Has("--subscription") },
	// develop creates a branch unless it only lists them
	"issue develop": func(r cli.Result) cli.Match { return r.Has("-l", "--list") },
	// set-default writes the repo's git config unless it only views
	"repo set-default": func(r cli.Result) cli.Match { return r.Has("-v", "--view") },
	// actions-lock rewrites workflows and the lockfile unless --no-fix
	"actions-lock": func(r cli.Result) cli.Match { return r.Has("--no-fix") },
	// notify prints statically with -s, marks notifications read with -r, and unsubscribes with -u
	"notify": func(r cli.Result) cli.Match {
		if r.Has("-r", "-u").Possible() {
			return cli.No
		}
		return r.Has("-s")
	},
	"api": func(r cli.Result) cli.Match {
		if apiWrites(r) {
			return cli.No
		}
		return cli.Yes
	},
}

// isRead reports a resolved gh command that changes nothing on GitHub or in gh's own setup
func isRead(r cli.Result) bool {
	key := Key(r)
	if when, ok := ghWhen[key]; ok {
		return when(r) == cli.Yes
	}
	k, ok := ghKinds[key]
	return ok && k != write
}

// Key is the command's path after gh, as ghKinds lists it
func Key(r cli.Result) string { return strings.Join(r.Path[1:], " ") }

// classified reports whether the policy lists the command at path, for the test that keeps it complete
func classified(path string) bool {
	_, kind := ghKinds[path]
	_, when := ghWhen[path]
	return kind || when
}

// showsToken reports a gh command that prints the auth token
func showsToken(r cli.Result) cli.Match {
	if r.Is("gh", "auth", "token") == cli.Yes {
		return cli.Yes
	}
	if r.Is("gh", "auth", "status") == cli.Yes {
		return r.Has("-t", "--show-token")
	}
	return cli.No
}

// Verdict is the policy's answer for one gh command
type Verdict int

const (
	// Reads changes nothing on GitHub or in gh's own setup, or only prints help
	Reads Verdict = iota
	// ShowsToken prints the auth token
	ShowsToken
	// Unresolved is a command the spec cannot place: a flag before the subcommand may take it as its value
	Unresolved
	// WritesAPI is a gh api call that may write
	WritesAPI
	// Writes is any other command, one this policy has not classified included
	Writes
)

// Judge is the policy's verdict on a gh command
func Judge(r cli.Result) Verdict {
	switch {
	case r.Help():
		return Reads
	case showsToken(r).Possible():
		return ShowsToken
	case !r.Resolved:
		return Unresolved
	case isRead(r):
		return Reads
	case Key(r) == "api":
		return WritesAPI
	}
	return Writes
}

// Resolve reads gh's words against the gh spec
func Resolve(argv []string) cli.Result { return cli.Resolve(specs.GH, argv) }

// DiscardsWork reports gh pr checkout --force, which runs git reset --hard onto the pr head
func DiscardsWork(r cli.Result) bool {
	return r.Is("gh", "pr", "checkout") == cli.Yes && r.Has("-f", "--force").Possible()
}

var (
	graphqlQuery = regexp.MustCompile(`^\s*(query\b|\{)`)
	mutation     = regexp.MustCompile(`(?i)mutation`)
)

// apiWrites reports a gh api call that may write: a method other than GET or HEAD, fields without a method,
// which gh sends as a POST, or an option the spec does not list. graphql always posts, so it reads only with
// one literal query with no mutation. a $ is a write too, since a shell expansion and a graphql variable look the same
func apiWrites(r cli.Result) bool {
	if len(r.Unknown()) > 0 {
		return true
	}
	var methods, queries []string
	for _, o := range r.Opts {
		if o.Option == nil || len(o.Values) == 0 {
			continue
		}
		v := o.Values[len(o.Values)-1]
		switch {
		case o.Is("--method"):
			methods = append(methods, strings.ToUpper(v))
		case o.Is("--field", "--raw-field"):
			if q, ok := strings.CutPrefix(v, "query="); ok {
				queries = append(queries, q)
			}
		}
	}
	if slices.ContainsFunc(methods, func(m string) bool { return m != "GET" && m != "HEAD" }) {
		return true
	}
	fields := r.Has("-f", "--raw-field", "-F", "--field", "--input").Possible()
	if len(methods) > 0 || !fields {
		return false
	}
	if len(r.Operands) == 0 || r.Operands[0] != "graphql" || len(queries) == 0 || r.Has("--input").Possible() {
		return true
	}
	return slices.ContainsFunc(queries, func(q string) bool {
		return !graphqlQuery.MatchString(q) || strings.Contains(q, "$") || mutation.MatchString(q)
	})
}
