---
name: audit
description: Use when asked to audit or sweep existing code or config for anything worth fixing, or to review a branch or PR.
argument-hint: "[empty for whole repo | area | 'diff' for uncommitted changes | branch or PR] [+ a lens to narrow: cleanup|quality|debt|modernize|structure|architecture|consistency|correctness|robustness|concurrency|security|contract|performance|tests|operability|docs]"
effort: high
---

Survey existing code and report what is worth fixing, then apply the accepted fixes once confirmed.

- Read the actual code and config. Never judge from names.
- These are personal or small-group / student-club projects, never enterprise. Skip enterprise
  theater: no dollar ROI, sprints, or blanket coverage mandates.

Scope: default to the entire codebase. That is all of it, long-committed code included, not just
what changed recently or sits uncommitted in the working tree.

- Narrow only on an explicit ask: an area or path, or the uncommitted changes ("diff",
  "uncommitted", "staged", "working").
- A branch or PR name means its diff against the merge base with the default branch, judged in the
  context of the whole repo.

By default the sweep is complete. Review as a senior engineer would, for code they would call
great, not merely code with no bugs.

- Hunt everything that engineer would flag as improper in any way, and the shape that keeps
  producing it.
- The lenses below are a checklist to force that breadth, not a fence. Reach for the list to check
  you have missed no dimension, never to bound what you look for.
- A genuine problem that fits no named lens still counts.
- Narrow to a single lens, or to `cleanup` / `quality` for the debt+structure+modernize group, only
  when the ask names one.
- The `architecture` lens runs `architecture-review` alone, at any depth.

Match depth to the ask too:

- A light ask is one of "surface", "quick", "cleanup", "tidy", or a small named target. It gets a
  single direct pass for the obvious, high-confidence wins: read, report, and apply on confirm.
  Skip the coordinated apparatus below.
- A wide ask is the whole repo, or "thorough" / "deep" / "everything". It earns the full sweep in
  Survey the scope.
- A named area larger than a few files also gets the full sweep, bounded to that area.

## Survey the scope (full sweep)

You are the coordinator. Run until the whole scope is reviewed and the findings are validated.
Read-only throughout.

Coverage contract:

- Inventory every identifiable subsystem. Give each:
  - a stable ID and name
  - an exact ownership boundary
  - its key files and major interfaces
  - a status (queued, in review, finding, skip)
- Keep one canonical inventory file in the task's scratch directory (see the Environment rules). It
  holds the inventory, confirmed findings, explicit skips, cross-cutting patterns, duplicates, and
  priorities.
- A broad catch-all row does not prove coverage.
- Do not skip the unglamorous corners: scripts, CLIs, build and deploy config, and vendored assets
  are subsystems too.

Dispatch fresh `auditor` agents in parallel, one distinct subsystem each with a non-overlapping
boundary.

- Only where no subagent mechanism exists, run each subsystem review yourself in sequence.
- Bound concurrency to the lanes you can coordinate, wait on the batch together, and harvest each
  result.
- Every worker brief opens with a `Lenses:` line naming each lens the worker applies within its
  boundary: all of them, or the one the ask names. A brief limited to defects is a narrowed audit.
- The brief points the worker at this file's Lenses and Rules sections by path.
- The worker may note cross-subsystem concerns but must not expand scope.

For each finding the worker returns:

- what and where (`file:line`)
- severity or effort
- `Owner impact:`, what it does to the project's owner, in a concrete failure scenario
- the proposed fix
- regression risk
- confidence

Run `architecture-review` once over the same scope, alongside the subsystem lanes. Its
findings span subsystems, so they keep their own section instead of one subsystem owner.

Run one worst-outcome pass over the same scope too: a fresh `auditor`, shown no other findings, whose
brief asks "what is the worst this could do to its owner?" It tends to find one kind of harm, so it
adds to the lanes and never replaces one.

Validate every finding against the current code before accepting it.

- Reject or demote findings that are vague, duplicate another, misread intentional semantics, or
  merely relocate complexity.
- A wrong "bug" or "bypass" claim costs more than a missed nitpick, so verify the decisive line
  before believing the worker.
- Deduplicate, and assign each finding to one authoritative subsystem.
- Tie each finding to its root cause: the architecture finding that produces it, or `local`.
- Record skips as completed coverage.

Audit the audit with fresh passes:

- repository coverage and missing boundaries
- duplication and ownership overlap
- materiality and over-abstraction
- severity and priority ranking

A real omission gets its own subsystem row, audited. Do not hide it by broadening a finished
boundary.

Done when all of these hold:

- every subsystem has a finding or explicit skip
- the `architecture-review` report and the worst-outcome pass are in
- each finding has complete evidence / owner impact / fix / severity / risk
- duplicates and weak claims are removed
- the repository is unchanged

## Lenses

Apply only the lenses that fit the code in front of you. A lens with nothing to say is a clean
pass, not a reason to invent findings.

Quality and design

- **debt**:
  - duplication that must change in lockstep
  - tangled or deeply nested control flow
  - dead code, unused deps, stale config, leftover debug
  - deprecated deps and APIs (flag, never auto-upgrade)
  - TODO/FIXME/HACK and what they imply
- **modernize**: non-idiomatic or deprecated-but-working code the project's target standard has a
  cleaner form for.
  - Read the standard from build config (tsconfig target, Cargo edition, -std, go directive,
    python_requires) and stay within it. Flag the standard itself only if it is stale and cheap to
    bump.
  - Match the language actually present and its linter (statix, luacheck, shellcheck, clippy).
  - Reach for the newest usable idiom, never novelty for its own sake.
- **structure**: never force an abstraction where boring local code is already clear. Look for:
  - invalid states made representable (scattered booleans or nullables that want a state machine or
    discriminated union)
  - repeated shape assumptions that want a shared type
  - duplicated branching a small map, registry, or reducer removes
  - unclear ownership a module boundary clarifies
- **consistency**: for each new piece, find how the repo already does the same job (nearest
  neighbor, shared helpers, test framework, naming, config layout, CI and justfile wiring) and flag
  every place the change rebuilds or departs from it.

Correctness and robustness

- **correctness**:
  - boundary and off-by-one errors
  - encoding and normalization (utf-8 vs utf-16 length, percent-encoding, unicode NFC/NFD, case,
    null bytes)
  - validation gaps, and rules that disagree between the write path and the read path
  - wrong or inconsistent error taxonomy (status codes, error shape)
- **robustness**:
  - unhandled failures and silently swallowed errors
  - partial-write and cleanup gaps
  - behavior when a dependency is down (fail-open vs fail-closed)
  - retries and idempotency
- **concurrency**:
  - races and TOCTOU (check-then-act)
  - multi-step writes that are not atomic and orphan or duplicate on interruption
  - lifecycle or async states whose representation permits stale or contradictory values

Security and contract

- **security**: this lens is the broad net that finds where to aim a deeper dedicated pass. For
  that pass, Claude Code has the built-in `security-review`. Look for:
  - authn/authz on every path
  - CSRF and origin checks
  - XSS and injection, with escaping correct for the context it lands in, not just some context
  - sandbox and CSP
  - secret handling and exposure
  - info leakage in errors
  - SSRF and open-redirect
  - supply-chain (vendored, pinned, integrity-checked)
- **contract**:
  - http/api semantics (status codes, headers, conditional and range requests, redirects and their
    cache stickiness)
  - caching and invalidation (stale-on-mutate, and read-your-write on an eventually-consistent
    store)
  - platform and runtime limits (memory, cpu, subrequest count, size caps)
  - data-model invariants and namespace consistency
  - backward/forward compatibility of the contract

Cross-cutting

- **performance**: only where it is real here, not microbenchmark theater. Look for:
  - needless work
  - repeated scans or per-call allocations
  - N+1 access
  - payload or bundle weight
  - cold-start cost
- **tests**: not blanket coverage. Look for:
  - whether tests assert the load-bearing invariants rather than incidental strings or a mock's own
    shape
  - high-value gaps where a bug would bite right next to a tested path
  - isolation footguns (shared state, order dependence, flaky timers)
- **operability**:
  - logging, telemetry, and an audit trail for state changes
  - deploy, rollback, and migration safety
  - config drift across environments
- **docs**:
  - a comment that misstates the code (worse than none)
  - a missing load-bearing invariant or onboarding fact
  - a misleading name

## Rules

- Every item earns its place with a concrete win: a real defect, or clearer / safer / less code /
  fewer footguns.
  - "Newer", "more standard", or "more abstract" alone is not a reason. Skip mere taste.
  - A departure from an established repo convention is not taste: it is a second way to do one job.
- KISS/YAGNI: add no abstraction and rewrite no working code for fashion. If the code is
  already right, say so and move on.
- A larger refactor earns its place when it removes a recurring cost: a fix that must land twice, a
  boundary crossed per action, a workaround at every call site.
  - Rank it by that cost against its risk like any other item.
- Materiality: a finding needs a failure someone would plausibly hit.
  - On a public surface, that someone is any anonymous client sending hostile input.
  - On an owner-only surface, that someone is the owner and their real clients, so guards against
    the owner's own malformed input or nonexistent callers go in note-only.
- Exception: judge authn, authz, CSRF, injection, and secret-exposure findings as if every
  outer layer (Access, WAF, the edge) has failed. Defense in depth is never demoted for
  being behind another layer.
- Unverified platform behavior on a public surface stays in the fix list as "verify, then
  fix", not note-only. Probe the live system read-only when a probe can settle it.
- Leave formatting and whitespace to the formatter; do not flag those.
- A fix that would break a deliberate, tested behavior is not a fix. When a finding collides
  with an existing decision the code or tests encode, surface the collision instead of
  applying it blindly.

## Report and apply on confirm

Rank by what to fix first, and lead with the highest-impact:

- correctness, security, and robustness defects by severity
- quality items by pain-to-effort

For each, give:

- what and where (`file:line`)
- `Owner impact:`, what it does to the owner (a concrete failure scenario for a defect)
- the fix with rough effort (small / medium / large)

Group note-only items at the end with why they can wait. A note-only item is low value, or a design
decision rather than a bug.

Give every defect a `Root cause:` line naming its architecture finding, or `local`.

- An architecture finding ranks by the combined impact of the defects it causes, and those defects
  sit under it, so the list reads cause first.
- Recommend what a senior engineer would: fix the shape first, then land its symptoms on the new
  shape.
- Architecture findings otherwise keep the shape `architecture-review` gives them.

Present the ranked list and change nothing yet. On confirmation:

- Apply the accepted findings in priority order, highest-impact first. Where accepted findings share
  a root cause, apply the root cause first.
- This covers only fixes inside one subsystem. An accepted architecture finding follows
  `architecture-review`'s last paragraph.
- Every edit traces to a listed finding. Make no change beyond the list.
- Leave note-only or risky items untouched unless explicitly approved.
- After applying, re-run the relevant tests or checks.
