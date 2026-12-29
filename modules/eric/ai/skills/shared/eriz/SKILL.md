---
name: eriz
description: Use when sharing a file, a page you made, or a link at a public URL, or when listing, updating, or removing what is on eriz.cc.
---

eriz is the user's link shortener (`eriz.cc/<slug>`) and file host (`f.eriz.cc/<name>`), driven
by the `eriz` CLI. Run `eriz --help`, then `eriz <link|file> <command> --help`, for the commands
and their flags. This skill holds only what help does not.

## Rules

- Everything on eriz is public to anyone with the URL. Upload only what the user asked to share.
  Never print or copy `~/.config/eriz/credentials`; the CLI reads it itself
- Give the user the exact URL eriz prints. A new file's name carries a random token that keeps the
  URL unguessable, and the printed URL is the only place it appears. Pass `--exact` only when the
  user wants a clean name
- To fix something already shared, keep its URL: `eriz file put <path> <file>` for new bytes,
  `eriz link put <url> <link>` for a new target. Another `add` makes a second, different URL
- A page is one file: inline its CSS, scripts and images (as `data:` URLs). Its scripts run in a
  sandbox without popups, so use plain links, not `target="_blank"`
- In a browser, code and text files open in a highlighted viewer and markdown renders. `curl` gets
  the bytes, and `?raw` or `?download` on the URL forces them
- For a temporary share, pass `--expire` (`30m`, `12h`, `7d`, `2w`)
- Pass `--json` when you parse the output. Write the full nouns `link` and `file`, not the
  aliases, so the commands read plainly later

Done when the user has the URL and it opens.
