---
name: tex-math
description: Use before writing a chat reply that contains math (a formula, a symbol, a derivation) or a table with math in it, or math in a markdown file.
---

# tex-math

The tex-math mod (`~/nixos-config/modules/eric/ai/claude/mods/tex-math/`) draws LaTeX in Claude Code
replies as images. Write math so it draws.

- Write all math in LaTeX: `$...$` inline, `$$...$$` for display
- A table is either fully LaTeX and not a markdown table, or has no LaTeX in it. For a table
  with math, write one `$$\begin{array}...\end{array}$$` block. The mod draws math in prose, list
  items, headings and quotes, display math in quotes included. In a markdown table it leaves
  every formula as its LaTeX source, so keep math out of tables except a single array block
- Math inside a code span or code block stays plain text. Keep formulas out of backticks
- The `hw-sols.cls` macros are defined for the mod in `hooks/macros.tex` (`\R`, `\abs`, `\set`,
  ...). Use only those or standard LaTeX. Never define macros in a reply (`\newcommand`, `\def`,
  `\DeclareMathOperator`, ...): a formula that defines one stays source text
- Inside `$$...$$` any environment MathJax supports works. `ENVIRONMENT` in `hooks/scan.ts`
  lists only the environments (`align`, `equation`, `cases`, `pmatrix`, ...) whose bare
  `\begin{...}` block is drawn without `$$`
- Always use `\limits` for lim and summation, so their subscripts and superscripts sit vertically
  under and above: `\lim\limits_{n\to\infty}`, `\sum\limits_{k=0}^{n}`

Before sending, check every table in the reply: each one is a single LaTeX `array` or contains
no `$`.

## Markdown files

The user reads `.md` files in `mdd`, not through the mod, and its rules differ. Follow the `mdd`
skill (`~/nixos-config/modules/eric/ai/skills/shared/mdd/SKILL.md`).
