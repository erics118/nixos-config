"""Have claude judge the scan findings that no earlier run judged, and write the alert if one is due.

usage: triage.py STATE_DIR NIXPKGS HOST.csv...
STATE_DIR/verdicts.json maps "CVE package host" to why it is serious, or to null when it is not
it is saved after every batch, so a run that stops early keeps what it paid for
"""

import csv
import datetime
import functools
import json
import pathlib
import subprocess
import sys
import urllib.request

HERE = pathlib.Path(__file__).parent
BATCH = 40
SCHEMA = {
    "type": "object",
    "required": ["serious"],
    "properties": {
        "serious": {
            "type": "array",
            "items": {
                "type": "object",
                "required": ["key", "reason"],
                "properties": {"key": {"type": "string"}, "reason": {"type": "string"}},
            },
        }
    },
}


@functools.cache
def record(cve):
    """The cve's own record, cut short. the scanners' output has no description."""
    try:
        with urllib.request.urlopen(f"https://cveawg.mitre.org/api/cve/{cve}", timeout=30) as response:
            cna = json.load(response)["containers"]["cna"]
        return {
            "description": cna["descriptions"][0]["value"][:800],
            "affected": json.dumps(cna.get("affected"))[:800],
        }
    except (OSError, LookupError, ValueError) as error:
        return f"no record: {error}"


def main(state, nixpkgs, *reports):
    state = pathlib.Path(state)
    verdicts = json.loads((state / "verdicts.json").read_text())
    found = {}
    for report in map(pathlib.Path, reports):
        with report.open(newline="") as file:
            for row in csv.DictReader(file):
                found[f"{row['vuln_id']} {row['package']} {report.stem}"] = row
    todo = sorted(found.keys() - verdicts.keys(), reverse=True)
    print(len(todo), "new findings")

    def save(fresh):
        """Alert about fresh ones at once, and about all that are still there every monday."""
        (state / "verdicts.json").write_text(json.dumps(verdicts))
        monday = datetime.date.today().weekday() == 0
        due = [key for key in sorted(found) if verdicts.get(key) and (monday or key in fresh)]
        # ntfy turns a message over 4096 bytes into a file
        (state / "alert.txt").write_text("\n".join(f"{key}: {verdicts[key]}" for key in due)[:3500])

    fresh = set()
    save(fresh)
    for start in range(0, len(todo), BATCH):
        batch = todo[start : start + BATCH]
        findings = [
            {
                "key": key,
                "version": found[key]["version_local"],
                "severity": found[key]["severity"],
                "record": record(found[key]["vuln_id"]),
            }
            for key in batch
        ]
        (state / "batch").mkdir(exist_ok=True)
        (state / "batch" / "findings.json").write_text(json.dumps(findings, indent=1))
        answer = subprocess.run(
            ["sh", HERE / "claude.sh", HERE / "triage.md", json.dumps(SCHEMA), "60", state / "batch", nixpkgs],
            stdout=subprocess.PIPE,
            check=True,
        ).stdout
        serious = {item["key"]: item["reason"] for item in json.loads(answer)["serious"]}
        verdicts.update({key: serious.get(key) for key in batch})
        fresh |= serious.keys() & set(batch)
        save(fresh)


main(*sys.argv[1:])
