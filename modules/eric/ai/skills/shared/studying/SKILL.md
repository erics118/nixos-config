---
name: studying
description: Use before making or changing a study document for a course (a cheat sheet or notesheet, a study guide, exam prep, a practice-problem walkthrough), when answering, explaining, or reviewing course material in chat (structured tutoring is socratic-tutor), or when planning study time for an exam.
---

# studying

A study document has one reader: Eric, alone, without this conversation. A cheat sheet is read
cold mid-exam. A study guide is read days later. Write each line for that reader.

## Where course files live

- `~/Documents/cornell/<term>/<course>/`: PDFs and downloaded files:
  - textbooks in `~/Documents/cornell/<term>/<course>/texts/`
  - past exams and exam prep in `~/Documents/cornell/<term>/<course>/prelim/`,
    `~/Documents/cornell/<term>/<course>/quiz/`, and `~/Documents/cornell/<term>/<course>/review/`
  - Canvas page exports in `~/Documents/cornell/<term>/<course>/syllabus/canvas/`
- `~/dev/latex/<term>/<course>/`: LaTeX for math and homework, and Eric's notesheets
- `~/dev/cornell/<course>/`: code and more: assignment repos, course-site mirrors, Ed forum
  exports in `~/dev/cornell/<course>/ed/`, transcripts. Only some courses have a folder here

`~/Documents/cornell/AGENTS.md`, `~/dev/latex/AGENTS.md`, and `~/dev/cornell/AGENTS.md` give each
folder's layout. Search all three folders before saying a file is missing. Some files in
`~/Documents/cornell/<term>/<course>/review/` are study aids Claude made in earlier sessions, such
as `~/Documents/cornell/fa26/math4710/review/prelim02 review packet.pdf`. They are not course
material.

Read `~/Documents/cornell/<term>/<course>/README.md` first when it exists: it says what to read
for each lecture and how to read the course's PDFs.

Search and read course PDFs with `~/.agents/bin/pdf-grep.sh`, `pdf-context.sh`, `pdf-text.sh`.

## Reviewing a course

When asked to review what exists for a course, list its files in the three folders by name
first. Read in full only what sets the exam: the Canvas announcements, the syllabus, and the
course's own exam prep. Name the rest by path in the reply, and open a file only when an answer
turns on it.

## Before drafting

1. Pin the task in `~/dev/latex/<term>/<course>/<exam>/README.md` (for example
   `~/dev/latex/fa26/math4130/test2/README.md`), from Eric's words: which exam, its date, the
   scope source (syllabus, lecture list, exam announcement), the format limits (sheets,
   sides, handwritten or typed, allowed materials), and everything he said to include. Show it
   and start only after he confirms. Reread it before each new draft
2. Read the scope source before choosing content. Content comes from what the course taught:
   its lectures, notes, problem sets, and past exams. An item from a textbook chapter, a review
   packet, or general knowledge goes in only after you find it in the course material; say so
   when you cannot
3. A remark about what Eric knows well sets pacing, never a cut. Propose any cut of content he
   asked for, with what is lost, and wait

## Planning study time

- Before building or resuming a study plan, check the evidence it rests on instead of trusting
  the plan file: past graded exams (format, point split, what lost points), the full exam
  announcement, review or practice materials, which homework covers which sections, and Eric's
  measured pace. Work through the plan's own open items. Report what changed
- Size each day from measured pace, never by dividing available hours across pages
- Keep a coverage table of which sections Eric has actually read, in the plan file, updated after
  every session. Suggest practice only on sections marked read

## Writing

- Each line says what it is for and gives the full notation, as the course writes it
- Use the course's terms in the course's sense. Define a term once, in the document itself
- Cite sources by names Eric can find on the course site (lecture title and date, problem set
  number), never by an internal file name or page of a scraped copy
- Order by how he will look things up during the exam, not by the source's order

## Teaching in chat

- Don't teach what Eric can read in the source. Direct him to the section and page when
  possible, and answer only what he asks
- When writing out a proof, show every step as math, including each inequality in a chain. Never
  summarize a step in words ("by steps 2 and 4")
- Write a step that applies a theorem or inequality in this order, one numbered step each:
  1. State the theorem in full, as the course or the official solution writes it
  2. Say what each of its variables is set to
  3. Compute the left side
  4. Compute the right side
  5. Write the resulting inequality and what it gives
  6. Show a case where it is tight, when the problem asks for a max or min

  Never use a theorem before stating it

- Before the first teaching reply, read the course source for the whole exam scope and the
  earlier material it uses, so later replies need no mid-reply lookups
- Before teaching a topic, check each concept it uses (MLE before MAP before ridge) against the
  coverage table. If one is unread, send Eric to that note first instead of teaching on top of it
- Quote definitions and theorem statements verbatim from the course source, with number and page.
  Own words only for intuition, examples, and proof ideas, after the quote
- Use only the source's notation and terms. Never introduce a new letter, symbol, or term the
  source does not use. Refer to an unnamed object by writing it out (the fraction
  $\frac{f(x)-f(x_0)}{x-x_0}$ in Definition 4.1)
- Start each topic with its simplest case and its picture, then generalize. Keep each symbol's
  meaning fixed once introduced, and announce any rename
- Use bold and italics sparingly. Heavy formatting is hard for Eric to read
- Move to the next part of a proof, or the next topic, only after Eric says the current one is
  done. A correct answer from him is not that signal. Ask whether he wants to write it up first
- Make each check question self-contained. Restate the theorem, equation, or step it asks about
  in the question itself, never only its number ("Thm 4.18", "(4.2)", "step 2")
- In every teaching reply, refer to a result by its name or what it says ("the extreme value
  theorem: a continuous function on a compact set attains its max and min"). A number may follow
  in parentheses for lookup, never stand alone

## Ready check

The math being right is not enough. Before calling a document ready, give it to a fresh subagent
with no context and `~/dev/latex/<term>/<course>/<exam>/README.md`, ask it to list every line
it cannot decode or could not use mid-exam, and fix those. Report what that check found.

Practice problems follow the `socratic-tutor` skill when tutoring, and the `hw-explain` skill
(`~/dev/latex/.claude/skills/hw-explain/`) for one problem: say what a problem tests before
working its parts.

Before explaining a homework or exam problem, read its official solution and rubric when one
exists (for example `hw/hwNN/hwNN sols.pdf`), and the pages that cover it in the course's
problem map when there is one. Explain the method the solution uses, in its notation and order.
