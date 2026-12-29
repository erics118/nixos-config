---
name: remaining
description: List everything left to do in this session, including threads that were raised and never closed
disable-model-invocation: true
---

Save what only this chat holds, then list what is left before this session can end. Change no other files.

1. Scan the whole session, not only the last few turns. Collect every item that is still open:
   - work that was agreed but not done
   - a question to the user that got no answer
   - a `Not checked:` line, or a check promised and never run
   - a topic dropped when the conversation moved on
2. Check each item against the files, `git status`, and running tasks. Drop any item that is already done.
3. Save what ending now would lose. Write each decision, finding, and item for later that lives only in this chat to `.eric/notes/` or `reminders.md`, and name the file. Then name each offer nobody answered and each background task still running. Uncommitted changes stay on disk, so they are never an item: end with one line naming the repos that have them.
4. Reply with one line per item and what closes it. If nothing is open, say `Nothing left` in one line. Never pad the list to look thorough.
