import type { EngineInterface, Register, RenderChildren } from "claude-code";
import { fences, mathSpans, type Span } from "./scan";

// png is the picture's bytes, base64, for a terminal that cannot open the file
type Rendered = { file: string; columns: number; rows: number; png?: string };
type Chunk = { text: string; fence: boolean; spans: Span[] };

// reply text is the terminal's default color, which a mod cannot read
// these are catppuccin mocha's and latte's text colors
const DARK_FG = "#cdd6f4";
const LIGHT_FG = "#4c4f69";

// an inline formula waits in the prose as its index between two private-use marks
const MARK = /(\d+)/;
// the inline markdown a reply uses: code, bold, italic, strikethrough, links
const SPAN =
  /`([^`]+)`|\*\*(.+?)\*\*|(?<![\w*])[*_](?=\S)(.+?)(?<=\S)[*_](?![\w*])|~~(.+?)~~|\[([^\]]+)\]\(([^)\s]+)\)/g;
const LIST = /^(\s*)([-*+]|\d+[.)])\s+/;
const HEADING = /^#{1,6}\s+/;
const QUOTE = /^>\s?/;
// a render hook's $ calls fail past 30 s in all, so the helper must give up before that
const TIMEOUT_MS = 25_000;
// how long a failed helper keeps formulas as plain text before another try
const RETRY_MS = 60_000;
// a tree's image bytes are capped at 2 MiB together, decoded
const MAX_TREE_BYTES = 2 * 1024 * 1024;
// a GFM table's delimiter row, which holds at least one pipe, in a quote or not
const DELIMITER_ROW =
  /^(?:[ \t]*>)*[ \t]*(?=[^\n]*\|)\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/m;
// how many drawn formulas the session keeps in memory
const MAX_CACHED = 5_000;
// how long a read of the theme's text color is reused
const COLOR_MS = 5_000;

// a table's formulas stay source, since a row of pictures would break its columns
const outsideTables = (text: string, spans: Span[]) => {
  const tables: [number, number][] = [];
  let at = 0;
  for (const para of text.split(/(\n{2,})/)) {
    if (DELIMITER_ROW.test(para)) tables.push([at, at + para.length]);
    at += para.length;
  }
  return spans.filter(
    (s) => !tables.some(([a, b]) => s.start < b && s.end > a),
  );
};

// the reply cut at its code fences, each other piece with its formulas
const chunks = (text: string) => {
  const out: Chunk[] = [];
  let last = 0;
  const tail: [number, number] = [text.length, text.length];
  for (const [start, end] of [...fences(text), tail]) {
    const prose = text.slice(last, start);
    if (prose)
      out.push({
        text: prose,
        fence: false,
        spans: outsideTables(prose, mathSpans(prose)),
      });
    if (end > start)
      out.push({ text: text.slice(start, end), fence: true, spans: [] });
    last = end;
  }
  return out;
};

export const register: Register = (on) => {
  let failedAt = -Infinity;
  let color: Promise<string> = Promise.resolve(DARK_FG);
  let colorAt = -Infinity;
  let sendBytes: Promise<boolean> | undefined;
  const cache = new Map<string, Promise<Rendered | null>>();
  const isLocked = () => Date.now() - failedAt < RETRY_MS;

  on("ui.render", { component: "AssistantMessage" }, async ($, e, next) => {
    if (e.surface !== "terminal") return next(e);
    const parts = chunks(e.props.text);
    const spans = parts.flatMap((c) => c.spans);
    if (!spans.length) return next(e);
    const { Box, Text, Markdown, Image } = $.ui.resolve(e);

    // a terminal across ssh cannot open a file source, and tmux passes only bytes through
    sendBytes ??= Promise.all([
      $.env.get("SSH_CONNECTION"),
      $.env.get("TMUX"),
    ]).then((values) => values.some(Boolean));
    const isBytes = await sendBytes;
    const home = (await $.env.get("HOME")) ?? "/tmp";
    if (Date.now() - colorAt > COLOR_MS) {
      color = textColor($, home);
      colorAt = Date.now();
    }
    const fg = await color;
    const columns = Math.max(1, Math.min((e.viewport?.columns ?? 80) - 4, 255));
    const mode = (s: Span) => (s.display ? "display" : "inline");
    const key = (s: Span) => `${fg}:${columns}:${mode(s)}:${s.tex}`;

    // a redraw when the lockout ends draws the formulas it left as text
    const fail = () => {
      if (isLocked()) return;
      failedAt = Date.now();
      // the timer ends the lockout itself, since it can fire a moment before Date.now agrees
      $.clock.after(RETRY_MS, () => {
        failedAt = -Infinity;
        $.ui.invalidate("ui.render");
      });
    };

    // one helper run draws a batch, shrinking a formula wider than the columns
    const draw = (batch: Span[]) => {
      const run = $.process
        .run(["tex-math-render"], {
          stdin: JSON.stringify({
            fg,
            columns,
            macros: `${$.plugin.root}/hooks/macros.tex`,
            cache: `${home}/.cache/tex-math`,
            items: batch.map((s) => ({ tex: s.tex, mode: mode(s) })),
          }),
          timeoutMs: TIMEOUT_MS,
        })
        .then(
          (r) => {
            if (r.exitCode !== 0) {
              fail();
              throw new Error(`tex-math-render failed: ${r.stderr}`);
            }
            return JSON.parse(r.stdout) as (Rendered | { error: string })[];
          },
          (error) => {
            // a newer render aborting this one is no fault of the helper
            if (!next.signal.aborted) fail();
            throw error;
          },
        );
      return batch.map((s, i) => {
        const p = run.then((rs) => {
          const r = rs[i];
          if (!r || !("file" in r)) return null;
          if (!isBytes) return r;
          return $.fs.read(r.file, { as: "bytes" }).then(
            ({ base64 }) => ({ ...r, png: base64 }),
            () => null,
          );
        });
        // awaited later, so a rejection here is not unhandled
        p.catch(() => {});
        // a Map iterates oldest first, so this drops the least recently added
        if (cache.size >= MAX_CACHED) cache.delete(cache.keys().next().value!);
        cache.set(key(s), p);
        return p;
      });
    };

    // a failed helper is not run again until its lockout ends, but what it drew still serves
    const todo = new Map<string, Span>();
    for (const s of spans) if (!cache.has(key(s))) todo.set(key(s), s);
    if (todo.size && !isLocked()) draw([...todo.values()]);

    // a newer render aborts this one's helper run, so a shared result may reject
    // then the entry is dropped and this render draws those formulas itself
    const drawn = new Map<string, Rendered | null>();
    const retry = new Map<string, Span>();
    for (const s of spans) {
      if (drawn.has(key(s)) || retry.has(key(s))) continue;
      const entry = cache.get(key(s));
      if (!entry) {
        drawn.set(key(s), null);
        continue;
      }
      try {
        drawn.set(key(s), await entry);
      } catch {
        cache.delete(key(s));
        retry.set(key(s), s);
      }
    }
    // an abort of this render rejects the retry too, which leaves those formulas as text
    const batch = [...retry.values()];
    const results = batch.length && !isLocked() ? draw(batch) : [];
    for (const [i, s] of batch.entries())
      drawn.set(key(s), (await results[i]?.catch(() => null)) ?? null);

    // past the byte cap a formula stays text, and one drawn twice counts twice
    if (isBytes) {
      let left = MAX_TREE_BYTES;
      for (const s of spans) {
        const r = drawn.get(key(s));
        if (!r) continue;
        const size = r.png ? (r.png.length * 3) / 4 : Infinity;
        if (size > left) drawn.set(key(s), null);
        else left -= size;
      }
    }
    if (![...drawn.values()].some(Boolean)) return next(e);

    // a file source keeps the pictures out of the tree's 2 MiB of image bytes
    // bytes are sent only where the terminal cannot open the file
    const image = (r: Rendered, alt: string) => (
      <Image
        source={r.png ? { png: r.png } : { file: r.file, format: "png" }}
        columns={r.columns}
        rows={r.rows}
        alt={alt}
      />
    );

    // a line with inline math becomes a wrapping row of words and pictures
    const line = (src: string, marks: [Rendered, string][]) => {
      const parts: RenderChildren[] = [];
      const words = (s: string, style: Record<string, unknown> = {}) => {
        // split leaves each mark's index at an odd position
        for (const [i, piece] of s.split(MARK).entries()) {
          if (i % 2 === 1) {
            const [r, alt] = marks[Number(piece)]!;
            parts.push(image(r, alt));
            continue;
          }
          for (const word of piece
            .replace(/\\([\\`*_{}[\]()#+\-.!$~])/g, "$1")
            .split(/(?<=\s)/)) {
            if (word) parts.push(<Text {...style}>{word}</Text>);
          }
        }
      };
      // bold, italic, strikethrough and link text can hold math, so they recurse
      const spans = (s: string, style: Record<string, unknown>) => {
        let last = 0;
        for (const m of s.matchAll(SPAN)) {
          words(s.slice(last, m.index), style);
          last = m.index + m[0].length;
          const [, code, bold, italic, strike, label, href] = m;
          if (code !== undefined)
            parts.push(<Text color="permission">{code}</Text>);
          else if (bold !== undefined)
            spans(bold, { ...style, weight: "semibold" });
          else if (italic !== undefined)
            spans(italic, { ...style, italic: true });
          else if (strike !== undefined)
            spans(strike, { ...style, strikethrough: true });
          else if (href !== undefined) {
            spans(label ?? "", style);
            words(` (${href})`, style);
          }
        }
        words(s.slice(last), style);
      };
      let rest = src;
      const quote = rest.match(QUOTE);
      if (quote) {
        parts.push(<Text dimColor>{"│ "}</Text>);
        rest = rest.slice(quote[0].length);
      }
      const list = rest.match(LIST);
      const heading = rest.match(HEADING);
      const base = heading ? { weight: "semibold" } : {};
      if (list) {
        parts.push(
          <Text>{`${list[1]}${/\d/.test(list[2] ?? "") ? list[2] : "-"} `}</Text>,
        );
        rest = rest.slice(list[0].length);
      } else if (heading) {
        rest = rest.slice(heading[0].length);
      }
      spans(rest, base);
      return (
        <Box flexDirection="row" flexWrap="wrap">
          {parts}
        </Box>
      );
    };

    const prose = (text: string, marks: [Rendered, string][]) =>
      text
        .split(/\n{2,}/)
        // the quote marker left before a quoted display formula draws nothing
        .filter((para) => /[^\s>]/.test(para))
        .map((para) =>
          MARK.test(para) ? (
            <Box flexDirection="column">
              {para.split("\n").map((src) => line(src, marks))}
            </Box>
          ) : (
            <Markdown text={para} />
          ),
        );

    const blocks: RenderChildren[] = [];
    for (const chunk of parts) {
      if (chunk.fence) {
        // a fence nested in a list keeps its indent
        const indent = chunk.text.length - chunk.text.trimStart().length;
        const body = chunk.text.replace(
          new RegExp(`^[ \\t]{0,${indent}}`, "gm"),
          "",
        );
        blocks.push(
          <Box paddingLeft={indent}>
            <Markdown text={body} />
          </Box>,
        );
        continue;
      }
      // a formula that did not draw stays in the prose as its source
      const marks: [Rendered, string][] = [];
      let text = "";
      let last = 0;
      for (const s of chunk.spans) {
        const r = drawn.get(key(s));
        const src = chunk.text.slice(s.start, s.end);
        text += chunk.text.slice(last, s.start);
        last = s.end;
        if (!r) text += src;
        else if (!s.display) text += `${marks.push([r, src]) - 1}`;
        else {
          blocks.push(...prose(text, marks));
          text = "";
          blocks.push(<Box justifyContent="center">{image(r, src)}</Box>);
        }
      }
      blocks.push(...prose(text + chunk.text.slice(last), marks));
    }

    const body = (
      <Box flexDirection="column" gap={1} flexShrink={1}>
        {blocks}
      </Box>
    );
    if (!e.props.isFirstOfReply) return <Box paddingLeft={2}>{body}</Box>;
    return (
      <Box flexDirection="row">
        <Text>{"⏺ "}</Text>
        {body}
      </Box>
    );
  }).catch(($, e, next) => next(e));
};

// a custom theme's own text color wins, else the theme's light or dark base picks one
async function textColor($: EngineInterface, home: string) {
  const theme = String(
    (await $.config.list()).find((row) => row.key === "theme")?.value ?? "dark",
  );
  let base = theme;
  if (theme.startsWith("custom:")) {
    try {
      const file = JSON.parse(
        await $.fs.read(`${home}/.claude/themes/${theme.slice(7)}.json`),
      );
      if (/^#[0-9a-f]{6}$/i.test(file.overrides?.text ?? ""))
        return file.overrides.text as string;
      base = String(file.base ?? "dark");
    } catch {}
  }
  return base.includes("light") ? LIGHT_FG : DARK_FG;
}
