#!/usr/bin/env -S python3 -I
"""scrape an Ed Discussion course into OUT, merging into whatever OUT already holds

usage: ed-scrape.py COURSE_ID OUT, with the token in ED_TOKEN or the sops secret TOKEN_FILE
writes OUT/threads/NNNN.json, threads.jsonl, threads-md/NNNN.md, threads.md, files/
GET requests only. deletes nothing: threads and files the API stops returning are kept
"""
import html
import http.client
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from datetime import datetime
from pathlib import Path
from zoneinfo import ZoneInfo

API = "https://us.edstem.org/api/"
# python's default user agent is rejected
UA = {"User-Agent": "curl/8"}
TOKEN_FILE = Path("/run/secrets/api/ed")
# attachment urls come from post content, so only ed's own static host is fetched
STATIC = "https://static.us.edusercontent.com/"


class SameHostAuth(urllib.request.HTTPRedirectHandler):
    # urllib copies every header onto a redirect, so the token would follow one to any host.
    # the scheme counts too, so an https to http redirect never sends the token in the clear
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        new = super().redirect_request(req, fp, code, msg, headers, newurl)
        old, to = urllib.parse.urlsplit(req.full_url), urllib.parse.urlsplit(newurl)
        if new and (to.scheme, to.netloc) != (old.scheme, old.netloc):
            new.remove_header("Authorization")
        return new


OPENER = urllib.request.build_opener(SameHostAuth)


def fetch(url, headers):
    req = urllib.request.Request(url, headers=UA | headers)
    for wait in (5, 15, 45, 0):
        try:
            with OPENER.open(req, timeout=60) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            if not (e.code == 429 or e.code >= 500) or not wait:
                raise
            time.sleep(wait)


def token():
    t = os.environ.get("ED_TOKEN") or (TOKEN_FILE.read_text().strip() if TOKEN_FILE.is_file() else "")
    if not t:
        sys.exit(f"ed-scrape: no token. set ED_TOKEN or provide {TOKEN_FILE}")
    return t


def api(path):
    try:
        return fetch(API + path, {"Authorization": "Bearer " + TOKEN})
    except urllib.error.HTTPError as e:
        if e.code == 401:
            sys.exit("ed-scrape: token rejected (401). the Ed token needs replacing")
        raise


def save(path, data):
    tmp = path.with_name(path.name + ".part")
    tmp.write_bytes(data)
    tmp.replace(path)


def when(ts):
    # a deleted comment has the year 1, which overflows when moved to eastern time
    if ts.startswith("0001-"):
        return "no date"
    return datetime.fromisoformat(ts).astimezone(ZoneInfo("America/New_York")).strftime("%Y-%m-%d %H:%M ET")


def text(doc):
    doc = doc or ""
    doc = re.sub(r"<(break|paragraph|heading[^>]*|list-item|code[^>]*|pre[^>]*)>", "\n", doc)
    doc = re.sub(r'<image[^>]*src="([^"]+)"[^>]*/?>', r"[image: \1]", doc)
    doc = re.sub(r'<file url="[^"]+" filename="([^"]+)"[^>]*/?>', r"[file: \1]", doc)
    doc = re.sub(r'<link href="([^"]+)">', r"[link \1] ", doc)
    doc = re.sub(r"<math>(.*?)</math>", r"$\1$", doc, flags=re.S)
    doc = re.sub(r"<[^>]+>", "", doc)
    return re.sub(r"\n{3,}", "\n\n", html.unescape(doc)).strip()


def walk(c, depth, users, out):
    who = users.get(c["user_id"], {})
    name = "anonymous" if c.get("is_anonymous") else who.get("name", "?")
    tag = "answer" if c.get("type") == "answer" else "comment"
    out.append(f"{'  ' * depth}- [{tag}] {name} ({who.get('course_role', '')}), {when(c['created_at'])}:")
    for line in text(c.get("content")).splitlines():
        out.append(f"{'  ' * depth}  {line}")
    for k in c.get("comments", []):
        walk(k, depth + 1, users, out)


def render(d):
    t = d["thread"]
    users = {u["id"]: u for u in d.get("users", [])}
    author = users.get(t["user_id"], {})
    name = "anonymous" if t.get("is_anonymous") else author.get("name", "anonymous")
    out = [
        f"# #{t['number']} {t['title']}",
        f"{t['type']} | {t['category']} {t.get('subcategory') or ''} | {when(t['created_at'])} | "
        f"{name} ({author.get('course_role', '')})",
        "",
        text(t.get("content")),
        "",
    ]
    for a in t.get("answers", []):
        walk(a, 0, users, out)
    for c in t.get("comments", []):
        walk(c, 0, users, out)
    return "\n".join(out) + "\n"


def strings(x):
    if isinstance(x, str):
        yield x
    elif isinstance(x, dict | list):
        for v in x.values() if isinstance(x, dict) else x:
            yield from strings(v)


def attachments(n, d):
    for s in strings(d):
        for url, name in re.findall(r'<file url="([^"]+)" filename="([^"]+)"', s):
            yield f"{n:04d}-{html.unescape(name).replace('/', '_')}", url
        for url in re.findall(r'<image src="([^"]+)"', s):
            yield f"{n:04d}-img-{url.rsplit('/', 1)[1]}", url


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    global TOKEN
    TOKEN = token()
    course, out = sys.argv[1], Path(sys.argv[2])
    tdir, mdir, fdir = out / "threads", out / "threads-md", out / "files"
    if any(tdir.glob("*.md")):
        sys.exit(f"ed-scrape: {tdir} holds .md files, the older md-only layout. pick another OUT")
    for d in (tdir, mdir, fdir):
        d.mkdir(parents=True, exist_ok=True)

    listed, offset = [], 0
    while True:
        page = json.loads(api(f"courses/{course}/threads?limit=100&offset={offset}&sort=new"))["threads"]
        listed += page
        if len(page) < 100:
            break
        offset += 100

    # merge by id: fresh entries in Ed's newest-first order, then old ones Ed no longer lists
    jl = out / "threads.jsonl"
    ids = {t["id"] for t in listed}
    old = [ln for ln in jl.read_text().splitlines() if ln] if jl.exists() else []
    lines = [json.dumps(t, ensure_ascii=False, separators=(",", ":")) for t in listed]
    lines += [ln for ln in old if json.loads(ln)["id"] not in ids]
    save(jl, ("\n".join(lines) + "\n").encode())

    # no ?view=1: that query marks the thread as viewed
    skipped, failed = [], []
    for t in listed:
        try:
            raw = api(f"threads/{t['id']}")
            json.loads(raw)["thread"]
        except urllib.error.HTTPError as e:
            if e.code in (403, 404):
                skipped.append(t["number"])
            else:
                failed.append(f"thread #{t['number']} ({e}), kept any old file")
            continue
        # one dropped connection or bad body costs only that thread, so threads.md is always written
        except (OSError, http.client.HTTPException, ValueError, KeyError) as e:
            failed.append(f"thread #{t['number']} ({e}), kept any old file")
            continue
        save(tdir / f"{t['number']:04d}.json", raw)

    bodies, got, seen = [], 0, {}
    for p in sorted(tdir.glob("*.json"), key=lambda p: int(p.stem)):
        d = json.loads(p.read_text())
        n = d["thread"]["number"]
        body = render(d)
        (mdir / f"{n:04d}.md").write_text(body)
        bodies.append(body)
        for name, url in attachments(n, d):
            # a thread can name the same file twice
            # of two different files under one name, only the first is fetched
            if name in seen:
                if seen[name] != url:
                    failed.append(f"{name} (two attachments share this name: {seen[name]} and {url})")
                continue
            seen[name] = url
            if (fdir / name).exists():
                continue
            if not url.startswith(STATIC):
                failed.append(f"{name} (not on {STATIC}: {url})")
                continue
            try:
                save(fdir / name, fetch(url, {}))
                got += 1
            # OSError covers timeouts and resets, which URLError misses, and HTTPException a body cut short
            # (IncompleteRead), which is no OSError, so threads.md is always written
            except (OSError, http.client.HTTPException) as e:
                failed.append(f"{name} ({e})")
    (out / "threads.md").write_text("\n\n".join(bodies))

    print(f"listed {len(listed)}, skipped {skipped}, threads on disk {len(bodies)}, new files {got}")
    for f in dict.fromkeys(failed):
        print("FAIL", f)
    if failed:
        sys.exit(1)


main()
