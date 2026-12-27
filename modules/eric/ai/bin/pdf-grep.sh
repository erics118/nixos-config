#!/usr/bin/env bash
# list the pdfs under each DIR (default .) that match an extended regex, case-insensitive,
# with the match count and the pages that match, most matches first
# pdf-text.sh names pages with no text, such as scans, on stderr
# usage: pdf-grep.sh [-l] REGEX [DIR...]
# text comes from pdf-text.sh's cache, so only new or changed pdfs get extracted
set -euo pipefail

layout=()
while getopts l o; do
  case $o in
  l) layout=(-l) ;;
  *) exit 2 ;;
  esac
done
shift $((OPTIND - 1))
export PDF_GREP_RE=${1:?usage: pdf-grep.sh [-l] REGEX [DIR...]}
shift
(($#)) || set -- .
# fd only warns about a missing DIR when another DIR exists
for d; do
  [[ -d $d ]] || {
    echo "pdf-grep: $d is not a directory" >&2
    exit 1
  }
done

# -HI because course folders often gitignore their pdfs
# an unreadable pdf prints an error and is skipped: xargs exits 123 when one pdf-text.sh run fails
{ fd -0 -HI -e pdf . "$@" |
  { xargs -0 -r -P "$(nproc)" -n1 "$(dirname -- "$0")/pdf-text.sh" "${layout[@]}" -c || (($? == 123)); }; } |
  while IFS=$'\t' read -r pdf cache; do
    # read by line so ^ and $ anchor per line, as in pdf-context.sh. a form feed starts each new page
    awk -v pdf="$pdf" 'BEGIN { IGNORECASE = 1; re = ENVIRON["PDF_GREP_RE"] }
      { f += gsub(/\f/, ""); n = gsub(re, "&")
        if (n) { c += n; if (f + 1 != last) { last = f + 1; pages = pages sep last; sep = "," } } }
      END { if (c) printf "%d\t%s\tp. %s\n", c, pdf, pages }' "$cache"
  done | sort -t$'\t' -k1,1nr -k2,2
