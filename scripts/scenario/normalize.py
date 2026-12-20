#!/usr/bin/env python3
"""Normalize aur-curator's three logs so two runs can be compared by content.

Usage: scripts/scenario/normalize.py [--sort] <run-dir> <rootPath> [<repositoryPath>]

Reads a run's logs and writes <run-dir>/norm/errors.txt, activity.txt,
trace.txt. Compare two runs with:  diff -ru <run-a>/norm <run-b>/norm

A run holds either the v1 logs (errors.log, activity.log, trace.log:
v1.13.0's formats) or the v2 logs (aur-curator.log, debug.log: JSON
lines, #601). The v2 records are first projected back to v1's lines
(see "Projection" below), then normalized the same way, so a v2 run
compares against a v1 baseline.

What is replaced, because it differs between runs that did the same thing:

- timestamps (ISO, the trace's elapsed column, wall=HH:MM:SS)  -> <T>
- the root and repository paths                                  -> <root>, <repo>
- /tmp/... paths                                                 -> <tmp>
- UUIDs (build, artifact IDs)                                    -> <U1>, <U2>, ...
- 40-hex commit hashes                                           -> <H1>, ...
- 32-hex random IDs (findings, risk assessments)                 -> <ID1>, ...
- 7-12 hex short hashes (with a digit and a letter)              -> <h1>, ...
- Go durations (1.2s, 340ms, 1m2s)                               -> <D>
- pid=N                                                          -> pid=<n>
- env=A,B,C (the process environment's order, buildEnv)         -> sorted
- traces with nothing but their start line (timing-dependent)    -> dropped
- identical traces repeated within a process                    -> one, "(repeated)"

Tokens are numbered by first appearance, shared across the three files,
so the same hash is the same token everywhere.

Trace IDs (t0, t1, ...) restart at t0 in every process and trace.log is
appended to, so an ID is not unique within the file. Each trace is
therefore named by its action and the first pkg= it logs, its lines are
kept together (concurrent traces interleave), and the traces of one
process are sorted, so the comparison does not depend on scheduling. In
the error log the ID becomes [<t>]: it cannot be matched to a trace
across processes.

--sort also sorts the lines of errors.txt and activity.txt. Use it only
if two runs of the same build differ by line order alone.

Projection (v2 JSON records -> v1 lines). Every rule names its reason;
a rule without one does not belong here (docs/plans/599-logging.md,
step 2a, guard 2):

- ERROR records of aur-curator.log -> errors.log lines
  "<time> [<source>] [<trace>] <msg>"  (the v1 format; time and trace ID
  are normalized after: findings 8, 9), then since #607 the record's
  other fields (cause, err, failed, hint, kept, ...) as k=<Go-quoted v>,
  in record order; trace, op and pkg stay out, as before. WARN records
  (#607) are errors.log lines too, "<time> WARN [<source>] ...": v1 had
  no WARN, and wrote those to the error log.
- INFO records of aur-curator.log -> activity.log lines
  "<time> [<msg>] package=<pkg> <k>=<Go-quoted v> ...", fields in record
  order (the v1 format; activitylog kept call order). A record's trace
  field is left out: v1 activity lines had none.
- DEBUG records of debug.log with a trace field -> trace.log lines
  "<tid> <elapsed> <msg> <k>=<%v of v> ...", keys sorted (the v1 format:
  trace.Log sorted them). A start record gives "action=<a> wall=<HH:MM:SS>"
  from its time; <a> is its op (#605), or its action field before #605. The elapsed column is written as 00:00.000: normalizing
  discards it.
- Trace IDs "<prefix>-<n>" -> "t<n>" (finding 9, D14: the prefix is the
  process; v1 restarted at t0 in every process, which is how trace()
  finds the processes).
- debug.log's ERROR and INFO records are skipped: aur-curator.log has
  them (D1: debug.log reads alone; v1's trace.log did not have them).
- DEBUG records without a trace field are skipped: debug.Logf takes no
  context, so its records have none, and v1 wrote them to --debug-log or
  stderr, never to trace.log. (v1's trace.Log wrote nothing without a
  trace either; #601's wrapper keeps that.)
- Values: a JSON string as is (a newline in it splits the line, as %v
  did); numbers, true/false, arrays "[a b]", objects "map[k:v]" as Go's
  %v writes them; activity values Go-quoted as %q did.

Known limit: JSON cannot hold a byte that is not UTF-8. slog writes it as
U+FFFD, so a v1 line with such a byte (%q's \xff) cannot be rebuilt and
shows as a difference. Control characters are a separate concern (D7).
"""
import json
import pathlib
import re
import sys


class Tokens:
    """Replaces each distinct match with <prefix><n>, n by first appearance."""

    def __init__(self, prefix):
        self.prefix = prefix
        self.seen = {}

    def __call__(self, m):
        v = m.group(0)
        if v not in self.seen:
            self.seen[v] = f"<{self.prefix}{len(self.seen) + 1}>"
        return self.seen[v]


ISO = re.compile(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})")
UUID = re.compile(r"\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b")
H40 = re.compile(r"\b[0-9a-f]{40}\b")
ID32 = re.compile(r"\b[0-9a-f]{32}\b")
SHORT = re.compile(r"\b(?=[0-9a-f]*[0-9])(?=[0-9a-f]*[a-f])[0-9a-f]{7,12}\b")
DUR = re.compile(r"(?<![\w.])(?:\d+(?:\.\d+)?(?:ns|µs|us|ms|h|m|s))+(?![\w.])")
WALL = re.compile(r"\bwall=\d{2}:\d{2}:\d{2}\b")
PID = re.compile(r"\bpid=\d+\b")
ENVLIST = re.compile(r"\benv=([A-Za-z0-9_,]+)")
TMP = re.compile(r"/tmp/[^\s\"'\])]+")


class Normalizer:
    def __init__(self, root, repo):
        self.paths = [(p, tok) for p, tok in ((repo, "<repo>"), (root, "<root>")) if p]
        # Longest first, so a repo path inside the root is replaced whole.
        self.paths.sort(key=lambda pt: -len(pt[0]))
        self.uuid = Tokens("U")
        self.h40 = Tokens("H")
        self.id32 = Tokens("ID")
        self.short = Tokens("h")

    def __call__(self, s):
        for p, tok in self.paths:
            s = s.replace(p, tok)
        s = TMP.sub("<tmp>", s)
        s = ISO.sub("<T>", s)
        s = WALL.sub("wall=<T>", s)
        s = UUID.sub(self.uuid, s)
        s = H40.sub(self.h40, s)
        s = ID32.sub(self.id32, s)
        s = SHORT.sub(self.short, s)
        s = DUR.sub("<D>", s)
        s = PID.sub("pid=<n>", s)
        # makepkg's env= list follows the process environment's order.
        s = ENVLIST.sub(lambda m: "env=" + ",".join(sorted(m.group(1).split(","))), s)
        return s


ERR_LINE = re.compile(r"^(\S+)( WARN)? \[([^\]]*)\](?: \[(t\d+)\])? ?(.*)$")
ACT_LINE = re.compile(r"^(\S+) (.*)$")
TRACE_LINE = re.compile(r"^(t\d+)\s+(\d{2}:\d{2}\.\d{3})\s+(\S+)\s?(.*)$")
ACTION = re.compile(r"\baction=(\S+)")
PKG = re.compile(r"\bpkg=(\S+)")


def read_lines(path):
    if not path.exists():
        return []
    return path.read_text(encoding="utf-8", errors="backslashreplace").splitlines()


def errors(lines, norm):
    out = []
    for line in lines:
        m = ERR_LINE.match(line)
        if m and ISO.fullmatch(m.group(1)):
            # A WARN record (#607) keeps its mark, after the time.
            warn = m.group(2) or ""
            tid = " [<t>]" if m.group(4) else ""
            out.append(f"<T>{warn} [{m.group(3)}]{tid} {norm(m.group(5))}")
        else:
            # A continuation: a message with a raw newline in it.
            out.append("  | " + norm(line))
    return out


def activity(lines, norm):
    out = []
    for line in lines:
        m = ACT_LINE.match(line)
        if m and ISO.fullmatch(m.group(1)):
            out.append(f"<T> {norm(m.group(2))}")
        else:
            out.append("  | " + norm(line))
    return out


def trace(lines, norm):
    """Groups trace lines into traces, per process, and sorts each process's traces."""
    processes = []  # list of {tid: [raw lines]} with start order
    current = None
    last = None
    for line in lines:
        m = TRACE_LINE.match(line)
        if not m:
            if last is not None:
                last.append(("|", line))
            continue
        tid, _elapsed, event, rest = m.groups()
        if event == "start" and (current is None or tid in current):
            current = {}
            processes.append(current)
        if current is None:
            current = {}
            processes.append(current)
        last = current.setdefault(tid, [])
        last.append((event, rest))

    out = []
    for n, proc in enumerate(processes, 1):
        out.append(f"### process {n}")
        blocks = []
        for tid, entries in proc.items():
            action, pkg = "?", ""
            body = []
            for event, rest in entries:
                if event == "start":
                    a = ACTION.search(rest)
                    action = a.group(1) if a else action
                if not pkg:
                    p = PKG.search(rest)
                    pkg = p.group(1) if p else ""
                if event == "|":
                    body.append("    | " + norm(rest))
                else:
                    body.append(f"  {event} {norm(rest)}".rstrip())
            if len(entries) == 1 and entries[0][0] == "start":
                # A trace that logs nothing after its start says nothing, and
                # how many there are can depend on timing (build_log_load
                # runs as often as the build log is shown: zero times or more).
                continue
            header = f"== {action}" + (f" {norm(pkg)}" if pkg else "")
            blocks.append([header] + body)
        blocks.sort()
        # Identical traces repeated a varying number of times (build_log_load
        # follows the build's duration) are kept once.
        prev = None
        for b in blocks:
            if b == prev:
                if not out[-len(b)].endswith(" (repeated)"):
                    out[-len(b)] += " (repeated)"
                continue
            out.extend(b)
            prev = b
    return out


# --- Projection: v2 JSON records -> v1 lines ----------------------------

TID = re.compile(r"^[0-9a-f]{4}-(\d+)$")


def go_v(v):
    """v as Go's %v wrote the value it was made from."""
    if isinstance(v, bool):
        return "true" if v else "false"
    if v is None:
        return "<nil>"
    if isinstance(v, (int, float)):
        return str(v)
    if isinstance(v, list):
        return "[" + " ".join(go_v(x) for x in v) + "]"
    if isinstance(v, dict):
        return "map[" + " ".join(f"{k}:{go_v(v[k])}" for k in sorted(v)) + "]"
    return v


_GO_ESC = {"\a": r"\a", "\b": r"\b", "\f": r"\f", "\n": r"\n", "\r": r"\r",
           "\t": r"\t", "\v": r"\v", "\\": "\\\\", '"': '\\"'}


def go_quote(s):
    """s as Go's %q (strconv.Quote) writes it."""
    out = ['"']
    for ch in s:
        if ch in _GO_ESC:
            out.append(_GO_ESC[ch])
        elif ch.isprintable() or ch == " ":
            out.append(ch)
        elif ord(ch) < 0x80:
            out.append(f"\\x{ord(ch):02x}")
        elif ord(ch) <= 0xFFFF:
            out.append(f"\\u{ord(ch):04x}")
        else:
            out.append(f"\\U{ord(ch):08x}")
    out.append('"')
    return "".join(out)


def v1_tid(t):
    m = TID.match(t or "")
    return f"t{m.group(1)}" if m else t


def read_records(path):
    """The JSON records of path, one per line; a line that is not JSON is
    an error: v2 writes nothing else."""
    out = []
    for n, line in enumerate(read_lines(path), 1):
        if not line.strip():
            continue
        try:
            out.append(json.loads(line))
        except json.JSONDecodeError as e:
            raise SystemExit(f"{path}:{n}: not a JSON record: {e}")
    return out


HEAD = ("time", "level", "msg")


def project(main_records, debug_records):
    """v1's three logs as lists of lines, from v2's two files."""
    errs, acts, traces = [], [], []
    for r in main_records:
        if r.get("level") in ("ERROR", "WARN"):
            tid = f" [{v1_tid(r['trace'])}]" if "trace" in r else ""
            warn = " WARN" if r["level"] == "WARN" else ""
            line = f"{r['time']}{warn} [{r.get('source', '')}]{tid} {r.get('msg', '')}"
            for k, v in r.items():
                if k in HEAD or k in ("source", "trace", "op", "pkg"):
                    continue
                line += f" {k}={go_quote(v if isinstance(v, str) else go_v(v))}"
            errs.extend(line.split("\n"))
        elif r.get("level") == "INFO":
            parts = [f"[{r.get('msg', '')}] package={r.get('pkg', '')}"]
            for k, v in r.items():
                if k in HEAD or k in ("pkg", "trace"):
                    continue
                parts.append(f"{k}={go_quote(v if isinstance(v, str) else go_v(v))}")
            acts.append(f"{r['time']} " + " ".join(parts))
    for r in debug_records:
        if r.get("level") != "DEBUG" or "trace" not in r:
            continue
        event = r.get("msg", "")
        kv = {k: v for k, v in r.items() if k not in HEAD and k != "trace"}
        if event == "start":
            kv = {"action": kv.get("op", kv.get("action", "")), "wall": r["time"][11:19]}
        body = " ".join(f"{k}={go_v(kv[k])}" for k in sorted(kv))
        line = f"{v1_tid(r['trace']):<4} {'00:00.000':<12} {event:<5} {body}"
        traces.extend(line.split("\n"))
    return errs, acts, traces


def main(argv):
    sort = "--sort" in argv
    args = [a for a in argv if a != "--sort"]
    if len(args) < 2:
        print(__doc__.splitlines()[2], file=sys.stderr)
        return 2
    run = pathlib.Path(args[0])
    root = args[1].rstrip("/")
    repo = args[2].rstrip("/") if len(args) > 2 else ""
    norm = Normalizer(root, repo)

    outdir = run / "norm"
    outdir.mkdir(exist_ok=True)
    if (run / "aur-curator.log").exists():
        e, a, t = project(read_records(run / "aur-curator.log"),
                          read_records(run / "debug.log"))
    else:
        e = read_lines(run / "errors.log")
        a = read_lines(run / "activity.log")
        t = read_lines(run / "trace.log")
    results = {
        "errors.txt": errors(e, norm),
        "activity.txt": activity(a, norm),
        "trace.txt": trace(t, norm),
    }
    if sort:
        results["errors.txt"].sort()
        results["activity.txt"].sort()
    for name, lines in results.items():
        (outdir / name).write_text("".join(l + "\n" for l in lines), encoding="utf-8")
        print(f"{outdir / name}: {len(lines)} lines")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
