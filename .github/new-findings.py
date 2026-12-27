"""Print the scan findings that no earlier run has settled, as JSON for claude to judge.

usage: new-findings.py KNOWN.json CHANNEL HOST.csv...
KNOWN maps "CVE package host" to null once settled, or to the CHANNEL that had no fix for a serious one.
that one comes back when the channel moves, since the new release may hold the fix
"""

import csv
import json
import pathlib
import sys
import urllib.request


def describe(cve):
    """The cve's own record. the scanners' output has no description."""
    try:
        with urllib.request.urlopen(f"https://cveawg.mitre.org/api/cve/{cve}", timeout=30) as response:
            cna = json.load(response)["containers"]["cna"]
        # cut short, since the first run holds hundreds and a kernel record lists every commit
        return {
            "description": cna["descriptions"][0]["value"][:800],
            "affected": json.dumps(cna.get("affected"))[:800],
        }
    except (OSError, LookupError, ValueError) as error:
        return f"no record: {error}"


def main(known_file, channel, *reports):
    known = json.loads(pathlib.Path(known_file).read_text())
    new = {}
    for report in map(pathlib.Path, reports):
        with report.open(newline="") as file:
            for row in csv.DictReader(file):
                name = f"{row['vuln_id']} {row['package']}"
                key = f"{name} {report.stem}"
                if key in known and known[key] in (None, channel):
                    continue
                finding = new.setdefault(
                    name,
                    {
                        "id": row["vuln_id"],
                        "package": row["package"],
                        "severity": row["severity"],
                        # eric already got an alert for this one, with no fix out yet
                        "waiting": key in known,
                        "hosts": {},
                    },
                )
                finding["hosts"].setdefault(report.stem, []).append(row["version_local"])
    for finding in new.values():
        finding["record"] = describe(finding["id"])
    json.dump(list(new.values()), sys.stdout, indent=1)


main(*sys.argv[1:])
