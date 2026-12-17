# Messages: Where They Are Shown

How aur-curator tells the user something: the places on screen, and
which message goes where. Each screen's own doc shows the texts
(`tui-dashboard-wireframe.md` § 7, `tui-package-details.md`,
`tui-review.md`); this doc gives the rules they follow (#515).

> Status: proposed in #515. The places (§ 1) are as built; the rules
> (§ 2) are the design, and the code does not follow all of them yet.
> `docs/plans/515-message-display.md` § Current Bugs lists where it
> differs; each follow-up issue (#580, #581, #583–#585) brings its part of
> the code into line. #582 has: every failure is seen (P2), and a running
> Confirm has its verb.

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
2 queued  |  ⚠ 1 package not loaded (see the error log) ← 4 status bar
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
4. **Status bar** — the last line, on every screen: the queue length and
   problems that hold on every screen; `Idle` when nothing is running or
   queued and nothing is wrong.
5. **Modals** — a box over the screen that waits for an answer.
6. **The logs** — off screen: the error log (`<rootPath>/.aur-curator/errors.log`),
   the build log, the activity log. Not a place the user looks at
   unprompted, so a message on screen says when there is more there.

## 2. What Goes Where

| The message is about | Place | Example |
| --- | --- | --- |
| something the user just did: an acknowledgement, nothing to act on | toast row | `2 items ahead of you in queue`, `Package change approved` |
| background work: an operation running, succeeded, failed, cancelled, and what it found | its operation lane | `[yay] fetch: up to date`, `[yay] merge failed: master has 1 local commit(s) not in …` |
| a problem that holds on every screen until something changes | status bar | `⚠ 1 package not loaded (see the error log): x` |
| something this screen could not read or show | the screen, where it would be | `⚠ Could not load the build log: …` |
| this screen cannot show anything | the screen, the whole body, with how to recover | `Error loading packages: <error>` (`r` retries) |
| a question that must be answered before going on | modal | `This build includes 2 local commit(s) not on upstream. Build anyway?` |

### Principles

- **P1. One message, one place.** A message is shown in the place for its
  kind and nowhere else. The one exception: an operation that failed on
  the package the screen shows also gets a banner on Package Details and
  Review, because the lane is overwritten by the next operation on it
  and the banner stays until the package's next success.
- **P2. Every failure is seen.** A failure reaches a place on screen, the
  error log, or both; never only the trace log ("Silence about failure
  is not acceptable").
- **P3. One line.** Every message fits one line. One that is too long is cut
  at the end with `…`; it never wraps and never moves the screen. The
  whole text is in a log, and the message says which (`see the error
  log`, `see the Build Log`).
- **P4. Say it once.** A message names its package and its action once:
  `[yay] merge failed: <reason>`, never `[yay] merge: merge yay: …`.
- **P5. The look says how serious it is:**

  | Kind | Look |
  | --- | --- |
  | failed, cannot | `⚠` and the error style (red, bold) |
  | worth a look, not a failure | `⚠` and the caution style (amber, bold) |
  | information | plain or dimmed, no `⚠` |

  The toast is the whole row in one background colour, the same for
  every toast and used for nothing else, so it stands out from the
  header below it.
- **P6. A message lasts as long as it is true:**

  | Place | Clears |
  | --- | --- |
  | toast row | after 4 seconds (the startup notice 15), on any change of screen (Back too), or when another toast replaces it |
  | operation lane | when the next operation on that lane starts |
  | banner | when an operation on the package next succeeds, the screen is opened again, or another package is opened |
  | status bar | when the problem is gone |
  | the screen's own lines | when the content next loads |
  | modal | when answered |
