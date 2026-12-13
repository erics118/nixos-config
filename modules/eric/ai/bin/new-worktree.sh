#!/usr/bin/env bash
# make a git worktree for one task and print its path (see the .eric/ rules in AGENTS-global.md)
# usage: new-worktree.sh BRANCH [BASE]
# makes BRANCH from BASE (default HEAD) in the main repo's .eric/worktrees, named for the branch's last part without eric-agent-scratch-
# -E so the ERR trap below also fires inside init_submodules
set -Eeuo pipefail

branch=${1:?usage: new-worktree.sh BRANCH [BASE]}
base=${2:-HEAD}

# the main repo's root, also from inside a worktree
common=$(git rev-parse --path-format=absolute --git-common-dir)
if [[ ${common##*/} != .git ]]; then
  echo "new-worktree: run it from the main repo or one of its worktrees, not a submodule" >&2
  exit 1
fi
root=${common%/.git}
name=${branch##*/}
dir=$root/.eric/worktrees/${name#eric-agent-scratch-}

# git worktree add -b makes the branch before it fails on a taken path
# that leftover branch would block a retry
if [[ -e $dir ]]; then
  echo "new-worktree: $dir already exists (the folder is named for the branch's last part)" >&2
  exit 1
fi

git worktree add -q -b "$branch" "$dir" "$base" >&2
# a later failure leaves the worktree and branch behind, which would block a retry
trap 'printf "new-worktree: failed after making worktree %s on branch %s, both left in place. remove them with: git worktree remove --force %q && git branch -D %q\n" "$dir" "$branch" "$dir" "$branch" >&2' ERR

# a hack: hides the worktrees' duplicate docs from marksman, which skips the global gitignore and
# has no exclude setting. it leans on marksman reading .hgignore, which rg and fd don't, unlike a
# .ignore, which would hide every file in the worktrees from them. nothing here uses mercurial
[[ -e $root/.eric/worktrees/.hgignore ]] ||
  printf '%s\n' '# from ~/.agents/bin/new-worktree.sh, nothing to do with mercurial' \
    '# keeps marksman out of these worktrees: it reads .hgignore but not the global gitignore' \
    '# not .ignore, because rg and fd read that too and then see nothing in here' \
    '*' >"$root/.eric/worktrees/.hgignore"

# check out the submodules the main checkout has, a level at a time, borrowing its objects
init_submodules() {
  local wt=$1 main=$2 path
  [[ -f $wt/.gitmodules ]] || return 0
  # || true: git config exits 1 when no key matches, which would fire the ERR trap
  while read -r -u 3 _ path; do
    [[ -e $main/$path/.git ]] || continue
    git -C "$wt" submodule update -q --init --reference "$main/$path" -- "$path" >&2
    init_submodules "$wt/$path" "$main/$path"
  done 3< <(git config -f "$wt/.gitmodules" --get-regexp '\.path$' || true)
}
init_submodules "$dir" "$root"

printf '%s\n' "$dir"
