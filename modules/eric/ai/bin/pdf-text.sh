#!/usr/bin/env bash
# print a pdf's text, or pages FIRST to LAST of it, from a per-pdf cache
# usage: pdf-text.sh [-l] [-s] [-c] PDF [FIRST [LAST]]
#   -l  keep the layout (pdftotext -layout)
#   -s  squeeze runs of spaces and newlines
#   -c  print "PDF<tab>CACHEFILE" instead of the text
# pages are separated by form feeds (\f), so page N is the Nth \f-separated chunk
# pages with no text, such as scans, are named on stderr
set -euo pipefail

layout=() squeeze='' cacheonly=''
while getopts lsc o; do
  case $o in
  l) layout=(-layout) ;;
  s) squeeze=1 ;;
  c) cacheonly=1 ;;
  *) exit 2 ;;
  esac
done
shift $((OPTIND - 1))
pdf=${1:?usage: pdf-text.sh [-l] [-s] [-c] PDF [FIRST [LAST]]}
first=${2:-1}
# FIRST alone prints one page
last=${3:-${2:-1000000}}

dir=${XDG_CACHE_HOME:-$HOME/.cache}/pdf-text
mkdir -p "$dir"
# keyed by size and mtime too, so a replaced pdf gets a new cache even when its mtime is older
cache=$dir/$(printf '%s %s %s' "$(realpath -- "$pdf")" "$(stat -c '%s %Y' -- "$pdf")" "${layout[*]}" | sha1sum | cut -c1-40).txt
if [[ ! -e $cache ]]; then
  tmp=$cache.tmp.$$
  trap 'rm -f -- "$tmp"' EXIT
  pdftotext "${layout[@]}" -- "$pdf" "$tmp"
  mv -- "$tmp" "$cache"
fi

# pdf-grep.sh and pdf-context.sh read through this script, so they warn too
awk -v RS='\f' -v a="$first" -v b="$last" -v pdf="$pdf" '
  NR >= a && NR <= b && !/[[:alnum:]]/ {
    if (NR == end + 1 && end) end = NR
    else { add(); start = end = NR }
  }
  function add() { if (end) blank = blank (blank ? "," : "") start (end > start ? "-" end : "") }
  END { add(); if (blank) print "pdf-text: no text to read or search on p. " blank " of " NR ": " pdf }' "$cache" >&2

if [[ -n $cacheonly ]]; then
  printf '%s\t%s\n' "$pdf" "$cache"
  exit
fi
awk -v RS='\f' -v a="$first" -v b="$last" 'NR >= a && NR <= b { printf "%s\f", $0 }' "$cache" |
  if [[ -n $squeeze ]]; then tr -s ' \n'; else cat; fi
