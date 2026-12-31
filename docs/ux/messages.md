# Messages: Where They Are Shown

How aur-curator tells the user something: the places on screen, and
which message goes where. Each screen's own doc shows the texts
(`tui-dashboard-wireframe.md` § 7, `tui-package-details.md`,
`tui-review.md`); this doc gives the rules they follow (#515).

> Status: as built. Proposed in #515; its follow-ups brought the code
> into line: #582 (every failure is seen, P2; a running Confirm has its
> verb), #580 (the status bar, no toast for operation results, the
> toast's look), #581 (one row, P3; named once, P4; a Build failure's
> text), #583 (two looks, P5; the banner's kind capitalised), #585 (no
> `Error:` line). #584 (Back clears the toast) was closed wontfix: Back
> keeps it (P6). #590 opens the logs from the Nav Menu, and the pointers
> name its entry.

## 1. The Places

```text
Package change approved                          ← 1 toast row
aur-curator v1.12.0   Workspace: …   Last Refresh: 14:24
Packages › yay
┌──────────────────────────────────────────────┐
│ ⚠ Build failed: …                            │ ← 2 the screen
│ …                                            │
└──────────────────────────────────────────────┘
┌ Operations ──────────────────────────────────┐
│   Fetch     — [yay] fetch succeeded          │ ← 3 operation lanes
│   Analyze                                    │
│   Build     — [fd] build failed: …           │
│   Publish                                    │
└──────────────────────────────────────────────┘
2 queued  |  ⚠ 1 package not loaded: x (see the error log, menu 5) ← 4 status bar
```

1. **Toast row** — the first line, above the header, on every screen. One
   short message at a time, for a few seconds, the whole row in a
   background colour of its own.
2. **The screen** — what the current screen draws, inside its box: a
   banner line, a line where some content would be, or the whole body
   when the screen cannot show anything.
3. **Operation lanes** — the Operations panel, on every screen: one line
   per lane (Fetch, Analyze, Build, Publish), each showing the last
   operation on that lane.
4. **Status bar** — the last line, on every screen: the queue length,
   `Checking the AUR…` while the AUR check runs, and problems that hold
   on every screen; `Idle` when nothing is running or queued, no check is
   running and nothing is wrong. While only an operation runs it is
   empty: the lane shows the operation (#580).
5. **Modals** — a box over the screen that waits for an answer.
6. **The logs** — off screen: the error log (`<rootPath>/.aur-curator/aur-curator.log`, #601),
   the build log, the activity log. Not a place the user looks at
   unprompted, so a message on screen says when there is more there.
   The Nav Menu opens the error log (`5`: the WARN and ERROR records)
   and the activity log (`6`: everything that happened, failures
   included, #666) in the pager, newest first (#590, #611); the build log is Package Details' Build Log tab.

## 2. What Goes Where

| The message is about | Place | Example |
| --- | --- | --- |
| something the user just did: an acknowledgement, nothing to act on | toast row | `2 items ahead of you in queue`, `Package change approved` |
| background work: an operation running, succeeded, failed, cancelled, and what it found | its operation lane | `[yay] fetch: up to date`, `[yay] merge failed: master has 1 local commit(s) not in …` |
| a problem that holds on every screen until something changes | status bar | `⚠ 1 package not loaded: x (see the error log, menu 5)` |
| the AUR check running: background work with no lane | status bar | `Checking the AUR…` |
| something this screen could not read or show | the screen, where it would be | `⚠ Could not load the build log: …` |
| this screen cannot show anything | the screen, the whole body, with how to recover | `Error loading packages: <error>` (`r` retries) |
| a check that must end before a question can be asked | modal notice, after 200 ms; `Esc` cancels (`workflow.md` § While a Check Runs, #658) | `Checking yay before the build…` |
| a question that must be answered before going on | modal | `This build includes 2 local commit(s) not on upstream. Build anyway?` |

### Principles

- **P1. One message, one place.** A message is shown in the place for its
  kind and nowhere else. The one exception: an operation that failed on
  the package the screen shows also gets a banner on Package Details and
  Review, because the lane is overwritten by the next operation on it
  and the banner stays until the package's next success.
- **P2. Every failure is seen.** A failure reaches a place on screen, the
  error log, or both; never only the trace log ("Silence about failure
  is not acceptable"). A failed read the error log already has, seen
  again by a later load, is on screen again and in the debug log (#607).
- **P3. One line.** Every message fits one line. One that is too long is cut
  with `…`; it never wraps and never moves the screen. The whole text is
  in a log, and the message says which (`see the error log, menu 5`,
  `see the Build Log`): that pointer is never cut, the text before it
  is. In the TUI the error log's pointer names its Nav Menu entry (#590);
  the CLI has no menu. A Build
  failure's makepkg line is cut first, then its hints (#581). Newlines in
  a message become spaces. A git failure's reason is git's stderr, or the
  command and its exit when it wrote none (`fatal: …`, `git merge-base:
  exit status 128`, #607); the error log has the whole chain.
- **P4. Say it once.** A message names its package and its action once:
  `[yay] merge failed: <reason>`, never `[yay] merge: merge yay: …`. The
  place adds them (the lane `[<pkg>] <kind> failed:`, the banner `⚠
  <Kind> failed:`, its kind capitalised, #583); the reason below names
  neither (#581). The CLI keeps
  its own wording.
- **P5. The look says how serious it is:**

  | Kind | Look |
  | --- | --- |
  | failed, cannot | `⚠` and the error style (red, bold) |
  | worth a look, not a failure | `⚠` and the caution style (amber, bold) |
  | information | plain or dimmed, no `⚠` |

  A problem in a table cell (the Dashboard's `MEDIUM`, a pending review,
  Review's severities) takes the same two looks, without `⚠`; no
  colour is set inline (#583).

  The toast is the whole row in one background colour, the same for
  every toast and used for nothing else, so it stands out from the
  header below it.
- **P6. A message lasts as long as it is true:**

  | Place | Clears |
  | --- | --- |
  | toast row | after 4 seconds (the startup notice 15), when a screen is opened (Enter, a Nav Menu jump), or when another toast replaces it. Back keeps it: a toast is short-lived, and Review's `Package change approved` is sent with its Back, so it must survive it (#584, wontfix) |
  | operation lane | when the next operation on that lane starts |
  | banner | when an operation on the package next succeeds, the screen is opened again, or another package is opened |
  | status bar | when the problem is gone; `Checking the AUR…` when the check's result arrives |
  | the screen's own lines | when the content next loads |
  | modal | when answered |
