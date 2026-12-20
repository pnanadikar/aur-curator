# The Log Scenario

A fixed, manual run of aur-curator whose logs are compared with a
baseline, so a change to logging (or to anything that logs) shows as a
diff in the logs' content rather than as a surprise in use. Built for the
v2 logging work (`docs/plans/599-logging.md`, D8): every step of it is
checked against the logs of v1.13.0.

## What is here

| File | What it does |
| --- | --- |
| `collect.sh` | Copies a finished run's logs from `<rootPath>/.aur-curator/` into a run folder and normalizes them. |
| `normalize.py` | Writes `<run>/norm/errors.txt`, `activity.txt`, `trace.txt`: the logs with everything that differs between two runs doing the same thing replaced (times, paths, hashes, IDs, durations, …). Reads v1's three logs, or v2's two JSON files projected back to v1's lines. Its header lists every rule and its reason. |
| `roundtrip.py` | Checks the v2 projection against a v1 run: v1 logs → the JSON records v2 writes → back, normalized, must be identical. |
| `test_normalize.py` | Unit tests of the projection, against Go's own `%q` and `%v` output. |

```
scripts/scenario/collect.sh <rootPath> <run> [<repositoryPath>]
diff -ru <baseline>/norm <run>/norm
diff (sort <baseline>/norm/errors.txt | psub) (sort <run>/norm/errors.txt | psub)   # fish
scripts/scenario/roundtrip.py <v1-run> <rootPath> [<repositoryPath>]
python3 -I scripts/scenario/test_normalize.py
```

Name each run after the build that made it (`v1.13.0-a`, `601-c`): a
name that is reused overwrites a run.

**Check which binary the steps run.** The steps call `aur-curator` by
name, so an installed release earlier on `PATH` runs instead of the
build under test (it happened: two runs that were meant to test v2
builds ran v1.13.0). Before step 0, in every shell the steps use:

```
set -px PATH <repo>/bin          # fish; the build under test first
type -a aur-curator              # <repo>/bin/aur-curator must come first
aur-curator --version            # the build under test
```

Write `<run>/VERSION` from that same `aur-curator --version`, not from
the build directory. `collect.sh` says whether it found v2 logs
(`aur-curator.log`, `debug.log`) or v1 logs: v1 logs from a v2 run mean
the wrong binary ran.

## Reading a diff

- **Same content, different order** (the sorted comparison is empty):
  records from work that runs at the same time come in no fixed order
  (finding 11; e.g. Package Details' load and the App's snapshot load).
  Accepted only between such writers, named in the step's report.
- **Anything else** is a change in what is logged. Each step of the
  logging work lists every changed line it expects; an unlisted one is a
  finding.

## What is not here

The run itself: its steps (import, review, merge, a failed and a good
build, confirm, publish, two induced git failures, the AUR unreachable),
the git wrapper that makes a chosen git subcommand fail
(`AUR_CURATOR_GIT_FAIL=<subcommand>`), and the switches that induce and
undo faults (including a firewall table that blocks the AUR). They name
the machine's workspace, Gitea org and firewall, so they live with the
machine that runs the scenario. A run there takes about 25 minutes.
