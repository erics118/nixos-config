package main

import "regexp"

var (
	// words that mark a command that could lose work, change the system, or leave the machine
	riskyWord = regexp.MustCompile(`(^|[^\w.-])(git|gh|push|rm|rmdir|unlink|shred|trash|mv|dd|sudo|doas|defaults|nh|just|switch|nixos-rebuild|` +
		`darwin-rebuild|home-manager|launchctl|systemctl|diskutil|osascript|rex|tmux|kill|pkill|killall|ssh|scp|rsync|curl|wget)($|[^\w-])|-delete\b|\.git/|\|\s*"(ba|z|da|k)?sh\b`)
	// an editor that rewrites the file it is given, awk printing to a file a variable names, or code that writes or deletes one
	editsFile = regexp.MustCompile(`(?i:\b(sed|perl|ruby|g?awk))\b[^|;&\n]*\s-\w*i|\bg?awk\b[^\n]*\bprintf?\b[^;|}\n]*>\s*[A-Za-z_$(]|\bpatch\s|` +
		`open\([^)\n]*['"][wax]|write_text|write_bytes|writeFile|shutil\.|rmtree|unlink\(|os\.(remove|rename|replace)`)
)

// risky reports a command the guard should not let through unread. one that is not risky runs even when the guard cannot
// read it all: most such commands are harmless, and claude code's own auto mode check still sees them
func (h *hook) risky() bool {
	return riskyWord.MatchString(h.command) || editsFile.MatchString(h.command)
}
