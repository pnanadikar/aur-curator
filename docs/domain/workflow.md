# Package Lifecycle

> Last updated: 2026-11-10
> Status: Active
> Companion docs: domain.md, tui-review.md, developer-guide.md,
> git-command-walkthrough.md (the git commands behind each step)

```plaintext
Repository Imported
        │
        ▼
Fetch Upstream
        │
        ▼
Review Changes
        │
        ▼
Approve or Reject
        │
        ▼
Merge into Personal Repository
        │
        ▼
Build Package
        │
        ▼
Publish Repository
```

Publish is the final step aur-curator performs. Installing and upgrading
curated packages is done with plain pacman from the local package
repository (§ Installation); aur-curator never installs or uninstalls
packages (#351).

## Import (New Package)

A package with no prior reviewed commit (first-time addition to the curated
collection) has no local `master` to diff against. In this case, Review
presents the entire upstream state as an additive diff — every line of
PKGBUILD, .SRCINFO, .install (if present), and patches (if present) appears
as an addition, rather than a delta against a prior version.

```text
Reviewing: (new) vs upstream/master (9f8e7d6)         1 commit, 4 files added
```

The same Review workflow applies unchanged: the user inspects the diff (here,
the whole file), optionally runs analyzers, and records an Approve or Reject
decision. Approval proceeds to Merge as normal.

### Import Mechanics

Import creates the repository from scratch and lands the package directly
in **Review Pending** — there is no separate Fetched step for a new
package, since Import already retrieves the upstream content that Fetch
would otherwise pull.

Import is a CLI command (`aur-curator <config-file> import <package>`;
the TUI's Import is deferred, #112). The Git Provider performs the
repository part as one operation:

1. Check that the package exists on the AUR (RPC), and that
   `<rootPath>/<pkg>` does not exist; nothing is created otherwise.
2. In a working directory, `<rootPath>/.aur-curator/importing/<pkg>`:
   create an empty repository, add the AUR as its `upstream` remote and
   fetch it.
3. Commit an empty placeholder as local `master`. `master` holds no
   upstream content, at any point of the Import. This is what makes the
   "(new) vs upstream/master" comparison above genuine: the diff is fully
   additive, not merely displayed as one.
4. Create an empty repository on the personal Gitea instance via its API.
5. Add it as the `origin` remote.
6. Move the working directory to `<rootPath>/<pkg>`.

The order is what makes a stopped Import safe (#629). A commit counts as
merged when it is in local `master`, so a `master` that held the AUR's
commits, even briefly, could make unreviewed content count as merged. And
a directory in `rootPath` is a package, so it appears there only when the
Import is complete.

The command then creates the package's first Review (Pending), and runs
the analyzers on it if `autoAnalyzeAfterImport` is set; a failed analysis
is reported but does not undo the Import.

There is deliberately no "register the package" step: Package Catalog
scans the filesystem on every call rather than keeping a cache
(`interfaces.md` § Package Catalog). The package is curated as soon as its
directory exists (step 6); the next catalog call anywhere sees it.

Nothing is pushed to `origin` during Import — the Gitea repository stays
empty until Merge, which creates local `master` from the reviewed
upstream commit and performs the first push. (See § Merge —
for an imported package, Merge creates `master` for the first time rather
than fast-forwarding an existing one.)

### Partial Import Failure

If Import fails, times out or is cancelled (`Ctrl-C`), it removes its
working directory. It does not undo what it created on Gitea: from step 4
on, the user is told which steps completed and what to clean up before
retrying. Silence about partial state is not acceptable; the message is
mandatory, not optional error text. It names:

- the Gitea repository (its clone URL) once it has been created, or the
  repository "if it was created" when the request to create it was
  interrupted;
- the working directory, if it could not be removed.

Before step 4 there is nothing to clean up. Every failure and timeout is
also written to the error log with the same guidance (#401).

If aur-curator is killed during an Import, the package is not listed. The
next Import of it removes the old working directory and starts again. If
the Gitea repository had been created, that Import fails because it
exists, and says to delete it (#629).

If Import succeeds but creating its first review fails, nothing
needs cleaning up: the CLI says the package is imported, and the
Dashboard creates the review the next time it loads the package.

## Review Decisions

Approve and Reject apply to the review as a whole (the full reviewed commit
range across all changed files), not to individual diffs or tabs.

Rejecting a review means no further action is taken on the reviewed commit —
the update is not merged, built, or published. Rejection does not delete or
revert the local repository; it simply records the decision. A future
upstream commit may be reviewed independently.

A rejected package offers no further in-app action until a Fetch brings a
newer upstream commit (§ State Transitions and Action Availability, T8). A previously published
version remains installable with plain `pacman -S`.

## Merge

Merge is **fast-forward only**: local `master` advances to the reviewed
upstream commit, and nothing else. If local `master` has commits of its own
(made outside aur-curator — see § Local Commits Not on Upstream), the
fast-forward is impossible and Merge fails with a clear message naming how
many there are; the user resolves it in git (rebase or reset) outside the
app. Conflict resolution is deliberately not built into the TUI at this scale.

Merge must fast-forward to `Review.UpstreamCommit` — the commit that was
actually reviewed and approved — not to the moving `upstream/master` ref, so
that only reviewed commits can ever be merged. Merge never pushes local
commits as part of a review: it pushes the reviewed commit itself, and if
`master` already contains the reviewed commit, nothing is merged and nothing
is pushed.

Merge pushes the reviewed commit to `origin` first, and moves local `master`
only after the push succeeded (#624). A failed or cancelled push changes
nothing local: the package stays Approved (T9) and Merge can run again. If
the push succeeds but `master` does not move (the local step fails, or the
app is killed in between), `origin` is ahead of `master` and the package is
still Approved; the next Merge's push sends nothing, then it moves `master`.
A failed local step says so: "reviewed commit `<short>` is on origin, but
local master was not updated: run Merge again".

The local step moves whichever branch the clone has checked out. So before
it pushes, Merge checks that this is `master`, and otherwise stops with
nothing pushed and nothing changed: "run git switch master in the clone,
then Merge again: it is on branch `<name>`" (#637).

For an imported package, Merge pushes the first content to `origin`, then
replaces Import's placeholder `master` with the reviewed commit.

## Local Commits Not on Upstream

Local `master` is a normal git repository, so commits can reach it outside
aur-curator. They have not been through Review. The responsibility for them
is the user's: the app points them out wherever they matter, never blocks on
them, and never claims more than git can establish.

- The app counts commits on `master` that are not on upstream
  (`git rev-list --count upstream/master..master`) and shows them on Package
  Details ("N local commit(s) not on upstream") and in the Dashboard's Local
  column ("N"). Import's placeholder commit (empty tree) is never
  counted.
- The wording is "not on upstream", not "unreviewed": git cannot distinguish
  a local edit from a previously reviewed upstream commit that the AUR later
  dropped by force-pushing. Both are real divergence from upstream.
- If the count cannot be determined, the app says so ("?" in the
  Dashboard's Local column, a warning row on Package Details). A failed
  check is never shown as 0 and never hides the indicator.
- Build requires explicit confirmation while N > 0, or when the check
  failed, on the Dashboard and Package Details alike: "This build includes N
  local commit(s) not on upstream. Build anyway?" The check runs live at the
  key press, not from the value shown on screen. This is one stage of the
  Build confirmation flow (§ Build Confirmation).
- The build's activity record records the count actually built
  (`local_commits`: the count, or `unknown`; #609).
- Merge cannot fast-forward past them (§ Merge).

How a user keeps a change of their own across AUR updates (rebase onto
each reviewed commit, push, the package is Merged without Merge) is in
`README.md` § Keeping your own changes (#568).

## State Transitions and Action Availability

This section is the single source of truth for package lifecycle
transitions and for which domain actions are enabled in each state, across
the Dashboard, Package Details, and Review screens. Dashboard and Package
Details must share identical conditions — any divergence between them is a
bug, to be fixed against this section, not per-screen discretion. The
section has one implementation, `internal/pkgstate`, which all three
screens call (#404, `developer-guide.md` § Package Snapshots and Action
Availability).

What each state *means*, and how it is derived, is defined in `domain.md`
§ Package → Lifecycle. In short: before the reviewed upstream commit is
merged, the state comes from the review (Review Pending / Approved /
Rejected). After it is merged, Built / Confirmed / Published
describe the **last successful build of local `master` HEAD** — a build of
any earlier commit does not count, and a running, failed, or cancelled build
never changes the state.

> **Implementation status (2026-10-17):** implemented. Published is a
> stored flag on the last success, not derived from the package
> repository — a deliberate trade-off, see § Published: Stored Flag, Its
> Limits, and Drift Detection.

### Transition Matrix

"Same state" means the package stays in the state it was in. "Last success"
is the most recent successful build; "HEAD" is local `master` HEAD.

| # | State | Action | Guard | System action | On success → | On failure / cancel → |
| --- | --- | --- | --- | --- | --- | --- |
| T1 | Not curated | Import | — | Fetch the AUR as `upstream` into a new repository with an empty local `master`, create the Gitea repo as `origin`, move into place | Review Pending | Not curated, partial-failure report [1] |
| T2 | Any | Fetch | `upstream/master` after the fetch differs from the stored review's upstream commit, or there is no review | Update `upstream/master`; replace the current review with a new Pending review | Review Pending | Same state [2] |
| T3 | Any | Fetch | `upstream/master` equals the stored review's upstream commit | Update `upstream/master` (nothing new) | Same state | Same state |
| T4 | Review Pending | Analyze (Review screen) | — | Run analyzers on the review's stored range, record findings | Review Pending | Review Pending [3][15] |
| T5 | Review Pending | Approve | AutoMerge off | Record Approved + optional reviewer notes | Approved | Review Pending [4][15] |
| T6 | Review Pending | Approve | AutoMerge on | Record Approved + notes, then Merge (T9) | Merged | Approved — merge failed, reported [5]; Review Pending if refused [15] |
| T7 | Review Pending | Reject | — | Record Rejected + optional rationale | Rejected | Review Pending [15] |
| T8 | Rejected | (none but Fetch) | — | — | — | — [6] |
| T9 | Approved | Merge | — | Fast-forward local `master` to the reviewed commit, push to `origin` | Merged | Approved — merge failed, reported [7] |
| T10 | Merged | Build | — | Build HEAD | Built (new last success, unconfirmed) | Merged [8] |
| T11 | Built | Confirm | Last success = build of HEAD | Confirm modal (§ Confirm Confirmation), then mark last success Confirmed | Confirmed | Built; refused if guard fails [9] |
| T12 | Confirmed | Publish | Last success = build of HEAD | Copy artifacts to the package repository, `repo-add`, mark last success Published | Published | Confirmed, repository directory restored [14]; refused if guard fails [9] |
| T15 | Built, Confirmed, Published | Build (rebuild) | Last success = build of HEAD | Rebuild prompt, then build HEAD | Built (new last success, unconfirmed) | Same state [11] |
| T16 | Any | Cancel (`^T`) | An operation is running | Abort the running operation | Same state | — [12] |
| T17 | Any | Remove (CLI) | — | Report whether installed, delete Gitea repo, build dirs, store records, local clone | Not curated | Partial, each step reported [13] |

T13 and T14 (Install, reinstall) were removed with the Install feature
(#351); the remaining row numbers are kept so existing references stay
valid.

Notes:

1. No automatic rollback; the user is told which steps completed (§ Partial Import Failure). Dashboard Import is deferred (#112). The first review shows a fully additive diff.
2. Replaces a Pending, Approved, or Rejected review. Local HEAD and the last success are unchanged. The AUR card can signal before Fetch that the AUR has moved past the reviewed commit (§ AUR Version Check). The comparison is with the upstream commit the stored review covers (`Review.UpstreamCommit`), not with the package version and not with where `upstream/master` was before this fetch — so a new commit without a version bump still starts a review, and it holds however `upstream/master` got there: this Fetch, an earlier `update`, or a `git fetch` outside the app (#405).
3. Changes only the findings status (Not Run / 0 / N), which selects the Approve prompt text (`tui-review.md` § Confirmation Flows). Analyze runs on the review the Review screen shows; it does not fetch and never starts a review (#399). If any analyzer fails, or the run is cancelled, nothing is recorded: the findings status keeps its previous value and the operation fails with an error naming the analyzer (#410).
4. The Approve modal is always shown; its notes go to `Review.ReviewerNotes`.
5. The Approved decision is recorded even when the merge fails.
6. The only way out of Rejected is a Fetch bringing a newer upstream commit (T2). A previously published version stays in the local package repository and remains installable with plain pacman (§ Installation). A rejected change can be fixed locally only outside the app (§ Local Commits Not on Upstream).
7. Fast-forward only (§ Merge), to the reviewed commit. Local commits not on upstream make the fast-forward impossible.
8. A failed or cancelled build leaves the state unchanged. A failure is shown through the latest attempt's status (build status column, Failed card); a cancelled build is not recorded at all (`domain.md` § Build → Cancellation). Build goes through the Build confirmation flow (§ Build Confirmation), identically on the Dashboard and Package Details.
9. Confirm and Publish act only on the last success whose commit equals HEAD. If it does not match — e.g. a merge moved HEAD — the operation refuses with a clear message, records nothing, and logs the refusal. The UI also disables these actions, but the guard is enforced in the operation itself, not only in the UI. Confirm also refuses when the last success is no longer the build shown in its modal (#525).
10. (Removed with Install, #351.)
11. The previous last success is untouched until the rebuild succeeds, so a running or failed rebuild never demotes the package; its published artifact stays in the package repository until a new one is published. A successful rebuild always needs a fresh Confirm. See § Rebuild Confirmation.
12. A cancelled build is not recorded (#304), unless its previous record cannot be restored (`domain.md` § Build → Cancellation, #632); every other cancelled operation leaves no state change. The exception is Publish once `repo-add` has started: the cancel comes too late, and the publish finishes (note 14).
13. CLI only. aur-curator does not uninstall the package; it reports whether it is installed. The shared package repository is deliberately untouched (§ Remove Mechanics).
14. Before it changes anything, Publish checks every package file in the build's directory against its artifact record: the file's SHA-256 must be the one the build recorded when it copied the file there. A file that differs, or a record with no checksum, refuses the publish with "`<file>` is not the file that was built …; remedy: rebuild, Confirm, Publish", and the repository is untouched (#561). Anything that can rewrite a package file can also rewrite its record, so this catches damage and mistakes, not an attacker on the machine. Publish records every change it makes to the repository directory and undoes them all if any copy or `repo-add` fails (#379), so a failed publish never leaves a file that differs from the database entry naming it. A cancel is honoured until `repo-add` starts: the changes are undone and the operation is shown as cancelled, or as failed if they could not all be undone. `repo-add` itself is never interrupted, since stopping it can leave its lock file, or a database that names the new file after the old one was put back; it runs to its end even if the app quits or is killed (#628). Per artifact: a file already there with the same content is left alone, except that its mode is set to `0644`; a different file with the same name (a rebuild of the same commit) is renamed to `<file>.aur-curator-backup` first, and put back on failure or deleted on success; a new file is removed again on failure. New content goes in through a temporary file (`.aur-curator-publish-*`) that is synced to disk and then renamed into place, so a file is never half-written, not even after a power loss. Once every file is in place, Publish syncs the repository directory, which makes the renames durable, and only then runs `repo-add`; a failure there undoes the changes like a failed copy. `repo-add` syncs nothing it writes, so after it succeeds Publish syncs the whole filesystem the repository is on (`syncfs`), and reports success only then. If that last sync fails, the database already names the new files: nothing is undone, Publish fails, the build is not marked Published, and `check` reports the package as in the database but not marked Published; publishing again fixes it (#552). Undoing changes and deleting backups do not sync: a power loss right after them can bring back a backup or a rolled-back file, which the next publish and `check` already handle. If restoring fails, the error says so and `check` reports the mismatch. A backup that already exists was left by a publish that was killed before it finished; Publish deletes it (error log entry) and goes ahead, since it is about to replace the file and the database entry anyway. If the file already has the new content, as when the same build is published again, the backup is deleted only once `repo-add` has succeeded, since until then the database may still name it (#628). If that publish fails too, the restored file may not be the one the database names: `check` reports it, and publishing again fixes it. A stray `.aur-curator-publish-*` temporary file left by a kill is never named by the database and can simply be deleted. Every package file Publish puts in the repository is mode `0644`, readable like the database files `repo-add` writes; publishing again repairs a file published `0600` by an earlier version (#480). If `repo-add` finds the repository locked (`<repoDBName>.lck`), Publish fails and says whether a `repo-add` or `repo-remove` is still running, with its process number, or none is and the lock can be deleted. Publish never deletes the lock: with a repository shared between machines, its owner may be running on another one (#628).
15. Analyze, Approve and Reject act only on the review the Review screen shows: each passes that review's ID, and if the stored review has a different one — a Fetch replaced it after the screen loaded it — the action is refused, records nothing, and is logged (the error log, like note 9's refusals; a failure is not activity, #609). The guard is enforced in the Review Engine (`RunAnalyzers`, `RecordDecision`), not only in the UI. The Review screen stays open, reloads the stored review, and shows the refusal as its error banner (#399). An Approve or Reject that fails for any other reason (the review cannot be written, say) is logged and shown the same way, and the screen stays open so it can be tried again (#582).
16. One writer per package (#545). Approve and Reject are saved by the App, never alongside another write to the same package: a decision made while an operation for that package is running (in practice a Fetch started elsewhere; an Analyze started on the Review screen blocks its keys) is held and saved as soon as that operation ends, whether it completed, failed or was cancelled, and before the queue starts anything else. A toast says so. When it runs, note 15's check applies, so a Fetch that replaced the review refuses the held decision. No operation starts while a decision is being saved. Quitting while a decision is being saved waits for it; quitting while one is held asks first, and says the decision is not saved yet.

### Dashboard / Package Details

Derived from the matrix. These two screens share the same domain-action set
and conditions. Letter keys are shown lowercase and work in either case
(#536).

| Action | Key | Enabled when | Matrix rows |
| --- | --- | --- | --- |
| Open (Dashboard) | `Enter` | a row is selected | — |
| Open Review (Package Details) | `Enter` | the package has a review | — |
| Fetch | `f` | always | T2, T3 |
| Merge | `m` | `state == Approved` | T9 |
| Build | `b` | `state ∈ {Merged, Built, Confirmed, Published}` | T10, T15 |
| Confirm | `c` | `state == Built` | T11 |
| Publish | `p` | `state == Confirmed` | T12 |
| Cancel | `^T` | an operation is running (global, App-level) | T16 |
| Refresh (Dashboard only) | `r` | always | — |
| Cards, Sort, Search (Dashboard only) | `^PgDn`/`^PgUp`, `^O`, type | always (Sort on the Packages card only) | — |
| Tabs (Package Details only) | `^PgDn`/`^PgUp` | always; the Build Log tab says "No builds yet" when there is none | — |
| Help | `?` | always | — |
| Back (Package Details only) | `Esc` | always | — |

Analyze is on the Review screen only (§ Review).

Merge and Build depend on whether the **reviewed commit** is in `master`
(`Git.IsMerged(Review.UpstreamCommit)`, the same check the lifecycle uses),
never on where upstream's tip is: a merged package whose upstream has moved
on can still be built, and has nothing to merge (#406).

Package Details has no Refresh: it reloads on every arrival and after each operation on its package. The Dashboard's Refresh re-scans the catalog and re-runs the AUR update check.

With `Confirmed` a distinct state, Confirm and Publish follow from the state
alone; no build flags are consulted for availability.

**A failed read is never a fact (#404).** The state is derived from what
is read about the package: the review, whether the reviewed commit is
merged, local HEAD and the last success (`domain.md` § Package →
Lifecycle). If a read that the state depends on fails, the screens show
the state as *unknown*. Merge, Build, Confirm and Publish are then
unavailable, with the failed read as the reason. Fetch, Refresh and
navigation stay available. A read the state does not depend on (HEAD,
with a Pending review) does not make it unknown. A failure is written to
the error log when a load first sees it and again when it changes; the
same failure on a later load goes to the debug log only (#607). Every
failed read is also shown where the package
is: a `⚠` in its Dashboard row and a warning row on Package Details, and
the status bar names the package. A package whose clone cannot be read is
listed like any other, never left out (#404).

**When a package is reread.** Everything the screens show about a package
is reread in one load, never piecemeal:
- after every operation result for it (completed, failed or cancelled);
- after every review decision;
- by the Dashboard for every package at startup and on Refresh;
- by Package Details and the Review screen on arrival.

A load never overlaps a write to the same package: one that would is
discarded and done again once the write ends.

### Review

| Action | Enabled when |
| --- | --- |
| Switch tab (`^PgDn` / `^PgUp`) | always — the `.SRCINFO`, `.install` and Patches tabs are enabled only when the review changes a file of their kind (on a first review, when the package has one), never based on lifecycle state (`tui-review.md` § Tab Bar, #385) |
| Run Analyzers (`a`) | `Review.Status == Pending` |
| Approve (`Enter`) | `Review.Status == Pending` |
| Reject (`^X`) | `Review.Status == Pending` |
| Help (`?`) | always |
| Back (`Esc`) | always |

Reject uses `^X`, not a plain letter, so a decision is never taken by a
stray keypress.

The Review screen also holds Run Analyzers, Approve and Reject while its
own Analyze runs (#551) or its decision is being saved (#545); those are
the screen's conditions, not the package's (`tui-review.md` § Action
Bar).

### While a Check Runs

The Build and Confirm flows read files before they can ask anything, and a
large package takes a noticeable time. Both wait in the same way (#658):

- After 200 ms a notice says what is being done, with `[Esc] Cancel`. A
  check that ends sooner shows none. When a question comes between two
  checks, the second is a new wait with its own 200 ms; two checks with no
  question between them are one wait.
- From the key press on, also before the notice is shown, every key is held
  back from the screen: the cursor stays on the package, and a second `b`
  or `c` does nothing. The keys that work on every screen (`^C`, `^Q`,
  `^T`) still work.
- `Esc` alone abandons the wait: nothing is built, confirmed or recorded,
  and a result that comes later is dropped. Enter does nothing, because it
  would answer yes to the question if that replaced the notice at that
  moment.
- Leaving the screen abandons the wait too. A key pressed just before `b`
  or `c` can do that; the result would reach the other screen and be lost.

Abandoning does not stop a file read that has started. It ends by itself,
and changes nothing.

### Build Confirmation

Pressing Build (T10, T15) on the Dashboard or on Package Details runs the
same confirmation flow, from one shared implementation; any difference
between the two screens is a bug. The stages run in order. Each either
passes silently or asks a Y/n question; answering no (or Esc) at any stage
ends the flow with nothing built and nothing recorded. Every check runs live
at the key press, never from a value shown on screen.

1. **Uncommitted changes.** If the working tree has uncommitted changes:
   *"You have uncommitted changes that won't be included in this build —
   Build always uses the last committed version. Continue?"* If the status
   check itself fails, this stage is skipped — Build uses the committed tree
   either way — and the remaining stages still run.
2. **Local commits not on upstream** — § Local Commits Not on Upstream.
3. **Rebuild** — § Rebuild Confirmation.

When every stage has passed, the build is requested.

While the checks run, the flow waits as in § While a Check Runs, showing
`Checking <package> before the build…`.

### Rebuild Confirmation

Rebuild (T15) is a mechanical repeat of the build step against the same
already-reviewed, already-merged commit — it does not reopen or re-derive any
trust decision, since the last success already records exactly which commit
was built. When `Build` is pressed and the last success is the build of HEAD:

- If the existing artifact's checksum still matches what's on disk:
  soft confirmation, not a block — *"A verified build already exists,
  rebuild anyway?"*
- If the checksum no longer matches (corruption, manual tampering,
  etc.): different messaging, still not a block — *"A build already
  exists but appears corrupted. Rebuild recommended. Proceed?"*
- If the last success is for an older commit (HEAD has moved): proceed
  silently — this is an ordinary new build (T10), not a rebuild.

Until the rebuild succeeds, the previous last success stays in effect: a
running or failed rebuild leaves the state unchanged.

### Confirm Confirmation

Pressing Confirm (T11) on the Dashboard or on Package Details runs the
same flow, from one shared implementation (#525). aur-curator first
inspects every artifact of the last success (`domain.md` § Build →
Confirmed), waiting as in § While a Check Runs with `Inspecting
<package>…`, then opens a modal:

- per artifact: its file name and the file's sha256, read with the
  inspection (not the one in its artifact record, #565), then each
  category found with its count, and up to 8 paths in all, in category
  order, then `… and N more`; or, after a blank line, `Nothing with
  special power.`;
- `Has an install script (.INSTALL): v to read it.`, when one has it;
- `Full list: a to go to the Artifacts tab.`, unless Confirm was pressed
  on the Artifacts tab, which already shows it (then `a` does nothing).

Keys: `y` confirms (T11); `n` or Esc ends the flow with nothing
recorded; `a` ends it the same way and opens Package Details on the
Artifacts tab; `v` opens the install script in the pager (as Review's
`v`, escapes visible, #491) and returns to the modal. An artifact that
could not be inspected is shown with its error; `y` stays available,
since the inspection is information, not a gate. The same holds for the
checksum: a file whose sha256 is not the one its record holds (or whose
record holds none) gets `⚠ not the file that was built: Publish will
refuse it (rebuild, Confirm, Publish)` under it, and one that cannot be
read `⚠ cannot read the file: <reason>` (also written to the error log).
Publish refuses such a file anyway (#561); the line says so before the
user confirms.

The modal names the build it inspected; Confirm refuses if the last
success has changed since (note 9).

This is integrity verification of the existing artifact, not a
reproducibility check — Linux builds (`makepkg` in particular) are not
expected to produce byte-identical output across runs even for an
unchanged commit, so a *new* rebuild's checksum is never compared
against the *old* one.

## Published: Stored Flag, Its Limits, and Drift Detection

"Published" is recorded as a stored flag on the last-success build record
(`Build.Published`), set only after `repo-add` succeeds (T12). The local
package repository itself is the real source of truth; the flag is the
app's working copy of it. Lifecycle, the Dashboard, and action
availability all read the flag. This is a deliberate trade-off (#317,
deferred), not an oversight.

**Why a stored flag is acceptable here:** the app never removes anything
from the package repository (no `repo-remove`, no pruning; Remove leaves it
untouched, § Remove Mechanics), and only one machine publishes to it.
Under those conditions the flag can only go stale through rare failures or
through actions outside the app.

**Known ways the flag and the repository can disagree:**

- **In the repository, not marked published.** The flag save failed after
  a successful `repo-add`; the app was killed between the two; or a
  multi-artifact `repo-add` (e.g. main + `-debug`) registered only some
  files. Harmless for installing.
- **Marked published, not in the repository.** Only through actions
  outside the app (manual pruning, rebuilding the repository database).
- **Repository file does not match its database entry.** `pacman -S`
  then fails its checksum check. Publish replaces a same-named file (a
  rebuild of the same commit produces the same filename) before
  `repo-add`, but undoes the replacement if `repo-add` fails (T12, note 14),
  so this needs Publish to be killed between the two, a failed restore
  (reported in Publish's error), or external damage. A package file
  damaged in the build's directory is refused before it gets there:
  Publish checks it against its artifact record first (note 14, #561).

**Detection:** `check` reports all three (§ Check (Consistency), check 3),
by matching each artifact's `checksum` against the database's
`%SHA256SUM%` and each repository file against its database entry. It
never changes the flag or the repository.

**Remedies:** in the repository but not marked → Confirm (if Built), then
Publish; registering an already-registered file again is harmless. Marked
but missing, or file/database mismatch → rebuild, Confirm, Publish (or
re-run `repo-add` by hand with the right file). A removal that was
intended → `remove` the package.

**Revisit (#317) if:** a second machine starts publishing to the shared
repository, or repository pruning/management is built (`roadmap.md`
Phase 4). Either makes the flag go stale routinely, and "published" should
then be derived from the repository (matching `%SHA256SUM%` against
`Artifact.Checksum`) instead of stored.

## Installation

aur-curator never installs or uninstalls packages (#351). Publish (T12)
places a package in the local package repository; from there it is
installed and upgraded with plain pacman, like any other repository:

- configure the local package repository in `/etc/pacman.conf`;
- `pacman -S <pkg>` installs a curated package, `pacman -Syu` upgrades
  curated packages together with the rest of the system.

The same applies on every machine that uses the shared repository, which
is how deployment to additional machines works. Installation needs root
and belongs to pacman; duplicating it in a TUI would add a sudo prompt and
nothing else.

## Remove (Decurate a Package)

Remove tears down an already-imported curated package entirely — the
inverse of Import. It is **not a lifecycle state**: there is no `Removed`
value in the lifecycle state machine shown above, because Remove doesn't
transition a package forward or backward through review — it removes the
package from curation altogether. A removed package simply stops
existing as a curated entity; if the user wants it back, they Import it
again from scratch, starting a fresh review history.

Remove is a CLI-only operation (`aur-curator <config-file> remove
<package-name>`), not exposed in the TUI.

### Remove Mechanics

Remove is owned by the CLI entry point directly (not the Git Provider,
unlike Import) and performs the following as one best-effort operation,
after an explicit interactive confirmation:

1. Check whether the package is installed, with `pacman -Q <pkg>` (no
   root needed). aur-curator does not uninstall it, just as it does not
   install it (§ Installation). If it is installed, Remove's summary ends
   with *Still installed: run `sudo pacman -Rs <pkg>`*, and Remove's
   activity record has the installed version as `installed` (#609). If the check itself fails, the summary says
   so ("could not check whether <pkg> is installed") — it is never
   silently skipped. An installed package that is no longer curated
   simply receives no further updates from the shared repository;
   removing it is the user's call.
2. Move the local git clone from the workspace to
   `<rootPath>/.aur-curator/removing/<pkg>`. A directory in `rootPath` is a
   package, so from here on this one is not curated, whatever happens next.
3. Delete the personal Gitea repository via its API, within 60 seconds. A
   repository Gitea does not find counts as deleted, and the summary says
   so, since Gitea also answers that for one the token may not see. If the
   deletion fails, the clone is moved back and nothing is removed.
4. Delete every build directory the package's records reference under
   `.aur-curator/builds/` — the latest attempt, the last success and the last failure.
5. Delete the package's store records: its Review and Build records, the
   `.aur-curator/packages/<pkg>/` directory that held them, and each of
   its Artifact records (`.aur-curator/artifacts/<artifact-id>/`). The Build
   records stay while a build directory they name could not be deleted.
6. Delete `removing/<pkg>`, only when all of this succeeded.

`removing/<pkg>` marks a removal that did not finish (#630). While it
exists, `remove <pkg>` does what is left, `import <pkg>` refuses, and the
TUI says so in its startup notice.

**The shared local pacman repository is deliberately untouched.** Remove
does not call into the Publisher, does not run `repo-remove`, and does
not delete the package's artifact file from the repository directory.
This is a considered exclusion, not an oversight: `prd.md`'s own
rationale for the local pacman repository — rollback capability and easy
deployment to additional machines — is independent of whether a package
is still actively curated. A package removed from curation remains
installable from the shared repository (via plain `pacman -S`, with no
aur-curator involvement) until the repository itself is separately
pruned, which Remove does not do.

### Partial Remove Failure

Remove ends in one of three ways, and says which (#630). The exit status is
0 only for the first.

- **Removed.**
- **Nothing was removed:** Gitea could not delete the repository, or the
  clone could not be moved. The package is as it was. If the request to
  Gitea was interrupted (a timeout, or `Ctrl-C`), the repository may be gone
  all the same; the message says so, and running `remove` again settles it.
- **Partly removed:** something in steps 4 to 6 could not be deleted. The
  others are still tried. The message lists each one with its cause, and
  running `remove` again finishes. A kill leaves the same state.

There is no rollback after step 3: the Gitea repository is gone, so going on
is the only way to a consistent end.

A record that cannot be read does not hold a removal up, since it would fail
the same way every time. Remove finishes, says which build directories or
artifact records it could not look up, exits with 1 and points to `check`.

One activity record says what was deleted (`remote`, `builds`, `review`,
`build`, `artifacts`, `store`, `clone`), written whenever anything was, a
partial removal too; each failure is an error record with its cause; each
step's outcome is in the debug log (#609).

## AUR Version Check

The `update` and `outdated` commands and the Dashboard (Available
column, AUR card) use this check. For every curated package, it tells
you whether the AUR has a commit you have not reviewed, which means a
Fetch would bring something new to review. It does this without
fetching any repository: one request to the AUR's API, and one `git
ls-remote` per package (#442).

### Terms

- **AUR repository**: the small git repository the AUR keeps for each
  package (`https://aur.archlinux.org/<pkg>.git`). It holds the build
  recipe: the PKGBUILD, `.SRCINFO`, and any patches or install scripts.
  An **AUR commit** is a commit in it.
- **Project source**: the code the recipe builds, which lives elsewhere
  (GitHub, the project's own site, …). A **source commit** is a commit
  there.
- **Version string**: the version as the AUR shows it,
  `[epoch:]pkgver-pkgrel`, for example `1.4.4-2`, `1:1.4.4-2` or
  `r123.abc1234-1`. It is built from the PKGBUILD's `epoch`, `pkgver` and
  `pkgrel` assignments; the epoch is left out when it is absent or 0.
  `pkgver` alone is only one part of it.

In aur-curator, **upstream** means the AUR repository, not the project
source: the AUR remote of each package repository is called `upstream`,
and a review's upstream commit is an AUR commit.

### The Problem

The AUR changes recipes all the time. To know which curated packages
have something new to review, aur-curator could fetch every AUR
repository, but that touches every repository. The check answers the
same question without changing anything: is the AUR's latest commit for
this package the one you reviewed?

It does not tell you whether the project has made a release or has new
source commits (§ VCS Packages, § Limits), whether the installed package
is current (that is pacman's job, § Installation), or what is left to do
with the reviewed commit (the lifecycle state and its Next Action show
that).

### How It Works

#### AUR Request

One request to the AUR's API (RPC v5 `info`) covers every curated
package. For each package the AUR returns the version string from the
`.SRCINFO` of its latest AUR commit; every push to the AUR must carry a
`.SRCINFO`. The request has a 15-second timeout.

The request says whether the AUR still has the package: the git
repository of a deleted package stays, with its last commit, so the
commit alone would read as up to date. Its version string is shown, but
does not decide anything.

#### AUR Commit

`git ls-remote upstream refs/heads/master` in the package's repository
returns the commit the AUR's `master` points at, without fetching: the
remote and branch a Fetch updates. Packages the AUR request did not
find, and packages with no reviewed commit, are not asked.

The calls run at most 4 at a time, each with a 15-second timeout, and are
cancelled with their child processes like any git command (the process
group is signalled). Measured on 7 packages: about 1 second each, 2.4
seconds for all of them 4 at a time; 8 at a time was no faster (#442).
An answer with no `master` (a name the AUR never had answers as an empty
repository) is a failure, as is a timeout or a network error.

#### Local Version: Git-Committed, Not Working Tree

The **reviewed commit** is the AUR commit your current review covers
(`Review.UpstreamCommit`), whatever the review's state: Pending,
Approved, Rejected, or Approved and merged. A package with no review, or
whose review names no commit, has none.

The **local version** is the version string from the PKGBUILD at the
reviewed commit. It is read from git, never from the PKGBUILD file on
disk. It is shown next to the AUR's, but does not decide anything
(#442).

The version string is built from the first plain `epoch`, `pkgver` and
`pkgrel` assignments in the PKGBUILD, indented or not. It cannot be read
when `pkgver` or `pkgrel` is missing, or when `epoch`, `pkgver` or
`pkgrel` is computed rather than written out: its value contains a `$` or
a backtick, and aur-curator does not run shell code. It cannot be read
either when one of them holds a control, bidi or zero-width character
(`tui-review.md` § Escaped Characters, #491): such a value would print
something other than itself, and the diff shows that line escaped. A `pkgver()` function
makes no difference; § VCS Packages says why. A version that cannot be
read is shown as unknown; the package is still checked.

**Why the reviewed commit, not local `master`:** `master` holds only what
has been merged. Comparing it with the AUR mixes two things: the AUR
moving, and reviewed work not merged yet. An approved review that is not
merged already covers the AUR's version, so a comparison with `master`
would offer a Fetch that finds nothing, on every check; a rejected review
would be offered for as long as the rejected version stays current on the
AUR.

**Why committed, not the file on disk:** Build clones local `master` into
a fresh directory and never reads the working tree, so an uncommitted
edit to a PKGBUILD has no effect on what is built. It has not been
reviewed either; reacting to it would mean reacting to unreviewed
changes. So an uncommitted edit is, by design, invisible to the check.

#### Comparison

The check asks whether the AUR commit is the reviewed commit. It does
not look at versions: an AUR commit that leaves the version string alone
(a recipe fix pushed without a rebuild, common for VCS packages) is a new
commit all the same (#442).

A different commit is a later one: the AUR refuses pushes that rewrite
history from ordinary users, so the reviewed commit is in the AUR's
history. A privileged user can rewrite it, rarely; the commit then still
differs, and a Fetch still brings it, which is the question.

How a stale package is shown: by the AUR's version string, unless it is
the same as the local version; then by `new commit` (Dashboard) or the
two short commit hashes (`update`, `outdated`).

#### Results

Every package gets exactly one result:

| Result | When |
| --- | --- |
| Stale | The AUR commit differs from the reviewed commit: a Fetch brings it |
| Up to date | The AUR commit is the reviewed commit |
| Not on the AUR | The AUR request does not know the package (deleted, renamed, or never there) |
| AUR check failed | `git ls-remote` failed for this package: timeout, network, no `master`. With the reason |
| No reviewed commit | No review, the review cannot be read, or it names no commit. With the reason |
| Request failed | The AUR request failed (network, HTTP error, bad response, timeout). Every package is unknown |

A local version that cannot be read (§ Local Version) is not a result:
it is shown as unknown.

Anything unknown is never shown or counted as up to date.

### VCS Packages

#### What a VCS package builds

A VCS package (`foo-git`, `-hg`, `-svn`, …) points its source at a
version-control repository without a fixed revision, for example
`git+https://example.com/foo.git`. `makepkg` therefore builds the latest
source commit of the project's default branch: its current development
state, not a release. A source pinned to a tag (`#tag=v1.2.3`) builds a
fixed release; such a package is normally named `foo`, not `foo-git`.

#### Where its version string comes from

A VCS PKGBUILD has both a plain `pkgver` assignment and a `pkgver()`
function. The function works out a version for the source being built,
for example `r123.abc1234` (commit count and short hash) or
`1.2.3.r45.gabc1234` (`git describe`: 45 commits after tag `1.2.3`).
After running it, `makepkg` writes the result back into the plain
assignment. So the plain `pkgver` in a VCS recipe is whatever `pkgver()`
produced at the maintainer's last build before pushing, and that is what
the AUR shows.

#### When the AUR moves

By AUR convention a VCS package is not pushed just because the project
has new source commits: every build picks them up anyway. A maintainer
pushes when the recipe changes (dependencies, build steps, sources), and
the plain `pkgver` usually changes too, because they built before
pushing.

#### What the check does

It compares the AUR commit like any other package's (#442): a recipe
change is a new AUR commit, which is what Review is for, whether or not
the maintainer rebuilt and changed the plain `pkgver`. The versions
shown are the plain `pkgver`s; the `pkgver()` function is ignored.

#### Rejected alternative

Treating a VCS package's version as not readable (before #442, when
versions decided). `update` would then never have offered a VCS
package.

#### How yay and paru handle them

By default they compare the installed version, which `pkgver()` produced
at build time, with the AUR's plain value. The installed one is usually
ahead, so a VCS package is rarely offered. With `--devel` they run
`git ls-remote` on the PKGBUILD's source repositories and offer a rebuild
when the project's latest source commit differs from the one recorded at
install time (yay keeps these in `~/.cache/yay/vcs.json`;
`yay -Y --gendb` seeds it). That answers "has the project's source
moved?", which aur-curator does not ask.

### Limits

- **One network call per package:** the AUR request, then a `git
  ls-remote` for each package, 4 at a time (§ AUR Commit).
- **New source commits of a VCS package** are not seen: the AUR has
  nothing new. Building a VCS package compiles the project's latest
  source commit at Build time, which no review has covered, whatever its
  `pkgver` says. That is a trust question rather than a version-check
  one, for the threat model (post-v1 plan, D). A release package (`foo`),
  where one exists, avoids it.
- **The AUR unreachable** gives "Request failed" for every package;
  nothing reads as up to date.

### Where It Is Used

- **`update`**: § Update. § Scan says how each result is reported and how
  it affects the exit status.
- **`outdated`**: § Outdated, a read-only list of the stale packages.
- **Dashboard**: the Available column and the AUR card
  (`tui-dashboard-wireframe.md` § Available). The check runs when the
  Dashboard starts and on Refresh (`r`). A failed request is written to
  `aur-curator.log` as a warning (WARN: the Dashboard carries on without
  it), and so is each package whose AUR commit could not be read (#442,
  #607). The Dashboard's State column also shows versions, read
  from git at the review's commits or at local `master` HEAD
  (`tui-dashboard-wireframe.md` § State). They are for display only and
  never take part in this comparison.

New code that needs a local version uses the same code. If the version on
local `master`, or on disk, is ever genuinely needed, it is a separate,
explicitly named concept, never substituted for "local version".

In the code: `internal/aurinfo`. `Client.BulkCheck` makes the request,
asks each package's AUR commit (`git.Provider.UpstreamHead`) and
compares; `NewGitLocalResolver` reads the reviewed commit and the local
version (`git.Provider.FileAtCommit`); `ExtractFullVersion` builds the
version string. Local reads run under `git.GitTimeout`.

### Decision History

| Issue | Decision | Why |
| --- | --- | --- |
| #331 | Unknown never reads as up to date | A failed or partial check must not hide an update |
| #402 | Every package gets one result, with a reason when unknown | Nothing is silently skipped |
| #426 | Compare with the reviewed commit, not local `master` | `master` mixes the AUR moving with reviewed work not merged yet |
| #433 | Compare same/different, not higher/lower; build the version string as the AUR does; computed values are unknown | The reviewed commit is one of the AUR's own; aur-curator does not run shell code |
| #434 | VCS packages compare their plain `pkgver`; `pkgver()` is ignored | A different version string is still a later AUR commit. Before #434 the code meant to treat `pkgver()` as not readable, but only noticed it on the PKGBUILD's first line, so real VCS packages were already compared this way |
| #442 | Compare the AUR commit (`git ls-remote`) with the reviewed commit; versions are shown only; the AUR request stays | A new AUR commit with the same version string was not seen, and a computed version was never checked. The request still tells a deleted package (its git repository stays) |

## Update

`aur-curator <config-file> update` is the daily step after
`pacman -Syu`: it checks every curated package against the AUR, offers a
Fetch where the AUR has moved past the reviewed commit, and ends by
saying what happened. Its exit status tells a wrapper whether there is
anything to review. It is CLI-only, takes the workspace lock, and never
installs anything.

### Scan

The AUR check (§ AUR Version Check) covers every curated package. If the
catalog cannot be read or the AUR request fails, `update` stops before
asking anything (exit 1).

Each package ends the scan as one of:

| Outcome | When | Reported |
| --- | --- | --- |
| Up to date | The AUR commit is the reviewed commit | Counted |
| Stale | The AUR has a later commit | Offered (§ Offer) |
| Not checked | Not on the AUR (§ AUR Version Check, Results) | Named with the reason. Does not affect the exit status: it is a property of the package, true on every run, not a failure of this one. |
| Check failed | AUR check failed, or no reviewed commit (§ AUR Version Check, Results); or, for an approved review, whether its commit is merged cannot be checked | Named with the reason. Exit 1. |

A package whose merge check failed is still offered if it is stale: it
is treated as not merged (fail-closed) and asked about on its own
(§ Offer), and the failure is named.

A package with a pending review that the AUR has not moved past prints
`<pkg>: review pending; it covers the AUR's current commit.`

### Offer

A Fetch that brings a new upstream commit replaces the stored review with
a new Pending one (§ Transition Matrix, note 2). Stale packages are
offered in two groups, by what that would discard:

1. **Asked one at a time, with a warning** — a pending review (its notes
   and findings), or an approved review not merged yet (the approval).
   Prompt: `[y/n/q]`.
2. **Nothing to discard** — approved and merged, or rejected. Listed
   first when there is more than one, then asked one at a time. Prompt:
   `[y/n/a/q]`.

| Answer | Meaning |
| --- | --- |
| `y`, `yes` | Fetch this package |
| `n`, `no` | Skip this package |
| `a`, `all` | Group 2 only: fetch this package and every remaining one in group 2 without asking |
| `q`, `quit` | Skip this package and every remaining one, in both groups |

Answers are case-insensitive. Anything else is asked again with a hint.
End of input (EOF) is `q`. Any other error reading the answer is `q` and
a failure (exit 1). Packages skipped by `q` are named:
`Aborted. Skipped: a, b.`

Each Fetch prints its outcome: a review was started for the new commit,
there was no new upstream commit, or it failed with the reason. A Fetch
that ran but could not read the upstream commit (no review step ran)
counts as failed.

### Summary and Exit Status

The last line answers: did anything change, and is there anything to
review?

- Every package up to date (nothing stale, not checked or failed):
  `All N curated packages match the AUR.`
- Otherwise one line, with only the non-zero parts, in this order:
  `Fetched 2 (new reviews pending: yay, broot); 1 skipped; 1 failed; 1 not checked; 3 up to date.`
  "Fetched" counts Fetches that completed; the names are those that
  started a review. "Skipped" counts packages answered `n` or skipped by
  `q`.

Before the summary line, every failed package is named with its reason
(stderr), and every not-checked package with its reason (stdout).
"Update complete." is no longer printed.

| Exit | Meaning |
| --- | --- |
| 0 | Completed. Nothing failed and no curated package has a Pending review. |
| 10 | Completed. Nothing failed, and at least one curated package has a Pending review when `update` ends: started by this run, already pending, or stale and not fetched. Open the TUI to review. |
| 1 | A check or a Fetch failed, reading an answer failed, or `update` could not start (workspace lock held, catalog unreadable, AUR request failed). Takes precedence over 10. |
| 2 | Usage error. |

An approved review that is not merged does not make the exit 10: what is
left there is a merge, not a review.

## Outdated

`update` is the only other way to ask which curated packages the AUR has
a new commit for, and it is interactive and fetches. Scripts need
the answer alone: a status bar module (waybar, polybar) that runs a
command every few minutes and shows its output, a shell greeting, a
timer. `aur-curator <config-file> outdated` prints that list and changes
nothing. It is the counterpart of `yay -Qua`.

### What It Does

It runs `update`'s scan (§ Update, § Scan) and stops there: one AUR
request, and local reads only. It never fetches, creates or changes a
review, writes a store, or writes the error or activity log. Like every
other command it takes the workspace lock, so it does not run while the
TUI or another command is open (exit 1, with the usual message).

### Output

One line on stdout per stale package, in catalog order:

```text
pfetch 1.11.0-1 -> 1.12.0-1
yay 12.4.1-1 -> 12.4.2-1 (older review pending)
broot 0.44.1-1 -> 0.45.0-1 (approved, not merged)
rua 0.19.10-1 (6e572fa -> 9b1c2d3)
```

- The left version is the reviewed commit's, the right one the AUR's
  (§ AUR Version Check). The right one is not necessarily higher. When
  the AUR's commit is new but its version string is the same, the
  version is followed by the reviewed and the AUR's short commit hashes
  (#442).
- The marker says what a Fetch would discard (§ Offer): a pending review
  for an older version (`older review pending`), or an approved review
  not merged yet (`approved, not merged`). Merged and rejected reviews
  have no marker.
- `->` is ASCII, so scripts can split on it. The number of lines is the
  number of stale packages.

What is not listed:

| Scan outcome | Shown |
| --- | --- |
| Up to date, including a pending review that already covers the AUR's version | Nothing |
| Not checked (not on the AUR) | Nothing. A property of the package, true on every run; `update` and the Dashboard name it |
| Check failed | Its name and reason on stderr |

### Exit Status

| Exit | Meaning |
| --- | --- |
| 0 | Completed, whether or not anything was listed |
| 1 | A package's check failed (the stale ones are still listed), or `outdated` could not start or scan (workspace lock held, catalog unreadable, AUR request failed) |
| 2 | Usage error |

Errors go to stderr only. A status bar running `outdated` every few
minutes while the AUR is down would otherwise fill the error log with the
same line.

### Decision History

| Issue | Decision |
| --- | --- |
| #403 | A separate `outdated` command rather than `update --list`; lists stale packages only, with the Fetch-discard markers; takes the workspace lock like every command; no log writes; exit 0 or 1 |

## Check (Consistency)

`aur-curator <config-file> check` cross-checks the curated package list
against aur-curator's own stored records and build output. It is
CLI-only and takes the workspace lock, so it never runs while the TUI is
open or a build is running.

It fixes some problems automatically and only reports others. It
reads the clones and asks Gitea for the organization's repositories (check
5), and reads the local pacman repository (check 3), but never changes any
of them. Check 4 starts the build
sandbox, which runs no package code.

| Check | What it looks for | Action |
| --- | --- | --- |
| 0 | Workspace root or `.aur-curator/` missing or not a directory | Fails immediately (exit 1) |
| 1 | A catalog package with no Review record, or an unreadable one | Report |
| 1 | A directory in the workspace root whose name is not a package name (`domain.md` § Package → Name) | Report |
| 1 | A name in the config's `buildNetwork` that is not a catalog package (`domain.md` § WorkspaceConfig, #522) | Report. It gives nothing the network; remove it or fix the spelling. |
| 1 | `.aur-curator/packages/<pkg>/` for a package no longer in the catalog | Delete. A directory there whose name is not a package name is reported, never deleted (#504). |
| 2 | A Build record listing an artifact ID whose record is missing | Remove the reference. A reference to an artifact record that exists but cannot be read is kept and reported. |
| 2 | Artifact records for packages no longer in the catalog | Delete |
| 2 | Artifact records from builds other than the package's last success | Delete |
| 2 | Artifact records that cannot be read | Report, one finding per record |
| 2 | Build directories under `.aur-curator/builds/` that no build record or artifact record references | Delete. Skipped with a finding if any build or artifact record cannot be read, because then no directory is known to be safe. |
| 2 | A latest build that succeeded but is not the last success: aur-curator stopped between saving the two records (#631) | Report. Remedy: build again. |
| 3 | `repo-add`'s lock file in the repository directory (§ Lifecycle Transitions, note 14) | Report, saying whether a `repo-add` is running or the lock can be deleted. |
| 3 | A successful build whose artifact file is missing from its build directory | Report |
| 3 | A repository database entry whose file is missing from the repository directory, or whose file's SHA-256 differs from the entry's `%SHA256SUM%` | Report. Remedy: rebuild, Confirm, Publish (or re-run `repo-add` by hand with the right file). |
| 3 | A last success not marked Published, though some or all of its artifact checksums are in the repository database | Report. Remedy: Confirm (if Built), then Publish. |
| 3 | A last success marked Published, though not all of its artifact checksums are in the repository database | Report. Remedy: rebuild, Confirm, Publish; if the removal was intended, `remove` the package. |
| 4 | The build sandbox cannot be set up (`bwrap` missing, too old, or refused by the kernel), or its self-test fails a check (`domain.md` § Build → Build Environment) | Report, one finding per failing check, with its detail. Every build would fail the same way (#496). |
| 5 | A clone that is not a git repository, has no `upstream` or `origin` remote, or has no `master` | Report. Remedy: `remove`, then `import`. |
| 5 | A clone that is not on `master` | Report. Remedy: `git -C <clone> switch master` (§ Merge, #637). |
| 5 | A reviewed commit that is in `master` but not on Gitea | Report. Remedy: the command that pushes that commit; if the review's range is empty, `remove`, then `import` and review. |
| 5 | A package without a repository on Gitea | Report. Remedy: create an empty one of that name on Gitea; for a merged package, then as in the row above. |
| 5 | A repository in the Gitea organization that is not a package here | Report. Remedy: delete it on Gitea if it is not needed; an `import` of that name fails until then. |
| 5 | Gitea's list cannot be read | Report: not checked. The rows that need no list still run. |
| 5 | `.aur-curator/importing/<pkg>/`, left by an interrupted Import (#629) | Delete |
| 5 | `.aur-curator/removing/<pkg>/`, left by an unfinished Remove (#630) | Report. Remedy: `remove <pkg>`. |

Check 5's rules (#631):

- **"On Gitea"** means that Gitea lists the repository as not empty and the
  clone's `origin/master`, which every successful push sets, contains the
  commit. The ref alone is not enough: it stays when the repository is
  deleted. Without Gitea's list, only the ref is used.
- **Only the reviewed commit counts.** The user's own commits on `master`
  are never pushed by Merge, and are not a finding.
- **A push is suggested only for content a review showed.** An Import or
  Remove interrupted before #629 and #630 could leave a package whose
  `master` already had everything when its review was created. That review's
  range is empty (it starts at the reviewed commit), so nobody has seen
  the content, and it must not be pushed.
- Nothing is fetched or pushed. Gitea is asked once, within 60 seconds.

Check 4 runs the self-test in a throwaway directory under
`.aur-curator/`, removed afterwards, with the paths a build uses. It
needs no package. It runs the policy of a build without the network,
so its `network` check (no interface but `lo`, no abstract socket)
covers every package not in `buildNetwork` (#522).

The check 3 repository rows are explained in § Published: Stored Flag, Its
Limits, and Drift Detection. A missing repository database means nothing
has been published yet. It is not an error. An artifact with an empty
checksum never matches a database entry. If the repository database or a
repository file cannot be read, the affected comparisons are skipped and
reported as a finding — never counted as a match or a mismatch.

Every deletion is written to the activity log; every failure and
finding to the error log, a finding's details (paths, checksums) to the
debug log (#609). Any
finding, or any report-only problem, makes `check` exit 1. Otherwise it
exits 0.
