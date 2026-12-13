#!/usr/bin/env bash
# show each line of a pdf that matches an extended regex, case-insensitive, with N lines of
# context (default 2), each line prefixed by its page: "p12:" marks a match, "p12-" context
# usage: pdf-context.sh [-C N] [-l] REGEX PDF
set -euo pipefail

ctx=2 layout=()
while getopts C:l o; do
  case $o in
    C) ctx=$OPTARG ;;
    l) layout=(-l) ;;
    *) exit 2 ;;
  esac
done
shift $((OPTIND - 1))
export PDF_CONTEXT_RE=${1:?usage: pdf-context.sh [-C N] [-l] REGEX PDF}
pdf=${2:?usage: pdf-context.sh [-C N] [-l] REGEX PDF}

"$(dirname -- "$0")/pdf-text.sh" "${layout[@]}" -- "$pdf" |
  awk -v c="$ctx" 'BEGIN { IGNORECASE = 1; re = ENVIRON["PDF_CONTEXT_RE"] }
    # a form feed starts each new page
    { f += gsub(/\f/, ""); page[NR] = f + 1; line[NR] = $0; if ($0 ~ re) hit[NR] = 1 }
    END {
      for (i = 1; i <= NR; i++) {
        if (!hit[i]) continue
        s = i - c < 1 ? 1 : i - c; e = i + c > NR ? NR : i + c
        if (done && s > done + 1) print "--"
        for (j = (s > done ? s : done + 1); j <= e; j++) printf "p%d%s %s\n", page[j], hit[j] ? ":" : "-", line[j]
        if (e > done) done = e
      }
    }'
