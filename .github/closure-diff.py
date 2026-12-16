"""Print one host's section of the closure-diff comment in check.yml.

usage: dix diff --output json OLD NEW | closure-diff.py HOST
"""

import json
import sys

KIB, MIB, GIB = 1 << 10, 1 << 20, 1 << 30

# the toggles in display order, each with the name prefix of its packages. the last match wins
GROUPS = {"Packages": "", "Neovim plugins": "vimplugin-", "tree-sitter grammars": "tree-sitter-"}


def group(name):
    return [title for title, prefix in GROUPS.items() if name.startswith(prefix)][-1]


def size(n, sign=""):
    for unit, scale in (("GiB", GIB), ("MiB", MIB), ("KiB", KIB)):
        if abs(n) >= scale or scale == KIB:
            return f"{n / scale:{sign}.1f} {unit}"


def version(v):
    # units and config files have no version
    return v["name"] or ""


def update(entry):
    """One dix version entry as an (old, new) pair, blank on the side it doesn't have."""
    match entry["kind"]:
        case "changed":
            return version(entry["old"]), version(entry["new"])
        case "added":
            return "", version(entry["version"])
        case "removed":
            return version(entry["version"]), ""
        case "amount_changed":
            name = version(entry["version"])
            return f"{name} x{entry['old_amount']}".strip(), f"{name} x{entry['new_amount']}".strip()


def is_output_of(pair, main):
    """An output repeats the main update with a suffix: 2.1-man -> 2.2-man repeats 2.1 -> 2.2."""
    suffix = (pair[0] or pair[1]).removeprefix(main[0] or main[1])
    return suffix.startswith("-") and pair == tuple(side and side + suffix for side in main)


def code(versions):
    text = ", ".join(v for v in versions if v)
    return f"`{text}`" if text else ""


def versions(package):
    pairs = [update(entry) for entry in package["versions"]]
    pairs = [pair for pair in pairs if not any(is_output_of(pair, main) for main in pairs)]
    return tuple(code(pair[side] for pair in pairs) for side in (0, 1))


def row(packages):
    """One row for packages that share a version change, such as neovim and neovim-unwrapped."""
    names = ", ".join(f"`{package['name']}`" for package in packages)
    old, new = versions(packages[0])
    delta = sum(package["size_delta"] for package in packages)
    # dix's own output blanks a size change of 8 KiB or less
    change = size(delta, "+") if abs(delta) > 8 * KIB else ""
    return f"| {names} | {old} | {new} | {change} |"


def main(host):
    diff = json.load(sys.stdin)
    groups = {title: {} for title in GROUPS}
    for package in diff["diffs"]:
        # dix's own output hides a package under 1 MiB whose versions did not change
        if package["kind"] == "version" or abs(package["size_delta"]) >= MIB:
            change = versions(package)
            # a package with no version shares its row with nothing
            key = change if any(change) else package["name"]
            groups[group(package["name"])].setdefault(key, []).append(package)

    old, new = diff["size_old"], diff["size_new"]
    print(f"### {host}\n\nClosure size: {size(old)} -> {size(new)} ({size(new - old, '+')})\n")
    for title, rows in groups.items():
        if rows:
            print(f"<details><summary>{title} ({len(rows)})</summary>\n")
            print("| Package | Old | New | Size |\n|---|---|---|--:|", *map(row, rows.values()), sep="\n")
            print("\n</details>\n")


main(*sys.argv[1:])
