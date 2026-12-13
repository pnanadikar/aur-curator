#!/usr/bin/env python3
"""movecheck: list the lines a refactor changed rather than moved (#540).

A refactor that only moves code removes each line in one place and adds
the same line in another. movecheck reads `git diff`, pairs removed and
added lines that are the same once leading and trailing whitespace is
stripped, and prints what is left: the lines that were not just moved.
For a pure move that is signatures, calls, returns and comments; any
other line is a change to read (#529 put this list in each step's
commit message).

Usage:
    scripts/movecheck.py                    working tree against HEAD
    scripts/movecheck.py HEAD~1 HEAD        one commit
    scripts/movecheck.py main -- internal/ui/app.go
    scripts/movecheck.py --cached           staged changes

Every argument goes to `git diff` as it is. Run it from inside the
repository.

Output: a first line with the number of moved lines and of lines removed
and added that are not moves, then each of those lines, `- ` for
removed and `+ ` for added, in diff order. Exit status 0 even when lines
are listed: it reports, it does not judge.

What counts as a move: lines are compared stripped (so a change of
indentation is still a move) and counted as a multiset: a line removed
twice and added once is one move and one removal. Blank lines are not
listed. Where a line came from or went to is not checked, so a line
added in a new place where it means something else (a `return` that
now leaves a different function) counts as moved: read the diff too,
with `git diff --color-moved=dimmed-zebra
--color-moved-ws=allow-indentation-change`, which shows the moved blocks.
"""

import collections
import subprocess
import sys


def diff_lines(args):
    """Return the removed and added lines of `git diff -U0 args`, stripped."""
    result = subprocess.run(
        ["git", "diff", "-U0", "--no-color", "--no-ext-diff"] + args,
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        sys.exit("movecheck: git diff failed:\n" + result.stderr.strip())
    removed, added = [], []
    for line in result.stdout.splitlines():
        if line.startswith(("---", "+++")):
            continue
        if line.startswith("-"):
            removed.append(line[1:].strip())
        elif line.startswith("+"):
            added.append(line[1:].strip())
    return removed, added


def not_moved(lines, counterpart):
    """Return the lines of `lines` beyond what `counterpart` holds of each,
    in order, blank lines left out."""
    seen = collections.Counter()
    out = []
    for line in lines:
        seen[line] += 1
        if line and seen[line] > counterpart[line]:
            out.append(line)
    return out


def main(argv):
    if argv[:1] in (["-h"], ["--help"]):
        print(__doc__.strip())
        return 0
    removed, added = diff_lines(argv)
    cr, ca = collections.Counter(removed), collections.Counter(added)
    moved = sum((cr & ca).values())
    r, a = not_moved(removed, ca), not_moved(added, cr)
    print(f"moved lines: {moved}; not moved: -{len(r)} +{len(a)}")
    for line in r:
        print("- " + line)
    for line in a:
        print("+ " + line)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main(sys.argv[1:]))
    except BrokenPipeError:
        # `movecheck.py | head` closes the pipe early; that is not an error.
        sys.exit(0)
