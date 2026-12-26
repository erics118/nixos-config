---
name: course-archive
description: Use when downloading, refreshing, or filing course material from Canvas or Gradescope, such as "download everything from my courses" or "get my graded exams", or when sorting misfiled course files.
---

# course-archive

Archive a course: export it from the logged-in browser tab, compare it with what is already filed,
and file only what is new. Ed is the ed-scrape skill's job. Run it in the same pass.

Scripts are in `scripts/`:

- `course-export.js` runs inside a Canvas or Gradescope tab and saves one `.coursebundle` per course
  to `~/Downloads`. It uses the tab's own login, so it needs no token
- `course-import.py` unpacks, compares, and files. Run it with no arguments for its usage

## Steps

1. **Read the filing rules**: `~/Documents/cornell/AGENTS.md`, `~/dev/cornell/AGENTS.md`,
   `~/dev/latex/AGENTS.md`, and each course's own `AGENTS.md` or `README.md`. Done when every course
   in scope has a known folder in each location it uses.
2. **Export.** Open the site with the claude-in-chrome skill. If it shows a login page, ask the user
   to log in. Paste the whole of `course-export.js` into the javascript tool, then call
   `courseExport.start([ids])`. The ids are the numbers in the course URLs. It returns at once. Read
   `courseExport.status()` until it says `finished`. Done when every id has a line there and none
   says `FAIL`.
3. **Unpack** into a scratch folder: `course-import.py unpack OUT ~/Downloads/*.coursebundle`. Read
   each `manifest.json`'s `skipped` list. Those are the files the user has to be told about.
4. **Compare**: `course-import.py compare OUT ~/Documents/cornell ~/dev/cornell ~/dev/latex`. Only
   the `new` rows of `OUT/compare.tsv` need filing.
5. **Plan**: write a tsv with one row per new file, and one per misfiled file. The user wants
   everything kept, readable or not: file the records in `canvas/` under the course's
   `syllabus/canvas/json/`, with `manifest.json`. Follow the names
   already in that folder (`hw03 graded.pdf`, `prelim01 sols.pdf`). Done when every `new` row is in
   the plan or on a list of files left out, with the reason.
6. **File**: `course-import.py place PLAN`, then the same with `--apply`. Then rerun step 4. Done
   when no planned file is still `new`.
7. **Clean up**: trash the bundles in `~/Downloads` and the scratch folder. Update any `README.md`
   that lists files you added or moved.

## Gotchas

- Canvas hides the Files tab in most courses (`http 403`). The exporter finds files through the links
  in modules, pages, assignments, announcements, discussions, and the syllabus instead, so a file
  that nothing links to is missed
- A javascript tool call stops at 45 seconds, so the export runs in the background of the page.
  Reloading or leaving the page ends it, and so does the Mac sleeping: run `caffeinate -i` meanwhile
- Do not download videos ever. The exporter lists each one under `skipped`
- `courseExport.start([ids], { records: true })` saves only the site's records, to refresh a course
  whose files are already filed. Use it instead of a full export for those courses
- A page can't fetch the script from a local server: the tab hangs. Paste it
- The javascript tool cuts returned strings at 1,000 characters. Return an array of short strings
- A Gradescope quiz answered online has no PDF or zip. Its questions and answers are in `viewer.json`
- Bundles hold no signed links: the exporter strips them, since they work without a login
- Compare before trusting a name. The same file often has one name on Canvas and another on disk
