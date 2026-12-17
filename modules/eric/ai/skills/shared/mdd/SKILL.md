---
name: mdd
description: Use when writing or editing a markdown file that has math, a diagram, or a wide table, or when the user asks to see a markdown file, as in "write it to an md file and show me in side".
---

# mdd

`mdd` (github.com/qu8n/mddog) is how the user reads `.md` files. It draws them as GitHub would:
tables, math, Mermaid diagrams, callouts, and checkboxes.

## Look at it

After writing a file with math, a diagram, or a wide table, draw it and read the image:

```sh
mdd --render <scratch>/page.png --cols 110 --rows 80 --theme light file.md
```

It prints two numbers: the row it starts at and the last row it can start at. For the rest of a long
file, run it again with `--scroll 80`, then 160, and finish with the last row itself. `mdd --help`
leaves `--render` out.

Compare each formula and diagram in the image with its source. Most failures show as text with a `$`
or a backslash. These look finished:

- Lines of a formula run together: `\\` or `&` outside an environment such as `aligned`
- Empty space where a diagram should be: a syntax error in a flowchart. An unknown diagram type
  shows as a code block
- A closed `<details>` hides its content. Draw a scratch copy with `<details open>`

Done when each page with math, a diagram, or a wide table has been read as an image and matches its
source.

## Inline math

The rule for `$...$` is about what touches the dollar signs:

| Where                  | Needs                                                   |
| ---------------------- | ------------------------------------------------------- |
| Before the opening `$` | a space, `(`, a bold or italic mark, or the line start  |
| Just inside both `$`   | no space                                                |
| After the closing `$`  | a space, punctuation, or the line end                   |
| Around the closing `$` | two different characters, so `($x$)` but not `($f(x)$)` |

The whole formula stays on one line. These are the ones that break:

| Breaks                 | Write                      |
| ---------------------- | -------------------------- |
| `($f(x)$)`             | ``($`f(x)`$)``             |
| `"$x$"`                | ``"$`x`$"``                |
| `[$x$]`                | ``[$`x`$]``                |
| `[$x$](https://a.com)` | ``[$`x`$](https://a.com)`` |
| `$n$th`                | `$n\text{th}$`             |
| `non-$k$`              | ``non-$`k`$``              |
| `$a$/$b$`              | `$a/b$`                    |
| `$ x + 1 $`            | `$x + 1$`                  |
| `\(x\)`                | `$x$`                      |

The form with backticks works next to anything. It is for files only: a chat reply shows it as text.
A price such as `$5` needs no escape.

## Other math

- A display formula goes on its own lines with a blank line above and below, and none inside.
  Touching a paragraph, `$$...$$` on one line is drawn inline, and with each `$$` on its own line it
  shows as text
- A formula with several lines needs an environment such as `aligned` inside the `$$`. A bare
  `\begin{align}` is not drawn. End a row with a plain `\\`, since `\\[4pt]` prints the `[4pt]`
- A `%` comment is printed
- Math works inside a markdown table, unlike in a chat reply. A `|` ends the cell, so write `\mid`
  for "given", `\lvert x\rvert` for a size, and `\lVert x\rVert` for a norm
- An `array` is drawn without its lines (`\hline`, `l|c`). Use a markdown table when the lines
  matter
- Use `\limits` on lim and sum: `\sum\limits_{k=0}^{n}`
- `\big`, `\Big`, and the rest change nothing. Use `\left(` and `\right)`

A command `mdd` doesn't know is printed as its name. `src/render/math.rs` in qu8n/mddog has the full
list it knows. These are the common ones it doesn't:

| Not drawn                                                                       | Write                                          |
| ------------------------------------------------------------------------------- | ---------------------------------------------- |
| a relation or arrow: `\cong`, `\succeq`, `\coloneqq`, `\parallel`, `\downarrow` | the character in `\mathrel`: `a \mathrel{≅} b` |
| a symbol: `\bot`, `\bullet`, `\square`, `\blacksquare`, `\therefore`            | the character: `⊥`                             |
| `\cdots`, drawn low like `\ldots`                                               | `⋯`                                            |
| `\bmod n`                                                                       | `\operatorname{mod} n`                         |
| `\pmod{n}`                                                                      | `\ (\operatorname{mod} n)`                     |
| `\argmax`                                                                       | `\operatorname*{argmax}`                       |
| `\substack{a \\ b}`                                                             | `\begin{subarray}{c} a \\ b \end{subarray}`    |
| `\middle` before a bar                                                          | `\mid`                                         |
| `\tag{3}`                                                                       | `\qquad (3)`                                   |
| `\hspace{1em}`                                                                  | `\quad`                                        |
| the `hw-sols.cls` macros, such as `\R` and `\abs`                               | `\mathbb{R}`, `\operatorname{Var}`             |
| `\boxed`, `\cancel`, `\color`, `\textcolor`                                     | the formula without it                         |

## Diagrams, callouts, and wide content

- Mermaid labels are plain text: `$x^2$` is printed, and `"$$\frac{a}{b}$$"` is drawn as `(a)/(b)`.
  Write `x² + y₁` or `a/b`, and put a formula that needs more below the diagram
- A callout is one of `[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`, `[!WARNING]`, and `[!CAUTION]`, alone on
  its line. A title after it, or any other kind, makes it a plain quote. Put a title in bold at the
  start of the body: `> **Theorem (Bolzano).** Every bounded ...`
- A formula or table wider than the page is cut off and scrolls sideways. Split it

## Show it to him

Give the path. When he says "show me", "in side", or "in mdd", open it in a Rex pane beside the chat.
"Side" here is never the `side` skill, which opens another Claude:

```sh
rex split -b "$REX_BLOCK" --split=right --focus=false -- mdd /absolute/path.md
```

It reloads when the file changes, so one pane is enough. `rex capture` sees only its title bar.
