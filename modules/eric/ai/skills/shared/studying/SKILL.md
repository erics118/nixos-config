---
name: studying
description: Use before making or changing a study document for a course (a study guide, exam prep, a practice-problem walkthrough; a cheat sheet or notesheet is cheat-sheet), when answering, explaining, quizzing, or reviewing course material in chat, when deciding what to regrade on a graded exam, or when planning study time for an exam.
---

# studying

A study document has one reader: the user, alone, days later, without this conversation. Write
each line for that reader. For a cheat sheet or notesheet, use the `cheat-sheet` skill instead of
this one.

## Read first

[course-files.md](course-files.md): where course files live and how to read them, and what to settle
before drafting. Read it before opening a course's files or starting a document.

## Reviewing a course

When asked to review what exists for a course:

1. List its files in the three folders by name
2. Read in full only what sets the exam: the Canvas announcements, the syllabus, and the course's own
   exam prep
3. Name the rest by path in the reply. Open one only when an answer turns on it

## Regrades

For a question about what to regrade, take each deduction in turn. Quote the rubric item the grader
applied, word for word, beside the work it graded. Recommend a request only where that item doesn't
describe the work.

## Planning study time

- Before building or resuming a study plan, check the evidence it rests on instead of trusting the
  plan file. Work through the plan's own open items, and report what changed. The evidence:
  - past graded exams: format, point split, what lost points
  - the full exam announcement, and review or practice materials
  - which homework covers which sections
  - the user's measured pace
- Size each day from measured pace, never by dividing available hours across pages
- Keep a coverage table of which sections the user has actually read, in the plan file, updated
  after every session
- Never test him unasked on something he has not learned. When he asks for a quiz, send a batch of
  full questions and grade them together, unless he wants one at a time

## Writing

- Each line says what it is for and gives the full notation, as the course writes it
- Use the course's terms in the course's sense. Define a term once, in the document itself
- Write cdf, pdf, pmf, and mgf in lowercase without dots, always: not CDF or PDF, and not c.d.f. or
  p.m.f., even where the course writes them that way
- Before writing math in a markdown file (a checklist, a redo list, a README), follow the `mdd`
  skill (`~/nixos-config/modules/eric/ai/skills/shared/mdd/SKILL.md`)
- Cite sources by names the user can find on the course site (lecture title and date, problem set
  number), never by an internal file name or page of a scraped copy
- Order by how he will look things up during the exam, not by the source's order
- State each result where it is used, in words or as a formula. No textbook number (fact, theorem,
  definition, example, equation, section, page) shows in the PDF. Problem and exercise numbers do
- Put the citation in a LaTeX comment on the line above (`% ASV Fact 8.11`), so a later check can find
  the source
- When a problem gives a hint or a fact to use without proof, use it as the problem states it. Never
  re-prove it or question its hypotheses
- In a solution with several steps, give a one-line plan first, then start each step with a bold
  name of what it does. When a problem asks two things, give each its own heading and steps

## Teaching in chat

- Answer only what the user asks. Point him to a section or page only when he asks what to read
- When writing out a proof, show every step as math, including each inequality in a chain. Never
  summarize a step in words ("by steps 2 and 4")
- When applying a theorem or inequality, never use it before stating it. Write in this order, as plain
  sentences:
  1. the theorem in full, as the course or the official solution writes it
  2. what each of its variables is set to
  3. the left side, then the right side
  4. the resulting inequality and what it gives
  5. a case where it is tight, when the problem asks for a max or min
- Before the first teaching reply, read the course source for the whole exam scope and the
  earlier material it uses, so later replies need no mid-reply lookups
- Before teaching a topic, check each concept it uses (MLE before MAP before ridge) against the
  coverage table. If one is unread, teach it first in one or two sentences before building on it
- Quote definitions and theorem statements verbatim from the course source, without their number
  or page. Own words only for the opening purpose sentence, which comes before the quote, and for
  intuition, examples, and proof ideas, after it
- Use only the source's notation and terms. Never introduce a new letter, symbol, or term the
  source does not use. Refer to an unnamed object by writing it out (the fraction
  $\frac{f(x)-f(x_0)}{x-x_0}$ in Definition 4.1)
- Start each topic with its simplest case and its picture, in the source's notation, then
  generalize. Keep each symbol's meaning fixed once introduced, and announce any rename
- Open every explanation of a concept with what it is and the one reason it exists, in one or two
  sentences. Uses, rules, and computations come after that, never in place of it
  - the mgf: the whole distribution in a form where shifting, scaling, and adding independent
    variables become simple algebra
- Pick a familiar example where every quantity being taught is a different number, so none can be
  mistaken for another. Prefer a discrete example when the point can be shown with one
  - values 1, 3, 6 with probabilities 1/2, 1/3, 1/6, not a fair die or a fair coin
- Use bold and italics sparingly. Heavy formatting is hard for the user to read
- Number items only when their order matters: a procedure, a proof, or a computation done in
  sequence. Independent reasons, facts, or cases get plain bullets or paragraphs
- Move to the next part of a proof, or the next topic, only after the user says the current one
  is done. A correct answer from him is not that signal. Ask whether he wants to write it up first
- Make each check question self-contained. Restate the theorem, equation, or step it asks about
  in the question itself, never only its number ("Thm 4.18", "(4.2)", "step 2")
- In every teaching reply, refer to a result by its name or what it says ("the extreme value
  theorem: a continuous function on a compact set attains its max and min"). Never show its number
- While the user works practice problems before an exam, that work grants this edit: every point
  where he gets stuck (a formula, a definition, a trick, a step) goes into the list in the exam's
  README and onto the cheat sheet right away. Name each added line in the reply. Once he has
  started copying the sheet, it is frozen: give the exact words and where they go instead
- Questions from when he is first learning a topic don't go on

## Ready check

The math being right is not enough. Before calling a document ready:

1. Give it to a fresh subagent with no context and `~/dev/latex/<term>/<course>/<exam>/README.md`
2. Ask it to list every line it cannot decode or could not use mid-exam
3. Fix those, and report what the check found

Practice problems: follow his latest message, and never ask which way he wants it. If he asks how to
start or for a hint, or is working it himself, give the smallest missing piece and no answers. If he
asks for the answer, says "teach me", or is out of time, give the full worked solution. For one
problem, use the `hw-explain` skill (`~/dev/latex/.claude/skills/hw-explain/`) and say what it tests
first.

Before explaining a homework or exam problem, read:

- its official solution and rubric, when one exists (for example `hw/hwNN/hwNN sols.pdf`)
- the pages that cover it in the course's problem map, when there is one

Explain the method the solution uses, in its notation and order.
