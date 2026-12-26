#!/usr/bin/env bash
# print all the text of a web page or a saved html file
# usage: web-text.sh URL|FILE
# exits 1 after printing when the page may need javascript, which this cannot run
set -euo pipefail

src=${1:?usage: web-text.sh URL|FILE}
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT

case $src in
http://* | https://*) curl -fsSL --compressed --max-time 60 -A 'Mozilla/5.0' -o "$tmp/page" -- "$src" ;;
*) cp -- "$src" "$tmp/page" ;;
esac
# pandoc would read a pdf or an image as garbage text
[[ $(file -b --mime-type -- "$tmp/page") == text/* ]] || {
  echo "web-text: $src is $(file -b --mime-type -- "$tmp/page"), not a web page" >&2
  exit 1
}

pandoc -f html -t plain --wrap=none -o "$tmp/text" -- "$tmp/page"
# pandoc pads table cells to one width, so squeeze the padding on table lines only
sed -E '/^ *[|+]/ { s/ {3,}/  /g; s/([-=]){4,}/\1\1\1/g }' "$tmp/text"

words=$(wc -w <"$tmp/text")
if ((words < 50)) && grep -qi '<script' "$tmp/page"; then
  echo "web-text: only $words words, so the page may need javascript. if text is missing, open it in a browser" >&2
  exit 1
fi
