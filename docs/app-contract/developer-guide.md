# Developer Guide: aur-curator

> Last updated: 2026-11-10
> Status: Active
> Companion docs: `architecture.md`, `interfaces.md`, `domain.md`,
> `workflow.md`, `ui-overview.md`; repository root `DEVELOPMENT.md`
>
> How the application is put together: the composition root, the Bubble Tea
> application, persistence, the operations queue, and the implementation
> rules that came from real defects. `architecture.md` and `interfaces.md`
> state the principles and contracts; `DEVELOPMENT.md` has the code layout,
> make targets and workflow.
>
> This guide describes structure and rules and points at the code. It does
> not copy struct definitions: the code is authoritative, and copied
> listings were what made earlier versions of this guide go stale.

---

1. [Composition Root](#composition-root)
2. [Application Structure](#application-structure)
3. [Screens](#screens)
4. [Messages](#messages)
5. [Operations Queue](#operations-queue)
6. [Package Snapshots and Action Availability](#package-snapshots-and-action-availability)
7. [Persistence](#persistence)
8. [Implementation Conventions & Gotchas](#implementation-conventions--gotchas)
9. [Known Gaps](#known-gaps)

---

## Composition Root

The application is assembled in two places, and only there:

1. **`cmd/aur-curator/main.go`** loads the configuration, sets up logging,
   and builds the services every command needs: the Package Catalog, the
   Gitea forge and the Git provider. It then dispatches to a command.
2. **`internal/deps.NewDependencies`** builds everything else from the
   configuration and those two services, and returns them as one
   `deps.Dependencies` value. Every command that needs more than Git calls
   it, so the TUI and the CLI commands are wired identically.

No other package constructs a service. Screens, engines and stores receive
what they use through constructors.

### Startup order

```text
sandbox-exec | sandbox-probe             hidden first argument: the in-sandbox helper (§ Sandbox); no config, no lock
config.Load(path)                        WorkspaceConfig (plain function, no provider interface)
  → workspace lock                       every command and the TUI (#601: taken in main)
  → applog.Open(root, debug log)         rotate, then open (domain.md § Workspace → Logs); the debug
                                         log when --debug or AUR_CURATOR_DEBUG=1 (#510)
  → catalog.NewFilesystemCatalog(root)
  → git.NewGiteaForge(baseURL, org, token)
  → git.New(catalog, ExecRunner{}, forge)
  → command:
       TUI       NewDependencies → recover interrupted builds → create missing reviews (#547) → ui.NewApp → tea.Program
       import    provider.Import → NewDependencies → EnsureReview [→ RunAnalyzers]
       remove    NewDependencies → confirm → forge + stores + files
       check     NewDependencies → consistency checks (4: sandbox self-test)
       update    NewDependencies → AUR check → prompts → FetchAndReview
       outdated  review store → AUR check → print the stale packages
```

`main` takes `<rootPath>/.aur-curator/workspace.lock` for every command
before anything else touches the workspace: one running aur-curator per
workspace. The logs open after it, so a process the lock refuses never
rotates the running one's logs (#601).

### What `NewDependencies` builds

| Field | Value | Notes |
| --- | --- | --- |
| `Git` | the provider from `main.go` | interface `git.Provider` |
| `Catalog` | the catalog from `main.go` | interface `catalog.PackageCatalog` |
| `ReviewDB`, `BuildDB`, `ArtifactDB` | JSON stores under `<rootPath>/.aur-curator/` | interfaces declared in `internal/domain` |
| `Analyzers` | `analyzer.New()` | no analyzer settings |
| `Policy` | `policy.NewEngine(domain.PolicyConfig{}, policy.WithUnmappedHook(…))` | no user overrides are loaded yet; the hook writes an unmapped finding category to the error log (#475) |
| `Reviews` | `*review.Engine` | concrete type |
| `Builder` | `build.NewMakepkgBuilder(build.SandboxPaths{…})`: `rootPath`, `repositoryPath`, the config file path (absolute), this binary (`os.Executable()`, symlinks resolved) and the home directory | always makepkg in the bubblewrap sandbox (§ Sandbox, #496); `config.Load` accepts no other `builderBackend` (#408). `main` passes the config file path, which nothing else in `deps` needs |
| `BuildEngine` | `*build.Engine` (builder, build and artifact stores, Git, paths) | concrete type; screens reach the stores through it too |
| `Repo` | `domain.PackageRepository{Location: repositoryPath}` | |
| `Publisher` | `publish.NewPublisher(...)` | |
| `AUR` | `*aurinfo.Client` | AUR RPC version checks |
| `SandboxPaths` | the `build.SandboxPaths` the `Builder` was made from | `check` 4 runs `build.CheckSandbox` with them, so it tests the sandbox a build gets (#496) |
| `Keyring` | `pgpkeys.GnuPG{}` | interface `pgpkeys.Keyring`: the user's own GnuPG, which Package Details and Review ask about a PKGBUILD's keys (#650) |
| `Config` | the whole `WorkspaceConfig` | read by App and screens (paths, `AutoMerge`) |

### Principles

- **Constructor injection.** A constructor returns a fully usable value;
  no setters after construction.
- **Consumers define interfaces.** `internal/git` declares `Runner` and
  `Forge`; the store interfaces live in `internal/domain` beside the
  structs they persist.
- **Singleton services, transient records.** Services are built once per
  process. Reviews, builds, findings and artifacts are created as needed.
- **No global state** other than the logging sinks (`trace`, `debug`),
  which are set once in `main.go`.
- **Adding a subsystem** means constructing it in one of the two places
  above and passing it to whatever uses it — never constructing it inside
  another service.

---

## Application Structure

The TUI is one Bubble Tea model, `ui.App` (`internal/ui/app.go`). It owns
navigation, the operations queue and the chrome around the screens: toast,
header, Operations Panel and Status Bar. Each screen is a
sub-model in `internal/ui/screens` that renders only its own area. **Only
App changes the active screen; no screen reads or writes another screen's
state.**

### `Update`

`App.Update` calls `update`, then `syncScreenSize`, which re-forwards the
content-area size to every screen whenever it changed. Chrome changes (a
toast appearing, the panel growing) therefore resize every screen through
one path. `update` is a dispatcher over one handler per stage, in this
order (#529); a handler that returns `done` stops the message there,
and otherwise the message goes on with the `App` the handler returned
(the handler may have changed it):

1. **Window size and keys App owns** (`handleKeys`). `WindowSizeMsg`
   resizes App and every screen. While the quit-confirm modal is open it
   gets every key. `Ctrl+C` / `Ctrl+Q` quit (through the same guard as
   below). `Ctrl+T` cancels the active operation and stops there; if none
   is running it drops the pending ones and, like every other key, goes
   on to the active screen (step 7).
2. **Navigation** (`handleNavigation`): `NavigateMsg`, `BackMsg`,
   `ReviewDecisionBackMsg`, `QuitRequestedMsg`.
3. **Toast** (`handleToasts`): `ToastMsg`, `ToolDoneMsg`,
   `OpenErrorLogMsg` and `OpenActivityLogMsg` (Nav Menu `5` and `6`:
   `screens.OpenLog`, #590), the startup notice, toast expiry. (`ErrorMsg` and the `Error:` line under the
   toast were removed in #585: nothing sent it.)
4. **Snapshot loads** (`handleSnapshots`): `SnapshotWantedMsg` and
   `SnapshotLoadedMsg` (§ Who Loads, and When; § Where the Check
   Happens).
5. **Operation results** (`handleOperationResult`;
   `OperationCompleted/Failed/CancelledMsg`): finish
   the active operation, update its lane, start the next one. No toast:
   the lane shows the result (#580).
   `DecisionSavedMsg` frees the decision slot (§ Review Decisions); a
   `DecisionRefusedMsg` is not a result and leaves it alone (#554).
   Not returned early: the message also continues to step 7.
6. **Operation requests** (`handleRequest`; `*RequestedMsg`): enqueue
   and start if idle (see § Operations Queue), through one helper,
   `enqueueRequest`, for every kind. `DecisionRequestedMsg` goes to
   `requestDecision` instead (§ Review Decisions).
7. **Delivery to screens** (`forward`):
   - operation results go to **every** screen, so each can refresh
     whichever screen is active;
   - `PackagesLoadedMsg` and `AURUpdateMsg` always go to the Dashboard,
     even when another screen is active (#286); an accepted
     `SnapshotLoadedMsg` goes to the Dashboard, Package Details and the
     Review screen from stage 4 (#404);
   - `DecisionSavedMsg` always goes to the Review screen, which made the
     decision (#545), and to the Dashboard and Package Details, which
     reload the package after a decision on it (#404);
   - `DecisionRefusedMsg` goes to the Review screen only: nothing was
     written, so there is nothing to reload (#554);
   - everything else goes to the active screen only.

### Navigation

- `NavigateMsg` pushes the current screen onto `history` and switches;
  a target that is the current screen pushes nothing. From the Nav Menu
  (`FromMenu: true`, digit keys) a target already in `history` is gone
  back to instead: `history` is cut there, so `Esc` walks back through
  menu jumps without visiting a screen twice (#533). Consequences:
  - `[1]` always empties `history`: the Dashboard is always its first
    entry;
  - `history` holds each screen at most once;
  - `history` holds screens, not packages. That is enough because the
    only drill-down is Dashboard → Package Details → Review, and a jump
    to another package goes through the Dashboard, which cuts both: they
    are in `history` only for the package the App's screens hold.

  Opening a screen (`handleNavigate`: Enter, a Nav Menu jump) clears the
  toast; Back (`handleBack`) keeps the toast, so Review's
  `Package change approved`, sent with its Back, shows on the screen it
  returns to (#584, wontfix; `messages.md` P6). The header's breadcrumb
  shows `history` and the current screen (#533).
- `BackMsg` pops `history`. `Changed: true` means the screen being left
  changed something: Package Details reloads, and the Dashboard reloads that
  package's row. Package Details also reloads when it has not loaded
  (`Loaded()` false: left while loading, or its load failed): its load
  messages reach the active screen only, so one that arrived while
  another screen showed is lost (#597).
- `ReviewDecisionBackMsg` is the Review screen's Back after Approve/Reject.
  It is handled as a `BackMsg`; the Dashboard reloads the package's
  snapshot, as after any decision (#404).
- **Quit** always goes through `requestQuit`: it quits at once if no
  operation is running, otherwise it asks first (#179). Screens emit
  `QuitRequestedMsg` and never return `tea.Quit` themselves (#300).
- The Review screen is created on first navigation to a package and reused
  (with `Refresh`) when the same package is opened again.

### `View`

Top to bottom: a reserved toast line, the header,
the active screen's body, the Operations Panel and the Status Bar. The body
is cut to the rows left for it, so a screen that renders too tall can never
push the header or toast off the top (#329).

Every message is one row (`messages.md` P3, #581): the toast, the
Operations Panel's lanes, the Status Bar and the screens' banners and
warning rows go through `widgets.FitLine`, which cuts with `…` and keeps
a pointer such as `(see the error log, menu 5)`. A failed lane and a banner add
the package and the kind; the error under them names neither (P4).
`widgets.FailureReason` gives the text they show: an error with a
`Reason()` gives its own short form (makepkg's, `domain.md` § Build;
git's, its stderr, or the command and its exit when it wrote none,
#607), any other its whole text on one line. The error log always gets
the whole error (`err`), and its `cause`.

---

## Screens

Screen IDs are `msgs.Screen` (`internal/ui/msgs/msgs.go`):

```text
Dashboard ([1])
 ├── Package Details        tabs: Summary · Commits · Build Log · Artifacts
 │     └── Review           (Enter; a separate screen, not a tab)
 ├── Repository Status ([2])
 └── Settings ([3])         stub: the menu key does nothing yet
```

| Screen | File | Notes |
| --- | --- | --- |
| Dashboard | `screens/dashboard.go` | Summary cards filter the package list (`^PgDn`/`^PgUp`), `^O` sorts. Row actions: Fetch, Merge, Build, Confirm, Publish, Refresh. |
| Package Details | `screens/detail.go` | Tabs switch with `^PgDn`/`^PgUp` (or `^→`/`^←`). Same actions as the Dashboard for one package; `End` on Build Log reloads the log and follows it. |
| Review | `screens/review_screen.go` and siblings | Diff tabs, Findings, Run Analyzers, Approve/Reject modals (`tui-review.md`). |
| Repository Status | `screens/repostatus.go` | Read-only view of the local pacman repository. |

The Nav Menu (`1` Packages, `2` Repository, `3` Settings, `4` Help, `5`
Error Log, `6` Activity Log, `q` Quit) appears on every screen except
Review, which is a focused task that ends in a decision and is left with
`Esc`. `4`, `5` and `6` open a text in the pager, not a screen, so they go
into no history (#590, #661).

`4` opens the guide (`internal/help/help.md`): the screen sends
`OpenGuideMsg`, and the App, which has the terminal's width, returns
`screens.OpenGuide`. `aur-curator --help=full` opens the same text
(`help.ForPager`) when its output is a terminal, and prints it plain when it
is not (`cmd/aur-curator/guide.go`). The guide is aur-curator's own text, so
it keeps its colours in the pager; every other text the pager gets is plain
(`tui-review.md` § Your Own Tools). `internal/pager` makes the command for
all of them.

For a log the screen sends `OpenErrorLogMsg` or
`OpenActivityLogMsg`, and the App, which has the paths, returns
`screens.OpenLog` with the view (`logview.Errors` for `5`,
`logview.Activity` for `6`, #611). That command reads `aur-curator.log`
and its rotated copies, has `internal/logview` turn them into the view's
text (`tui-dashboard-wireframe.md` § 1: the records of its levels,
newest first, one line each, every value Go-quoted, then
`sanitize.Escape`), and writes that to a private temp file named
`….log` and opens it, as `v` does (`tui-review.md` § Your Own Tools). A
view with no record is a toast, and no pager. `internal/logview` is
pure: bytes in, text out; the reading is `OpenLog`'s. The Build confirmation flow (local commits, dirty tree, rebuild,
`workflow.md`) is one shared component, `BuildGate`, used by both the
Dashboard and Package Details.

`BuildGate` and `ConfirmGate` share `gateWait` (`screens/gatewait.go`, #658):
the timer and the notice of a check that takes long (`workflow.md` § While a
Check Runs). A gate holds every key while its stage is a checking one,
whether or not the notice is shown. A gate's results reach the active screen
only, so a gate left waiting on another screen would hold that screen's keys
for good: `App.leaveScreen` resets the gates of the screen it leaves, on
every navigation and every Back.

---

## Messages

Kept as separate types so `Update` stays a flat switch (see § Distinct
message semantics get distinct types).

| Category | Types | Where |
| --- | --- | --- |
| Navigation | `NavigateMsg` (`To`, `Package`, `FromMenu`), `BackMsg` (`Changed`), `ReviewDecisionBackMsg`, `QuitRequestedMsg` | `internal/ui/msgs` |
| Operation requests | `FetchRequestedMsg`, `AnalyzeRequestedMsg`, `MergeRequestedMsg`, `BuildRequestedMsg`, `ConfirmRequestedMsg`, `PublishRequestedMsg` — each `{Pkg, TraceCtx}` | `internal/ui/msgs` |
| Operation results | `OperationCompletedMsg` (`Result`, optional `Review` / `Build`), `OperationFailedMsg` (`Kind`, `Err`), `OperationCancelledMsg` | `internal/ui/msgs` |
| App-level | `ToastMsg`, `AURUpdateMsg`, `ToolDoneMsg`, `OpenErrorLogMsg`, `OpenActivityLogMsg`; `clearToastMsg`, `startupNoticeMsg` | `msgs`; the last two in `internal/ui` |
| Decisions | `DecisionRequestedMsg` (`Pkg`, `ReviewID`, `Status`, …), `DecisionSavedMsg` (`Pkg`, `Review`, `Err`, `Event`), `DecisionRefusedMsg` (`Pkg`, `Err`, `Event`) (#545, #554, #582, § Review Decisions) | `internal/ui/msgs` |
| Snapshots | `SnapshotWantedMsg` (`Pkg`, `TraceCtx`), `SnapshotLoadedMsg` (`Pkg`, `Gen`, `Snapshot`) (#404, § Package Snapshots and Action Availability) | `internal/ui/msgs` |
| Screen data | `PackagesLoadedMsg` (routed by App to the Dashboard); `detailLoadedMsg`, `reviewLoadedMsg`, `buildLogLoadedMsg`, `artifactLoadedMsg`, `PackageSelectedMsg`, … | `internal/ui/screens`, beside the screen that uses them |

Every request and result carries a `TraceCtx`, so one operation's trace
lines share an ID from key press to completion.

**Approve and Reject are not operations.** Nothing is queued: the Review
screen sends `DecisionRequestedMsg`, and the App saves it (§ Review
Decisions). When the result arrives, the screen goes back with
`ReviewDecisionBackMsg`. With `autoMerge` on, Merge follows a successful
Approve automatically.

**The Review screen shows what is stored (#399).** Analyze, Approve and
Reject carry the ID of the review on screen, and the Review Engine refuses
them with `*review.ReviewChangedError` when the stored review has another
ID. The screen never takes a review from an operation's `Result`: after
any completed or failed operation for its package it reloads review and
diff through `loadReviewCmd` (without setting `loading`). A reload that
brings a different review shows a "replaced" toast; a refusal keeps the
screen open and shows the opFailure banner instead of going back. The
reload only lands while Review is the active screen — App routes
`reviewLoadedMsg` to the active screen only — which is enough, because
opening Review always reloads (`Init`).

---

## Operations Queue

`internal/ui/ops.go`. All work that runs git, makepkg or the publisher
goes through one strict FIFO with **one active operation at a time**; there
are no concurrent builds.

| Kind | Panel lane | What `executeOperation` runs (`app.go`) |
| --- | --- | --- |
| `OpFetch` | Fetch | `review.FetchAndReview`, under one 60-second timeout (#409): fetch; if the stored review is not for `upstream/master`, start a new Review (#405) |
| `OpMerge` | Fetch | requires an Approved review; `Git.Merge(review.UpstreamCommit)` |
| `OpAnalyze` | Analyze | `RunAnalyzers` on the review the screen showed (`Operation.ReviewID`); no fetch, no new review (#399) |
| `OpBuild` | Build | requires Approved and the reviewed commit merged (`Git.IsMerged`, #406); `BuildEngine.RunBuild` |
| `OpConfirm` | Publish | requires a successful, unconfirmed last success built from local HEAD; sets `Confirmed` |
| `OpPublish` | Publish | requires a confirmed last success built from local HEAD; `Publisher.Publish`, sets `Published` |

**One operation per package.** `Operation.ID` is the package name, and
`Enqueue` refuses an ID already pending or active ("Already queued"), so a
package can never have two operations queued, of any kind. When a request
is queued behind others, a toast shows how many are ahead.

### Flow

1. A `*RequestedMsg` reaches `App.update`, which wraps its `TraceCtx` with
   `context.WithCancel` and calls `ops.Enqueue`.
2. `drainQueueCmd` dequeues the head **synchronously, on the App value
   being returned** (see § Value-receiver discipline), marks its lane
   started, and returns `executeOperation(op)` as a `tea.Cmd`. That Cmd
   only does I/O; it never touches queue state.
3. The Cmd returns a Completed, Failed or Cancelled message. App clears the
   active operation, updates the lane (Failed also writes the error log;
   Cancelled writes the debug log only, #609), then calls `drainQueueCmd` again.
4. `Ctrl+T` calls the active operation's cancel function; the operation
   returns `OperationCancelledMsg` — Fetch, Analyze, Merge and Build map an
   error matching `context.Canceled` to it, not to `OperationFailedMsg`
   (#417). A cancel that no longer matches the active operation is ignored
   (#335).

### Review Decisions

Approve and Reject are not operations, but they write the review, so the
App runs them too, under one rule: one writer per package (#545,
`workflow.md` note 16). `internal/ui/decisions.go`:

- The Review screen sends `msgs.DecisionRequestedMsg` (with the ID of the
  review it shows, note 15) and handles `msgs.DecisionSavedMsg`, as it
  handled its own save before.
- `requestDecision` refuses a second decision while one is held or being
  saved (`decisionSlot.busy`), with a `DecisionRefusedMsg`. The refusal
  leaves the slot as it is: it never reaches `onDecisionSaved`, and the
  Review screen handles it as it handles a failed save (#554). A
  decision `RecordDecision` refuses because the review changed (#399)
  is different: that save started, so it ends with `DecisionSavedMsg`.
  Every save that fails, refused or not, is written to the error log by
  `recordDecisionCmd` (a failure is not activity, #609); the Review screen stays open
  and shows it as its banner (#582). A `DecisionRefusedMsg` is shown the
  same way but not logged: nothing failed.
  `requestDecision` holds a decision whose package has the
  active operation, and otherwise starts it.
- `drainQueueCmd` checks two things first: a held decision whose package
  is now free starts before any operation, and no operation starts while
  a decision is being saved. Every place that finishes an operation
  already calls it, so nothing else changes.
- `onDecisionSaved` frees the slot and drains the queue, or quits if a
  quit was waiting for the save.

The places where a writer starts and ends are exactly four:
`drainQueueCmd`, the three operation result handlers, `startDecision` and
`onDecisionSaved`.

### Panel

The Operations Panel shows four fixed lanes (Fetch, Analyze, Build,
Publish), each with a status (idle, running, completed, failed, cancelled),
its last package and its last log line. Lane state is a read-side view of
the one queue: queue depth is computed from `pending` on every read, never
stored. The Status Bar shows the pending count, not the active
operation, which its lane shows (#580).

---

## Package Snapshots and Action Availability

Which actions a package offers is decided in one place, and every
screen asks that place (#404). The answer comes from three pieces,
each feeding the next:

```text
pkgstate.Load (I/O, in a tea.Cmd)  →  Snapshot  →  lifecycle.DeriveState (pure)  →  state
                                            └────→  pkgstate.Actions (pure)  →  each action: enabled, or disabled with a reason
```

A screen shows a package and enables its keys from the same snapshot,
so the two can't disagree. `workflow.md` § State Transitions and Action
Availability is the rule; `internal/pkgstate` is its only
implementation.

### The Snapshot

`pkgstate.Load(ctx, sources, pkg)` reads everything the screens need
about one package into a `pkgstate.Snapshot`, each read with its error
beside its value. `sources` is the narrow set of `internal/deps`
interfaces it uses. It only reads: it never creates or changes anything
(#547).

| Read | From | Used for |
| --- | --- | --- |
| Review | `ReviewStore` (not found: no review, not an error) | the state; Open Review; the Review screen |
| Merge check | `Git.IsMerged(review.UpstreamCommit)` | the state (Approved or merged) |
| master HEAD | `Git.LocalHeadCommit` | the state (which build counts) |
| Last success | `BuildStore.GetLastSuccess` (not found: none) | the state (Built, Confirmed, Published) |
| Latest attempt | `BuildStore.Get` (not found: none) | build status, the Failed card |
| State versions | `aurinfo.VersionAt`, at the review's commits or HEAD | the State column's versions (display only) |
| Commits behind, local commits | `Git.CommitsBehind`, `Git.LocalOnlyCommits` | the Local column, warning rows |

Each git read runs under its own `git.GitTimeout`. The screens' other
reads stay with them: Package Details' diff, status and metadata (in
`loadDetailCmd`), and the Review screen's diff of the review's stored
range (#387) and, after a refused decision, the upstream version
(#399). They decide no state and no action.

### State and Unknown

`Snapshot.State()` returns the lifecycle state from
`lifecycle.DeriveState`, which is unchanged (`domain.md` § Package →
Lifecycle), when every read the derivation uses succeeded. Which reads
it uses depends on the review:

| Review | Reads that decide the state |
| --- | --- |
| none, Pending or Rejected | the review |
| Approved | the review, the merge check |
| Approved and merged | the review, the merge check, master HEAD, the last success |

**A failed read is never a fact.** If one of those reads failed, the
state is *unknown*, with the failed read as its reason ("could not read
the review", "could not check merge state", "could not read master
HEAD", "could not read the last build"). Unknown is a display, not a
lifecycle state, and nothing is stored. A read the state does not use
(HEAD with a Pending review, say) does not make it unknown. A failed
read is written to the error log when a load first sees it for the
package and again when it changes: the App keeps each package's last
logged failure (in memory, per process), a load with the same failure
writes it to the debug log only, and a clean load clears it (#607). It
is on screen on every load (below).

### Availability

`pkgstate.Actions(snapshot)` gives Merge, Build, Confirm, Publish and
Open Review, each enabled or disabled with a reason code: `workflow.md`
§ Dashboard / Package Details written as code. With the state unknown,
the four lifecycle actions are disabled with the unknown reason. Open
Review needs a readable review. `pkgstate.ReviewActions(review)` gives
Analyze, Approve and Reject (`workflow.md` § Review). Both are pure and
table-tested against `workflow.md`, every unknown case included.

The reason codes become text in `screens/actiontext.go`, with the other
action-bar wording. The Dashboard's Next column comes from the same
mapping (`Availability.Next`, its text in `nextText`), so it never names
an action that is not available; `TestNextIsAvailable` checks that for
every combination of review, merge, build and failed read.

A screen adds only conditions that are its own, not the package's:
- the Dashboard needs a selected row;
- the Review screen waits while its review loads, while its Analyze
  runs (#551), and while its decision is saved (#545).

Unavailable actions stay visible and dimmed: with a short reason on
Package Details (`(requires …)`), without it on the Dashboard, and in
the full help on both (`tui-package-details.md` § Action Bar).

### Who Loads, and When

The App starts every snapshot load. A screen asks with
`msgs.SnapshotWantedMsg{Pkg}`, and the result, `msgs.SnapshotLoadedMsg`,
goes to the Dashboard, Package Details and the Review screen, each of
which takes its own package.

| Screen | Asks for a snapshot |
| --- | --- |
| Dashboard | every package at startup and on Refresh (`r`); one package after any operation result for it (completed, failed or cancelled) and after a review decision on it |
| Package Details | its package on arrival, and after any result or decision for it |
| Review screen | its package on arrival, and after any result for it |

There is no partial update: a reload replaces the whole snapshot.
While a writer for the package is in progress, the App does not load it
(§ Generations): it hands the screens the package's last accepted
snapshot, if it has one, and loads the package when the writer ends. So
Package Details opened during a Build shows the package as it was before
the Build, as the Dashboard does. Arriving at the Dashboard does not
reload. Only one aur-curator can
change the workspace (the workspace lock), so the only changes made
outside the app are local commits in a package's clone; Refresh picks
them up, and the operations' guards and the Build confirmation flow
check them live.

### Generations

A load runs in a `tea.Cmd`, alongside the operations queue and review
decisions. Every write starts and ends in `App.Update` (§ Review
Decisions), so the App needs no locks to keep a snapshot consistent;
it uses one number per package, its *generation*
(`internal/ui/generations.go`):

- A writer is in progress for a package from the moment the App starts
  it (the operation becomes the active one, or the decision's save
  begins) until the App handles its result. A queued operation is not
  yet a writer.
- **When a writer starts, the App bumps its package's generation**, in
  `drainQueueCmd` (an operation becomes active) and in `startDecision`.
  That invalidates any load of the package already in flight.
- **No load starts while a writer for its package is in progress.** The
  package is marked wanted instead. When the writer's result is handled,
  the App first drains the queue (which may start the package's next
  writer, such as a held decision), and only then reloads the package,
  or marks it wanted again if a new writer has just started.
- A load's `tea.Cmd` records the generation when it is created, copies
  everything else it needs (package name, dependencies, trace context),
  and never reads the model. Its result carries the generation.
- **The App checks the generation when the result arrives**, before any
  screen sees it (§ Where the Check Happens).

A reload after an operation keeps that operation's trace, never its
cancel: after `^T` the operation's context is cancelled, and git reads
under it fail (#648).

A dropped load is not retried: the writer that caused it reloads the
package when it ends. Some drops are unnecessary, since a load may have
finished its reads before the writer started, its result merely arriving
later. The App can't tell, so it drops whatever might have overlapped,
never accepts it.

So every snapshot a screen accepts is the package's state at an instant
when no aur-curator writer was changing it. Changes made outside the
app are not covered; Refresh shows them. An accepted snapshot stays on
screen while a later writer runs: the queue refuses a second operation
for the package, the operations' guards check live, and the writer's end
reloads the package.

#### Why the Bump Is at the Writer's Start

In a database with transactions, a writer's changes are invisible until
it commits, so a version number bumped at commit would be enough. Here
there are no transactions: the stores and git are separate files and
refs, and a writer is a sequence of writes, each visible the moment it
happens. Fetch moves `upstream/master` and then saves a new review;
Build writes a Running record, and later the result and the last
success; Merge fast-forwards `master` and then pushes. Each single write
is atomic (git updates a ref with a lock file and a rename; the stores
since #546), so a single read never sees a torn file. But nothing makes
a writer's writes appear together, and a load is itself several reads
in a row. A load overlapping a writer can therefore see some of its
writes and not others, for example the new review beside the old
`upstream/master`: each read is right, but together they describe a
moment that never existed.

So the whole span of a writer counts as dirty. The bump at its start
rejects any load already in flight when it began, and no load starts
during it. A bump at its end, as at a commit, would accept a load that
began just before a Merge and finished during it. The App acts as the
transaction manager the stores lack: it is the only part that knows when
each writer starts and ends, since both happen in `Update`.

#### Where the Check Happens

The collision is detected in one place: `App.Update`, when a
`msgs.SnapshotLoadedMsg` arrives, before the snapshot is forwarded.

```go
case msgs.SnapshotLoadedMsg:
	if !a.gens.Accept(msg.Pkg, msg.Gen) {
		return a, nil // a writer started since this load began: dropped
	}
	// forwarded to the Dashboard, Package Details and the Review screen,
	// which derive the state and enable or disable the actions from it
```

- **Screens never see a rejected snapshot.** Only accepted ones are
  forwarded, so every state shown and every action enabled or disabled
  comes from a snapshot that passed the check.
- **Nothing can slip in between.** `Update` is single-threaded and
  writers start only inside it, so no writer can start between `Accept`
  returning true and the screens updating from that snapshot: both
  happen in the same `Update` call. That call is the "commit".
- **The load itself checks nothing.** Its `tea.Cmd` only reads and
  returns the generation it recorded; deciding is the App's job.

#### Worked Example: Approve With AutoMerge

`g` is `yay`'s generation.

| # | What happens | `g` |
| --- | --- | --- |
| 1 | You approve `yay`; `startDecision` (a writer starts) | 3 → 4 |
| 2 | `DecisionSavedMsg` (it ends); `yay` is reloaded: load A starts, recording 4 | 4 |
| 3 | The Review screen's AutoMerge queues Merge; `drainQueueCmd` starts it (a writer starts) | 4 → 5 |
| 4 | Load A's result arrives with 4: **dropped**. It may have read `master` mid-merge | 5 |
| 5 | Merge's result (it ends); `yay` is reloaded: load B starts, recording 5 | 5 |
| 6 | Load B's result arrives with 5: accepted and forwarded; the screens show Merged | 5 |

### How Unknown Looks

| Screen | Shows |
| --- | --- |
| Dashboard | `⚠ unknown` in State, `—` in Next; counted in the Packages card only (`tui-dashboard-wireframe.md` § State) |
| Package Details | `Lifecycle: unknown` in the header, and the failed read as a warning row (`tui-package-details.md` § 3, § 5) |
| Review screen | a failed review read is the screen's error, with `Esc Back`, as before |

Fetch, Refresh and navigation stay available, so a failure that
clears (a git timeout, say) clears on the next reload.

A failed read the state does not depend on is shown too, so no failure
is only in the error log: the Dashboard marks the row's State with `⚠`
(`⚠ Review Pending`), Package Details has its warning row, and the status
bar names every package whose last accepted snapshot has a failed read
(`Snapshot.Failures`), as it names skipped packages (#513). A package
whose clone cannot be read is listed, not skipped: only a clone that was
read and lacks a remote is (`tui-dashboard-wireframe.md` § 4).

---

## Persistence

aur-curator persists only what cannot be derived (`architecture.md`
§ Store Only Irreducible State): review decisions, build history and
build artifacts. Diffs, commit history, merge status and lifecycle state
are always computed live — from Git, or by `lifecycle.DeriveState` from
the stored records — and never written to a store.

### Stores

There are three store interfaces, each with one JSON implementation:

| Interface | Declared in | Persists | Implementation |
| --- | --- | --- | --- |
| `ReviewStore` | `internal/domain/review.go` | the current `Review` per package (decision, notes, findings, frozen `RiskAssessment`) | `internal/store/json/review_store.go` |
| `BuildStore` | `internal/domain/build.go` | `Build` records: the latest attempt and the last success (status, times, log location, reviewed commit, confirmation, publication) | `internal/store/json/build_store.go` |
| `ArtifactStore` | `internal/domain/artifact.go` | `Artifact` records (filename, version, architecture, checksum, size) | `internal/store/json/artifact_store.go` |

Stores are storage only. They never query Git, never derive or validate
state, and never compute a review's or package's status: that belongs to
Review Engine and `internal/lifecycle`. Every store is reached through its
interface, so screens and engines can be tested with fakes.

### Interface placement

All three store interfaces are declared in `internal/domain`, next to the
structs they persist (`domain.md`). `internal/domain` holds no
logic, but an interface declaration is not logic, and keeping the contract
beside its struct means the domain package defines both the shape of a
record and how it may be stored. `ArtifactStore` was moved there from
`internal/store` in #394. New store interfaces belong in `internal/domain`.

### Backend

The only backend is JSON files under a single workspace-level root,
`<rootPath>/.aur-curator/`, never inside a package's own Git repository:

```text
.aur-curator/
├── packages/<package>/
│   ├── review.json          ReviewStore: the current Review
│   ├── build.json           BuildStore: the latest Build attempt
│   └── last-success.json    BuildStore: the latest successful Build
├── artifacts/<artifact-id>/
│   └── artifact.json        ArtifactStore: one Artifact record
├── builds/<build-id>/
│   ├── build.log            build output log
│   ├── work/                disposable build checkout (see git-command-walkthrough.md)
│   └── *.pkg.tar.zst        built package files
├── importing/<package>/     an Import in progress; moved to <rootPath>/<package> when complete (#629)
├── removing/<package>/      the clone of a package whose removal has not finished (#630)
├── aur-curator.log          always: the activity record (INFO) and the error log (WARN, ERROR), JSON lines
├── aur-curator.log.N.gz     rotated copies, N = 1 (newest) to 3
├── debug.log                when the debug log is on: every record, DEBUG included
├── debug.log.N.gz           rotated copies, N = 1 (newest) to 3
└── workspace.lock           one running aur-curator per workspace
```

The logs before #601 (`errors.log`, `activity.log`, `trace.log`) are left
in place; nothing writes or reads them.

Store records are keyed differently: reviews and builds by package name,
artifacts by artifact ID (found by package through `Artifact.PackageName`,
see below). Build output directories are keyed by build ID; only the
directories referenced by a package's latest attempt and last success are
kept.

Plain files are simple, human-inspectable and sufficient at the scale this
project targets (around a dozen packages). The interfaces exist so the
backend could change (e.g. to SQLite) without touching engines or the UI;
there is no plan to do so, and only one backend is ever active.

### Review: current, not historical

`ReviewStore` holds exactly one Review per package. Fetching a new
upstream commit replaces the stored Review — Pending or decided — with a
new Pending one, and the superseded review's notes, findings and rationale
are not kept (`domain.md` § Review Scope: Current, Not Historical). Git
history remains the record of what was reviewed and merged.

### FindingsStatus

Storage must distinguish three findings states, matching the Review screen
(`tui-review.md` § Tab Bar):

| FindingsStatus | Findings | Meaning |
| --- | --- | --- |
| `not_run` | nil/empty | Analyzers were never run for this review |
| `run` | empty slice | Analyzers ran, found nothing |
| `run` | non-empty slice | Analyzers ran, found N issues |

`not_run` must never be stored the same way as `run` with an empty slice:
the Approve flow and the Risk column depend on the difference.

### Artifact's denormalized PackageName

`Artifact.PackageName` duplicates what is reachable through
`Artifact.BuildID → Build.PackageName`. It is kept deliberately, because
Package Details looks artifacts up by package, and joining through
`BuildStore` for every lookup is not worth the purity
(`domain.md` § Artifact).

### Write before signalling

Any operation that writes a store must finish the write before it returns
the message that reports completion. Screens re-derive state from the
stores as soon as that message arrives; a completion message sent before
the write lands makes them derive from stale records. Confirm and Publish
(`app.go`) save the last-success record before returning
`OperationCompletedMsg`; every new operation must do the same.

### Stopping halfway

A package's state is spread over its clone, Gitea, the stores, the build
directories and the pacman repository. No transaction covers them, and all
of them can change outside the app, so aur-curator cannot promise that
they always agree. It promises three things instead (#627):

1. **Nothing shown is false.** What the app shows is true, or it says
   "unknown". A failed read is never shown as a fact (§ State and
   Unknown).
2. **No operation is silently half-done.** An operation that fails, is
   cancelled or is killed has either finished, left things as they were,
   or left something the app names, with how to finish it.
3. **No dead ends.** From any state there is a way forward: an action in
   the app, or a manual step the app points to.

An operation that writes more than one place therefore needs an answer for
a stop between any two of its writes. In order of preference:

- **Order the writes so that running it again finishes it.** Merge pushes
  first and moves `master` last (#624).
- **Undo what was done.** Publish restores the repository directory (#379).
  An undo can itself fail, and a kill skips it, so this alone is not
  enough.
- **Work where nothing looks, and move the result into place last.**
  Import builds the repository under `.aur-curator/` (#629).
- **Say what is left.** Import names the Gitea repository to delete
  (#401).

`check` finds what the operations could not prevent: crashes, and changes
made outside the app (`workflow.md` § Check (Consistency)).

---

## Implementation Conventions & Gotchas

### Bubble Tea rules

These apply to everything under `internal/ui`, `internal/widgets` and
`internal/theme`.

- **One model per screen; App routes.** A screen never navigates, quits
  or reads another screen; it emits a message and App acts on it.
- **No goroutines in `Update`.** All async work is a `tea.Cmd` returned
  from `Update`; every call into Git, stores, the builder or the publisher
  happens inside such a Cmd.
- **No I/O in `View`.** `View` renders state already loaded by a Cmd and
  delivered as a message.
- **`Update` returns new state** rather than mutating shared structures.
  Queue bookkeeping in App is ordinary state transition, done on the value
  being returned (next rule).
- **Styling lives in `internal/theme`; reusable components in
  `internal/widgets`** (tab bar, action bar with dimmed actions, modals,
  content pane, nav menu, layout helpers). Prefer a Bubbles component where
  one exists.
- **Key bindings use `bubbles/key`.**
- **`tea.Batch` for independent commands, `tea.Sequence` when order
  matters** (e.g. a save that must land before navigating away).
- **Sizes come from App.** Every screen handles `tea.WindowSizeMsg`; App
  sends each screen the content-area size, not the terminal size, and
  re-sends it whenever the chrome changes.
- **Every exported identifier has a GoDoc comment; `gofmt`; table-driven
  tests** for branchy pure functions (lifecycle derivation, action
  predicates, findings states, layout arithmetic).
- **Keep files small.** Split a screen into several files before it grows
  hard to review; `dashboard.go`, `detail.go` and `app.go` are already past
  that point (§ Known Gaps).

The rules below each come from a real defect that passed `go test`,
`golangci-lint` and review and was only caught in a manual run. They are
hard rules, not style preferences.

### Value-receiver discipline on `App`

**Rule:** every method on `App` that is called from `Update` and is
expected to affect persisted state must use a value receiver
(`func (a App) ...`), never a pointer receiver (`func (a *App) ...`).

**Why:** Bubble Tea persists whatever `App` value `Update` returns as the
new live model. A pointer-receiver method called from inside `Update`
operates on the address of `Update`'s local parameter — a *different* copy
from whatever gets returned as the new model. If that method's job is to
schedule a `tea.Cmd` closure that mutates state later (e.g. draining a
queue), the mutation lands on an orphaned copy that Bubble Tea never sees
again.

This was #50's root cause: `OperationsQueue.Dequeue()` never removed
anything from the live model, because `drainQueueCmd` had a pointer
receiver. The queue looked idle from the outside but silently re-executed
the same operation forever. The bug only shows across the boundary between
synchronous `Update` mutation and asynchronous `tea.Cmd` execution, which a
unit test calling `Update` directly won't exercise unless written to.

**Concretely:** a method that both mutates `App` and returns a `tea.Cmd`
has the signature `func (a App) foo(...) (App, tea.Cmd)` — mutate the local
`a`, return it alongside the Cmd. Every call site uses the returned value
(`a, cmd := a.foo(...)` or `return a.foo(...)`), never `a.foo()` with the
App discarded. `drainQueueCmd`, `setToast` and `syncScreenSize` all follow
this shape.

### Distinct message semantics get distinct types

**Rule:** two messages that mean different things — even if they'd
naturally share most of their fields — must be two separate Go types with
two separate `case` arms in `Update`, never one type dispatched on a shared
discriminator field.

**Why:** merging a "set" signal and a "clear" signal into one type (e.g.
`ToastMsg{ID int, Text string}`, dispatched by checking whether `ID`
matches a current generation counter) makes it possible for a "set"
delivery to be misrouted into the "clear" branch. This happened: a toast
was set synchronously via `setToast`, then also redundantly delivered
through a batched Cmd emitting `ToastMsg{ID: N, Text: reason}`; that
redelivery matched the current generation and was treated as a dismiss —
clearing the toast before it ever rendered.

**Concretely:** `ToastMsg{Text}` only ever means "show this";
`clearToastMsg{id}` only ever means "clear if this generation is still
current". `setToast` is the one place toast state is written, called
directly wherever an App value is at hand, never round-tripped through a
message. The same reasoning made `OperationCancelledMsg` its own type
rather than a flag on `OperationFailedMsg`.

### Key bindings

**Rule:** actions use plain letter keys (`f`, `m`, `b`, `c`, `p`, `r`, `a`).
`Ctrl` combinations are for navigation and App-wide keys (`^PgUp`/`^PgDn`
tabs and cards, `^O` sort, `^T` cancel, `^C`/`^Q` quit), and for Reject
(`^X`), so that a rejection is never taken by a stray keypress. While a text input
has focus (the Approve notes and Reject reason modals), no plain-letter
binding may fire: the input gets the keys.

**Why:** the Review screen once had an always-focused Reviewer Notes field,
so typing a note could trigger actions (`x` rejected, #41), which led to
`Ctrl`-modified action keys on that screen only. Since #22 moved notes into
the Approve modal, Review uses plain letters like every other screen.

### Tab/Shift+Tab reserved for focus, not content-switching

**Rule:** `Tab`/`Shift+Tab` only move focus between focusable elements
(fields, scrollable panes, buttons). Switching tabs or views within a
screen uses a distinct binding (`^PgDn`/`^PgUp`), shown in the action bar.
Any widget that consumes its own keys (a viewport scrolling on
`PgUp`/`PgDn`, a text input) is a full member of the screen's focus cycle;
"read-only but focusable" is a legitimate focus target.

**Why:** an earlier Review implementation had no focus model, so every key
not intercepted earlier fell into the notes field. The fix that introduced
focus state also repurposed `Tab` from focus to tab-switching as a side
effect, without that ever being decided. Changing what `Tab` means is a
design decision, never a bugfix side effect.

### Scrollable-content convention

**Rule:** any pane or tab that can hold variable-length content renders
through a bounded, scrollable widget (`widgets.ContentPane` /
`bubbles/viewport`), never as a plain string joined into the screen's
sections. This is judged per tab, not per screen.

**Why:** #76 ("Review screen chops the top of the viewport") was first fixed
only for the Diff tabs. The Findings tab rendered through a separate
function with no viewport and no height bound, so the same bug stayed fully
reproducible there — and more likely, since findings grow with real
analyzer output.

**Concretely:** a screen with tabs feeds every tab's content through the
same bounded pane, re-populating it on tab switch. Package Details does
this through `refreshContent`, the only place tab content is set.

### Single source of truth for section layout

**Rule:** a screen's sections (nav menu, header, warnings, tab bar, content,
action bar, …) are built by one function that both `View` and the height
calculation call — never assembled independently in two places.

**Why:** the #76 fix measured section strings built in one helper while
`View` built its own copy of the same sections. The two agreed by
coincidence; the next edit to one would have sized the pane against
content that isn't what's drawn, with no compiler error.

**Concretely:** each screen has `fixedPartsAboveContent` /
`fixedPartsBelowContent` (Dashboard: `fixedPartsAboveList`), used by both
`View` and the size calculation, and `widgets.FlexHeight` turns the
remaining height into the pane size. No hardcoded row counts.

### External tools: the event loop blocks

`d` and `v` (#488) run the user's diff tool or pager through
`tea.ExecProcess`. Bubble Tea runs it inside its event loop, which blocks
until the tool exits: messages sent meanwhile (an operation finishing)
wait on the unbuffered message channel and are handled afterwards. None
is lost, but no key reaches the app, so nothing can be cancelled while a
tool is open. Do not add a feature that relies on handling messages
during a tool's run.

`ExecProcess` sends the tool's stderr to the terminal, where the redraw
wipes it out. `runTool` sets the command's `Stderr` itself (Bubble Tea
keeps a `Stderr` that is already set) and keeps the tail, so a failure
reaches the toast and the error log.

### Sandbox

Builds run in a bubblewrap sandbox (#496). Its rules are
`domain.md` § Build → Build Environment; its threats
`threat-model.md` § The Sandbox.

- **Only `internal/sandbox` knows bwrap.** `Policy` is a value (what is
  writable, hidden, bound read-only; the environment; network on or
  off). `Argv` turns it into bwrap's arguments and is pure, so its tests
  pin the argument list. `Command` builds the `exec.Cmd`; `SelfTest`
  runs the probe.
- **Every command that runs package code goes through
  `sandbox.Command`:** `makepkg --printsrcinfo` and the build. `git`,
  `repo-add` and `pacman -Q` run on the host; they run no package code.
- **The helper is the aur-curator binary.** `main` dispatches a hidden
  first argument before loading any config: `sandbox-exec` joins a new
  session keyring and execs the command on the same thread;
  `sandbox-probe` runs the in-sandbox self-test checks and prints one
  line per check. Neither is listed in `usage`. The binary is bound in
  read-only, because `make install` puts it under `$HOME`, which the
  sandbox hides.
- **No fallback.** A sandbox that cannot be set up fails the build. Do
  not add a path that runs makepkg without it, for tests either: tests
  use a fake `makepkg` reached through the allowlisted `PATH`.
- **A new bind, environment variable or hidden path** changes what a
  hostile build can reach: update `domain.md` § Build Environment and
  `threat-model.md` in the same branch, and extend the self-test when
  it can be checked.

### Git timeouts: one per call, recorded

**Rule:** a git call that can hang gets its own timeout from
`git.GitTimeoutCtx` (60s) or `git.ImportTimeoutCtx` (2m), both built on
`git.WithTimeout`, which records the duration in the context. Don't put a
deadline around a whole command or phase: it nests the per-call timeouts,
and when it fires first the error can't say which call hung or for how
long. Build (makepkg) has no timeout by design (#211).

**Why:** the git runner labels an error from a done context with
`git.Interrupted`: "timed out after 1m0s" when the recorded timeout fired,
plain "timed out" when some other deadline did, "cancelled" on a cancel. The
label wraps `ctx.Err()`, so `errors.Is` matches `context.DeadlineExceeded`
and `context.Canceled`. Before #417 all three read "signal: killed".

### Context lifetime: never defer cancel() on a context embedded in an outgoing Msg

**Rule:** if a context is going to be embedded in a message returned from a
`tea.Cmd` — for reuse by work that runs later, when `Update` handles that
message — do not `defer cancel()` in the closure that created it. Let its
own timeout (`git.GitTimeoutCtx`) be the cleanup.

**Why:** `defer cancel()` fires when the creating closure returns, not when
the context's last use ends. A context created, put in a message's
`TraceCtx` and returned is already cancelled by the time the work spawned
from that message runs. Code that fails closed on cancellation then
silently returns wrong answers: the Dashboard Refresh bug, where `IsMerged`
read a dead context as "not merged", came from exactly this.

**Concretely:** `defer cancel()` is correct when the context only bounds
work inside the creating closure. If it escapes — into a message, onto the
model, into later work — discard the cancel deliberately and say why in a
comment (the Dashboard's Refresh handler does), or tie cancellation to the
point where the last consumer finishes.

---

## Known Gaps

Places where the code does not yet follow this guide or the docs. Each is
known; fix it under its own issue, not as a side effect.

- **Large files.** `screens/dashboard.go` (~1,360 lines), `screens/detail.go`
  (~1,170) and `ui/app.go` (~1,030, with six near-identical request cases in
  `update`).
- **Unused or unread pieces:** `PolicyConfig` overrides; the Settings
  screen.
- **`OperationCompletedMsg.Result` is `any`**, narrowed by kind at each
  use. Revisit if per-kind result types become worth it.
