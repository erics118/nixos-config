#!/bin/sh
# print the version and patch names of a package in today's nixos-unstable
# the only command security-scan.yml lets claude run
# usage: newest-nixpkgs.sh ATTR
set -eu

case ${1-} in
'' | *[!A-Za-z0-9._-]*)
  echo "not a plain attribute path: ${1-}" >&2
  exit 2
  ;;
esac
exec nix eval --json "https://channels.nixos.org/nixos-unstable/nixexprs.tar.zst#legacyPackages.x86_64-linux.$1" \
  --apply 'p: { inherit (p) version; patches = map (x: x.name or (baseNameOf (toString x))) (p.patches or [ ]); }'
