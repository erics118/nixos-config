---
name: rex
description: Use before any rex command, and whenever the user mentions a terminal pane, tab, split, side pane, window, or session, such as asking to watch, read, or run something in one. Covers the rex CLI for managing Rex sessions, opening tabs, arranging panes, running commands, reading terminal output, and controlling connected Rex apps.
---

# rex

A session holds tabs (`window` in the CLI), and a tab holds panes (`block`). `$REX_BLOCK` is your
own pane.

| To                                    | Run                                                                           |
| ------------------------------------- | ----------------------------------------------------------------------------- |
| Open something beside the chat        | `rex split -b "$REX_BLOCK" --split=right --focus=false --json -- COMMAND`     |
| Open it in a new tab                  | `rex window new NAME --focus=false --json -- COMMAND`                         |
| Start a session in a folder           | `rex new NAME --cwd DIR --json`                                               |
| List sessions, or panes               | `rex ls`, `rex block ls -s SESSION`                                           |
| Read a pane                           | `rex capture -s SESSION -b PANE --trim`                                       |
| Type into a pane                      | `rex send -s SESSION -b PANE 'text' && rex send-key -s SESSION -b PANE enter` |
| Run a command and get its exit status | `rex run --label NAME --keep-open --focus=false --wait -- COMMAND`            |
| Close a pane you made                 | `rex block close -s SESSION eric-agent-scratch-NAME`, with no `-b`            |
| Use narwhal or turtle                 | `rex -S HOST ...` before any command. `rex hosts` lists them                  |

- Commands act on your own session. A pane in another one needs `-s` too, even by its full ID, or it
  is "not found"
- On another host, `$REX_BLOCK` is ignored, so name a session there with `-s`, and write paths as
  that host has them. A `--cwd` folder that doesn't exist opens the home folder with no error
- `split`, `run`, and `window new` print the new pane as `.block_ids[0]`. `rex new` prints it as
  `.initial_windows[0].block_ids[0]`
- New panes take the user's focus without `--focus=false`
- A pane closes when its program ends. `--keep-open` leaves the output up, but the pane takes no
  more input. For something he may restart, such as a dev server, open a plain shell and type the
  command into it
- For a pipe or `&&`, pass `-- sh -c '...'`
- Capture a pane before typing into it, since the text goes to whatever runs there. Never type into
  your own
- Make test sessions and panes as `eric-agent-scratch-<name>`, and close them by that name when
  done. The guard blocks closing anything else
- To test a server restart, run your own server in the background with `REX_SERVER` set to its
  socket: `env REX_SERVER=unix://<scratch>/s.sock rex server run --listen unix://<scratch>/s.sock
  --state-dir <scratch>/state --config <scratch>/init.lua`. Its panes inherit `REX_SERVER`, and
  without it their hooks reach the user's server. Address it as
  `rex --autostart=false -S unix://<scratch>/s.sock ...`, `server stop` included

When a command here fails, or the job needs more (moving or resizing panes, `init.lua`, keys, port
forwarding, copying files, controlling the app), read `rex COMMAND --help`. For the full guide, save
the output of `rex __internal skill --feature-session-naming=false` to scratch and search it.
