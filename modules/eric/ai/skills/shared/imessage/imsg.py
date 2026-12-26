#!/usr/bin/env -S python3 -I
"""read iMessage, SMS, and RCS chats from this Mac's Messages database, without changing it"""

import argparse
import mimetypes
import plistlib
import re
import signal
import sqlite3
import sys
from collections import Counter, defaultdict
from dataclasses import dataclass, field
from datetime import datetime, timedelta
from pathlib import Path

MESSAGES_DB = Path.home() / "Library/Messages/chat.db"
CONTACTS_DIR = Path.home() / "Library/Application Support/AddressBook"
# message dates count nanoseconds from 2001-01-01 utc
APPLE_EPOCH = 978307200
GROUP_STYLE = 43

REACTIONS = {
    0: "loved",
    1: "liked",
    2: "disliked",
    3: "laughed at",
    4: "emphasized",
    5: "questioned",
    6: "reacted {emoji} to",
    7: "put a sticker on",
}
# keyed by item_type, group_action_type
GROUP_EVENTS = {
    (3, 0): "left the chat",
    (3, 1): "changed the group photo",
    (3, 2): "removed the group photo",
    (3, 3): "changed the group photo",
    (3, 4): "changed the chat background",
    (3, 5): "changed the chat background",
    (3, 6): "removed the chat background",
    (3, 7): "changed the chat background",
}
OTHER_EVENTS = {
    5: "kept an audio or video message",
    6: "started a FaceTime or SharePlay session",
    7: "stopped sharing an emergency transcript",
    8: "sent their location to emergency services",
}
# keyed by the last part of balloon_bundle_id
APPS = {
    "ext": "GamePigeon",
    "FindMyMessagesApp": "Find My",
    "PeerPaymentMessagesExtension": "Apple Cash",
    "PhotosMessagesApp": "Photos",
    "SafetyMonitorMessages": "Check In",
    "DigitalTouchBalloonProvider": "Digital Touch",
    "HandwritingProvider": "Handwriting",
}


@dataclass(eq=False)
class Person:
    full: str
    short: str
    names: set = field(default_factory=set)


@dataclass
class Chat:
    ids: list
    is_group: bool
    name: str
    members: list
    count: int
    last: int


def fail(message):
    sys.exit(f"imsg: {message}")


def open_db(path):
    db = sqlite3.connect(f"{path.as_uri()}?mode=ro", uri=True)
    db.row_factory = sqlite3.Row
    return db


def local_time(apple_ns):
    return datetime.fromtimestamp(apple_ns / 1e9 + APPLE_EPOCH)


def apple_time(when):
    return int((when.timestamp() - APPLE_EPOCH) * 1e9)


def normalize(name):
    return " ".join(name.replace("\u2019", "'").casefold().split())


def handle_key(handle):
    """a phone number's last ten digits, so +1 (609) 555-0100 and 6095550100 are one person"""
    if re.search("[a-z@]", handle, re.IGNORECASE):
        return handle.casefold()
    return re.sub(r"\D", "", handle)[-10:]


def each_names_someone(parts, people):
    """whether every part is the name of a different person"""
    return not parts or any(
        parts[0] in person.names and each_names_someone(parts[1:], [p for p in people if p is not person])
        for person in people
    )


def decode_body(blob):
    """the string inside attributedBody, a typedstream archive of an NSAttributedString"""
    start = blob.index(b"\x84\x01+", blob.index(b"NSString")) + 3
    size = int.from_bytes(blob[start : start + 1])
    start += 1
    if size >= 0x80:
        width = {0x81: 2, 0x82: 4}.get(size)
        if width is None:
            raise ValueError("unknown length marker")
        size = int.from_bytes(blob[start : start + width], "little")
        start += width
    text = blob[start : start + size]
    if len(text) != size:
        raise ValueError("truncated string")
    return text.decode()


def app_caption(payload):
    """the caption an iMessage app stores for its bubble, such as a payment amount"""
    try:
        objects = plistlib.loads(payload)["$objects"]
        root = next(o for o in objects if isinstance(o, dict) and "NS.keys" in o)
        pairs = zip(root["NS.keys"], root["NS.objects"])
        caption = {objects[k.data]: objects[v.data] for k, v in pairs}.get("ldtext")
    except (plistlib.InvalidFileException, StopIteration, KeyError, TypeError, AttributeError):
        return ""
    return caption if isinstance(caption, str) else ""


class Messages:
    def __init__(self):
        if not MESSAGES_DB.exists():
            fail(f"no Messages database at {MESSAGES_DB}")
        self.db = open_db(MESSAGES_DB)
        self.handles = {r["ROWID"]: r["id"] for r in self.db.execute("SELECT ROWID, id FROM handle")}
        self.people = self.load_contacts()
        self.labels = {}
        self.undecodable = set()

    def load_contacts(self):
        people = {}
        paths = sorted(CONTACTS_DIR.glob("Sources/*/*.abcddb")) + sorted(CONTACTS_DIR.glob("*.abcddb"))
        for path in paths:
            db = open_db(path)
            records = {}
            for r in db.execute(
                "SELECT Z_PK, ZFIRSTNAME, ZLASTNAME, ZNICKNAME, ZORGANIZATION FROM ZABCDRECORD"
            ):
                pk, first, last, nickname, company = ((v or "").strip() if i else v for i, v in enumerate(r))
                full = f"{first} {last}".strip() or nickname or company
                if full:
                    names = {normalize(n) for n in (first, last, nickname, company, full) if n}
                    records[pk] = Person(full, nickname or first or full, names)
            for table, column in (("ZABCDPHONENUMBER", "ZFULLNUMBER"), ("ZABCDEMAILADDRESS", "ZADDRESS")):
                for owner, handle in db.execute(f"SELECT ZOWNER, {column} FROM {table}"):
                    if handle and owner in records:
                        people.setdefault(handle_key(handle), records[owner])
            db.close()
        if not people:
            print("imsg: no contacts found, so people show as numbers", file=sys.stderr)
        return people

    def person(self, handle):
        """the contact who owns a handle, or a stand-in named by the handle itself"""
        key = handle_key(handle)
        return self.people.setdefault(key, Person(handle, handle, {normalize(handle)}))

    def chats(self):
        """every chat that has messages, newest first, with the rows of one conversation merged"""
        members = defaultdict(list)
        for chat_id, handle_id in self.db.execute("SELECT chat_id, handle_id FROM chat_handle_join ORDER BY rowid"):
            members[chat_id].append(self.handles[handle_id])
        merged = {}
        for r in self.db.execute(
            """SELECT c.ROWID, style, display_name, group_id, chat_identifier,
                      count(*) AS count, max(m.date) AS last
               FROM chat c
               JOIN chat_message_join j ON j.chat_id = c.ROWID
               JOIN message m ON m.ROWID = j.message_id
               GROUP BY c.ROWID ORDER BY last DESC"""
        ):
            is_group = r["style"] == GROUP_STYLE
            people = [self.person(h) for h in members[r["ROWID"]] or [r["chat_identifier"]]]
            # sms, imessage, and rcs each get their own chat row, even for one conversation
            key = (r["group_id"] or r["ROWID"]) if is_group else people[0]
            chat = merged.setdefault(key, Chat([], is_group, "", [], 0, r["last"]))
            chat.ids.append(r["ROWID"])
            chat.name = chat.name or r["display_name"] or ""
            chat.members += [p for p in people if p not in chat.members]
            chat.count += r["count"]
        return list(merged.values())

    def find(self, query):
        """the chats that match a query best: by title, then by members, then by part of a name"""
        chats = self.chats()
        wanted = normalize(query)
        parts = [p for p in re.split(r"\s*(?:,|&|\band\b)\s*", wanted) if p]
        key = handle_key(query)

        def is_titled(chat):
            if wanted == normalize(title(chat)):
                return True
            person = chat.members[0]
            return not chat.is_group and (wanted in person.names or (key and self.people.get(key) is person))

        def has_members(chat):
            return chat.is_group and len(parts) > 1 and each_names_someone(parts, chat.members)

        def mentions(chat):
            names = {normalize(title(chat))}.union(*(p.names for p in chat.members))
            return wanted and any(wanted in name for name in names)

        for matches in (
            is_titled,
            lambda chat: len(chat.members) == len(parts) and has_members(chat),
            has_members,
            mentions,
        ):
            found = [chat for chat in chats if matches(chat)]
            if found:
                return found
        return []

    def add_groups(self, found):
        """the chats found, then every other group with a person from a one-on-one chat among them"""
        people = [chat.members[0] for chat in found if not chat.is_group]
        ids = {chat.ids[0] for chat in found}
        return found + [
            chat
            for chat in self.chats()
            if chat.is_group and chat.ids[0] not in ids and any(p in chat.members for p in people)
        ]

    def label_senders(self, chat):
        """use short names, except for two people in the chat who share one"""
        marks = ",".join("?" * len(chat.ids))
        senders = self.db.execute(
            f"""SELECT DISTINCT handle_id FROM message m JOIN chat_message_join j ON j.message_id = m.ROWID
                WHERE chat_id IN ({marks}) AND NOT is_from_me""",
            chat.ids,
        )
        people = {self.person(self.handles[r[0]]) for r in senders if r[0] in self.handles}
        people.update(chat.members)
        shared = Counter(p.short for p in people)
        self.labels = {p: p.short if shared[p.short] == 1 else p.full for p in people}

    def who(self, handle_id):
        if handle_id not in self.handles:
            return "Someone"
        person = self.person(self.handles[handle_id])
        return self.labels.get(person, person.full)

    def sender(self, r):
        # a location share is marked as not from me even when I was the one sharing
        my_location = r["item_type"] == 4 and r["other_handle"] and not r["share_direction"]
        return "Me" if r["is_from_me"] or my_location else self.who(r["handle_id"])

    def attachments(self, message_id):
        described = []
        for r in self.db.execute(
            """SELECT filename, transfer_name, mime_type, is_sticker FROM attachment a
               JOIN message_attachment_join j ON j.attachment_id = a.ROWID
               WHERE j.message_id = ? AND NOT hide_attachment ORDER BY a.ROWID""",
            (message_id,),
        ):
            mime = r["mime_type"] or mimetypes.guess_type(r["transfer_name"] or "")[0] or ""
            kind = mime.split("/")[0]
            kind = "sticker" if r["is_sticker"] else kind if kind in ("image", "video", "audio") else "file"
            path = Path(r["filename"]).expanduser() if r["filename"] else None
            if path and path.exists():
                described.append(f"[{kind}: {path}]")
            else:
                name = r["transfer_name"] or "unnamed"
                described.append(f"[{kind} not on this Mac: {name}]")
        return described

    def content(self, r):
        """what a message says, with a bracketed note for anything that is not text"""
        text = r["text"]
        notes = []
        if text is None and r["attributedBody"]:
            try:
                text = decode_body(r["attributedBody"])
            except ValueError:
                self.undecodable.add(r["ROWID"])
                notes.append(f"[could not decode message {r['ROWID']}]")
        # placeholders that mark where an attachment or an app bubble sits in the text
        has_placeholder = "\ufffc" in (text or "")
        text = re.sub("[\ufffc\ufffd]", "", text or "").strip()
        if r["subject"]:
            text = f"{r['subject']}: {text}"

        bundle = r["balloon_bundle_id"]
        if bundle and not bundle.endswith("URLBalloonProvider"):
            app = bundle.split(".")[-1]
            caption = app_caption(r["payload_data"] or b"")
            notes.append(f"[{APPS.get(app, app)}{': ' + caption if caption else ''}]")
        notes += self.attachments(r["ROWID"])
        if has_placeholder and not notes:
            notes.append("[attachment no longer on this Mac]")

        try:
            summary = plistlib.loads(r["message_summary_info"] or b"")
        except plistlib.InvalidFileException:
            summary = {}
        if summary.get("rp"):
            notes.append("[part unsent]" if text or notes else "[unsent]")
        elif r["date_edited"]:
            notes.append("[edited]")
        if r["is_from_me"] and r["error"]:
            notes.append("[not delivered]")
        return " ".join(filter(None, [text, *notes])) or "[empty message]"

    def quote(self, guid):
        """a short quote of the message a reaction or a reply points at"""
        r = self.db.execute("SELECT * FROM message WHERE guid = ?", (guid,)).fetchone()
        if not r:
            return "a message not on this Mac"
        text = " ".join(self.content(r).split())
        return f'{self.sender(r)}: "{text if len(text) <= 60 else text[:57] + "..."}"'

    def event(self, r):
        """what a row did, when it is a reaction or a change to the chat and not a message"""
        kind, action, target = r["item_type"], r["group_action_type"], r["other_handle"]
        if kind == 1:
            if action == 0 and target == r["handle_id"]:
                return "changed their phone number"
            if action in (0, 1):
                return f"{'removed' if action else 'added'} {self.who(target)}"
        if kind == 2:
            return f'named the group "{r["group_title"]}"' if r["group_title"] else "removed the group name"
        if kind == 4 and r["share_status"] in (0, 1):
            return f"{'stopped' if r['share_status'] else 'started'} sharing location"
        if kind:
            return (
                GROUP_EVENTS.get((kind, action))
                or OTHER_EVENTS.get(kind)
                or f"[unknown event {kind}/{action}, message {r['ROWID']}]"
            )

        # 2 and 3 are an app bubble's later turns, such as a game move, and read as messages
        kind = r["associated_message_type"] or 0
        if kind in (0, 2, 3):
            return None
        if kind == 4000:
            return "voted in a poll"
        reaction = REACTIONS.get(7 if kind == 1000 else kind % 1000)
        if kind not in (1000, *range(2000, 2008), *range(3000, 3008)):
            return f"[unknown event {kind}, message {r['ROWID']}]"
        reaction = reaction.format(emoji=r["associated_message_emoji"] or "an emoji")
        # the guid follows a prefix that says which part of the message was reacted to
        quote = self.quote((r["associated_message_guid"] or "")[-36:])
        return f"took back: {reaction} {quote}" if kind >= 3000 else f"{reaction} {quote}"

    def line(self, r):
        time = local_time(r["date"]).strftime("%H:%M:%S")
        event = self.event(r)
        if event:
            return f"{time} * {self.sender(r)} {event}"
        reply = f"(replying to {self.quote(r['thread_originator_guid'])}) " if r["thread_originator_guid"] else ""
        return f"{time} {self.sender(r)}: {reply}{self.content(r)}".replace("\n", "\n    ")

    def read(self, chat, limit, since, until):
        self.label_senders(chat)
        marks = ",".join("?" * len(chat.ids))
        source = f"""FROM message m JOIN chat_message_join j ON j.message_id = m.ROWID
                     WHERE j.chat_id IN ({marks}) AND m.date >= ? AND m.date < ?"""
        bounds = [*chat.ids, apple_time(since) if since else 0, apple_time(until) if until else 2**63 - 1]
        total = self.db.execute(f"SELECT count(*) {source}", bounds).fetchone()[0]
        rows = self.db.execute(
            f"SELECT m.* {source} ORDER BY m.date DESC, m.ROWID DESC LIMIT ?", [*bounds, limit]
        ).fetchall()

        print(describe(chat))
        print(f"senders: Me, {', '.join(sorted(f'{label} = {p.full}' for p, label in self.labels.items()))}")
        cut = f", {total - len(rows)} older ones cut (raise -n to see them)" if total > len(rows) else ""
        print(f"showing {len(rows)} of {total} entries{cut}")
        day = None
        for r in reversed(rows):
            if (date := local_time(r["date"]).strftime("%a %Y-%m-%d")) != day:
                day = date
                print(f"\n== {day} ==")
            print(self.line(r))
        if self.undecodable:
            print(f"imsg: {len(self.undecodable)} message bodies could not be decoded", file=sys.stderr)


def title(chat):
    if chat.name or not chat.is_group:
        return chat.name or chat.members[0].full
    names = [p.short for p in chat.members]
    return " & ".join(filter(None, [", ".join(names[:-1]), names[-1]]))


def describe(chat):
    last = local_time(chat.last).strftime("%Y-%m-%d %H:%M")
    people = f" | {', '.join(p.full for p in chat.members)}" if chat.is_group else ""
    return f"id {chat.ids[0]} | {title(chat)} | {chat.count} entries, last {last}{people}"


def positive(value):
    number = int(value)
    if number < 1:
        raise argparse.ArgumentTypeError("must be 1 or more")
    return number


def moment(value):
    try:
        return datetime.fromisoformat(value)
    except ValueError:
        raise argparse.ArgumentTypeError("use YYYY-MM-DD or 'YYYY-MM-DD HH:MM'") from None


def end_moment(value):
    """a bare date as an end means through the end of that day"""
    when = moment(value)
    return when + timedelta(days=1) if len(value) == 10 else when


def parse_args():
    parser = argparse.ArgumentParser(prog="imsg.py", description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    chat_help = "a group's title, its members ('Ana, Ben & Cy'), or one person's name, number, or email"

    listing = commands.add_parser("list", help="list chats, newest first")
    listing.add_argument("chat", nargs="?", help=f"only chats that match: {chat_help}. a person's groups follow")
    listing.add_argument("-n", type=positive, default=20, help="how many chats (default 20)")

    reading = commands.add_parser("read", help="print one chat, oldest message first")
    which = reading.add_mutually_exclusive_group(required=True)
    which.add_argument("chat", nargs="?", help=chat_help)
    which.add_argument("--id", type=int, help="the chat's id, as list prints it")
    reading.add_argument("-n", type=positive, default=100, help="newest entries to print (default 100)")
    reading.add_argument("--since", type=moment, metavar="DATE", help="YYYY-MM-DD or 'YYYY-MM-DD HH:MM'")
    reading.add_argument("--until", type=end_moment, metavar="DATE", help="same forms, a bare date is included")
    return parser.parse_args()


def main():
    # a reader like head can close the pipe early
    signal.signal(signal.SIGPIPE, signal.SIG_DFL)
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    args = parse_args()
    messages = Messages()

    if args.command == "read" and args.id is not None:
        found = [chat for chat in messages.chats() if args.id in chat.ids]
    else:
        found = messages.find(args.chat) if args.chat else messages.chats()
    if not found:
        fail("no chat with messages matches. run list to see them")

    if args.command == "list":
        if args.chat:
            found = messages.add_groups(found)
        for chat in found[: args.n]:
            print(describe(chat))
        if len(found) > args.n:
            print(f"{len(found) - args.n} more chats cut (raise -n to see them)")
        return
    if len(found) > 1:
        listed = "\n".join(describe(chat) for chat in found[:20])
        fail(f"{len(found)} chats match, newest first. pick one with --id\n{listed}")
    messages.read(found[0], args.n, args.since, args.until)


if __name__ == "__main__":
    try:
        main()
    except sqlite3.Error as error:
        fail(f"{error}. if access was denied, give this terminal Full Disk Access in System Settings")
