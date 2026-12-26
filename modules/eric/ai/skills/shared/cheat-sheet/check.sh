#!/usr/bin/env bash
# print the lines of a cheat sheet that break a rule a search can find. comments are skipped
# usage: check.sh FILE.tex...
set -euo pipefail
[[ $# -gt 0 ]] || {
  echo "usage: check.sh FILE.tex..." >&2
  exit 2
}

found=0
flag() {
  local why=$1 pattern=$2 text hits rc=0
  shift 2
  # the file and number of each line, then its text before any %
  text=$(awk -v OFS=: '{ t = $0; gsub(/\\%/, "", t); sub(/%.*/, "", t); print FILENAME, FNR, t }' "$@") || exit 2
  # the lines whose text matches, with rg -P, since macOS grep has no -P
  # exit 1 is no match, and anything else is an error
  hits=$(rg --no-config -P -- "^[^:]*:\d+:.*(?:$pattern)" <<<"$text" | cut -c1-200) || rc=$?
  ((rc != 1)) || return 0
  ((rc == 0)) || {
    echo "check.sh: the search for '$why' failed (exit $rc)" >&2
    exit 2
  }
  found=1
  printf '%s\n' "$why"
  while IFS= read -r l; do printf '  %s\n' "$l"; done <<<"$hits"
}

flag 'names an exam, homework, or grading' '(?i)\b(prelim|practice (final|exam)|homework|hw ?\d|quiz \d|midterm|full credit|lost \d|points?\b.{0,12}(earn|lost)|rubric)\b' "$@"
flag 'a textbook, section, or slide number' '(?i)\b(fact|theorem|thm|definition|def|example|lemma|section|sec|chapter|slide|lecture)\.? ?\d' "$@"
flag 'points to another part of the sheet' '(?i)\bsee (section|above|below|part|page)\b|&\s*below\s*&' "$@"
flag 'a label that says nothing' '\\(f|fs|li|mt?)\{(?i)\s*(use|given|sources?|groups?|facts?|note|domain|same space\?|not implied)\s*:?\s*\}' "$@"
flag 'a true/false block' '(?i)(true ?/ ?false|\bT/F\b).{0,8}(facts|block|bank|list)' "$@"
flag 'a function or integral without its input' '\\i+nt[^$]{0,20}\bg ?\\?,? ?f\b(?!\w|\()|\\sum[^$]{0,12}\bg ?\\?,? ?p\b(?!\w|\()' "$@"
flag 'a distribution name where a variable goes' 'P\(\\(Geom|Bin|Pois|Exp|Unif|Negbin|Gam)\b' "$@"
flag 'CDF, PDF, PMF, or MGF in capitals or dots' '\b(CDF|PDF|PMF|MGF)s?\b|\b[cp]\.[dm]\.f\.' "$@"
flag 'an empty table cell' '&\s*(&|\\\\)' "$@"
flag 'several cases on one line' ';[^;$]*\$[^$]*[<>=][^$]*\$:[^;]*;' "$@"

exit "$found"
