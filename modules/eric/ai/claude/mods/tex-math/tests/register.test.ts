import type { On } from "claude-code";
import { type Engine, expect, mock, test } from "claude-code/testing";

type Helper = { items: { tex: string }[] };

// a fake helper that draws every formula, or fails as `failure` says
// a real 25 by 50 PNG, padded to whole base64 groups so that more bytes can follow
const PNG =
  "iVBORw0KGgoAAAANSUhEUgAAABkAAAAyCAYAAACpgnCWAAAALklEQVR4nO3NMQ0AAAwCMIJ/0XPBsbQG2gw0AxKJRCKRSCQSiUQikUgkEsmn5AACBABlo56PegAAAABJRU5ErkJgggAA";

const world = (on: On, env: Record<string, string>, png = PNG) => {
  const runs: string[][] = [];
  let failure: "exit" | "reject" | undefined;
  mock.env(on, { HOME: "/home/t", ...env });
  const clock = mock.clock(on);
  on("config.list", () => ({ value: [] }));
  on("fs.read", () => ({ value: { base64: png } }));
  on("process.run", ($, e) => {
    const { items } = JSON.parse(e.init?.stdin ?? "") as Helper;
    runs.push(items.map((i) => i.tex));
    if (failure === "reject") return { deny: "spawn tex-math-render ENOENT" };
    return {
      value: {
        exitCode: failure === "exit" ? 127 : 0,
        stdout: JSON.stringify(
          items.map((_, i) => ({ file: `/c/${i}.png`, columns: 2, rows: 1 })),
        ),
        stderr: "",
        isStdoutTruncated: false,
        isStderrTruncated: false,
      },
    };
  });
  return { runs, clock, fail: (how: typeof failure) => (failure = how) };
};

const mount = async ($: Engine, text: string) => {
  const ui = await $.ui.mount({
    plugin: "tex-math",
    surface: "terminal",
    component: "AssistantMessage",
    props: { text, isFirstOfReply: true },
    viewport: { columns: 80, rows: 24 },
  });
  const images = await ui.findAll({ type: "Image" });
  await ui.unmount();
  return images.map((i) => i.props.source as Record<string, unknown>);
};

test("draws a formula from its file", async ($, on) => {
  const w = world(on, {});
  const images = await mount($, "a $x$ b");
  expect(images).toEqual([{ file: "/c/0.png", format: "png" }]);
  expect(w.runs).toEqual([["x"]]);
});

test("sends bytes across ssh", async ($, on) => {
  world(on, { SSH_CONNECTION: "1.2.3.4 5 6.7.8.9 22" });
  expect(await mount($, "a $x$ b")).toEqual([{ png: PNG }]);
});

test("sends bytes inside tmux", async ($, on) => {
  world(on, { TMUX: "/tmp/tmux-501/default,1,0" });
  expect(await mount($, "a $x$ b")).toEqual([{ png: PNG }]);
});

test("keeps a formula past the byte cap as text", async ($, on) => {
  // each picture is about 1.2 MB, so only the first fits the tree's 2 MiB
  const big = PNG + "A".repeat(1_600_000);
  world(on, { SSH_CONNECTION: "1.2.3.4 5 6.7.8.9 22" }, big);
  expect(await mount($, "$x$ and $y$")).toEqual([{ png: big }]);
});

test("draws display math in a quote without its markers", async ($, on) => {
  const w = world(on, {});
  expect(await mount($, "> $$\n> x = 1\n> $$")).toHaveLength(1);
  expect(w.runs).toEqual([["x = 1"]]);
});

test("keeps a table's formulas as source", async ($, on) => {
  const w = world(on, {});
  const text = "| a | b |\n|---|---|\n| $x$ | $$y$$ |\n\nthen $z$";
  expect(await mount($, text)).toEqual([{ file: "/c/0.png", format: "png" }]);
  expect(w.runs).toEqual([["z"]]);
});

test("keeps a quoted table's formulas as source", async ($, on) => {
  const w = world(on, {});
  expect(await mount($, "> | a |\n> |---|\n> | $x$ |")).toEqual([]);
  expect(w.runs).toEqual([]);
});

for (const how of ["exit", "reject"] as const) {
  test(`a helper that fails (${how}) is locked out, its drawings still served`, async ($, on) => {
    const w = world(on, {});
    expect(await mount($, "$x$")).toHaveLength(1);
    w.fail(how);
    expect(await mount($, "$x$ and $y$")).toHaveLength(1);
    expect(await mount($, "$x$ and $z$")).toHaveLength(1);
    expect(w.runs).toEqual([["x"], ["y"]]);
    w.fail(undefined);
    await w.clock.advance(60_000);
    expect(await mount($, "$x$ and $z$")).toHaveLength(2);
    expect(w.runs).toEqual([["x"], ["y"], ["z"]]);
  });
}
