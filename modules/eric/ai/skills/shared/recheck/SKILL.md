---
name: recheck
description: Use when the user doubts or pushes back on factual claims in the last reply, to re-check them against sources before acting. Whether a part is needed goes to overkill.
argument-hint: "[claim, file, or empty for the last reply]"
effort: high
---

Re-check claims instead of defending them. Change no files.

1. Restate. Turn each factual claim in the last reply, or in the target given, into a neutral question: "Is it true that X?". Include claims that something exists, is unused, works, is done, or has no alternative. For each recommendation, add the fact it rests on as a claim.
2. For each claim, note how it was known: ran: command, read: `path:line`, searched: which forms, memory, or none.
3. Re-check every claim not backed by a run or a file read this session, and mark it holds, wrong, or unsettled. An absence claim holds only after searching the basename and any path built from variables.
4. Reply in this order:
   - Each wrong claim: what is true instead, its source, and what rested on it
   - Each unsettled claim, and what would settle it
   - `Held: N claims`
   - The full table: claim | how it was known | re-check done | result
