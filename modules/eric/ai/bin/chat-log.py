#!/usr/bin/env -S python3 -I
"""print the messages of Claude Code chats from their transcripts, oldest first, in local time"""

import argparse
import json
import re
import signal
import sys
from datetime import datetime
from pathlib import Path

PROJECTS = Path.home() / ".claude/projects"
# text the harness adds to a user message
REMINDER = re.compile(r"<system-reminder>.*?</system-reminder>", re.DOTALL)
# older transcripts don't record a message's origin, so these openings mark what the user didn't type
INJECTED = ("<task-notification>", "<local-command-", "<command-message>", "Caveat: ")


def fail(message):
    sys.exit(f"chat-log: {message}")


def find(chat):
    """a transcript's path, given that path or the start of its session id"""
    if Path(chat).is_file():
        return Path(chat)
    found = [] if "/" in chat else sorted(PROJECTS.glob(f"*/{glob_escape(chat)}*.jsonl"))
    if len(found) != 1:
        listed = "".join(f"\n{path}" for path in found)
        fail(f"{len(found)} transcripts match {chat}{listed}")
    return found[0]


def glob_escape(text):
    return re.sub(r"([*?[])", r"[\1]", text)


def joined(content):
    """the text of a content field, which is a string or a list of blocks"""
    if isinstance(content, str):
        return content
    return "\n".join(b.get("text") or f"[{b.get('type')}]" for b in content or [] if isinstance(b, dict))


def typed(entry, content):
    """what the user typed in an entry, or '' when the harness wrote it"""
    if entry.get("isMeta") or (entry.get("origin") or {}).get("kind", "human") != "human":
        return ""
    if isinstance(content, list):
        content = joined([b for b in content if b.get("type") != "tool_result"])
    text = REMINDER.sub("", content or "").strip()
    return "" if text.startswith(INJECTED) else text


def messages(entry):
    """each (speaker, text) in one transcript line"""
    kind = entry.get("type")
    if kind == "attachment":
        # a message sent while Claude was working
        queued = entry.get("attachment") or {}
        if queued.get("type") == "queued_command" and queued.get("commandMode", "prompt") == "prompt":
            yield "user", typed(queued, queued.get("prompt"))
        return
    content = (entry.get("message") or {}).get("content")
    if kind == "user":
        yield "user", typed(entry, content)
    if kind not in ("user", "assistant") or isinstance(content, str):
        if kind == "assistant":
            yield "claude", content
        return
    for block in content or []:
        if kind == "assistant" and block.get("type") == "text":
            yield "claude", block["text"]
        elif block.get("type") == "tool_use":
            yield "tool", f"{block['name']} {json.dumps(block.get('input'), ensure_ascii=False)}"
        elif block.get("type") == "tool_result":
            yield "error" if block.get("is_error") else "result", joined(block.get("content"))


def entries(path):
    """each (line number, entry) that can hold a message"""
    with path.open("rb") as lines:
        for number, line in enumerate(lines, 1):
            # these repeat the whole conversation, so parsing them is slow
            if line.startswith(b'{"type":"api-request'):
                continue
            try:
                entry = json.loads(line)
            except ValueError:
                # a running chat's last line can be half written
                continue
            if isinstance(entry, dict):
                yield number, entry


def show(path, args):
    print(f"== {path}")
    subagent = "subagents" in path.parts
    for number, entry in entries(path):
        if entry.get("isSidechain") and not subagent:
            continue
        stamp = entry.get("timestamp")
        when = datetime.fromisoformat(stamp).astimezone() if stamp else None
        if (args.since and (not when or when < args.since)) or (args.until and (not when or when >= args.until)):
            continue
        for speaker, text in messages(entry):
            if not text or speaker not in args.speakers or (args.grep and not args.grep.search(text)):
                continue
            cut = f"\n(first {args.chars} of {len(text)} characters, raise -c for the rest)"
            body = text if len(text) <= args.chars else text[: args.chars] + cut
            clock = when.strftime("%Y-%m-%d %H:%M") if when else "no time"
            print(f"L{number} {clock} {speaker}: " + body.replace("\n", "\n    "))


def moment(value):
    try:
        return datetime.fromisoformat(value).astimezone()
    except ValueError:
        raise argparse.ArgumentTypeError("use YYYY-MM-DD or 'YYYY-MM-DD HH:MM', in local time") from None


def pattern(value):
    try:
        return re.compile(value, re.IGNORECASE)
    except re.error as error:
        raise argparse.ArgumentTypeError(f"bad regex: {error}") from None


def parse_args():
    parser = argparse.ArgumentParser(prog="chat-log.py", description=__doc__)
    parser.add_argument("chat", nargs="+", help="a transcript's path, or the start of its session id")
    parser.add_argument("-g", "--grep", type=pattern, metavar="REGEX", help="only messages that match, any case")
    parser.add_argument("-u", "--user", action="store_true", help="only what the user typed")
    parser.add_argument("-t", "--tools", action="store_true", help="also tool calls and their results")
    parser.add_argument("--since", type=moment, metavar="TIME", help="YYYY-MM-DD or 'YYYY-MM-DD HH:MM', local")
    parser.add_argument("--until", type=moment, metavar="TIME", help="same forms, not included")
    parser.add_argument("-c", "--chars", type=int, default=2000, help="most characters per message (default 2000)")
    args = parser.parse_args()
    args.speakers = {"user"} if args.user else {"user", "claude"}
    if args.tools:
        args.speakers |= {"tool", "result", "error"}
    return args


def main():
    # a reader like head can close the pipe early
    signal.signal(signal.SIGPIPE, signal.SIG_DFL)
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    args = parse_args()
    for path in [find(chat) for chat in args.chat]:
        show(path, args)


main()
