# Course files

Shared by the `studying` and `cheat-sheet` skills.

## Where they live

- `~/Documents/cornell/<term>/<course>/`: PDFs and downloaded files
  - textbooks in `texts/`
  - past exams and exam prep in `prelim/`, `quiz/`, and `review/`
  - Canvas page exports in `syllabus/canvas/`
- `~/dev/latex/<term>/<course>/`: LaTeX for math and homework, and the user's notesheets
- `~/dev/cornell/<course>/`: assignment repos, course-site mirrors, transcripts, and Ed forum exports
  in `ed/`. Only some courses have a folder here

Each of the three has an `AGENTS.md` with its layout. Search all three before saying a file is
missing.

Read `~/Documents/cornell/<term>/<course>/README.md` first when it exists. It says what to read for
each lecture and how to read the course's PDFs.

Some files in `review/` are study aids Claude made earlier, such as
`~/Documents/cornell/fa26/math4710/review/prelim02 review packet.pdf`. They are not course material.

Search and read course PDFs with `~/.agents/bin/pdf-grep.sh`, `pdf-context.sh`, and `pdf-text.sh`.

## Before drafting

1. Pin the task in `~/dev/latex/<term>/<course>/<exam>/README.md`, in plain sentences, never his
   pasted chat messages:
   - which exam and its date
   - the scope source: syllabus, lecture list, or exam announcement
   - the format limits: sheets, sides, handwritten or typed, allowed materials
   - everything he said to include
2. Show it, and start after he confirms. Reread it before each new draft
3. Read the scope source before choosing content. Content comes from what the course taught: its
   lectures, notes, problem sets, and past exams
4. An item from a textbook chapter, a review packet, or general knowledge goes in only after you
   find it in the course material. Say so when you cannot
5. A remark about what the user knows well sets pacing, never a cut. Propose any cut of content he
   asked for, with what is lost, and wait
