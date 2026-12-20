#!/usr/bin/env python3
"""Unit tests for normalize.py's v2 projection. Run: python3 -I scripts/scenario/test_normalize.py

The expected texts are Go's own output (fmt %q and %v, Go 1.26.10), so
the projection is checked against what v1 actually wrote.
"""
import pathlib
import sys
import unittest

sys.dont_write_bytecode = True  # no __pycache__ beside the scripts
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import normalize as nz  # noqa: E402

# fmt.Sprintf("%q", s) for each s, from Go.
GO_Q = {
    "": '""',
    "LGTM": '"LGTM"',
    "a\nb\tc": r'"a\nb\tc"',
    "back\\slash": r'"back\\slash"',
    "bell\a": r'"bell\a"',
    "ctl\x01\x7f": r'"ctl\x01\x7f"',
    "emoji \U0001F642": '"emoji \U0001F642"',
    "naïve — ok": '"naïve — ok"',
    "nbsp\u00a0x": r'"nbsp\u00a0x"',
    'say "hi"': r'"say \"hi\""',
    "zero\u200bwidth": r'"zero\u200bwidth"',
}


class GoQuote(unittest.TestCase):
    def test_as_go(self):
        for s, want in GO_Q.items():
            with self.subTest(s=s):
                self.assertEqual(nz.go_quote(s), want)


class GoV(unittest.TestCase):
    def test_as_go(self):
        # fmt.Sprintf("%v", x) from Go, for the JSON x becomes.
        cases = [(["rev-parse", "x"], "[rev-parse x]"), ([], "[]"),
                 ({"b": 2, "a": 1}, "map[a:1 b:2]"), (True, "true"), (False, "false"),
                 (None, "<nil>"), (1.5, "1.5"), (3, "3"), ("a\nb", "a\nb")]
        for v, want in cases:
            with self.subTest(v=v):
                self.assertEqual(nz.go_v(v), want)


class TraceID(unittest.TestCase):
    def test_prefix_dropped(self):
        self.assertEqual(nz.v1_tid("a3f9-3"), "t3")
        self.assertEqual(nz.v1_tid("a3f9-12"), "t12")

    def test_other_left(self):
        self.assertEqual(nz.v1_tid("t3"), "t3")
        self.assertEqual(nz.v1_tid("xyz"), "xyz")


class Project(unittest.TestCase):
    T = "2026-12-19T22:35:05.123+05:30"

    def test_error(self):
        e, a, t = nz.project([
            {"time": self.T, "level": "ERROR", "msg": "boom", "source": "build", "trace": "a3f9-2"},
            {"time": self.T, "level": "ERROR", "msg": "two\nlines", "source": "state"},
        ], [])
        self.assertEqual(e, [f"{self.T} [build] [t2] boom", f"{self.T} [state] two", "lines"])
        self.assertEqual((a, t), ([], []))

    def test_activity_keeps_record_order_and_quotes(self):
        _, a, _ = nz.project([{"time": self.T, "level": "INFO", "msg": "build", "pkg": "etherwake",
                               "trace": "a3f9-1", "status": "failed", "error": 'say "x"\n'}], [])
        self.assertEqual(a, [f'{self.T} [build] package=etherwake status="failed" error="say \\"x\\"\\n"'])

    def test_trace_sorted_and_padded(self):
        _, _, t = nz.project([], [
            {"time": self.T, "level": "DEBUG", "msg": "start", "trace": "a3f9-0", "action": "fetch"},
            {"time": self.T, "level": "DEBUG", "msg": "handoff", "trace": "a3f9-0",
             "to": "caller", "cmd": ["rev-parse", "master"], "status": "failed"},
        ])
        self.assertEqual(t, [
            "t0   00:00.000    start action=fetch wall=22:35:05",
            "t0   00:00.000    handoff cmd=[rev-parse master] status=failed to=caller",
        ])
        m = nz.TRACE_LINE.match(t[1])
        self.assertEqual(m.groups()[0::2], ("t0", "handoff"))

    def test_error_fields_607(self):
        # Since #607 an error record's own fields follow its msg, in record
        # order; trace, op and pkg stay out. A WARN record is marked.
        e, _, _ = nz.project([
            {"time": self.T, "level": "ERROR", "msg": "state not read", "trace": "a3f9-2", "op": "load",
             "pkg": "rua", "source": "state", "cause": "fatal: x", "err": "merge check: fatal: x",
             "failed": ["merge state"]},
            {"time": self.T, "level": "WARN", "msg": "AUR check failed", "source": "aur", "cause": "timeout"},
        ], [])
        self.assertEqual(e, [
            f'{self.T} [state] [t2] state not read cause="fatal: x" err="merge check: fatal: x" failed="[merge state]"',
            f'{self.T} WARN [aur] AUR check failed cause="timeout"',
        ])

    def test_warn_line_normalized_607(self):
        # errors() reads project()'s lines: a WARN line is a record of its
        # own, with its trace ID replaced, not a continuation (found in 607-a).
        e, _, _ = nz.project([
            {"time": self.T, "level": "WARN", "msg": "AUR check failed", "source": "aur",
             "trace": "a3f9-2", "cause": "timeout"},
            {"time": self.T, "level": "ERROR", "msg": "boom", "source": "build", "trace": "a3f9-3"},
        ], [])
        self.assertEqual(nz.errors(e, lambda x: x), [
            '<T> WARN [aur] [<t>] AUR check failed cause="timeout"',
            "<T> [build] [<t>] boom",
        ])

    def test_start_op_605(self):
        # Since #605 a start record holds its action as op, like every
        # record of its trace; the v1 line is the same.
        _, _, t = nz.project([], [
            {"time": self.T, "level": "DEBUG", "msg": "start", "trace": "a3f9-0", "op": "fetch", "pkg": "yay"},
        ])
        self.assertEqual(t, ["t0   00:00.000    start action=fetch wall=22:35:05"])

    def test_skipped(self):
        e, a, t = nz.project([], [
            {"time": self.T, "level": "ERROR", "msg": "dup", "source": "x"},
            {"time": self.T, "level": "INFO", "msg": "dup", "pkg": "p"},
            {"time": self.T, "level": "DEBUG", "msg": "size", "tag": "app"},
            {"time": self.T, "level": "DEBUG", "msg": "no trace"},
        ])
        self.assertEqual((e, a, t), ([], [], []))


if __name__ == "__main__":
    unittest.main()
