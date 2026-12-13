---
name: ed-scrape
description: Use when scraping, refreshing, or archiving an Ed Discussion (edstem) course into a local folder.
---

# ed-scrape

Scrape every thread an account can see in an Ed course into a folder, through the Ed API. A rerun
into the same folder is a merge: it refetches every thread and deletes nothing.

## Run

```bash
~/.agents/skills/ed-scrape/scripts/ed-scrape.py COURSE_ID OUT
```

- `COURSE_ID` is the number in the course's Ed URL (`edstem.org/us/courses/<id>/discussion`).
  Known ids: CS 3410 fa26 is `101162`, CS 3780 fa26 is `102224`. Course folders keep the scrape
  in `~/dev/cornell/<course>/ed`.
- The script reads the Ed API token from the sops secret `/run/secrets/api/ed`, or from
  `ED_TOKEN` when that is set. It exits with a message when neither has one, and stops on a 401
  (rejected token). On either, stop and tell the user. Never try to log in or fetch a new token.
- Never print the token or put it on a command line. Keep it out of files, command output, and
  replies.
- Run it in the background and test a changed script on a scratch copy of the folder first.
- A line of counts prints threads listed, thread numbers skipped (403 or 404), thread files on
  disk, and attachments downloaded. After it, a `FAIL` line names each thread fetch that failed
  (its old file is kept), each attachment that failed, and each pair of attachments in one thread
  that share a file name. The script exits 1 when it printed any `FAIL` line.

## Layout

| Path                    | What                                                                       |
| ----------------------- | -------------------------------------------------------------------------- |
| `threads/NNNN.json`     | raw API response for thread number NNNN (`thread` plus `users`)            |
| `threads.jsonl`         | one compact list entry per thread, newest first                            |
| `threads-md/NNNN.md`    | one thread as text: header, body, then nested `[answer]`/`[comment]` items |
| `threads.md`            | every `threads-md` file in thread order, joined by a blank line            |
| `files/NNNN-<filename>` | a `<file>` attachment, under the filename Ed shows                         |
| `files/NNNN-img-<key>`  | an `<image>`, named by its key in the static URL, no extension             |

Merge rules:

- Thread JSON is replaced only by a fresh, valid response. A thread Ed stops returning keeps its
  old file, and stays in `threads-md` and `threads.md`.
- `threads.jsonl` keeps old entries Ed no longer lists, after the fresh ones.
- An attachment whose file name already exists is not fetched again.
- Files the script does not write (`lessons.json`, `resources.json`, `threads.json` in the CS 3410
  folder, from an October scrape) stay as they are.

## Gotchas

- The script refuses an `OUT` whose `threads/` holds `.md` files. That is the older md-only layout
  (`threads/NNNN.md` plus `ed all threads.md`), which `~/dev/cornell/cs3780/ed` still uses. Write to
  a new folder, or ask the user before migrating that one.
- Gaps in thread numbers are normal: deleted threads and other people's private threads are not
  listed.
- `files/` holds older duplicates from earlier naming schemes: spaces turned to `_`
  (`0232-Calling_Conventions.pptx`), and PDFs saved as `NNNN-img-<key>`. `img` in a name does not
  mean the file is an image. Check with `file`.
- Times in the md are Eastern (`America/New_York`), shown as `ET`.

Fixes from past runs, kept in the script. Keep them when changing it:

- No `?view=1` on thread fetches: it marks the thread as viewed.
- Python's default User-Agent is rejected, so requests send `curl/8`.
- Every listed thread is refetched. Skipping existing files missed new replies on old threads.
- Only API calls carry the token. Attachment URLs on `static.us.edusercontent.com` need none, and
  an attachment on any other host is not fetched: it gets a `FAIL` line.
- Refresh a folder by rerunning the script. Hand-copying one thread in left `threads.md` and
  `threads.jsonl` stale.
