#!/usr/bin/env -S python3 -I
"""unpack course bundles, compare them with what is already filed, and file the new ones

usage:
  course-import.py unpack OUT BUNDLE...     write each bundle to OUT/<site>-<id>/, with manifest.json
  course-import.py compare OUT ROOT...      write OUT/compare.tsv: status, file, where it was, match
  course-import.py dupes ROOT...            print sets of identical files
  course-import.py place PLAN [--apply]     run a tsv of: copy|move, source, destination

compare statuses: same (identical bytes), text (a pdf with the same words), new
place never overwrites. without --apply it only checks the plan. with it, each action is appended to
PLAN.log, and nothing runs when any row has a problem
"""
import csv
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

SKIP = {".git", "node_modules", ".direnv", "__pycache__", ".DS_Store", ".eric", ".latex-aux"}


def walk(root):
    for d, dirs, names in os.walk(Path(root).expanduser()):
        dirs[:] = sorted(x for x in dirs if x not in SKIP)
        for n in sorted(names):
            p = Path(d) / n
            if n not in SKIP and p.is_file() and not p.is_symlink():
                yield p


def digest(p):
    with p.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def words(p):
    # gradescope can rebuild a graded pdf on download, so its bytes may not repeat
    if p.suffix.lower() != ".pdf":
        return None
    r = subprocess.run(["pdftotext", str(p), "-"], capture_output=True)
    t = re.sub(rb"\s+", b"", r.stdout)
    return hashlib.sha256(t).hexdigest() if r.returncode == 0 and len(t) > 200 else None


def unpack(out, *bundles):
    for b in map(Path, bundles):
        with b.open("rb") as f:
            head = json.loads(f.readline())
            c = head["course"]
            dest = (Path(out) / f"{c['site']}-{int(c['id'])}").resolve()
            if dest.exists():
                sys.exit(f"{dest} exists. unpack into a new OUT")
            dest.mkdir(parents=True)
            left = b.stat().st_size - f.tell()
            if left != sum(x["size"] for x in head["files"]):
                sys.exit(f"{b}: size does not match its manifest, download it again")
            for x in head["files"]:
                p = (dest / x["path"]).resolve()
                if not p.is_relative_to(dest) or p.exists():
                    sys.exit(f"{b}: bad or repeated path {x['path']}")
                p.parent.mkdir(parents=True, exist_ok=True)
                p.write_bytes(f.read(x["size"]))
        (dest / "manifest.json").write_text(json.dumps(head, indent=1, ensure_ascii=False))
        print(f"{dest.name}: {c['name']}: {len(head['files'])} files, {len(head['skipped'])} skipped")


def compare(out, *roots):
    out = Path(out)
    files = [p for r in roots for p in walk(r)]
    sizes = {p.stat().st_size for p in walk(out)}
    same_size = [p for p in files if p.stat().st_size in sizes]
    by_hash, by_words = {}, {}
    with ThreadPoolExecutor() as pool:
        for p, h in zip(same_size, pool.map(digest, same_size)):
            by_hash.setdefault(h, p)
        for p, w in zip(files, pool.map(words, files)):
            if w:
                by_words.setdefault(w, p)
    count = {}
    with (out / "compare.tsv").open("w", newline="") as f:
        t = csv.writer(f, delimiter="\t")
        for m in sorted(out.glob("*/manifest.json")):
            for x in json.loads(m.read_text())["files"]:
                p = m.parent / x["path"]
                # the site's own records, not course files
                if x["path"].startswith("canvas/") or p.name == "viewer.json":
                    continue
                hit, status = by_hash.get(digest(p)), "same"
                if not hit:
                    hit, status = by_words.get(words(p)), "text"
                status = status if hit else "new"
                key = (m.parent.name, status)
                count[key] = count.get(key, 0) + 1
                t.writerow([status, p.relative_to(out), "; ".join(x.get("where") or []), hit or ""])
    for (c, s), n in sorted(count.items()):
        print(c, s, n)


def dupes(*roots):
    seen = {}
    for r in roots:
        for p in walk(r):
            if p.stat().st_size:
                seen.setdefault(digest(p), []).append(p)
    for ps in seen.values():
        if len(ps) > 1:
            print(*ps, "", sep="\n")


def place(plan, *flags):
    plan = Path(plan)
    with plan.open(newline="") as f:
        rows = [r for r in csv.reader(f, delimiter="\t") if r]
    bad, dests = [], set()
    for r in rows:
        if len(r) != 3 or r[0] not in ("copy", "move"):
            bad.append(f"bad row: {r}")
            continue
        src, dst = (Path(x).expanduser() for x in r[1:])
        if not src.exists():
            bad.append(f"no source: {src}")
        # macos paths ignore case, so two names that differ only in case are one file
        if dst.exists() or str(dst).lower() in dests:
            bad.append(f"destination taken: {dst}")
        dests.add(str(dst).lower())
    if bad:
        sys.exit("\n".join(bad))
    print(f"{len(rows)} rows ok")
    if "--apply" not in flags:
        return
    with plan.with_name(plan.name + ".log").open("a", newline="") as f:
        log = csv.writer(f, delimiter="\t")
        for op, *paths in rows:
            src, dst = (Path(x).expanduser() for x in paths)
            dst.parent.mkdir(parents=True, exist_ok=True)
            if op == "move":
                shutil.move(src, dst)
            else:
                shutil.copy2(src, dst)
            log.writerow([op, src, dst])
            f.flush()
    print(f"applied {len(rows)}")


def main():
    cmds = {"unpack": (unpack, 2), "compare": (compare, 2), "dupes": (dupes, 1), "place": (place, 1)}
    fn, least = cmds.get(sys.argv[1] if len(sys.argv) > 1 else "", (None, 0))
    if not fn or len(sys.argv) - 2 < least:
        sys.exit(__doc__)
    fn(*sys.argv[2:])


main()
