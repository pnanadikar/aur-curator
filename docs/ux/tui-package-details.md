# Package Details

> Last updated: 2026-11-10
> Status: Active
> Companion docs: ui-overview.md, domain.md, workflow.md, tui-dashboard-wireframe.md

## Purpose

Answers: **What is the current state of this package, and what should I
do next?**

Reached with `Enter` on a Dashboard row.

---

## Layout

Summary tab, for a package in the Merged state:

```text
aur-curator v1.2.0          Workspace: /home/pramod/repos/aur          Last Refresh: 19:07   ← App header
Packages › duplicati-bin                                                                     ← breadcrumb
┌────────────────────────────────────────────────────────────────────────────────────────────┐
│ [1] Packages [2] Repository [3] Settings [4] Help [5] Error Log [6] Activity Log [q] Quit  │
│                                                                                            │
│duplicati-bin  Lifecycle: Merged                                                            │
│Commits Behind: 0  Status: Clean  Branch: master  Origin: https://gitserver.n/aur/dup...    │
│ [ Summary ]   Commits   Build Log   Artifacts                                              │
│                                                                                            │
│Review Summary                                                                              │
│Findings: 6 (3 HIGH, 3 LOW)                                                                 │
│Status: Approved                                                                            │
│Decided on: 2026-10-09 13:17:32                                                             │
│                                                                                            │
│Latest Build                                                                                │
│Status: success  Start: 2026-10-09 19:01:01                                                 │
│Duration: 23s                                                                               │
│                                                                                            │
│                                                                                            │
│ENTER Open Review  ^PgDn/^PgUp Tabs  f Fetch  m Merge  b Build  c Confirm  p Publish  ...   │
└────────────────────────────────────────────────────────────────────────────────────────────┘
┌────────────────────────────────────────────────────────────────────────────────────────────┐
│ Operations                                                                                 │  ← App level
│ ────────────────────────────────────────────────────────────────────────────────────────── │
│   Fetch                                                                                    │
│   Analyze                                                                                  │
│   Build                                                                                    │
│   Publish                                                                                  │
└────────────────────────────────────────────────────────────────────────────────────────────┘
Idle                                                                                            ← status bar, App level
```

The action bar is abbreviated in the drawing; the full bar ends with
`Esc Back  ? more`. Dimmed entries cannot be shown in plain text here.
The App header, toast row, Operations Panel and status bar are drawn by
the App, as on every screen (`tui-dashboard-wireframe.md` § 7).

The content area between the tab bar and the action bar is one scrollable
pane. It holds the selected tab's content and fills the remaining height.

---

## Sections

### 1. Nav Menu

The same Nav Menu as the Dashboard, followed by a blank line. `[1]` jumps
to the Dashboard. `[3]` is dimmed until the Settings screen exists. `[5]`
and `[6]` open the error and activity logs in the pager
(`tui-dashboard-wireframe.md` § 1, #590). A Nav
Menu jump goes into the Back history, so `Esc` returns
(`developer-guide.md` § Navigation, #533). The Nav Menu is shown, and
works, while the screen loads and after a failed load too (§ 9, #597).

### 2. Operation Failure Banner

Shown only after an operation on this package fails while the screen is
open (for example a Fetch or Build), above the header:

```text
⚠ Build failed: <error>
```

One row: a longer error is cut with `…`, keeping its pointer
(`messages.md` P3). The kind is capitalised; the Operations lane's is
not (`[fd] build failed: …`, #583). A Build failure reads `⚠ Build failed: A failure
occurred in build(); <short hints> (see the Build Log)`
(`domain.md` § Build, #581).

It does not replace the screen's content. It clears when an operation on
the package next succeeds, or when the screen is re-entered.

### 3. Header

```text
<package>  Lifecycle: <state>
```

Where `Esc` goes is shown by the App header's breadcrumb
(`tui-dashboard-wireframe.md` § 7), not here (#533).

The state is derived the same way as on the Dashboard, from the same
snapshot (`lifecycle.DeriveState`, `domain.md` § Package → Lifecycle;
`developer-guide.md` § Package Snapshots and Action Availability). When a
read the state depends on failed, the header says `Lifecycle: unknown`,
the failed read is a warning row (§ 5), and Merge, Build, Confirm and
Publish are unavailable, with that read as the reason (#404).

### 4. Stats Row

```text
Commits Behind: N  Status: <working tree>  Branch: <branch>  Origin: <url>
```

| Field | Values |
| --- | --- |
| Commits Behind | Fetched upstream commits not merged into local `master` |
| Status | `Clean`, `Detached HEAD`, `Has untracked files`, `Uncommitted changes` |
| Branch | The checked-out branch |
| Origin | The `origin` remote URL |

A field whose check failed shows `—`, never a guessed value.

### 5. Warning Rows

One row per warning, under the stats row, each starting with `⚠`, in
`messages.md` P5's look (#583): a failed check in the error style, local
commits in the caution style:

- a check that failed, e.g. `⚠ Could not check commits behind: <error>`
  (the field it feeds shows `—`). The build records are checks too: a
  failed read of the last success or the latest attempt is a row
  (`⚠ Could not check the last build: <error>`), never shown as "no
  build" (#404); Summary's Latest Build then says `Could not read the
  latest build`
- local commits not on upstream: `⚠ N local commit(s) not on upstream`
  (`workflow.md` § Local Commits Not on Upstream)

No rows when there is nothing to report.

### 6. Tab Bar

```text
[ Summary ]   Commits   Build Log   Artifacts
```

The selected tab is in brackets. `^PgDn` / `^→` and `^PgUp` / `^←` move
to the next or previous tab, wrapping around. All four tabs are always
available. Opening the screen shows the Summary tab.

### 7. Tabs

#### Summary

Three blocks:

**Review Summary**

| Line | Content |
| --- | --- |
| Findings | Findings summary, shared with the Review screen (#198): `Not Run`, a zero-findings result, or `N (x HIGH, y LOW)` |
| Status | `Pending`, `Approved` or `Rejected` |
| Decided on | Decision time, or `—` while Pending |

With no review at all, the block shows only No review.

**Signing Keys**: the PGP keys the package's sources may be signed with,
and what your own GnuPG keyring has for each (§ Signing Keys).

**Latest Build**: the latest build attempt, any status.

| Line | Content |
| --- | --- |
| Status / Start | Build status (`pending`, `running`, `success`, `failed`) and start time |
| Duration | Shown once the build has ended |

With no build, the block shows `No builds recorded`.

#### Signing Keys

The `validpgpkeys` of the PKGBUILD at the commit the next build would use
(#650). The heading names that commit: the reviewed commit while the
review is Pending or Approved and not merged, else local `master` HEAD,
which is what Build builds.

```text
Signing Keys (a1b2c3d)
E0A3EB202F8E57528E13E72FD7574483BB57B18D  in your keyring: Jonathan Esk-Riddell <jr@jriddell.org>
0AAC775BB6437A8D9AF7A3ACFE0784117FBCE11D  not in your keyring
The build needs only the key that signed the sources: see Help (menu 4)
```

| After the fingerprint | When | Look |
| --- | --- | --- |
| `in your keyring: <user ID>` | the keyring has it | plain |
| `not in your keyring` | it does not. The build needs it only if it signed the sources (`domain.md` § Build, step 3) | plain when another listed key can be used, else caution (#652) |
| `in your keyring, expired: <user ID>` | makepkg accepts its signatures, with a warning | caution |
| `in your keyring, revoked: <user ID>` | makepkg refuses its signatures | caution |
| `a subkey of <fingerprint>: makepkg will refuse it` | makepkg compares with the main key's fingerprint | caution |
| `not a fingerprint: only the build can check it` | the entry is a variable, `$(…)` or anything but a full fingerprint, shown as written | caution |

- The PKGBUILD is read as text and nothing in it is run
  (`analyzer-specs.md` § PKGBUILD Parsing). The user ID is the one in your
  keyring, never the package's. Both it and the entry show control and
  invisible characters as escapes (`tui-review.md` § Escaped Characters).
- A key can be used when the keyring has it, expired or not, and it is
  neither revoked nor a subkey. Once one can, a missing key is plain:
  amber would press you to import keys the build may never need (#652).
- The line on what the build needs shows only when a key is missing. When no
  listed key can be used it is `Check who a key belongs to before importing
  it: see Help (menu 4)`.
- **No source is signed** (#655): makepkg then checks no signature, whatever
  the keys. The last line says so, also when you have every key, and replaces
  the one on what the build needs:

  ```text
  Signing Keys (a1b2c3d)
  D81C0CB38EB725EF6691C385BB463350D6EF31EF  not in your keyring
  No source is signed: makepkg checks no signature, so these keys do nothing
  ```

  The line and the keys are plain, whatever a key's state, since none can
  affect the build. Only `not a fingerprint` stays in the caution style: it
  stops the build all the same.
- **It cannot be told whether a source is signed**, because a variable decides
  it or `source` could not be read: the block is as for signed sources, and
  one more plain line follows, `Cannot tell if a source is signed: see Help
  (menu 4)`. Which sources count: `analyzer-specs.md` § Signed Sources.
- It is information, not a gate: it makes no action unavailable, and
  aur-curator never imports a key (#621).
- gpg is asked after the screen has loaded, for at most 10 seconds.
  Until it answers: `Checking your keyring…`. The keys are read again
  with every load of the package and when `Esc` returns to this screen, so
  a key imported in another terminal shows after leaving the screen and
  coming back; the old answer stays until the new one arrives.

Otherwise, or as well:

| Shown | When |
| --- | --- |
| `None named in the PKGBUILD` | `validpgpkeys` is missing or empty |
| `⚠ validpgpkeys at line <n> of the PKGBUILD could not be read: look at it yourself` | The parser could not read that assignment (caution style); the other keys are still shown |
| `⚠ Could not read your keyring: <reason>` | gpg failed, in the error style; the keys not looked up show no state, never `not in your keyring`. Also written to the error log |
| `⚠ Could not read the PKGBUILD: <error>` | In the error style. Also written to the error log |
| `Nothing to build yet` | The first review was rejected, or there is no review |
| `Could not tell which commit the next build uses` | A read it depends on failed; that failure is already a warning row (§ 5) |

#### Commits

The upstream commits not yet merged, one per line. A control, bidi or
zero-width character in an author or subject shows as an escape in the
error style (`tui-review.md` § Escaped Characters, #491):

```text
  635e866  Yigit Sever  upgpkg: pfetch 1.11.0-1  2026-06-10T01:43:29+03:00
```

Short hash, author, subject, date. With nothing to merge, it shows
`No commits in diff`.

#### Build Log

The log of the latest build attempt, under a header line naming that
build: its commit (7 characters), start time (local, with the year)
and status, read from the build record each time the log is read
(#507), then the network the build had (#522):

```text
a1b2c3d · 6 Nov 2026 20:13 · running · network for downloading only
⚠ An update merged since (2e00dba) is not built yet.

aur-curator: build environment: …
aur-curator: network: for downloading only
```

The network part is read from the log's `aur-curator: network:` line
(`domain.md` § Build → Build Environment, Build log): `network for
downloading only`, or `network for the whole build` for a package in
`buildNetwork`. A log without that line (a build from before #522, or
one that failed before writing it) gives no network part.

The status is the record's: `pending` or `running` while the build runs
(`End` re-reads it with the log), then `success` or `failed`. The second
line, the update note, appears only when the build is behind (§ Update
Note). A blank line separates the header from the log.

Otherwise one of these lines, with no header:

| Shown | When |
| --- | --- |
| `No builds yet` | The package has never been built |
| `Build queued — press End to load its output` | Right after Build was pressed on this screen (the tab switches here automatically) |
| `Waiting for the build to start…` | The requested build has not started; the latest record is still the previous build |
| `Waiting for output…` | The build is running but has written no log yet |
| `Loading build log…` | A build just finished; its log is being read |
| `Build cancelled` | The requested build was cancelled |
| `No log recorded for this build` | The build record has no log path |
| `Build log is empty` | The build finished with an empty log |
| `⚠ Could not load the build log: <error>` | Reading failed, in the error style. Also written to the error log |

The log's first line is written by aur-curator, not makepkg:
`aur-curator: build environment:` followed by the names of the variables
passed into the build sandbox (`domain.md` § Build → Build Environment).
A build whose sandbox self-test failed shows the failing checks instead
of makepkg's output. Logs of builds before #496 start with
`aur-curator: removed from build environment:`, and logs before #473
with makepkg's own output.

`End` on this tab re-reads the log and jumps to its bottom: the way to
follow a running build. When a build completes, the screen switches to
this tab and loads the finished log.

The log is shown the way a terminal would show it: on lines containing carriage returns (e.g. curl progress), only the text after the l
ast \r is shown. Other control characters except tab are dropped. The log file on disk is never modified.

#### Artifacts

The artifacts of the last successful build, under a header line naming
that build: its commit and start time, as on the Build Log tab, with the
same update note when it applies (§ Update Note, #507):

```text
a1b2c3d · 6 Nov 2026 20:13

  1. duplicati-bin-2.4.0.1-2-x86_64.pkg.tar.zst (x86_64) 2.4.0.1-2
     Checksum: fa7faf305612fb1fa666f43f39214b2b3b9d684b250219e75ad16567210c4dde
     Size: 81.7 MB

  2. duplicati-bin-debug-2.4.0.1-2-x86_64.pkg.tar.zst (x86_64) 2.4.0.1-2
     Checksum: ee1669b6ea5fef33193a9cfa8c64e65b6b608fb907d645c4ca61824c9e09e2ab
     Size: 4.1 MB
```

Under each artifact, what it installs with special power (`domain.md`
§ Build → Confirmed, #525), read from the archive when the tab loads:

```text
  1. example-bin-2.1.0-1-x86_64.pkg.tar.zst (x86_64) 2.1.0-1
     Checksum: 3b6e…
     Size: 52.0 MB
     setuid / setgid (1)
       -rwsr-xr-x root root  opt/example/example-sandbox
     systemd unit (1)
       usr/lib/systemd/system/example.service
     under /etc (1)
       etc/example.conf
```

Category headings are highlighted (bold amber), so findings stand out
from the artifact's other lines; the Confirm modal shows them the same
way. `Nothing with special power.` (dimmed) when no entry falls in a
category; `⚠
cannot inspect: <error>` when the archive cannot be read (also written
to the error log; the other artifacts are still shown).

`Checksum:` is the package file's SHA-256, read with the inspection, not
the one in the artifact record (#565). When they differ, or the record
holds none, a warning follows it (`workflow.md` § Confirm Confirmation):

```text
     Checksum: 9c1d…
     ⚠ not the file that was built: Publish will refuse it (rebuild, Confirm, Publish)
```

A file that cannot be read shows `⚠ cannot read the file: <reason>` in
place of the checksum.

Older builds' artifacts are not kept: a new successful build deletes the
previous one's records and files (#130, #352). Otherwise one of these lines:

| Shown | When |
| --- | --- |
| `Loading artifacts…` | The tab was just opened; the list is being read |
| `No artifacts recorded for this package` | The read succeeded and the package has no artifacts |
| `⚠ Could not load artifacts: <error>` | Reading failed, in the error style. Also written to the error log |

If some artifact records cannot be read, the tab lists each unreadable record first, noting it may 
belong to any package, then this package’s readable records (or the empty state). If the artifact 
store itself cannot be read, it shows only the error.

The header names the last successful build only when every listed
artifact's build ID is that build's. Otherwise the records disagree,
which aur-curator never does itself: the header is left out, and a
`⚠` line names the artifacts' build ID(s) and asks for a bug report
(#507). If the last successful build's record cannot be read, a `⚠`
line gives the error instead of the header (also written to the error
log).

#### Update Note

The second header line on Build Log and Artifacts, shown when the build
the tab names is not the package's newest reviewed code (#507). Checked
in this order, against the build's commit:

| Shown | When |
| --- | --- |
| `⚠ An update merged since (<commit>) is not built yet.` | In the caution style (#583). Local `master` (HEAD) is not the build's commit. `<commit>` is HEAD |
| `⚠ An update fetched since (<commit>) is not built yet.` | In the caution style. The review's upstream commit is not merged, and the review is not Rejected. `<commit>` is the upstream commit |

Nothing is shown when the build is current, or for a fetched commit
whose review is Rejected (the update was turned down, not left to
build). A row whose input could not be read (local HEAD for the first,
the merge state for the second) is skipped, not guessed; that failure
is already a warning on Summary.

### 8. Action Bar

Follows § Action Bar Convention below. Actions, in bar order:

| Key | Action | Available when |
| --- | --- | --- |
| `Enter` | Open Review | The package has a review |
| `^PgDn` / `^PgUp` | Tabs | Always |
| `f` | Fetch | Always |
| `m` | Merge | Review Approved and commits behind > 0 |
| `b` | Build | Review Approved and its commit merged (Merged or later) |
| `c` | Confirm | State is Built |
| `p` | Publish | State is Confirmed |
| `v` | View: the active tab's content in `$PAGER` (`tui-review.md` § Your Own Tools, #488) | The tab has content |
| `Esc` | Back | Always |

These conditions follow `workflow.md` § Action Availability and match the
Dashboard's. There is no Refresh and no Analyze on this screen; analyzers
run from the Review screen. There is no Install: installation is done with
pacman (`workflow.md` § Installation, #351).

Build always goes through the Build confirmation flow (`workflow.md`
§ Build Confirmation), shown as a modal over the screen. Confirm always
goes through the Confirm modal (`workflow.md` § Confirm Confirmation,
#525); its `a` switches to the Artifacts tab. While either reads files
first, a notice says so and only `Esc` works (`workflow.md` § While a
Check Runs, #658).

With `?` pressed, the full help replaces the compact bar (state: Merged).
After the actions it lists the scroll keys (§ Interaction, #471), which
the compact bar leaves out: it is not cut to the screen width.

```text
│ ENTER        Open Review                   v            View                               │
│ ^PgDn/^PgUp  Tabs                          Esc          Back                               │
│ f            Fetch                         ↑/↓ k/j      Scroll line                        │
│ m            Merge — nothing to merge      ←/→ h/l      Scroll sideways                    │
│ b            Build                         PgUp/PgDn    Scroll page                        │
│ c            Confirm — requires Built      Home/End     Top/Bottom                         │
│ p            Publish — requires Confirmed  ?            Close help                         │
```

### 9. Loading and Error States

| Situation | Shown |
| --- | --- |
| Loading | The Nav Menu, `Loading <package>…` and `Esc Back` |
| The diff could not be loaded | The Nav Menu, `⚠` and the error, in the error style, and `Esc Back` |

In both, `Esc` goes back and the Nav Menu works (`1`, `2`, `4`, `5`,
`6`, `q`); no other key acts, `?` included, since the keys it lists act
on a loaded package (#597). A failed load is also written to the error
log (source `detail`), so `5` shows it; the screen shows the whole
error, so it has no pointer.

Going back to a Package Details that has not loaded (left while loading
or after a failed load) loads it again: App routes its load to the
active screen only, so a load that arrived while another screen showed
is gone. For a failed load this is a retry (#597).

Any other failed read does not fail the screen: it shows as `—` in its
field plus a warning row (§ 5). A failed review read makes the state
unknown (§ 3); Summary says `⚠ Could not read the review` (error style),
and Open Review
is unavailable (#404).

---

## Interaction

- `↑`/`↓` and `k`/`j` scroll the content pane one line (#471), `PgUp` /
  `PgDn` a page; `Home` and `End` jump to its top and bottom (`End` on
  Build Log also reloads the log). `Home` also goes back to the left
  edge. Only `PgUp`/`PgDn` reach the viewport's own key handling: it
  would also act on `f`, `b`, `d`, `u` and space, and the key of an
  unavailable action (`b` with Build disabled) reaches the scroll
  handling.
- `←`/`→` and `h`/`l` scroll the content pane sideways by half its
  width, as far as the longest line goes (#564), on every tab: lines
  longer than the pane are cut at its edge until scrolled. Switching tab
  goes back to the left edge; a reload (`End` on Build Log, a finished
  operation) keeps the position. Tabs in the build log show as four
  spaces. `v` shows the whole content in the pager (#488).
- `Esc` goes back to the previous screen. While the full help is open,
  `Esc` closes the help instead.
- `Enter` opens the Review screen for this package.
- Operations keep running while you navigate.

---

## Design Notes

### Action Bar Convention

This section is the single definition of the action bar for **every
screen**: Dashboard, Package Details, Review and Repository Status
(#333). Every screen but the Dashboard lists `Esc Back`: a Nav Menu jump
goes into the back history (#533).

It replaces the earlier "dimmed with inline `(requires …)` reason"
convention and its Dashboard Exception: with more actions per screen
(Confirm and Publish on Package Details, #340) inline reasons no longer
fit on one line, and the Dashboard already omitted them.

**Compact bar (default).** One line at the bottom of the screen:

- Every action relevant to the screen is listed, regardless of state, as
  key + short label (`b Build`), in a fixed order per screen. A letter
  key is shown lowercase and works in either case (#536). The bar's
  layout therefore does not shift as the state changes — on the
  Dashboard, as the cursor moves between rows.
- Available actions render normally; unavailable actions render dimmed,
  **with no reason text**.
- The bar ends with `? more`, except on Help, which has no full help:
  its bar is `Esc Back` alone (#533).
- The bar must fit on one line at the minimum screen width. If a screen's
  bar does not, its labels are shortened; the bar is never wrapped and
  never truncated.

**Full help (`?`).** Pressing `?` replaces the compact bar with the full
help, in place, below the screen's content:

- Every action, in columns: key, label, and — for an unavailable action —
  its prerequisite (`Merge — requires Approved`).
- `?` or `Esc` closes it. While it is open, `Esc` closes the help rather
  than navigating back.
- Its height is part of the screen's single layout (`developer-guide.md`
  § Single source of truth for section layout): the content area shrinks
  while it is open; nothing overflows or is pushed off screen.

**Prerequisite text.** Each action's prerequisite is written once and
shared by every screen. It states the rule in `workflow.md` § Action
Availability, in its terms:

| Action | Prerequisite text |
| --- | --- |
| Run Analyzers / Approve / Reject | requires a Pending review |
| Merge | requires Approved |
| Build | requires Merged or later |
| Confirm | requires Built |
| Publish | requires Confirmed |

An action that is unavailable for a reason the lifecycle does not express
(e.g. no package selected) uses a short specific reason instead.

**Unchanged rules.**

- Pressing a dimmed action's key is a no-op (or optionally surfaces a
  one-line status message restating the prerequisite).
- Dimmed actions are **not focusable** — keyboard navigation skips them.
- An open modal owns every key: `?` does nothing while a modal is open.
- `?` is handled like the screen's other action keys. If a screen ever
  gives a text-entry field exclusive focus outside a modal, `?` goes to
  the field instead.

The full action vocabulary stays visible at all times, and the full help
teaches the lifecycle rules from the UI itself.

### Implementation Note

`bubbles/help` omits disabled key bindings rather than dimming them, so
it cannot render the compact bar as specified. The bar is a shared
widget (`internal/widgets`) that may borrow `bubbles/help`'s short/full
layout but renders availability itself. Screens supply the action list
and each action's availability; they do not format the bar.
