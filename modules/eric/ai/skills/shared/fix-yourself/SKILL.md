---
name: fix-yourself
description: Use when the user wants an agent failure fixed for good, such as "can we fix this", "fix yourself", or "stop doing that", about how Claude itself behaved. Finds the cause and installs a durable fix in the right layer (guard check, skill, instruction file).
argument-hint: "[the conversation that failed: path, session id, or tab title] [what went wrong]"
effort: high
---

I hit a failure worth fixing durably, not just correcting in-session. Work the steps in order; each ends with a check.

Run only from a session in `~/nixos-config`. Anywhere else, change nothing: give me the failing conversation's transcript path to take there.

The conversation that failed is the one the argument names, or this one when none is named. Read it in full, then its project's `AGENTS.md` and any skill it loaded, by path. The fix goes where the cause is, which can be a file in that project.

0. **Sweep for the class.** List every other instance of the same failure class in that conversation, and in past sessions via the recall skill.
   Done when: the list is in the reply, even if it has one item.

1. **Locate the divergence, not the symptom.**
   - Quote the actual request and the actual behavior
   - Trace to the earliest moment the process left the request. It is usually where the request was translated into an internal artifact (plan, script, spec, assumption) and something was lost

   Done when: you can name the exact step where behavior diverged. Show it with its evidence, and go on through steps 2 and 3, which change nothing. Before step 4, wait until I agree it is the root.

2. **Find the instruction that should have fired.** First read `~/nixos-config/.eric/notes/2026-12-17-claude-failures.md` and the ledger of tried fixes it names. Never propose a fix the ledger lists as failed or rejected unless you have new evidence. Then search the global AGENTS.md, the project instruction file, memory, and the skill bodies (not just their names) for a rule covering this case. A hit means the rule existed and did not change behavior. Weigh three options:
   - delete it, when it never changed behavior or caused the failure
   - move the job to a lower layer in step 4
   - reword it, so that it binds to a checkable action at a specific moment

   Never add a sibling rule.

   Done when: you can name the rule that failed, or state that none exists.

3. **Generalize.** Write the fix for the failure class, not the instance. No detail of the triggering incident may appear in the wording. Then name:
   - two other plausible instances of the class
   - one case where the current behavior is right and must stay right

   Done when: the two instances and the right case are written down; step 5 tests the fix on them.

4. **Choose the layer**, lowest layer that fits. A hook that changes behavior is never a layer: the user ruled them out.
   - must always/never happen and is mechanically checkable: a check in the Go guard at `~/nixos-config/modules/eric/ai/guard/`, one file per check. Harness enforcement beats prose
     - add its row, with the tools it runs on, to the table in `guard/checks.go`
     - add its cases to the `cases` map in `guard/checks_test.go`. `TestEveryCheckHasCases` fails on a check with none, and the package build runs it
     - it goes live with `just switch`
   - judgment behavior one skill's task needs: that skill
   - judgment behavior spanning projects and tasks: global AGENTS.md
   - project-specific fact or constraint: the project instruction file or its docs, never memory
   - repeatable multi-step process: new or amended skill, via writing-great-skills

   Done when: one layer is chosen and you can say why not the others.

5. **Show the fix changes behavior.** Reading the wording proves nothing about behavior.
   - Write a pass/fail test first
   - Replay the failing turn, the two instances, and the right case from step 3, with and without the fix, at least 3 runs each. Grade each reply against the test
   - The method and scripts are in `~/nixos-config/.eric/notes/2026-11-14-rules-benchmark.md` and the folder beside it
   - A replay can't show a failure that needs tools or spans many turns. Measure that one live per failure mode against labeled past corrections, or choose a guard check in step 4
   - Don't install a fix that moves nothing or breaks the right case. Record it in the notes

   Done when: you have pass counts with and without the fix, or the reason only live measurement can show the effect and how it will be measured.

6. **Propose, then install and prune.**
   - Check every capability, default, flag, or mechanism the wording relies on against the code, config, or docs, never memory or inference. A rule built on an unchecked premise fails silently
   - Show me the exact wording, the layer, the step 5 results, and everything the new rule supersedes. Wait for my approval, then install
   - Delete or merge every superseded duplicate, leaving the meaning in exactly one place
   - Prefer deleting or tightening a rule over adding one
   - A line stays only on evidence that it changes behavior, or because it states a fact the agent can't work out itself

   Done when: the rule's premises are checked, I approved, the edit is verified on disk, and no duplicate remains.
