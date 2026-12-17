# How to write a line

Contents: the test, what he keeps, wording, one entry of each kind, gaps that cost points, layout.

The pairs are real, from the user's own sheets. "Before" is a line he attacked or lost points on.

## The test

Cover the right side of the line. The left side should read like the exam's question. The right side
should be the next thing he writes down.

Then check the line alone, with nothing else in front of you:

1. What is each symbol, and how does he get it from the problem?
2. When does the line apply?
3. What does he write first?

## What he keeps when he copies

He copies formulas almost exactly and cuts the words around them. A typed line had about 6 English
words, and his copy had 2.

- Write the formula half so that it still works after he cuts the words
- Never put a fact only in words when a formula can say it. He copied 0 of 17 traps written as prose
- A condition goes at the start of the line or in the label. One buried mid-line gets lost
- Use his short forms: cts, indep, iid, rv, w/, bc, eg, s.t., iff. Not ones he had to ask about, such
  as "supp"

## Wording

| Before                                     | After                                                                                            | Rule                                                               |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------ |
| Sources: iid; draws without replacement    | Automatically exchangeable: iid; draws without replacement                                       | The label says what the line lets him conclude                     |
| Use: any k positions act like the first k  | move any positions to the front. If told some draws, remove those items and redraw from the rest | No label that needs decoding                                       |
| Only mean/variance asked: skip convolution | Only E or Var of a sum asked: use linearity and the variance rules, no convolution               | "Don't" also says what to do                                       |
| exch. ⇏ indep.                             | exchangeable doesn't mean indep (cards without replacement)                                      | A "doesn't mean" needs a counterexample                            |
| ∫ g f                                      | ∫ g(x) f(x) dx                                                                                   | Every function shows its input, every integral its dx              |
| Var = E[X²] − (EX)²                        | Var(X) = E[(X−μ)²] = E[X²] − (E[X])²                                                             | Definition first, then the shortcut, with all brackets             |
| S=k: k ± ½                                 | S=k: from k−½ to k+½                                                                             | An interval is written as an interval                              |
| P(Geom > k) = qᵏ                           | X ~ Geom(p): P(X > k) = qᵏ, k ≥ 0                                                                | Only a random variable goes inside P, and the range is on the line |
| λ: U, underfit                             | λ up: training error rises, test error falls then rises. Too large: underfit                     | No coined symbol, even with a legend                               |

- A test that proves only one answer says so. Before: "quick test: support must be a product set".
  After: "support not a product set (infinite sides are fine): dependent. Otherwise compare f with
  f_X f_Y"
- When a formula is written more than one way, say which part changes: "use the question's ||w|| term,
  with or without the 1/2". His exam left out the 1/2 that the sheets printed
- Use the course's words and every other name the exam could use: "RBF (Gaussian) kernel"
- Replace a label only this course uses with what it means: not "regime 2" but "once both curves are
  flat above ε"
- Write cdf, pdf, pmf, and mgf in lowercase, even where the course doesn't
- Spell out a term before its short form: "empirical risk minimization (ERM)"
- One letter per meaning on the whole sheet, unless the course itself reuses one
- One variable letter inside a block: `t` for continuous, `k` for integer. Mixed letters caused
  several of his copying errors
- In the distributions table, densities use `x`, since `t` is the mgf's variable

## One entry of each kind

**Definition.** Name, what kind of thing it is, its defining equation.

> pmf (probability mass function) of a discrete X: p_X(k) = P(X=k). Adds to 1: Σ p_X(k) = 1

**Distributions, in a probability course.** One table, top left, before the topics. Columns: name and
parameters, pmf or density with its range, mean, variance, mgf.

- Put where each mgf is finite on a line below the table, so the columns fit
- Fill every cell. A blank one made him copy a whole column one row off
- Put cdfs and tails in their own block below it, every line in the same shape

**Method.** The title says what is given and what is asked.

> Given p_X, f_X or F_X, then?
>
> - asked c, discrete: Σ p_X(k) = 1
> - asked f_X, given F_X: f_X = F_X′

Inside it:

- Step 1 starts from what the question gives. Each step uses only what an earlier step produced
- Number the steps only when they happen in order. A menu gets "asked ..." labels
- One case per line, indented, condition first. A case that looks impossible still gets its line:

> Y = X², X cts
>
> - t < 0: F_Y(t) = 0, since Y ≥ 0
> - t ≥ 0: F_Y(t) = P(−√t ≤ X ≤ √t) = F_X(√t) − F_X(−√t)
> - density, t > 0: f_Y(t) = (f_X(√t) + f_X(−√t)) / (2√t)

**Theorem.** Conditions, statement, then the form he plugs into. Keep both forms when they take
different inputs. A cleanup once deleted the CLT form he actually used:

> S a sum of many iid: P(S ≥ t) ≈ 1 − Φ((t − E[S]) / √Var(S))

**Trap.** The wrong move beside the right formula, on the rule's own line. Traps collected in a box
were mostly left uncopied.

> Y = e^X: E[Y⁴] = E[e^{4X}] = M_X(4), no derivative. Don't start from M_Y: it isn't given, and for X
> normal it is infinite for t > 0

**Fact, in a course that asks why.** The fact, then its reason, then the negative written out. Each
tested fact gets its own label under its concept, never a true/false block.

> Sparsity: L1 gives exact zeros, since its pull is constant. L2 doesn't: its pull shrinks with w

**Sentence for "why" or "explain".** Print the sentence, since graders take points for a missing one.

> Draws without replacement are exchangeable, so (X₅, X₁₀) has the same distribution as (X₁, X₂)

**Example.** For each kind of question he must compute by hand: the setup in full, "asked:", one
labeled line per quantity, the answer. A printed sheet has room only for the kinds asked most.

> Deal 5 cards from 52. S = number of aces. Asked: E[S], Var(S)
>
> - I_i = 1 if card i is an ace: E[I_i] = 4/52 = 1/13
> - E[S] = 5/13
> - one pair: E[I_i I_j] = (4/52)(3/51) = 1/221, so Cov = 1/221 − 1/169
> - Var(S) = 5 · 12/169 + 20 Cov

- Every quantity is a different number, and none is 1. A unit square hid "divide by the area"
- Use numbers all the way through. Mixing λ and λ=2 in one example caused a copying error
- Never print only the answer, and never an example that needs the exam paper

## Gaps that cost points

| Gap                                                  | Fix                                                    |
| ---------------------------------------------------- | ------------------------------------------------------ |
| A formula with several inputs and no steps           | Write the steps, from what is given to what is written |
| A general symbol never tied to the problem           | Say how to read it off: "c·e^{−ax}, x ≥ 0, is Exp(a)"  |
| The fact was true but printed only as a special case | State the general case                                 |
| The asked fact ended a long line                     | One askable fact per line, fact first                  |
| The line said what, not why                          | Add the one-line reason                                |

## Layout

- Sections are topics, in course order. Definitions, formulas, methods, and examples for a topic sit
  together. Never a separate definitions part
- One fact per line. Split a line before shrinking its type
- Write the general form. A special case goes in only as a marked example, or when exams ask for that
  exact case, such as Y = aX+b and Y = X²
- No pointers such as "see section 5". The distributions table is the one thing he may look up
- Before rewording a line, check that it isn't a repeat. Delete repeats, but keep a second form that
  takes different inputs
- Color marks the kind of line, never the topic:
  - purple: the label of a fact
  - blue: a method's title and its step numbers
  - green: a worked example, with ▷ on each of its steps
  - red: the words a question turns on, such as "only if the data is linearly separable"
  - yellow behind a line: copy this by hand
