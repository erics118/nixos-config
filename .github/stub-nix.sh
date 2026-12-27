#!/bin/sh
# run nix on this flake without the private and rex logins, using stub/ in their place
# claude may run only `build`, which stays in the nix sandbox and takes no options
# usage: stub-nix.sh build ATTR | stub-nix.sh fmt
set -eu

stub=path:$(cd -- "$(dirname -- "$0")" && pwd)/stub
verb=$1
attr=${2-}
set -- --no-write-lock-file --override-input nixos-config-private "$stub" --override-input rex "$stub"

case $verb in
build)
  case $attr in
  '' | *[!A-Za-z0-9._-]*)
    echo "not a plain attribute path: $attr" >&2
    exit 2
    ;;
  esac
  # a flake can't see untracked files
  git add --intent-to-add .
  exec nix build --no-link --print-out-paths --print-build-logs "$@" ".#$attr"
  ;;
fmt) exec nix fmt "$@" ;;
*) exit 2 ;;
esac
