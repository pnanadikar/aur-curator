# TUI Dashboard Wireframe

> Last updated: 2026-11-06
> Status: Active
> Companion docs: ui-overview.md, domain.md, workflow.md, tui-package-details.md

## Purpose

The Dashboard is the primary landing view of **aur-curator**. It answers:

> **What requires my attention, and what should I do next?**

It is a derived projection over Package, Review, RiskAssessment, Build,
git state and the AUR update check. No dashboard field is stored.

---

## Layout

```text
1 item ahead of you in queue                                              ← toast, only while active
aur-curator v1.2.0          Workspace: /home/pramod/repos/aur          Last Refresh: 14:24   ← App header
Packages                                                                                     ← breadcrumb
┌────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐
│ [1] Packages   [2] Repository   [3] Settings   [4] Help   [5] Error Log   [6] Activity Log   [q] Quit              │
│ [ Packages: 6 ]  | AUR: 1 | Fetched: 2 | To review: 1 | Approved: 1 | Merged: 1 | ...                              │
│Filter: Packages  Sort: (·) Alphabetical   ( ) Lifecycle                                                            │
│  Package      State                               Next Action  Available      Published  Risk     Local  Behind    │
│> yay          Review Pending 12.4.1-1 → 12.4.2-1  Review       —              No         HIGH            ↑2        │
│  broot        Approved       0.44.1-1 → 0.45.0-1  Merge        —              No         LOW             ↑1        │
│  fd           Merged                    10.1.0-1  Build        —              Older      LOW                       │
│  bat          Built                     0.24.0-2  Confirm      —              No         Not Run                   │
│  ripgrep      Confirmed                 13.0.0-1  Publish      14.1.1-1       No         LOW                       │
│  units        Published                 2.24-1    —            —              Yes        LOW      2                │
│                                                                                                                    │
│ ^PgDn/^PgUp Cards  ^O Sort  ENTER Open  m Merge  f Fetch  r Refresh  b Build  c Confirm  p Publish  ? more         │
└────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┘
┌────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐
│ Operations                                                                                                         │  ← App level
│ ────────────────────────────────────────────────────────────────────────────────────────────────────────────────── │
│   Fetch                                                                                                            │
│   Analyze                                                                                                          │
│   Build                                                                                                            │
│   Publish                                                                                                          │
└────────────────────────────────────────────────────────────────────────────────────────────────────────────────────┘
Idle                                                                                                                    ← status bar, App level
```

The first box is the Dashboard's own area. The header, toast row,
Operations Panel and status bar are drawn by the App and appear on every
screen (§ 7). `>` marks the selected row. The selected card is shown in
brackets.

The row under the toolbar is the table's header row (§ 4, Header Row).

---

## Sections

### 1. Nav Menu

The first row of the Dashboard:

```text
[1] Packages  [2] Repository  [3] Settings  [4] Help  [5] Error Log  [6] Activity Log  [q] Quit
```

A single key press jumps to that screen, or for `[4]`, `[5]` and `[6]`
opens a text in the pager. A jump goes into the Back
history, so `Esc` returns; a jump to a screen already in it goes back to
that screen (`developer-guide.md` § Navigation, #533). `[1]` is the
current screen, so it does nothing here. `[3]` is dimmed until the Settings screen
exists.

`[4]` opens the guide (`help.md`), the text of `aur-curator --help=full`, in
the pager (#661): wrapped at the terminal's width, at most 100 columns, with
headings and code in colour and the rest in the terminal's own colour. It is
plain when `NO_COLOR` is set or `TERM` is `dumb`.

`[5]` and `[6]` open the error log and the activity log in the pager
(`$PAGER`, else `less -R`), at the first line. Both are views of
`<rootPath>/.aur-curator/aur-curator.log` (#601, #611):

- `[5]`, the error log: its WARN and ERROR records, one line each, in
  aligned columns `TIME  LEVEL  SOURCE  PKG  MSG`, then the record's
  other fields as `k=v` (`cause`, `err`, the rest, then `op` and
  `trace`). A line of the file that is not a record (a crash in the
  middle of a write) is a row of its own, level `?`.
- `[6]`, the activity log: everything that happened, its INFO, WARN and
  ERROR records in one list (#666). `TIME  LEVEL  EVENT  PKG`, then for a
  success the record's fields as `k=v` (`domain.md` § Workspace → Logs), and
  for a problem its `cause`, or its fields when it has none; `[5]` has the
  rest. `LEVEL` is empty for a success, so that a problem stands out.

  The records are grouped by run of aur-curator, each run under a heading:

  ```text
  TIME                 LEVEL  EVENT         PKG
  ── this session, since 2026-12-31 10:02:11 ──
  2026-12-31 10:14:02  ERROR  build failed  unison  cause="…"
  2026-12-31 10:11:40         build         sysz    build_id="…" …
  ── earlier run, 2026-12-30 21:40:03 ──
  2026-12-30 21:47:19         publish       yay     build_id="…" …
  ```

  This session is always first, with the time it started; without a record
  of its own its heading ends `: nothing yet`. An earlier run has the time of
  its first record in the log. A run that wrote no record is not listed, and
  neither is an operation that changed nothing, such as a cancelled build or
  a fetch that found nothing new (#609). A record that carries no trace ID
  goes with this session when it is not older than its start, else with the
  run of the record before it.

Newest first, so the first screen shows what just happened, across the
current file and its rotated copies (`aur-curator.log.1.gz` to `.3.gz`,
read in place). A copy that cannot be read is left out, with a line at
its place naming it and why. Time is local, `2006-01-02 15:04:05`. Every
value is quoted as Go quotes it (`"a\nb"`), so it stays on its line and
a newline, tab or hidden character in it shows as an escape. The pager
gets a copy, as for `v` (`tui-review.md` § Your Own Tools), with hidden characters shown as
escapes (`\x1b`). A log with no record for the view (none yet, or only
the other kind) opens no pager: the toast says `The error log is empty`
(or `The activity log is empty`). A log that cannot be read gives the
toast `Opening the error log failed: <error>`, also written to the error
log (#590).

Quitting the pager returns to the screen as it was. The guide and the logs
are not screens: nothing goes into the Back history. While the pager is open
the Operations panel is not visible, and a result that comes meanwhile is
handled afterwards (`developer-guide.md` § External tools: the event loop blocks).

---

### 2. Summary Cards

Nine cards, in this order. Each card shows a short label and a count; the
toolbar's `Filter:` line shows the card's descriptive name while it is
selected. Each card's count comes from the same predicate that filters the
table when the card is selected, so the count always matches the rows shown.
The stage cards (To review through Confirmed) do not overlap; Packages,
AUR, Fetched and Failed cut across them.

| Card | Filter line | Counts packages where |
| --- | --- | --- |
| Packages | Packages | Always (every curated package) |
| AUR | AUR fetch pending | The AUR has moved past the reviewed commit (§ 4, Available). Shows `?` instead of a count until the check arrives, or if it failed |
| Fetched | Fetched (not merged) | Commits behind upstream > 0: fetched upstream commits not yet merged |
| To review | Review Pending | State is Review Pending |
| Approved | Approved (not merged) | State is Approved |
| Merged | Merged (not built) | State is Merged |
| Built | Built (not confirmed) | State is Built |
| Confirmed | Confirmed (unpublished) | State is Confirmed |
| Failed | Last build failed | The latest build attempt failed, for a package in the build flow (Approved through Published). A failed rebuild of a Published package counts here without changing its state (#309) |

`^PgDn` / `^PgUp` move the selection to the next or previous card, and the
table shows only that card's packages. Packages is selected at startup and
shows everything.

---

### 3. Toolbar

One row under the cards:

- **Filter**: shows the label of the selected card.
- **Sort**: `(·) Alphabetical   ( ) Lifecycle`, toggled with `^O`. Only
  available while the Packages card is selected; on other cards it is
  dimmed.

---

### 4. Package Table

The main working area. A header row naming the columns, then one row per
curated package.

Columns, in order:

| Column | Content |
| --- | --- |
| Package | Package name |
| State | Lifecycle state, followed by the versions it concerns (below) |
| Next Action | The action the state calls for (table below) |
| Available | The AUR's version, when the AUR has moved past the reviewed commit (below) |
| Published | `Yes` / `Older` / `No` (below) |
| Risk | Highest finding severity, or `Not Run` (below) |
| Local | Commits on local `master` not on upstream (below) |
| Behind | `↑N`: commits behind upstream, i.e. fetched but not merged. Blank when 0 |

A package whose clone is not a curated one is left out of the table: it
has no `origin` or no `upstream` remote. Each one is written to the error
log with the reason ("no origin/upstream remotes found"), and the status
bar names them (§ 7).

A package whose clone cannot be read (git fails on it, say its `.git` is
unreadable) is not left out: whether its remotes are right is unknown, and
a failed read is never a fact (#404). It is listed, the remote check is
written to the error log, and its row shows what its reads give (§ State):
`⚠` and, when a read its state depends on failed, `unknown`. Once the
clone can be read again, the next load checks its remotes.

If git cannot be started at all (not installed, not on `PATH`), or the
load times out or is cancelled, the list is not loaded and no package is
shown (§ 6, #513): one cause is reported once, not as a skip per package.

#### Header Row

One row above the package rows, naming the columns: `Package`, `State`,
`Next Action`, `Available`, `Published`, `Risk`, `Local`, `Behind`.

- Each label starts where its column starts. `Package` starts two cells
  in, under the package names, not under the `>` cursor.
- State's width depends on the page: it is the longest State cell among
  the rows shown, versions included, up to 34 cells (§ State). The header
  uses the same width, so its labels stay over their columns as you page.
- `Behind` labels the `↑N` count. Being the last column, it has no fixed
  width. Without the label, `↑N` read as a misplaced Local value whenever
  Local was blank.
- Drawn dim, like other secondary text. No rule line under it.
- Shown whenever the table is: also above "No packages match the current
  filter.", so the layout does not move when a filter empties the list.
  It is not shown while the package data is still loading, when the
  plain list is shown instead.
- It takes one row from the table: the page size allows for it.
- It follows the page's layout (§ Column Widths): a column narrowed or
  hidden there is narrowed or hidden here too.

#### Column Widths

The table never draws a line wider than the Dashboard's box: the
terminal width less 6 cells, but at least 122 (the summary cards' row),
so the narrowest supported terminal is 128 columns (#457). Narrower than
that, the whole box is cut on the right, as before.

| Column | Width (cells) | Narrowest | Hidden |
| --- | --- | --- | --- |
| Package | 24 | The page's longest name (at most 24) | Never |
| State | The page's (below, § State), at most 34 | The page's longest state | Never |
| Next Action | 12 | — | Never |
| Available | The page's longest value: at least 9 (`Available`), at most 25 | 10, or the page's width if less | Fourth |
| Published | 9 | — | Second |
| Risk | 9 | — | Third |
| Local | 5 | — | First |
| Behind | `Behind`, or the widest `↑N` | — | Never |

Published, Risk and Local are as wide as their label or longest value.
Available, like State, takes only what its page needs: a page of `—`
leaves the room to State.
Columns are two cells apart. When a page does not fit, it gives up space
in this order, only as much as it needs:

1. State drops its base versions, then cuts its versions with `…`,
   down to the state alone. The state itself is never cut.
2. Available cuts its versions with `…`, down to 10 cells.
3. Package cuts names with `…`, but never below the page's longest name:
   the names on a page are always shown whole, up to 24 characters.
4. Columns are hidden, the fewest that let the page fit: Local, then
   Published, then Risk, then Available. Package, State, Next Action and
   Behind are always shown.

With room to spare, every column keeps its width above; nothing grows.
Like State, the layout is worked out per page, so the columns may move
as you page.

#### Page Size

A page holds as many package rows as fit between the header row and the
action bar, down to a single row, so the selected row is always on
screen. `↓` on a page's last row and `↑` on its first move to the next or
previous page (§ Interaction). When not even one row fits, the Dashboard
shows a single line instead (§ 6).

#### State

The lifecycle state (`lifecycle.DeriveState`), followed by the versions
that state is about. A version is the PKGBUILD's `[epoch:]pkgver-pkgrel`,
written as the AUR writes it (`workflow.md` § AUR Version Check), read
from git at a commit:

| State | Shows | Version read at |
| --- | --- | --- |
| Not Reviewed | `Not Reviewed` | — |
| Review Pending, Approved | `Approved 1.10.0-1 → 1.11.0-1` | The review's base commit, then its reviewed commit: the range the Review screen shows |
| Review Pending, Approved, first review | `Review Pending → 1.11.0-1` | The reviewed commit. A first review has no base commit |
| Rejected | `Rejected 1.11.0-1` | The reviewed commit |
| Merged, Built, Confirmed, Published | `Merged 1.11.0-1` | Local `master` HEAD: what Build builds, and what Published compares against |
| unknown (a read the state depends on failed, #404) | `⚠ unknown` | — |

- Next Action shows no versions. It always sits beside State, so the
  same pair would show twice.
- The versions are read when the Dashboard loads the package's review
  data (at start, on Refresh, and after an operation), not from the AUR.
  They show even when the AUR request fails.
- The versions line up down the page: the state names are padded to the
  longest one, the arrows sit in one column, and each row's own version
  (reviewed, or `master` HEAD) starts in the same column:

  ```text
  Review Pending 1.10.0-1 → 1.11.0-1
  Approved                → 2.27-1
  Merged                    1.11.0-1
  ```
- The State column is at most 34 cells, less when the table is short of
  space (§ Column Widths). When the page does not fit, every pair drops
  its base version (`Approved → r345.abc1234-1`), so the arrows stay in
  one column; a cell still too long is cut with `…`, and a cell with no
  version left shows the state alone.
- When a version cannot be read, State shows the state alone, never half
  a pair. A version the PKGBUILD computes, or one it lacks, is a property
  of the package (Available shows `?` for it). A failed git read is
  written to the error log.
- Sorting and filtering go by the state, not the versions.
- `unknown` means a read the state depends on failed: the review, the
  merge check, local HEAD or the last success (`workflow.md` § Dashboard
  / Package Details). The row's Merge, Build, Confirm and Publish are
  unavailable ("state unknown"); Fetch and Refresh still work. The row
  counts in the Packages card only, in no lifecycle card.
- `⚠` before the state marks a row whose last load had any failed read,
  whether or not the state depends on it: `⚠ unknown`, or `⚠ Review
  Pending` when, say, the clone of a package with a Pending review cannot
  be read. The status bar names the package (§ 7); Package Details shows
  each failed read as a warning row, and the error log has the error
  (#404). A column whose own read failed shows `?`, never a value: Risk
  without the review, Published without the last success (or, for a
  published build, without HEAD), and Local as `? local`; Behind is
  blank.

#### Next Action

Derived from the same mapping as the actions (#404), so it never names an
action that is unavailable.

| State | Next Action |
| --- | --- |
| Not Reviewed | Fetch |
| Review Pending | Review |
| Approved | Merge |
| Merged | Build |
| Built | Confirm |
| Confirmed | Publish |
| Published | — |
| unknown | — |
| any other state | — |

Not Reviewed normally cannot be seen: Import creates the review, and the
TUI creates a missing one at startup (#547). It shows only when that
creation failed, which is also written to the error log; Fetch creates
the review.

Building has no state of its own between Merged and Built. Build progress
is shown in the Operations Panel (§ 7), not by a Next Action.

Published is the final state. Installing and upgrading are done with
pacman from the local repository (`workflow.md` § Installation, #351).

#### Available

Whether the AUR has moved past the commit the current review covers,
i.e. whether a Fetch would bring something new. What is compared, every
possible result, the limits (VCS packages included) and the decisions
behind them are in `workflow.md` § AUR Version Check; this section only
says how the column shows them. An update that is already fetched and
waiting for review is shown by `↑N` and the Review Pending state, not
here; one that is approved but not merged, by the Approved state and its
Merge Next Action.

| Value | Meaning |
| --- | --- |
| `y` | Stale: the AUR has a new commit, with version `y`, which differs from the reviewed commit's version (State shows that one) or is the only one known. `y` is not necessarily higher |
| `new commit` | Stale: the AUR has a new commit with the same version string (#442) |
| `—` | Up to date |
| `not on AUR` | Not on the AUR |
| `?` | AUR check failed, no reviewed commit, or request failed |
| `…` | Check still running |

The column is as wide as the page's longest value, at most 25 cells (§
Column Widths). A version longer than that, or than the column when the
table is short of space (down to 10 cells), is cut with `…`.

Only a completed, successful check may read as `—`. While the check has
not arrived or has failed, the AUR Update card shows `?` instead of a
count. A failed check is written to the error log, and so is each
package whose AUR commit could not be read (#442); the status bar says
so (§ 7, #582).

#### Published

From the package's last successful build (`workflow.md` § State
Transitions, #309):

| Value | Meaning |
| --- | --- |
| `Yes` | The last success is published, and it was built from the current local `master` HEAD |
| `Older` | The last success is published, but for an older commit. A previous version is in the package repository; the merged one is not built and published yet. In the caution style (`messages.md` P5, #583) |
| `No` | No successful build, or the last success is not published |

#### Risk

| Situation | Shows |
| --- | --- |
| No review | `No review`, dimmed |
| Analyzers not run | `Not Run`, dimmed |
| Analyzers run, no findings | `NONE`, green |
| Approved or Rejected, findings present | The highest severity frozen in its RiskAssessment (`HIGH` / `MEDIUM` / `LOW`) |
| Pending, findings present | The highest severity of the current findings, computed live by the Policy Engine |

These are always distinct: `Not Run` never stands for "analyzers ran and
found nothing" (see the FindingsStatus rule in `developer-guide.md`), and a
review with no findings never shows a severity.

`HIGH` is in the error style, `MEDIUM` in the caution style, `LOW` and
`NONE` green. The other problem cells take the same two looks
(`messages.md` P5, #583): the State `Rejected` in the error style;
`Review Pending`, Published `Older` and the Local count in the caution
style. Review's Findings use the same looks for `HIGH` and `MEDIUM`.

#### Local

Commits on local `master` that are not on upstream (`workflow.md` § Local
Commits Not on Upstream).

| Value | Meaning |
| --- | --- |
| (blank) | None |
| `N` | N commits not on upstream |
| `?` | The check failed |

Local commits never disable Build: pressing Build runs the Build
confirmation flow, which asks (`workflow.md` § Build Confirmation, #320).

---

### 5. Action Bar

The last row of the Dashboard. It follows the Action Bar Convention
(`tui-package-details.md` § Action Bar Convention): a compact one-line
bar, unavailable actions dimmed with no reason text, and `?` to open the
full help, which gives each unavailable action's prerequisite. `?` or
`Esc` closes the help. While the help is open the table gets shorter.

Actions, in bar order:

| Key | Action | Available when |
| --- | --- | --- |
| `^PgDn` / `^PgUp` | Next / previous card | Always |
| `^O` | Toggle sort | Packages card selected |
| `Enter` | Open Package Details | A row is selected |
| `m` | Merge | State is Approved and commits behind > 0 |
| `f` | Fetch | A row is selected |
| `r` | Refresh | Always |
| `b` | Build | State is Merged, Built, Confirmed or Published (a rebuild from the last three) |
| `c` | Confirm | State is Built |
| `p` | Publish | State is Confirmed |

These conditions follow `workflow.md` § Action Availability. Actions apply
to the selected row only.

Build always goes through the Build confirmation flow (`workflow.md`
§ Build Confirmation). Its prompts open as a modal over the Dashboard.
Confirm always goes through the Confirm modal (`workflow.md` § Confirm
Confirmation, #525); its `a` opens Package Details on the Artifacts tab.
While either reads files first, a notice says so and only `Esc` works
(`workflow.md` § While a Check Runs, #658).

`r` reloads the package list, review data and AUR check. If the list is
empty (for example because the first load failed), it shows the loading
state while retrying; otherwise the rows update in place.

---

### 6. Loading and Empty States

| Situation | Shown |
| --- | --- |
| Package list loading | `Loading packages...` |
| Package list failed to load, including git not starting (§ 4) | `Error loading packages: <error>` (press `r` to retry); the error is also written to the error log |
| No curated packages | `No curated packages found.` |
| Packages found, but every one left out (§ 4) | `No packages loaded: <N> left out (see the error log, menu 5).` |
| Review data still loading | A plain list of package names, each with its state or `(loading...)`; cards, toolbar and columns appear once every package's data has arrived |
| Terminal too short for one package row | `Terminal too small: At least <N> lines and <M> columns recommended.` in place of the Dashboard |

In the "terminal too small" line, `<N>` is the terminal height at which a
page holds 6 package rows, and `<M>` the width at which the Dashboard's
widest line is not cut. Both are worked out from what is on screen at the
time, so they change with the number of Operations Panel lines and the
action-bar help. Only the height brings up the line: the table adapts to
the width (§ Column Widths), and a terminal narrower than 128 columns
cuts the whole box on the right.

---

### 7. App-Level Areas

Drawn by the App, around every screen, not by the Dashboard:

- **Header**: two lines above the screen's box.
  - The first shows `aur-curator`, the running version dimmed (the same
    value as `--version`, #481), the workspace path and the last refresh
    time (`Last Refresh: HH:MM`): when the package list last loaded
    successfully, at start or on `r`. A failed load leaves it (the
    Dashboard shows the error); before the first load it is `—`.
    Navigating does not change it (#532).
  - The line is laid out for the terminal's width, taken as at least 128
    columns (§ Column Widths): the gaps between its three parts shrink
    from 10 cells to 2, then the path is shortened in the middle
    (`/home/…/aur`). On a narrower terminal it is cut on the right, like
    the box (#533).
  - The second line is the breadcrumb (#533): the screens `Esc` goes back
    through, then the current one, separated by ` › `, e.g. `Packages ›
    yay › Review`. The labels are the Nav Menu's (Packages,
    Repository), the package's name for Package Details, and Review. Wider than
    the line, it is cut from the left with `…`, so the current screen
    always shows.
- **Toast row**: the very first line, above the header. Short messages
  about something the user just did, such as a queue position, a
  decision saved, or a reset selection; never an operation's result,
  which its lane shows (#580). Shown only while a toast is active, as the
  whole row in bold cream on deep blue (`theme.ToastStyle`); one longer
  than the row is cut with `…` (`messages.md` P3, P5).
- **Operations Panel**: a bordered box titled `Operations` with four fixed
  lanes, one per line: Fetch, Analyze, Build and Publish. Each lane shows
  its status (idle, running, completed, failed, cancelled) and keeps its
  own log. A completed Fetch says what it found: `[yay] fetch: up to
  date`, `[yay] fetch: new upstream commit 1234567, review started`, or
  `[yay] fetch: upstream changed (1234567 → 89abcde)`; a Fetch that
  could not read the upstream commit has failed, and no review step
  ran (#580). A failed lane names the package and the kind once, then
  the reason: `[yay] merge failed: master has 1 local commit(s) not in
  reviewed commit 1234567; …`; a Build failure ends with `(see the Build
  Log)` (`domain.md` § Build). Each lane is one row, cut with `…`
  (`messages.md` P3, #581). Only one operation runs at a time
  (`developer-guide.md` § Operations Queue). `^T` cancels the running
  operation only; queued operations are not affected.
- **Status bar**: the last line, under the Operations Panel. It shows
  `<N> queued` when operations are queued, and `Checking the AUR…`
  (dimmed) while the AUR check runs, at start and on `r`; the old
  Available values and the last check's warning stay until the new
  result (#580). It does not name the running operation: its lane does.
  `Idle` when nothing is running or queued, no check is running and there
  is no warning; empty while only an operation runs. The parts are joined
  with `  |  `: `1 queued  |  Checking the AUR…  |  ⚠ …`. When the last package-list load left
  packages out (§ 4), it also shows
  `⚠ <N> package(s) not loaded: a, b, c (see the error log, menu 5)`, naming up to
  three and then `+<M> more`, on every screen, until a load leaves none
  out (#513). When a package's last load had a failed read (§ State),
  it shows `⚠ Could not read: a, b, c (see the error log, menu 5)`, named the
  same way, until that package's reads succeed (#404). When the last AUR
  check failed (§ Available), it shows `⚠ AUR check failed (see the
  error log, menu 5)`; when the AUR commit of some packages could not be read,
  `⚠ AUR check failed: a, b, c (see the error log, menu 5)`, named the same way;
  either until the next check (`r`) succeeds for them (#582). Several
  are one warning, in that order, with one pointer at its end: `⚠ 1
  package not loaded: x; could not read: a; AUR check failed (see the
  error log, menu 5)`. The bar is one row: a longer warning is cut with `…`
  before the pointer, which stays (`messages.md` P3, #581).

---

## Interaction

- `↑` / `↓` or `k` / `j` move the table cursor. `↓` on the last row of a
  full page moves to the next page; `↑` on the first row of any page but
  the first moves to the previous page, onto its last row (#447).
- `Enter` opens Package Details for the selected row.
- Fetch, Build and other operations keep running while you navigate.
- There is no multi-select and no Tab focus cycle on this screen. `Tab`
  is reserved for moving focus within a screen (`developer-guide.md`
  § Tab/Shift+Tab).

---

## Design Notes

The Dashboard is intentionally action-oriented. The Summary Cards, the
Next Action column and the Operations Panel together answer three
questions without opening Package Details:

1. What changed?
2. What needs attention?
3. What should I do next?
