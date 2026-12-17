---
name: cheat-sheet
description: Use before making, changing, or checking an exam cheat sheet, notesheet, or memorization sheet, or when the user starts copying one by hand or sends photos of one.
---

# cheat-sheet

When the user lost points with a sheet, most of the content was already on it. What was missing was
the step from the line to the answer.

**The test for every line:** the left side reads like the exam's question, and the right side is the
next thing he writes.

## Read first

1. `~/.claude/skills/studying/course-files.md`: where files live, and pinning the task in the exam's
   README
2. [lines.md](lines.md): how to write each kind of line, from his own before-and-after pairs. Read
   it before writing any line

Start the file from [template.tex](template.tex), the one template for every sheet. It has the look of
his CS 3780 final sheet (`~/dev/latex/fa26/cs3780/final/cheatsheet.pdf`), which he likes best. Keep
its colors, its font, and its macros. Save the sheet beside the exam's README.

## 1. Pin how he will use it

He confirms the README, never the sheet's design.

**Copied by hand.** Write a full source over as many pages as it needs, at 9pt in 3 columns. Mark the
lines to copy in yellow with the `must` environment, each method's title included.

Mark about 130 entries, since 139 nearly filled his last two sides. Mark in this order:

1. the question kinds exams ask most, and the ones he lost points or got stuck on
2. what he couldn't work out himself
3. one worked example for each kind he got stuck on

**Printed.** One sheet, both sides full, no yellow, at 6.8pt in 4 columns. To fit, cut whole lines.
Never shrink the type or pack two facts into one line. List the cuts in the README.

**Memorized.** Only exact definitions and theorem statements, kept short.

## 2. Collect what he needs

First set aside, unread, the questions for the check in section 4: one practice exam, or textbook
exercises that were never assigned when there is only one or none. Split them in two, since the rerun
needs questions the fixes weren't written for.

Then work through these in order, and write the result as a list in the README:

1. His graded exams in this course. For each lost point, what he would have needed to read
2. His chats for this course, found with the `recall` skill, and any stuck-point or checklist file in
   `~/dev/latex/<term>/<course>/`. Each problem he got stuck on is a line. A question about what
   something means is not
3. His last sheet, and the lines he marked as used, if any
4. Every kind of question the homework and practice exams ask, in the exam's wording

Weight the list by what the exams ask, counted from real ones:

- **Probability:** formula and table lookups (38 of 53 parts), then short methods
- **Machine learning:** facts with a reason (118 of 173), then hand computation, then derivations
- **Proofs:** definitions written as the goal, and one named identity

Printing the formula is not enough. He lost the most where a line skipped a working step, and next
most where a symbol was never tied to the problem.

Ask what an exam can make him do with each formula, model, and algorithm. Each answer is a line on the
sheet:

- **Compute:** given numbers, what does he work out first, next, and last?
- **Compare:** given two options, which wins, and at what value do they tie?
- **Change one thing:** an input, a constant, a label, a feature, a data point. What stays the same,
  and what breaks?
- **Extend:** from two to many, and from many down to one variable. What does each symbol become?
- **Count:** how many terms, features, or steps, and what does one step cost?
- **Explain:** what sentence says why?

Write the answers as a table in the README, one row per formula, model, or algorithm, with no empty
cell. Write "never asked" where no lecture, homework, or exam does it. An answer you worked out from
course material counts as course material.

When they don't all fit, drop first what no homework or past exam asks.

Done when every item in the scope source has a row, its question kinds, and a source.

## 3. Write

1. Write one topic completely and check it against `lines.md`
2. Write the rest in the same shape. One writer, one notation: splitting a sheet between agents
   made it drift
3. Put each source in a LaTeX comment above its line
4. Where the exam asks why, or tells him to show his reasoning, print the reason he should write

## 4. Check

1. **True.** Compute every example. Then give a fresh subagent the sheet and ask for a counterexample
   to each line. On one sheet this found 8 false lines and about 18 missing a condition, after the
   sheet had been compared with the course source
2. **Script.** Run `~/.claude/skills/cheat-sheet/check.sh <file.tex>` and fix what it prints
3. **Cold read.** Ask the three questions in `lines.md` about every line. Claude skipped this before
   saying "ready"
4. **Held-back questions.** Give a fresh subagent only what he will have in the exam: the marked
   lines, or the printed sheet. It quotes a line for every step or writes `MISSING: <what>`. This
   finds gaps. It cannot tell whether he can use a line
5. **Nothing lost.** If there is an earlier version, list every line removed or shortened
6. **Pages.** From the sheet's folder, build it and look at each page:

   ```sh
   nix develop ~/dev/latex --command latexmk -pdf <file>.tex
   pdftoppm -r 200 -png <file>.pdf page
   ```

After a fix, or a change to what is marked, rerun 1 to 4 on the changed lines and 6 on the whole PDF.
Stop when a rerun finds nothing new to fix. After the second rerun, stop and report what is left.

## 5. He works from it

Give him practice questions to answer with the sheet in hand, a few kinds at a time. This found the
gaps that mattered, and Claude's own tests missed them.

Where he stops, ask what he looked for. Fix that line or its label. Stop when he says so.

## 6. He copies it

- The file is frozen from here. For a fix, send the exact words and where they go: page, column, and
  box
- When he sends photos, zoom in and compare every copied line with its source, symbol by symbol. Then
  list what is missing
- Check the usual copying errors: a dropped factor, f for F, a lost square, a plus for a minus, a
  table column one row off

## Already rejected

- True/false blocks or lists, under any name
- A table of which section to open for which question
- Past exam names, scores, point values, or grading talk
- Theorem, section, or slide numbers in print
- Tables of numbers, such as z values. One value inside an example is fine
- One color per topic
- Examples that need the exam paper
- A short rewrite from a blank page. It dropped steps he needed
