import { describe, expect, test } from "claude-code/testing";
import { fences, mathSpans } from "../hooks/scan";

// each case is a reply's text and the [tex, display] pairs it scans to
const CASES: [string, string, [string, boolean][]][] = [
  ["prices", "$5 and $10", []],
  ["price then formula", "costs $5, or $x$ here", [["x", false]]],
  ["price range", "$5-$10 range", []],
  ["price with decimals", "price $5.99/mo; formula $a+b$", [["a+b", false]]],
  [
    "price before parenthesized formula",
    "costs $5 (about $n$ units)",
    [["n", false]],
  ],
  ["table of prices", "| $5 | $10 |", []],
  ["closer before a digit", "$x$5", []],
  ["escaped dollars", "escaped \\$5 and \\$x\\$", []],
  [
    "escaped dollar inside",
    "$\\text{cost } \\$5$ ok",
    [["\\text{cost } \\$5", false]],
  ],
  ["lone dollar sign", "a $ sign $x$", [["x", false]]],
  [
    "suffix after formula",
    "$n$th and $n$-th",
    [
      ["n", false],
      ["n", false],
    ],
  ],
  ["formula before words", "triangle $ABC$ is right", [["ABC", false]]],
  ["code span", "`$x$` in code", []],
  ["double backtick code span", "``a ` $x$ ``", []],
  ["price runs into code span", "The $5 fee, see `$HOME` docs", []],
  ["env var runs into code span", "The $PATH entry, see `$PATH`", []],
  ["env var with no closer", "$HOME is set", []],
  ["formula then code span", "$x$ and `$y$`", [["x", false]]],
  ["grave accent in a formula", "$\\`a$", [["\\`a", false]]],
  ["fenced code", "  ```\n$x$\n  ```\n$y$", [["y", false]]],
  [
    "html code",
    "a $x$ b <pre>$y$</pre> $z$",
    [
      ["x", false],
      ["z", false],
    ],
  ],
  ["İ before html code", "İ <code>$x$</code> $y$", [["y", false]]],
  ["İİ before html code", "İİ <code>$a$</code>$b$ z", [["b", false]]],
  ["uppercase html code", "İ <CODE>$a$</Code> $b$", [["b", false]]],
  ["verb", "see \\verb|$| then $x$", [["x", false]]],
  [
    "percent in prose",
    "50% of $x$ and 20% of $y$",
    [
      ["x", false],
      ["y", false],
    ],
  ],
  ["percent before formula", "%$x$ comment?", [["x", false]]],
  [
    "percent in inline math",
    "Growth is $5%$ per year, and $x$ too",
    [
      ["5%", false],
      ["x", false],
    ],
  ],
  [
    "percent in inline math then more",
    "$a % b$ then $c$",
    [
      ["a % b", false],
      ["c", false],
    ],
  ],
  [
    "percent in display math",
    "$$x = 50%$$\nSome prose here.\n\n$$y$$",
    [
      ["x = 50%", true],
      ["y", true],
    ],
  ],
  [
    "percent before a display closer",
    "$$a % comment $$ \n b$$",
    [["a % comment", true]],
  ],
  [
    "percent in an environment",
    "\\begin{align}a&=50%\\end{align} then $x$",
    [
      ["\\begin{align}a&=50%\\end{align}", true],
      ["x", false],
    ],
  ],
  ["display across a blank line", "$$\na\n\nb\n$$", [["a\n\nb", true]]],
  ["quoted display", "> $$\n> x = 1\n> $$", [["x = 1", true]]],
  ["nested quoted display", "> > $$\n> > x > 1\n> > $$", [["x > 1", true]]],
  ["quoted bracket display", "> \\[\n> a\n> \\]", [["a", true]]],
  ["greater than outside a quote", "$$\na\n> b\n$$", [["a\n> b", true]]],
  [
    "align",
    "\\begin{align}a&=b\\end{align}",
    [["\\begin{align}a&=b\\end{align}", true]],
  ],
  [
    "equation",
    "\\begin{equation}x\\end{equation}",
    [["\\begin{equation}x\\end{equation}", true]],
  ],
  [
    "inline environment",
    "\\begin{math}x\\end{math}",
    [["\\begin{math}x\\end{math}", false]],
  ],
  [
    "nested environments",
    "\\begin{equation}\\begin{array}{c}1\\end{array}\\end{equation}",
    [["\\begin{equation}\\begin{array}{c}1\\end{array}\\end{equation}", true]],
  ],
  ["undetected environment", "\\begin{tabular}x\\end{tabular}", []],
  [
    "parens and brackets",
    "\\(x\\) and \\[y\\]",
    [
      ["x", false],
      ["y", true],
    ],
  ],
  ["table cell", "| a | $x^2$ |", [["x^2", false]]],
  [
    "bold and italic",
    "**bold $x$** and _it $y$_",
    [
      ["x", false],
      ["y", false],
    ],
  ],
];

// bare words after $ still scan as math, as pandoc reads them: kept here so a change is seen
const KNOWN: [string, string, [string, boolean][]][] = [
  ["env var path", "set $HOME/$USER now", [["HOME/", false]]],
  ["adjacent env vars", "use $FOO$BAR", [["FOO", false]]],
  ["indented code", "    echo $A$B indented code", [["A", false]]],
];

describe("mathSpans", () => {
  for (const [name, text, want] of [...CASES, ...KNOWN]) {
    test(name, () => {
      expect(mathSpans(text).map((s) => [s.tex, s.display])).toEqual(want);
    });
  }

  test("spans index the text they came from", () => {
    const text = "İİ <code>$a$</code>$b$ z";
    const [span] = mathSpans(text);
    expect(text.slice(span!.start, span!.end)).toBe("$b$");
  });
});

describe("fences", () => {
  test("finds a fence and one still streaming in", () => {
    const text = "a\n```\n$x$\n```\nb\n~~~\n$y$";
    expect(fences(text)).toEqual([
      [2, 14],
      [16, text.length],
    ]);
  });
});
