#!/bin/sh
# stage claude's patch in REPO, or fail if it touches anything outside modules/ or a file that controls access
# this only stops a fix that strays. eric's review is what judges the content
# usage: apply-fix.sh REPO PATCH
set -eu

git -C "$1" apply --index - <"$2"

# raw lines are ":oldmode newmode oldsha newsha status<tab>path", and git quotes an odd path
refused=$(git -C "$1" diff --cached --raw --no-renames | awk -F '\t' '
  {
    split($1, meta, " ")
    path = tolower($2)
    # a symlink or submodule could point the build at another file
    if (meta[2] !~ /^(100644|100755|000000)$/ ||
        path !~ /^modules\// ||
        path ~ /ssh|sops|secret|auto-upgrade|nix-common|^modules\/eric\/ai\//)
      print $2
  }')

if [ -n "$refused" ]; then
  echo "the fix touches files it may not change:" >&2
  echo "$refused" >&2
  exit 1
fi
