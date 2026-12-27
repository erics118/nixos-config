#!/bin/sh
# commit a flake.lock update that moves each outside input only to where its branch pointed a week ago
# the wait lets a broken or hijacked release surface before the hosts deploy it
# prints a line for the pr about each input it had to leave alone
# usage: GH_TOKEN=... update-week-old.sh COMMIT_SUMMARY
set -eu

summary=$1
old=$(cat flake.lock)
set --

# one name|owner|repo|branch|rev line per input. the channel behind nixpkgs is a branch of NixOS/nixpkgs
inputs=$(jq -r '
  .nodes as $nodes | .nodes.root.inputs | to_entries[] | $nodes[.value] as $n
  | [.key]
    + (if .key == "nixpkgs"
       then ["NixOS", "nixpkgs", ($n.original.url | capture("channels.nixos.org/(?<c>[^/]+)/").c)]
       else [$n.original.owner, $n.original.repo, $n.original.ref] end)
    + [$n.locked.rev]
  | map(. // "") | join("|")' flake.lock)

while IFS='|' read -r name owner repo branch rev; do
  # no wait for eric's own repos, or for rex, whose url keeps no dated history
  if [ "$owner" = erics118 ] || [ -z "$repo" ]; then
    set -- "$@" "$name"
    continue
  fi
  [ -n "$branch" ] || branch=$(gh api "repos/$owner/$repo" --jq .default_branch)

  # the first push of the past week replaced what the branch pointed to a week ago
  # github dates the pushes, so a backdated commit can't skip the wait
  target=$(gh api "repos/$owner/$repo/activity?ref=refs/heads/$branch&time_period=week&direction=asc&per_page=1" --jq '.[0].before // empty')
  [ -n "$target" ] || target=$(gh api "repos/$owner/$repo/commits/$branch" --jq .sha)

  status=$(gh api "repos/$owner/$repo/compare/$rev...$target?per_page=1" --jq .status) || status=unknown
  case $status in
  ahead) ;;
  # already locked at that commit or a newer one, such as after a security update
  identical | behind) continue ;;
  # the branch was force-pushed, so neither commit is known to be the newer one
  *)
    echo "- **$name was not updated**: the week-old \`$target\` does not follow the locked \`$rev\`. Run \`nix flake update $name\` if its history looks right"
    continue
    ;;
  esac

  if [ "$name" = nixpkgs ]; then
    version=$(gh api "repos/$owner/$repo/contents/lib/.version?ref=$target" -H 'Accept: application/vnd.github.raw')
    # a release is named nixos-<version>pre<commit count>.<short rev>, and only the bucket lists the count
    release=$(curl -sSf --retry 3 "https://nix-releases.s3.amazonaws.com/?delimiter=/&prefix=nixos/unstable/nixos-${version}pre" |
      grep -o "<Key>[^<]*\.$(printf %.12s "$target")</Key>" | sed 's/<[^>]*>//g')
    [ -n "$release" ] || {
      echo "no nixos-unstable release of $target in the bucket" >&2
      exit 1
    }
    date=$(gh api "repos/$owner/$repo/commits/$target" --jq '.commit.committer.date | fromdate')
    # the channel url redirects to this same form, and the system version label comes from the query
    set -- "$@" --override-input nixpkgs "https://releases.nixos.org/$release/nixexprs.tar.zst?rev=$target&lastModified=$date"
  else
    set -- "$@" --override-input "$name" "github:$owner/$repo/$target"
  fi
done <<EOF
$inputs
EOF

nix flake update --commit-lock-file --option commit-lock-file-summary "$summary" "$@"

# --override-input also replaces the url that nix compares with flake.nix, so restore those
new=$(jq --argjson old "$old" 'reduce ($old.nodes.root.inputs | to_entries[]) as $i (.;
  .nodes[.nodes.root.inputs[$i.key]].original = $old.nodes[$i.value].original)' flake.lock)
printf '%s\n' "$new" >flake.lock
# no commit means nothing moved
git diff --quiet flake.lock || git commit --quiet --amend --no-edit flake.lock
