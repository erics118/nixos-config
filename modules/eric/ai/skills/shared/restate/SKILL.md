---
name: restate
description: Use when the user says "restate", or asks whether Claude gets what he means, such as "dykwim", "ykwim", "yk?", "you know what I mean", "make sense?", or "do u understand", to restate his request before doing any of it.
---

# restate

Restate the request this skill was invoked with, then stop. With no text, restate my previous
message. Change no files. Read whatever you need to settle what my words point at.

Write all of it in full sentences of your own. Never quote my message, since my wording is rough.
Keep names exact: files, commands, numbers.

The restatement has three parts:

- `Request:` what I'm asking for, in one or two sentences, with every limit, example, and named
  thing in my message
- `Next step:` the concrete change you would make, or the answer you would give
- `Assumptions:` each word or reference that could go two ways (a "this", a count, a loosely named
  file or option), with the reading you picked and the source that settled it, or that nothing
  did. Leave it out when there are none

The restatement is done when every limit in my message appears in `Request:`. End with
`Is this what you mean?` as the last line, and start the work only after I confirm or correct it.
