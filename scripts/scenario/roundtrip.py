#!/usr/bin/env python3
"""Check normalize.py's v2 projection against a v1 run, before v2 exists.

Usage: scripts/scenario/roundtrip.py <v1-run-dir> <rootPath> [<repositoryPath>]

Turns the run's v1 logs (errors.log, activity.log, trace.log) into the
JSON records #601's writer is planned to write (docs/plans/599-logging.md,
step 2a), into a temporary run, normalizes both runs, and compares them.
Exit 0 and "identical" when the projection gives back the v1 run exactly
(guard 1 of step 2a); otherwise the diff, and exit 1.

The records written here follow the plan's shape:
  errorlog    {"time","level":"ERROR","msg":<message>,"source":<source>[,"trace"]}
  activitylog {"time","level":"INFO","msg":<event>,"pkg":<package>,<k>:<v>...}
              (fields in call order)
  trace.Log   {"time","level":"DEBUG","msg":<event>,"trace":<prefix-n>,<k>:<v>...}
  trace.Start {"time","level":"DEBUG","msg":"start","trace":<prefix-n>,"op":<a>} (#605)
ERROR and INFO records go to aur-curator.log, and to debug.log too (D1),
DEBUG records to debug.log. Like the writer, trace records keep their
keys in call order (written here reversed, so the projection must sort
them as v1 did), and INFO records carry a trace field (v1's activity
lines had none, so the projection must drop it). Every trace value is written as the string
v1 printed: the type of a value cannot be read back from v1's text, so
go_v's rendering of numbers, lists and maps is checked by its own tests
(test_normalize.py), not here.
"""
import difflib
import json
import pathlib
import re
import subprocess
import sys
import tempfile

HERE = pathlib.Path(__file__).resolve().parent
sys.dont_write_bytecode = True  # no __pycache__ beside the scripts
sys.path.insert(0, str(HERE))
import normalize as nz  # noqa: E402

ACT_HEAD = re.compile(r"^\[([^\]]*)\] package=(\S*)(.*)$")
GO_STR = re.compile(r' ([A-Za-z0-9_]+)=("(?:[^"\\]|\\.)*")')
KV_START = re.compile(r" (?=[A-Za-z0-9_]+=)")


def go_unquote(q):
    """The string Go's %q wrote as q."""
    body = q[1:-1]
    out, i = [], 0
    simple = {"a": "\a", "b": "\b", "f": "\f", "n": "\n", "r": "\r", "t": "\t",
              "v": "\v", "\\": "\\", '"': '"', "'": "'"}
    while i < len(body):
        c = body[i]
        if c != "\\":
            out.append(c)
            i += 1
            continue
        n = body[i + 1]
        if n in simple:
            out.append(simple[n])
            i += 2
        elif n == "x":
            out.append(chr(int(body[i + 2:i + 4], 16)))
            i += 4
        elif n == "u":
            out.append(chr(int(body[i + 2:i + 6], 16)))
            i += 6
        elif n == "U":
            out.append(chr(int(body[i + 2:i + 10], 16)))
            i += 10
        else:
            raise ValueError(f"unknown escape \\{n} in {q}")
    return "".join(out)


def prefix(n):
    return f"{0xa000 + n:04x}"


def from_errors(lines):
    recs = []
    for line in lines:
        m = nz.ERR_LINE.match(line)
        if m and nz.ISO.fullmatch(m.group(1)):
            r = {"time": m.group(1), "level": "ERROR", "msg": m.group(4), "source": m.group(2)}
            if m.group(3):
                # v1's error log does not say which process; any prefix does,
                # since normalizing turns the ID into [<t>].
                r["trace"] = f"{prefix(0)}-{m.group(3)[1:]}"
            recs.append(r)
        elif recs:
            recs[-1]["msg"] += "\n" + line
        else:
            raise SystemExit(f"errors.log: continuation with nothing before it: {line!r}")
    return recs


def from_activity(lines):
    recs = []
    for line in lines:
        m = nz.ACT_LINE.match(line)
        if not (m and nz.ISO.fullmatch(m.group(1))):
            raise SystemExit(f"activity.log: not an activity line: {line!r}")
        h = ACT_HEAD.match(m.group(2))
        if not h:
            raise SystemExit(f"activity.log: no [event] package=: {line!r}")
        # The writer adds the context's trace to every record; v1's activity
        # lines had none, so the projection must leave it out.
        r = {"time": m.group(1), "level": "INFO", "msg": h.group(1), "pkg": h.group(2),
             "trace": f"{prefix(0)}-0"}
        rest = h.group(3)
        pos = 0
        for kv in GO_STR.finditer(rest):
            if kv.start() != pos:
                raise SystemExit(f"activity.log: unparsed text {rest[pos:kv.start()]!r} in {line!r}")
            r[kv.group(1)] = go_unquote(kv.group(2))
            pos = kv.end()
        if pos != len(rest):
            raise SystemExit(f"activity.log: unparsed text {rest[pos:]!r} in {line!r}")
        recs.append(r)
    return recs


def from_trace(lines):
    """DEBUG records; a new process (as trace() finds it) gets a new prefix."""
    entries = []  # [tid, event, text, process]
    procs, current = 0, None
    for line in lines:
        m = nz.TRACE_LINE.match(line)
        if not m:
            if not entries:
                raise SystemExit(f"trace.log: continuation with nothing before it: {line!r}")
            entries[-1][2] += "\n" + line
            continue
        tid, _elapsed, event, rest = m.groups()
        if event == "start" and (current is None or tid in current):
            current, procs = set(), procs + 1
        if current is None:
            current, procs = set(), procs + 1
        current.add(tid)
        entries.append([tid, event, rest, procs])
    recs = []
    for tid, event, text, proc in entries:
        r = {"level": "DEBUG", "msg": event, "trace": f"{prefix(proc)}-{tid[1:]}"}
        fields = {}
        if text:
            for part in KV_START.split(" " + text)[1:]:
                k, _, v = part.partition("=")
                fields[k] = v
        if event == "start":
            wall = nz.WALL.search(text)
            r["time"] = f"2026-12-19T{wall.group(0)[5:] if wall else '00:00:00'}.000+05:30"
            r["op"] = fields.get("action", "")
        else:
            r["time"] = "2026-12-19T00:00:00.000+05:30"
            # The writer keeps the caller's order, not v1's sorted one: the
            # projection must sort, so the keys go in reversed here.
            r.update(dict(reversed(list(fields.items()))))
        recs.append({"time": r.pop("time"), **r})
    return recs


def write(path, recs):
    path.write_text("".join(json.dumps(r, ensure_ascii=False) + "\n" for r in recs), encoding="utf-8")


def main(argv):
    if len(argv) < 2:
        print(__doc__.splitlines()[2], file=sys.stderr)
        return 2
    v1 = pathlib.Path(argv[0])
    rest = argv[1:]
    errs = from_errors(nz.read_lines(v1 / "errors.log"))
    acts = from_activity(nz.read_lines(v1 / "activity.log"))
    trs = from_trace(nz.read_lines(v1 / "trace.log"))
    with tempfile.TemporaryDirectory() as tmp:
        tmp = pathlib.Path(tmp)
        a, b = tmp / "v1", tmp / "v2"
        a.mkdir()
        b.mkdir()
        for f in ("errors.log", "activity.log", "trace.log"):
            (a / f).write_bytes((v1 / f).read_bytes() if (v1 / f).exists() else b"")
        main_recs = errs + acts  # one file; the projection splits it by level
        write(b / "aur-curator.log", main_recs)
        write(b / "debug.log", main_recs + trs)
        for run in (a, b):
            subprocess.run([sys.executable, "-I", str(HERE / "normalize.py"), str(run), *rest],
                           check=True, stdout=subprocess.DEVNULL)
        same = True
        for f in ("errors.txt", "activity.txt", "trace.txt"):
            x = (a / "norm" / f).read_text(encoding="utf-8").splitlines(keepends=True)
            y = (b / "norm" / f).read_text(encoding="utf-8").splitlines(keepends=True)
            if x != y:
                same = False
                sys.stdout.writelines(difflib.unified_diff(x, y, f"v1/{f}", f"v2/{f}"))
            print(f"{f}: {len(x)} lines, {'identical' if x == y else 'DIFFERENT'}")
    print("identical" if same else "DIFFERENT")
    return 0 if same else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
