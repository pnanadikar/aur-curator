# Domain Model: aur-curator

> Last updated: 2026-11-10
> Status: Active
> Companion docs: architecture.md, interfaces.md, workflow.md, risk-analysis.md
> Code: `internal/domain`

This document defines aur-curator's domain entities: what each one
represents, which attributes are stored and which are derived, and the
invariants that hold. It does not copy the Go types — `internal/domain`
is the listing. Read the code for field names and this document for what
they mean and why they exist. (It replaces the former
`go-domain-structs.md`.)

## Design Principles

- Git owns repository state whenever possible.
- Persist only irreducible information.
- Relationships express ownership, not implementation.
- Entities represent the problem domain rather than UI or storage concerns.

---

1. [Go Mapping](#go-mapping)
2. [Package](#package)
3. [Review](#review)
4. [Finding](#finding)
5. [RiskAssessment](#riskassessment)
6. [Build](#build)
7. [Artifact](#artifact)
8. [GitRepository](#gitrepository)
9. [PackageRepository](#packagerepository)
10. [PolicyConfig](#policyconfig)
11. [WorkspaceConfig](#workspaceconfig)
12. [Workspace](#workspace)
13. [Aggregate Relationships](#aggregate-relationships)
14. [Open Questions](#open-questions)

## Go Mapping

### Rules

- `internal/domain` holds structs, enums, ID types and store interfaces
  only — **no logic**. Behaviour lives in dedicated packages: lifecycle
  derivation in `internal/lifecycle`, severity and risk in
  `internal/policy`, review workflow in `internal/review`.
- Only **stored** attributes become struct fields. Derived values
  (lifecycle state, local and upstream version, `Finding` severity,
  repository status) are never fields; they are computed on read.
- Relationships are expressed by typed IDs or by the package name, not by
  pointers between entities.
- Store interfaces are declared beside the struct they persist
  (`ReviewStore` in `review.go`, `BuildStore` in `build.go`,
  `ArtifactStore` in `artifact.go`; the last moved there in #394). Stores
  only store: they never derive lifecycle, compute status, or validate Git
  state. The implementations are in `internal/store/json` and write under
  `<rootPath>/.aur-curator/`, never inside a package's own git repository.
- Three entities have no store: `WorkspaceConfig` and `PackageRepository`
  are built from the config file at startup, and `PolicyConfig` is not
  persisted yet (§ PolicyConfig).
- The storage format is an implementation detail and never appears in
  `internal/domain`.

### Files

| File | Contents |
| --- | --- |
| `ids.go` | ID types |
| `id_generators.go` | `NewFindingID`, `NewRiskAssessmentID` |
| `review.go` | `Review`, `ReviewStatus`, `FindingsStatus`, `ReviewStore`, `ErrNotFound` |
| `finding.go` | `Finding` |
| `risk_assessment.go` | `Severity`, `RiskAssessment` |
| `build.go` | `BuildStatus`, `Build`, `BuildStore` |
| `artifact.go` | `Artifact`, `ArtifactStore` |
| `repository.go` | `PackageRepository` |
| `policy_config.go` | `PolicyConfig` |
| `workspace.go` | `Secret`, `WorkspaceConfig` |

### Identifiers

- **`PackageName`** is a package's sole identifier: its actual name
  (e.g. `yay`). There is no surrogate ID. It is used everywhere a package
  is referenced — `Review.PackageName`, `Build.PackageName`,
  `Artifact.PackageName`, and every store's key. (Earlier drafts had a
  `PackageID` plus a redundant `Name` field; resolved to `PackageName`
  alone.)
- **`ReviewID`** is deterministic: `<name>@<upstreamCommit>`
  (§ Review Identity).
- **`FindingID`** and **`RiskAssessmentID`** have no natural key and are
  random 128-bit hex values from `id_generators.go`. `ReviewID` and
  `PackageName` must never be generated this way.
- **`WorkspaceID`** and **`PolicyConfigID`** exist only for
  `PolicyConfig`'s fields, which reference nothing persisted; outside
  `internal/domain` they appear only as filler values in test fixtures
  (§ PolicyConfig). `GitRepositoryID` and `PackageRepositoryID` were
  removed with the structs that used them (#407).

### Concepts Without a Live Go Type

**Package** and **Workspace** are real domain concepts with no struct.
Packages are handled by `PackageName` throughout, with each relationship
resolved through a store, and the application works with
`WorkspaceConfig` directly. The structs that once stood for them were
never used, and were removed with the ID types only they used (#407).
Their sections below describe the concepts.

---

## Package

### Purpose

Represents one curated AUR package managed by aur-curator. A package is
curated if and only if its directory exists under the workspace root —
Package Catalog discovers the set live (`interfaces.md` § Package
Catalog).

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| name | Canonical package name | Stored — `PackageName` |
| lifecycleState | Current workflow state | Derived — § Lifecycle, `internal/lifecycle` |
| localVersion | Version at the reviewed commit (`Review.UpstreamCommit`), whatever the review state | Derived — from a committed `PKGBUILD`, never the working tree (`workflow.md` § Local Version) |
| upstreamVersion | Latest upstream version | Derived |
| origin / upstream | Personal Gitea repository / AUR repository | Convention — the `origin` and `upstream` remotes of the clone at `<rootPath>/<name>`; not stored (§ GitRepository) |
| currentReview | Active review, if any | Relationship — `ReviewStore.Get(name)` |
| latestBuild | Most recent build attempt, any status | Relationship — `BuildStore.Get(name)` |
| lastSuccessfulBuild | Most recent successful build — the basis of Built / Confirmed / Published | Relationship — `BuildStore.GetLastSuccess(name)` (§ Build → Latest Attempt and Last Success) |
| artifacts | Artifacts of the last successful build | Relationship — `ArtifactStore.GetArtifactsByPackage(name)` |
| published | Whether the last success is published | Derived — the last success's `published` flag (§ Artifact) |

These relationships are resolved through the stores, keyed by name.
There is no `Package` struct (§ Go Mapping → Concepts Without a Live Go
Type).

### Name

A package name follows the AUR's rule: lowercase letters, digits and
`. + _ -`, starting with a letter or a digit (`^[a-z0-9][a-z0-9.+_-]*$`,
as aurweb checks it; stricter than makepkg's, which also allows `@`).
Every valid name is a single path element that cannot start with `-`.
One check, `internal/pkgname`, is applied wherever a name enters (#504):

- the CLI's `<package-name>` argument (`import`, `remove`): a usage
  error, before the config is read;
- the catalog scan: a directory in `rootPath` with any other name is not
  a package; it is reported (`interfaces.md` § Package Catalog);
- the store: `StorePaths.PackageDir`, and every per-package store path
  built on it, refuses any other name;
- the config's `buildNetwork` entries: a config error (§ WorkspaceConfig,
  #522).

### Lifecycle

```text
Review Pending → Approved → Merged → Built → Confirmed → Published
      └──────→ Rejected
```

Lifecycle state is **derived, never stored**. Transitions, their guards,
and their failure outcomes are defined in `workflow.md` § State Transitions
and Action Availability (the transition matrix) and are not repeated here.
This section defines what each state means and how it is derived
(`internal/lifecycle`, #312, #309):

1. **No review** → `Not Reviewed`.
2. **Review Pending / Rejected** → that state, from `Review.status`. The
   review's status takes precedence over everything below.
3. **Approved, reviewed commit not yet merged** into local `master` →
   `Approved`. "Merged" means `Review.upstreamCommit` is contained in local
   `master` (an ancestor of HEAD); with fast-forward-only Merge it is HEAD
   itself (`workflow.md` § Merge).
4. **Approved and merged** → derived from the package's **last successful
   build**, and only if that build is of the current local `master` HEAD
   (`Build.reviewedCommit == HEAD`; if HEAD is unknown, no build counts):
   - no such build → `Merged`
   - built, not confirmed → `Built`
   - confirmed, not published → `Confirmed`
   - confirmed and published → `Published`

`Published` is the final state. Whether a package is installed on a given
machine is pacman's concern, not lifecycle: aur-curator never installs or
uninstalls packages (`workflow.md` § Installation, #351).

Consequences:

- A build of an earlier commit never counts. After a new upstream commit is
  merged, the package derives as `Merged` until that commit itself is built,
  even though the previous version's artifacts may still be published.
- The **latest build attempt** never affects lifecycle. A running, failed,
  or cancelled build leaves the state exactly where the last success put
  it; the attempt's outcome is shown separately (build status, Failed card).
- `Confirmed` is a distinct state, not a flag within `Built`.

`Unknown` and `Fetched` are not states: Import creates a `Review` record
synchronously (`workflow.md` § Import, #156), so a package's first
observable state is `Review Pending`. When a read that the derivation
needs fails, the screens show the state as *unknown* (`workflow.md`
§ Dashboard / Package Details, #404). That is a display of a failed read,
not a lifecycle state, and nothing is stored. There is no `Build Pending` state
either — a build holds `BuildPending` only briefly as an internal
initialization marker before becoming `BuildRunning`.

`Confirmed` is a workflow gate, not a content check — it applies
package-wide to the artifact(s) of the last successful build as a single
unit, requiring explicit user acknowledgement before Publish. Before the
user confirms, aur-curator shows what each artifact installs with special
power (§ Build → Confirmed, #525); it verifies nothing and blocks
nothing.

### Relationships

- has one current Review (§ Review → Review Scope: Current, Not Historical)
- has a latest build attempt and at most one last successful build
- has the Artifacts of its last successful build
- belongs to one Workspace

---

## Review

### Purpose

Captures the current human review of a specific upstream repository state.
A Review brings together the review findings, the policy-derived risk
assessment, and the reviewer's decision as a single auditable unit.

Code: `review.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Unique identifier, deterministic from packageName@upstreamCommit — see § Review Identity | Stored |
| packageName | Reviewed package | Stored |
| upstreamCommit | Commit reviewed — the end of the reviewed range | Stored |
| baseCommit | Start of the reviewed range: the merge base of local `master` and `upstream/master` when the review was created; empty on a first review (Import), meaning "nothing reviewed before" — see § Reviewed Range | Stored |
| status | Pending / Approved / Rejected | Stored |
| decisionTime | Approval or rejection timestamp | Stored |
| reviewerNotes | Optional notes, captured on approval | Stored |
| rationale | Optional explanation, captured on rejection | Stored |
| findings | Findings produced during review (may be empty; see findingsStatus) | Stored |
| findingsStatus | Not Run / Run — distinguishes "never analyzed" from "analyzed, zero findings" | Stored |
| riskAssessment | Policy Engine's aggregate risk rollup, computed once when the decision is recorded — see § RiskAssessment | Stored — nil until decided, and stays nil if the review was decided without analyzers having run |
| aur | The AUR's maintainer record as this review's analysis read it: maintainer (or orphaned), co-maintainers, when it was read, and this review's ID — see § AUR Record | Stored — nil until the analyzers run and the read succeeds; frozen at the decision, since nothing changes it after (#495) |
| aurInfo | The package's first-submitted date, votes and popularity as the same read reported them; shown on the Findings tab, not a finding | Stored — nil when `aur` is nil (#495) |
| aurError | Why the AUR record could not be read during analysis | Stored — empty when the read succeeded or never ran (#495) |
| priorAur | The last recorded maintainer record from an earlier review, which this review's analysis compares against — see § AUR Record | Stored — set when the review is created; nil on a first review and on reviews that predate #495 |

### Ownership

Owns review decisions and metadata that cannot be reconstructed from Git.
The trust decision itself (outcome, rationale, timestamp) is not a separate
entity — there is no `Decision` struct. It is carried directly by
`status`, `rationale`, and `decisionTime` above.

### Lifecycle

Pending → Approved or Rejected. Once decided, status and decisionTime are
immutable. `status` is **stored, not derived**: it is the decision record,
and is never widened with values such as "Merged" — whether the reviewed
commit is merged is a Git fact (§ Package → Lifecycle, rule 3).

### FindingsStatus

`findingsStatus` and `findings` together represent three distinct states.
They must never collapse into one another, in storage or in the UI:

| findingsStatus | findings | Meaning |
| --- | --- | --- |
| `not_run` | nil/empty | Analyzers were never run for this review |
| `run` | empty | Analyzers ran and found nothing |
| `run` | non-empty | Analyzers ran and found N issues |

The Review screen's Findings tab label (`Not Run` / `0 findings` /
`N findings`) depends on this distinction.

Only a complete analyzer run sets `run`. If any analyzer fails, or the run
is cancelled, nothing is saved: `findingsStatus` and `findings` keep their
previous values and the failure is reported, so a failed analyzer never
reads as one that found nothing (#410).

### Review Scope: Current, Not Historical

A Review is anchored to a specific fetched upstream commit
(`upstreamCommit`), compared against local `master` at that moment — it is
an event record answering "should this specific incoming commit be
trusted?", not a live status of local state. The exact range it covers is
stored (`baseCommit` → `upstreamCommit`, § Reviewed Range), so the review
shows the same changes before and after Merge.

`ReviewStore` holds a single, current Review per package — not a history
of all past reviews. When a new upstream commit is fetched:

- If the existing stored Review is still Pending, it is replaced by the
  new comparison (the old Pending review was never decided, so nothing is
  lost).
- If the existing stored Review is terminal (Approved or Rejected), it is
  **overwritten** by a new Pending review for the new comparison. The
  superseded review's reviewerNotes, findings, and rationale are not
  retained past this point.

What survives regardless: Git history still shows which commit was
reviewed, merged, and built (see `architecture.md` § Git is an Audit
Trail) — this model only forgoes retaining the *reviewer's* notes/findings/
rationale for superseded reviews, not the fact that a review and merge
occurred. This was a deliberate simplicity tradeoff over a fully historical
Review log, made explicitly rather than left as a gap.

One thing does survive the overwrite: the last recorded AUR maintainer
record, carried into the new review as `priorAur` (§ AUR Record). The AUR
reports only the current maintainer, so a change can only be detected
against a record kept from before (#495).

### AUR Record

When a review's analyzers run, aur-curator reads the package's record
from the AUR (RPC v5 `info`) and stores it on the review as `aur`: the
maintainer, or that the package is orphaned, and the co-maintainers. The
AUR is not read anywhere else: Approve and Reject stay offline, and
Fetch and Import do not read it (#495).

A new review gets `priorAur` when it is created, from the review it
replaces:

- that review's `aur`, if it was decided and has one;
- otherwise that review's own `priorAur`. A review approved without
  analysis has no `aur` and passes the older record on; so does a
  Pending review replaced before any decision. An undecided analysis is
  never carried;
- nil when there is no earlier review (Import).

After the analyzers, the review engine compares `priorAur` with `aur`. A
different maintainer, orphaning, adoption, or a co-maintainer added or
removed is a `maintainer_changed` finding (Medium), whose summary names
both sides and the date of the record it compares against. When a review
was approved without analysis, a change is therefore flagged at the next
analysed review, not lost.

No finding is made when either side is missing: a first review, a review
from before #495, or a failed read. The Findings tab says which, so a
check that did not run is never silent. A failed read does not fail the
analysis: the analyzers' findings are saved, and `aurError` says why the
record was not read. Cancelling the analysis saves nothing, as before.

The AUR gives the current maintainer only and no history of who pushed
which commit. A takeover of the maintainer's account (same name) is not
detected here; `pgp_key_changed` and the diff remain the defence
(`threat-model.md` S5).

### Review Identity

`Review.ID` is derived deterministically from `PackageName` and
`UpstreamCommit` (e.g. `"yay@9f8e7d6"`), not a randomly generated
identifier. This follows directly from Review Scope above: because a
package has exactly one current Review, tied to a specific
`(PackageName, UpstreamCommit)` pair, that pair is already a natural key
— generating a separate random ID would only obscure the audit
relationship Git already encodes. A deterministic ID also has a useful
side effect: if review initiation is ever invoked twice for a package at
the same upstream commit, it produces the same ID rather than two IDs for
what the domain model treats as one review.

The ID is also what keeps a decision attached to the review it was made
on. Analyses and decisions name the review they act on by its ID, and the
Review Engine refuses them (`ReviewChangedError`, nothing recorded) when
the stored review has a different one — when a Fetch replaced it while it
was on screen (#399; `workflow.md` § State Transitions, note 15).

### Reviewed Range

The changes a Review covers are the range `baseCommit` → `upstreamCommit`:
upstream's commits and file changes since `baseCommit`. Both ends are
stored, and everything that shows or inspects the review uses them — the
Review screen's commits, file diffs and comparison summary, and the
analyzers. None of them read the live `master...upstream/master`.

`baseCommit` is set once, when the review is created, and never changes.
A review is created by Import, by Fetch, and at TUI startup for a
package that has none (import's review step failed, or the record was
deleted; #401, #547). Startup creates it before the program starts,
while nothing else can be writing. During a session nothing else creates
a review: loading a package only reads, and a package without a review
shows Not Reviewed until Fetch.

Its value, whichever creates the review:

- **Normal case:** the merge base of local `master` and `upstream/master`
  at that moment — the last upstream commit already in `master`. If
  `master` carries local commits that are not on upstream (#316), the base
  is still that upstream commit, not the local tip; local commits are
  never part of the reviewed range.
- **First review (Import):** empty. Import's placeholder `master` has no
  content and no history shared with upstream, so there is no base: the
  range is the whole of `upstream/master`'s history, and every file is an
  addition (diffed against the empty tree, `workflow.md` § Import).

**Why it is stored (#387).** Earlier this section argued that the local
side of the comparison was determined by the package and the upstream
commit, so it needed no field. That holds for identity — `(packageName,
upstreamCommit)` is still the natural key (§ Review Identity) — but not for
showing the review. Merge moves `master` to `upstreamCommit` itself
(fast-forward, or a reset on the first merge after Import), after which the
live `master...upstream/master` is empty and the start of the reviewed
range can no longer be derived from Git. The reflog was considered and
rejected: it mixes in manual moves of `master`, records the first
post-Import merge as a reset, is local to one clone, and expires. The base
is therefore irreducible state and is stored ("Store Only Irreducible
State", `architecture.md`).

**If a stored commit is missing** from the repository (possible only after
a manual history rewrite and garbage collection), the Review screen shows
an error naming the missing commit instead of a diff. It never falls back
to the live comparison, which would show something other than what was
reviewed.

A new Fetch while a Review is Pending replaces that Review (with a new
base) rather than reconciling two live comparisons (§ Review Scope:
Current, Not Historical). Local `master` is an ordinary git repository and
commits can reach it from outside the app; because the base is recorded
rather than recomputed, such commits do not corrupt the reviewed range.
They are unreviewed, and are detected and flagged rather than blocked
(`workflow.md` § Local Commits Not on Upstream, #316).

### ReviewStore

- `Get(name)` returns the package's one current Review, or `ErrNotFound`.
- `Save(name, review)` overwrites it.
- `Delete(name)` removes it; used when a package is removed from curation.

The JSON implementation writes
`<rootPath>/.aur-curator/packages/<name>/review.json`. `RiskAssessment` is
nested inside `Review` rather than stored separately, because `Review` is
the only record `ReviewStore` persists.

### Relationships

- belongs to one Package
- contains many Findings
- contains at most one RiskAssessment

---

## Finding

### Purpose

Represents a single observation produced by an analyzer.

Code: `finding.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Identifier (random, `NewFindingID`) | Stored |
| reviewID | Owning review | Stored |
| analyzer | Producing analyzer | Stored |
| category | Checksum, URL, PKGBUILD, etc. | Stored |
| severity | Low / Medium / High | Derived — computed by Policy Engine from `category` via default/user-override mapping, not assigned by the analyzer |
| summary | Short description | Stored |
| details | Supporting evidence (opaque JSON, shape owned by the analyzer) | Stored |
| location | Optional file/line reference | Stored |

### Ownership

Owned by a Review. `severity` is not owned by Finding itself and is never
a field — it is computed on read by Policy Engine from `category`, so two
identical categories always resolve to the same severity at a given point
in time, but that resolution can change if the user's policy overrides
change. Severity only becomes stored inside a `RiskAssessment` snapshot.

### Lifecycle

Created during analysis → Presented → Replaced with the Review

### Relationships

- belongs to one Review

---

## RiskAssessment

### Purpose

Represents the Policy Engine's objective assessment of a Review's findings.
Computed as an aggregate rollup of the severities of the Review's Findings
— one per Review, not one per Finding — it records the evaluated risk
independently of the human review decision.

Code: `risk_assessment.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Identifier (random, `NewRiskAssessmentID`) | Stored |
| reviewID | Assessed review | Stored |
| highestSeverity | Highest severity among the review's findings | Stored (snapshot) |
| countBySeverity | Count of findings per severity | Stored (snapshot) |
| policyVersion | Policy Engine mapping version in effect when computed | Stored |
| rationale | Optional explanation | Stored |

`Severity` has the three values defined in `risk-analysis.md`: `low`,
`medium`, `high`.

### Ownership

Owned by a Review. Computed once by Policy Engine and frozen — unlike
Finding.severity, which is derived live and can change if policy overrides
change, RiskAssessment is a point-in-time audit snapshot: it records what
the reviewer actually saw at decision time, tagged with the policy version
that produced it. This mirrors "Git is an audit trail," extended to the
review record itself.

Its fields look derived but are deliberately stored; this is the one
exception among values that are otherwise computed on read.

### Lifecycle

Computed when the decision is recorded → immutable thereafter

### Timing

A RiskAssessment is computed exactly once, in `RecordDecision`, at the
moment `status` changes from Pending to Approved **or** Rejected — not
when analysis finishes. It is an audit record of what the reviewer saw,
so it is made for both outcomes. Until then, finding severity is resolved
live (`risk-analysis.md` § Severity Over Time).

It is computed only if analyzers ran (`findingsStatus = run`). A review
decided without analysis has **no** RiskAssessment — nil, not an empty
one — so "never analyzed" stays distinguishable here too (§ Review →
FindingsStatus).

Two details of the stored values:

- With zero findings, `highestSeverity` is `low` and `countBySeverity` is
  empty. Read the counts, not `highestSeverity` alone, to tell "nothing
  found" from "only low findings".
- `policyVersion` comes from the active `PolicyConfig`, which is empty
  today (§ PolicyConfig), so it is currently an empty string.

### Relationships

- belongs to one Review

---

## Build

### Purpose

Represents a single build execution for an approved commit. It provides the
audit trail linking the reviewed source revision to the produced artifacts.

Code: `build.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Build identifier | Stored |
| packageName | Owning package | Stored |
| backend | Builder used: `makepkg+bwrap`, makepkg in the sandbox (§ Build Environment, #496). Builds before #496 say `makepkg` | Stored |
| status | Pending / Running / Success / Failed | Stored |
| startTime | Build start | Stored |
| endTime | Build completion (nil while running) | Stored |
| logLocation | Build log reference | Stored |
| reviewedCommit | Local `master` HEAD commit that was built (the merged, reviewed commit; see § Local Commits Not on Upstream in `workflow.md` for the exception) | Stored |
| artifactIDs | Produced artifacts | Relationship — `ArtifactID`s |
| confirmed | User's explicit acknowledgement gating Confirmed → Published. Meaningful only on the last-success record | Stored |
| confirmedAt | Confirmation timestamp (nil until confirmed) | Stored |
| published | Set when Publish succeeds. Meaningful only on the last-success record — see Artifact `published` | Stored |
| publishedAt | Publication timestamp (nil until published) | Stored |
| lastSuccessBuildID | ID of the package's last successful build | Stored |
| lastFailureBuildID | ID of the package's last failed build (its directory, log and workspace are kept for inspection) | Stored |

Every record the build engine saves carries both `lastSuccessBuildID` and
`lastFailureBuildID` (#308), so an interrupted build never loses them.

### Lifecycle

Pending → Running → Success or Failed. A successful build becomes the
package's last success; `confirmed` and then `published` are set on it by
the manual Confirm and Publish steps.

### Build Environment

Every build runs `makepkg` inside a bubblewrap (`bwrap`) sandbox (#496;
why: `threat-model.md` § The Sandbox). There is no unsandboxed backend:
if the sandbox cannot be set up, or its self-test fails, the build
fails and nothing runs.

**Filesystem.**

| Path | Inside the sandbox |
| --- | --- |
| `/usr`, `/etc`, `/opt`, `/sys`, `/var/lib/pacman` | Read-only |
| `/bin`, `/lib`, `/lib64`, `/sbin` | Symlinks into `/usr`, as on Arch |
| `/dev`, `/proc` | Fresh (`--dev`, `--proc`) |
| `/tmp`, `/var/tmp`, `/run`, `$HOME` | Empty tmpfs mounts; writes are discarded with the build |
| The build's workspace (`builds/<id>/work/src`) | Writable, at its host path; the only writable host path |
| Everything else: `/home`, `/root`, `/mnt`, `/media`, `/srv`, the rest of `/var`, `rootPath` and `repositoryPath` apart from the workspace, any other mount | Absent. The root is empty, and only the paths in this table are added |
| The config file, `repositoryPath` | Absent; when one is under a read-only tree above, `/dev/null` (a file) or an empty tmpfs (a directory) is put over it |
| The logs (`aur-curator.log`, `debug.log`, their rotated copies) | Absent: they are under `rootPath`'s `.aur-curator/`, of which only the path down to the workspace is there (the `hidden` check below proves it). They have no mask of their own since #602 |
| The user's makepkg configuration file | Read-only, at the path makepkg reads it from inside (below) |
| The PKGBUILD's keys | Read-only, as `$HOME/.gnupg/pubring.kbx` (below) |
| The aur-curator binary | Read-only; it starts the build inside (below) |
| `/etc/resolv.conf`, when it is a symlink into `/run` (systemd-resolved) | Its target is bound back read-only, so DNS still works; the `sockets` check skips only that path |

The filesystem is an allowlist, like the environment: a path nobody
listed does not exist inside, so a new mount or a forgotten directory
is hidden by default. A build that needs a path outside the list fails
loudly; the list grows by a change to this table, never by a fallback.

**makepkg configuration.** `/etc/makepkg.conf` and
`/etc/makepkg.conf.d/*.conf` are read through the read-only `/etc`. Of the
user's files, makepkg reads the first readable of
`${XDG_CONFIG_HOME:-$HOME/.config}/pacman/makepkg.conf` and
`$HOME/.makepkg.conf`. aur-curator picks the same one on the host and
binds it at `$HOME/.config/pacman/makepkg.conf` or `$HOME/.makepkg.conf`
inside, by where it came from. `MAKEPKG_CONF` is not passed, so a build
always reads the system file first.

**Environment.** An allowlist, never the user's whole environment:

- passed when set: `PATH`, `USER`, `LOGNAME`, `LANG`, `LC_*`, `TZ`,
  `TERM`, `MAKEFLAGS`, `PACKAGER`;
- set by aur-curator: `HOME` (the tmpfs); `PKGDEST`, `SRCDEST`,
  `SRCPKGDEST`, `LOGDEST` and `BUILDDIR`, each the workspace; and
  `FAKEROOTDONTTRYCHOWN=1`: in the user namespace the real `chown` to
  root fails (uid 0 is not mapped) with an error fakeroot does not
  ignore, so a `package()` that chowns to root would fail. fakeroot
  then only records the ownership, and the package still says
  `root root`;
- set by bwrap: `PWD`, the workspace (bwrap sets it after changing
  into it). makepkg
  keeps environment values over its configuration files, so these win
  over anything the user's makepkg configuration sets.

**Isolation.** Separate user, PID, IPC, UTS and cgroup namespaces; no
nested user namespaces (`--disable-userns`); `no_new_privs`, so setuid
binaries gain nothing; a new session (`--new-session`); the sandbox ends
when aur-curator does (`--die-with-parent`), so cancel (`^T`) ends the
whole build. Inside, the aur-curator binary joins a new, empty kernel
session keyring and then runs makepkg in its place.

**Network** (#522; why: `threat-model.md` § The network). Only the
download (step 4 below) shares the host's network namespace. Every other
run, the build among them, has a network namespace of its own with only
`lo`: no route out, no host DNS, and none of the host's abstract Unix
sockets. A package listed in `buildNetwork` (§ WorkspaceConfig) shares
the host's network in every run, as builds did before #522.

**Sequence.**

1. **Self-test** under the build's sandbox. Inside: no Unix socket
   accepts a connection (`sockets`); the session and user keyrings are
   empty (`keyring`); `no_new_privs` is set (`nnp`); a user namespace
   cannot be created (`userns`); the environment is exactly the
   allowlist (`env`); `/` holds only the entries in the table above,
   `rootPath` only the path down to the workspace (which hides the
   logs), and the config file and `repositoryPath` cannot be read
   (`hidden`); unless the package is in `buildNetwork`, no network interface but
   `lo` exists and no abstract Unix socket is reachable (`network`).
   On the host: marker files written inside into `rootPath` and
   `repositoryPath` are absent (`writes`). A failure fails the build,
   naming the check. The self-test runs under the policy of the build
   (step 5); the download differs from it only by the network.
2. **Keys.** `makepkg --printsrcinfo` runs in the sandbox with the
   workspace read-only and, like the build, without the network unless
   the package is in `buildNetwork`. Sourcing a PKGBUILD runs its
   top-level code; code that fetches there (tor-browser-bin reads its
   checksums with `curl`) gets nothing, and unless the package is listed
   the build fails here or at step 5. Here when what the fetch leaves
   behind is not a valid PKGBUILD: tor-browser-bin's quoted `curl` leaves
   one empty checksum, which makepkg 7 rejects while reading the file
   (`sha256sums does not allow empty values`). aur-curator reads `validpgpkeys` from
   its output, as `key = value` lines; it never sources the PKGBUILD
   itself. Each value must be a full 40-digit fingerprint, as makepkg
   requires; anything else fails the build, naming the value.
   (`validpgpkeys` is not an architecture-specific array in makepkg's
   schema, so there is no `validpgpkeys_<arch>`.)
3. **Keybox.** On the host, those of the keys the user's GnuPG has are
   exported into a new keybox under `builds/<id>/keyring/`, outside the
   workspace. With none, there is no keybox. A key the user's GnuPG does
   not have does not stop the build, not even when it has none of them:
   `validpgpkeys` names every key that may sign, and only the keys that
   did sign are needed, which is known once the signatures are downloaded.
   The build log names the missing keys. If one of them signed, makepkg
   refuses the source in step 4, before anything is built, and the build
   log says which key to check and how to import it (below, #621, #652).
   makepkg always checks the signatures: it never runs with
   `--skippgpcheck`. A keyring
   gpg cannot read, or a gpg that does not run, fails the build with
   gpg's reason: it is never reported as a missing key (#650).
   Both screens that lead to a build show the keys earlier
   (`tui-package-details.md` § Signing Keys).
   aur-curator never imports, fetches or refreshes a key: importing one
   is the user's decision to trust it.
4. **Download:** `makepkg --verifysource --nocolor` in the sandbox,
   with the network and the keybox: it downloads every source, checks
   its checksums and signatures, and stops. Nothing is extracted and no
   PKGBUILD function runs.
5. **Build:** `makepkg --holdver --noconfirm --nocolor` in the sandbox,
   without the network unless the package is in `buildNetwork`. makepkg
   finds the downloaded sources, checks them again, extracts them and
   runs `prepare()`, `pkgver()`, `build()`, `check()` and `package()`.
   `--holdver` keeps VCS sources at what step 4 fetched.

**Build log.** The first line is written by aur-curator, not makepkg:
`aur-curator: build environment:` and the names of the variables
passed, never their values. aur-curator's other lines all start with
`aur-curator:` too:

- `aur-curator: network: for downloading only` or `aur-curator:
  network: for the whole build (buildNetwork)`, the second line. Package
  Details' Build Log header reads it to name the network the build had;
  a log from before #522 has no such line;
- `aur-curator: sandbox self-test failed: <check>: <detail>`, one per
  failing check (the build stops there);
- `aur-curator: sandbox: abstract sockets reachable: <names>`: the
  abstract Unix sockets (`@` names) a run that shares the host's network
  can reach (the download, and every run of a package in
  `buildNetwork`). In a run without the network, one reachable socket
  fails the `network` check;
- `aur-curator: validpgpkeys: <fingerprints>`, the keys the build got
  (step 3), or the reason they could not be used;
- `aur-curator: validpgpkeys: not in your GnuPG keyring: <fingerprints>
  (going on: …)`, before the download, when keys are missing (#652). It
  is written whatever makepkg's language, which the next two are not;
- `aur-curator: signed by a key not in your GnuPG keyring: <fingerprints>
  …`, after makepkg's output, when makepkg failed with `unknown public key
  <key ID>` and the key ID is the end of a missing key's fingerprint:
  that key signed. Then the advice for those keys only (#621):
  how to check a key before importing it, strongest evidence first (the
  upstream's own list; a distribution that packages the same upstream;
  a key already imported for another package), and that the package's
  `keys/pgp/` and the PKGBUILD's comments come from its author, so they
  help find a key but do not confirm it. Then, per missing key, whether
  the package ships it as `keys/pgp/<fingerprint>.asc` in the kept
  workspace, with `gpg --show-keys <file>` to look at it, and how to
  import it once checked (`gpg --import <file>`, else `gpg --recv-keys
  <fingerprint>`); that no trust or signing is needed (makepkg accepts
  any `validpgpkeys` key in the keyring); and a brief for pasting into
  a search: the package and version, its `url`, the sources whose
  signatures makepkg checks, the keys advised on, and the keys already in
  the keyring. Every line of the advice starts `aur-curator: » `, so the block stands
  out from makepkg's lines. aur-curator does not read the key files: they
  are the PKGBUILD author's, and a file is named only if it and its
  directories are not symbolic links;
- `aur-curator: unknown public key <key IDs>: perhaps a subkey of a key
  not in your GnuPG keyring (<fingerprints>) …`, when keys are missing and
  the key ID ends none of their fingerprints (#652). A signature made by a
  subkey names the subkey, and nothing in it says which key that belongs
  to. The line also names the other two causes, those of #514's line
  below, and the same advice follows, for every missing key;
- `aur-curator: sources downloaded; building without network`, between
  steps 4 and 5, unless the package is in `buildNetwork`;
- `aur-curator: if the build needs the network: add <name> to
  buildNetwork in the config (check why first: prepare(), build(),
  check(); cargo, go, npm)`, right after it. It names the way out
  before the build runs, so it is in the log while a tool retries, even
  if the build is then cancelled and the hint below never comes. The
  action comes first because the log pane cuts long lines (#557);
- `aur-curator: this build had no network (#522); if the package needs
  it, check why in the PKGBUILD, then add <name> to buildNetwork in the
  config`, after makepkg's output, when step 2 or step 5 fails without
  the network. On every such failure, not only on a recognised network
  error: no pattern covers every tool, and some failures (a checksum
  list fetched at the top level) show none. The same text
  is the build's error record's `hint`, for the logs (#607); on screen it
  is short (below);
- `aur-curator: unknown public key <key IDs>: either your copy of
  <fingerprints> is out of date …, or the file is signed by a key not in
  validpgpkeys …`, after makepkg's output, when makepkg failed with
  `unknown public key`, the PKGBUILD names keys and none of them is
  missing (#514, #652). Signatures
  are first checked in the download (step 4), so that is where it
  fails, with the network; the "this build had no network" line above
  never comes with it.
  The signing key
  ID is in none of the keyring's copies: the copy predates the subkey that
  signed, or the signer is another key. The line names both and how to
  refresh a key; aur-curator never fetches or refreshes one. The same
  text is the build's error record's `hint`, for the logs (#607); on
  screen it is short (below). It is matched on makepkg's English output: in another
  language makepkg's own message is all there is.

**A failed build's message (#581).** The error log gets the whole
error (a failure is not activity, #609): the step, makepkg's exit and the last 200
characters of its stderr. The hints are not part of it, since a hint is
a possibility and not the cause (#607): the error record carries their
full forms as `hint`, and its `cause` is makepkg's last `==> ERROR:`
line. The Operations lane and the banner get
one row: makepkg's last `==> ERROR:` line, without that mark (its last
stderr line is nearly always `Aborting...`, which says nothing); with no
such line, its last stderr line that is not `Aborting...`; then each
hint's short form; then `(see the Build Log)`:

```text
[fd] build failed: A failure occurred in build(); no network: if it needs it, check why, then add fd to buildNetwork (see the Build Log)
```

| Hint | Short form |
| --- | --- |
| no network (#522) | `no network: if it needs it, check why, then add <name> to buildNetwork` |
| unknown public key (#514) | `unknown key <key IDs>: stale copy (refresh it) or another signer (check before trusting)` |
| signed by a missing key (#652) | `signed by a key not in your keyring: check it, then import it` (`signed by <n> keys not in your keyring: check them, then import them`) |
| perhaps signed by a missing key (#652) | `unknown key <key IDs>: perhaps one of <n> not in your keyring: check before importing` (`perhaps the one not in your keyring` with one) |

A step other than the build names itself first (`downloading the
sources: One or more PGP signatures could not be verified!`,
`reading the PKGBUILD: …`). Cut to fit, makepkg's line goes first, then
the hints; the pointer stays (`messages.md` P3). Like #514's hint, the
`==> ERROR:` match is on makepkg's English.

**What a build no longer has.**

- `PATH` entries under `$HOME` (`~/.cargo/bin`, `~/go/bin`) do not
  resolve: a build that needs a toolchain installed only in the home
  directory fails. Install it system-wide.
- The network, after the sources are downloaded (step 4), unless the
  package is in `buildNetwork`. A build that downloads anything in
  `prepare()`, `build()` or `package()` (cargo, go, npm dependencies), or
  at the top level of its PKGBUILD, fails until it is listed.
- Language caches in `$HOME` (cargo, npm, go) are empty each time, so
  a build in `buildNetwork` downloads its dependencies again.
- Nothing from `$HOME` but the one makepkg configuration file.
- Files that `package()` extracts from an archive as root-owned lose
  that ownership under the user namespace; `tar --no-same-owner` in the
  PKGBUILD avoids it.

makepkg still runs without `-s`: its own dependency check reads the
pacman database through the read-only `/var/lib/pacman` and stops on a missing
dependency, which the user installs (#351).

The same self-test is `check` 4 (`workflow.md` § Check (Consistency)).
Builds before #496 recorded `backend` `makepkg` and ran unsandboxed
with the user's environment minus a denylist (#473).

### Latest Attempt and Last Success

A package has two build records, both of type `Build`, each with one job:

- **Latest attempt** — the most recent build, any status (Pending, Running,
  Success, Failed). It answers "how did the most recent build go?" and
  drives build-status displays. It never affects lifecycle.
- **Last success** — a full copy of the most recent *successful* build,
  including its commit, artifacts, `confirmed`, and `published`. It answers
  "what is built and publishable?" and is the sole basis of Built /
  Confirmed / Published (§ Package → Lifecycle).

A successful build is written as both. A running, failed, or cancelled
build touches only the latest attempt; the last success is unchanged. The
`confirmed` / `published` fields are meaningful only on the last success —
Confirm and Publish write only there, and readers never take them from the
latest attempt.

If the latest attempt cannot be read when a build starts, the build goes on
with a warning in the error log, and replaces it (#632). The last success
stands in for it, a cancel's restore included. Which build failed last is
then unknown: `check` removes the directory that build left.

Only the last success's artifacts are kept: the previous success's
artifact records and directory are deleted once the new success is saved
(§ Artifact → Lifecycle).

Migration: packages that predate this split have a single record. If it
holds a success, it becomes the last success on first read. If it holds a
failure, the previous success's `confirmed` / `published` flags were
already overwritten; that package has no last success (derives `Merged`)
until its next successful build.

### BuildStore

- `Get` / `Save` address the latest attempt.
- `GetLastSuccess` / `SaveLastSuccess` address the last success (#309).
  Confirm and Publish update only this record.
- `ReadBuildLog` returns a build's log.
- `Delete` removes the latest-attempt record only (used when a cancelled
  first build leaves nothing to restore). The last success is unaffected;
  Remove deletes the whole package store directory.

The JSON implementation stores the two records as `build.json` and
`last-success.json` in the package's store directory.

### Cancellation

A cancelled build is not recorded. Cancelling produces no artifacts and no
outcome, so there is nothing irreducible to store ("Store Only Irreducible
State"); the cancel is in the debug log only, since nothing changed
(#609). Concretely, the build engine restores the package's previous
latest-attempt record (or removes it if this was the first build), deletes
the cancelled build's own directory (log and workspace included), and
leaves the previous failed build's directory and `lastFailureBuildID`
untouched. The last-success record is never touched by a cancel. A
cancelled rebuild therefore leaves the package's derived lifecycle state
exactly as it was before the build started.

If the previous record cannot be restored (or removed), the record on disk
still says Running, so the cancel is reported as a failed build that says
so (#632). The cancelled build's directory is then kept, since the record
names it, and the next TUI start marks the build failed (§ Interruption).

### Interruption

A build whose process ends without finishing — aur-curator quit while it
ran, crashed, was killed, or the machine lost power — leaves its
latest-attempt record at Pending or Running, because the build engine never
got to finish it. Unlike a cancel, nothing restores the previous record at
that moment.

At the next TUI start, before any operation runs, every latest-attempt
record still at Pending or Running is marked failed, with the same effect
as an ordinary failure: it becomes the package's last failure (its log and
workspace stay inspectable, and its directory is referenced and purged by
the next failure), and the previous failed build's directory is purged. A
closing line is appended to its log saying it was interrupted, and the
activity log records it (a `build` record with `status=interrupted`
and its `build_id`, #609). The
last-success record is never touched, so an interrupted rebuild leaves the
derived lifecycle state as it was. Recovery is idempotent.

Recovery is only safe because the TUI holds a single-instance lock on the
workspace (an exclusive `flock`, released by the kernel when the process
exits for any reason): while it is held, a Running record cannot belong to
a live build. The CLI never builds and never recovers.

A build runs in a workspace inside its own build directory,
`.aur-curator/builds/<build-id>/work/` (the package is cloned into
`work/src`), never in the system temp directory (#307). Successful and
cancelled builds remove their workspace. When a build fails after its
pending record is saved, the workspace is kept for inspection, and its path
is appended to the build log and named by the failed build's error record
(`kept`, #607). It stays until
the package's next failed build purges the previous failure's directory,
workspace included, or until `remove` deletes the package's build
directories. An interrupted build's workspace follows the same rule, since
recovery makes it the last failure. If the build fails before its pending
record is saved (the clone, or that save itself), no record names it, so
its directory is removed at once; if the process is killed in that window,
the unnamed directory is removed by `check`'s orphaned-build-directory
sweep. Any failure after makepkg succeeds — copying an artifact, syncing
it or the build directory (#558), computing its checksum, recording it, or
saving the build record — records the build as failed. If that cannot be
saved either, the error log says so, and the record keeps its last saved
status until the next TUI start or the next build (#632). The build's
artifact records are deleted only once the failure is saved: until then the
record on disk may say Success and name them. An artifact is
never recorded with an empty checksum: `checksum` is what `check` matches
against the package repository (`workflow.md` § Published: Stored Flag,
Its Limits, and Drift Detection), and what Publish checks the file
against before publishing it (`workflow.md` note 14, #561).

Not covered: an interrupted build's makepkg process group may keep running
after a hard kill. Its workspace is kept with the interrupted build
(above), so recovery deletes nothing under it.

### Confirmed

`confirmed` is a workflow gate, not a content check. It records the user's
explicit acknowledgement that the produced artifacts are ready to publish:
a stored gate, like `Review.status`, not a computed check.

**The inspection** (#525, P7). Before the user confirms, aur-curator
reads each artifact of the last success and lists what it installs with
special power: the facts the user confirms, not a verdict on them. It is
derived from the archive each time it is shown, never stored, never
blocking, and compares nothing with the PKGBUILD.

- **Read** with `bsdtar`'s mtree listing of the archive's own entries
  (`--format=mtree @<file>`; every field labelled, names escaped), in the
  build sandbox (§ Build Environment) with the build directory
  read-only and no network. Nothing is extracted. `.INSTALL`'s text is
  read the same way when the user asks to see it.
- **Listed**, each entry once, in the first category that applies:

  | Category | Entries |
  | --- | --- |
  | setuid / setgid | a file with mode 04000 or 02000 (with its mode and owner) |
  | not owned by root | an entry whose uid or gid is not 0, directories included (with its owner) |
  | install script | `.INSTALL` |
  | pacman hook | under `usr/share/libalpm/hooks/` or `etc/pacman.d/hooks/` |
  | systemd unit | under `usr/lib/systemd/system/`, `usr/lib/systemd/user/` or `etc/systemd/` |
  | sudoers | `etc/sudoers`, under `etc/sudoers.d/` |
  | sysusers / tmpfiles | under `usr/lib/sysusers.d/` or `usr/lib/tmpfiles.d/` |
  | udev rule | under `usr/lib/udev/rules.d/` or `etc/udev/rules.d/` |
  | polkit rule | under `usr/share/polkit-1/rules.d/` or `etc/polkit-1/rules.d/` |
  | under /etc | any other file or link under `etc/` |
  | unusual entry | a device, FIFO or socket; a path that is absolute or holds `..` |

  makepkg's own metadata (`.BUILDINFO`, `.MTREE`, `.PKGINFO`) is not
  listed; other directories are listed only when not owned by root.
- **An artifact that cannot be read** (missing file, not an archive,
  bsdtar failing) is shown as such and written to the error log; the
  others are still listed, and Confirm stays possible.
- **Shown** on Package Details' Artifacts tab and in the Confirm modal
  (`workflow.md` § Confirm Confirmation).
- **The build confirmed is the build inspected:** Confirm carries the
  inspected build's ID and refuses, recording nothing, if the last
  success is another build by then. `confirmed` is per-Build, not
per-Artifact: multiple assets from one build are treated as a single
Package-level unit, so one confirmation covers the whole artifact set.
Every new successful build replaces the last success with
`confirmed = false` (and `confirmedAt` nil) — a new artifact set always
requires a fresh confirmation.

**Commit guard.** Confirm and Publish act only on the last success whose
`reviewedCommit` equals local `master` HEAD. If it does not match — e.g. a
merge has moved HEAD past it — the operation refuses with a clear message,
records nothing, and logs the refusal. The UI disables these actions in
that case too, but the guard is enforced in the operation itself
(`workflow.md` § State Transitions and Action Availability, note 9).

### Relationships

- belongs to one Package
- produces one or more Artifacts

---

## Artifact

### Purpose

Represents a built package file.

Code: `artifact.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Artifact identifier | Stored |
| buildID | Producing build | Relationship — `BuildID` |
| packageName | Owning package | Stored — deliberate denormalization, see below |
| filename | Package filename | Stored |
| version | Built version | Stored |
| architecture | Target architecture | Stored |
| checksum | SHA-256 of the package file, taken when the build copies it into its build directory; never empty (§ Build → Interruption). Publish refuses a file that no longer matches it (#561) | Stored |
| size | Package size | Stored |
| published | Publication status | Not a field on Artifact. Stored once per build as `Build.published` on the last-success record — a deliberate trade-off over deriving it from the package repository (#317, deferred). Drift between the flag and the repository is detected by `check`, not prevented; see `workflow.md` § Published: Stored Flag, Its Limits, and Drift Detection |

**`packageName` is a deliberate exception** to "relationships via typed
IDs": it duplicates what is reachable via `buildID → Build.packageName`.
It is kept because artifacts are queried directly by package
(`GetArtifactsByPackage`, e.g. Package Details' artifact history), and
joining through `BuildStore` for every such lookup isn't worth the purity
cost. Decided 2026-09-08.

### Ownership

Owned by a Build.

### Lifecycle

Created → Published → Deleted

Only the last successful build's artifacts are kept. When a new build
succeeds, the previous success's artifact records are deleted first, and
then its build directory; if any record delete fails, the directory is
kept (#352). Remove deletes the package's artifact records too. Copies
already published to the package repository are not affected.

### ArtifactStore

Records are keyed by `ArtifactID`. `GetArtifactsByPackage` and `ListAll`
can return a partial list **together with** a non-nil error: the error
names every record that could not be read. Because an unreadable record's
package is unknown, `GetArtifactsByPackage` reports unreadable records
from the whole store, not only the requested package. A caller that cannot
use partial data must treat any error as a failure.

### Relationships

- produced by one Build
- published into one PackageRepository

---

## GitRepository

**Not modelled, by design.** There is no `GitRepository` struct and no
store. Everything such an entity would hold is either a fixed convention
or a one-line derivation:

- location: `<rootPath>/<name>` — a normal clone, not a bare mirror
- remotes: `origin` (personal Gitea repository) and `upstream` (AUR)
- status, commits behind, merge status, diffs, history: live from Git
  through the Git Provider (`interfaces.md` § Git Provider)

No consumer needs these bundled as a stored or derived unit. If a real need
appears, it should be a Git Provider read accessor (derived on call), never
a persisted struct.

---

## PackageRepository

### Purpose

Represents the local pacman repository that published packages are
installed from.

Code: `repository.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| location | Filesystem path | Stored — from `WorkspaceConfig.repositoryPath` |
| status | Health/status | Derived — computed live by the Publisher; not a field |
| signingStatus | Reserved for future package signing (roadmap.md) | Stored (reserved, unused) |

The repository database's filename comes from
`WorkspaceConfig.repoDBName`, not from this entity.

### Ownership

Owns package repository metadata, not package lifecycle.

There is exactly one `PackageRepository` per workspace, built once from
config at startup. It deliberately has **no `id`**, no store and no
service interface.

### Relationships

- belongs to one Workspace
- stores the published Artifacts

---

## PolicyConfig

### Purpose

Holds the user's overrides to the default category → severity mapping
defined in `risk-analysis.md`. The default mapping itself is not stored
here — it is versioned with the application, not user data — only
deviations from it are irreducible state.

Named `PolicyConfig`, not `PolicyEngine`, to avoid colliding with the
Policy Engine service (`interfaces.md`) that applies it: this struct is the
engine's configuration, not the engine.

Code: `policy_config.go`.

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| id | Identifier | Stored |
| workspaceID | Owning workspace | Stored — set only by test fixtures; see note below |
| overrides | Category → severity override map (opaque JSON) | Stored |
| version | Config version, referenced by RiskAssessment.policyVersion | Stored |
| updatedAt | Last modification time | Stored |

### Current state

`PolicyConfig` is **not persisted or loaded yet**: there is no store and
no config key for it, and the application passes an empty `PolicyConfig`
to Policy Engine at startup, so only the default mapping applies. It is
passed as a constructor argument, the same pattern as `WorkspaceConfig`.

### Ownership

Owned by a Workspace. Consumed by Policy Engine when classifying Findings.

### Relationships

- belongs to one Workspace

> **Note on `workspaceID`:** it assumes multi-workspace support the
> application has never needed — aur-curator manages exactly one
> workspace. This was an unexamined default, not a design choice.
> `WorkspaceConfig` deliberately has no equivalent field. Whether to drop
> `workspaceID` is undecided (§ Open Questions).

---

## WorkspaceConfig

### Purpose

The application's workspace-scoped settings: workspace and repository
locations, Gitea connection details, automation switches, and log
location. Loaded once at startup and held for the process lifetime.

Code: `workspace.go`; loading in `internal/config`.

### Attributes

| Key | Purpose | Required |
| --- | --- | --- |
| rootPath | Workspace root — one subdirectory per curated package | **Mandatory** |
| repositoryPath | Local pacman repository path — source of `PackageRepository.location` | **Mandatory** |
| repoDBName | Filename of the repository database archive inside `repositoryPath`, used by `repo-add`; the part before `.db` is the repository name in `pacman.conf` | Optional — defaults to `custom.db.tar.gz` |
| giteaBaseURL | Gitea instance base URL | **Mandatory** |
| giteaOrg | Gitea organization curated packages live under | **Mandatory** |
| giteaToken | Gitea API token | **Mandatory, precedence-aware** — see § Secret Handling |
| autoMerge | Merge automatically after a successful Approve, with no prompt; otherwise the review stays Approved until the user merges | Optional — defaults to false |
| autoAnalyzeAfterImport | Run analyzers automatically after a successful Import (Import's own fetch already establishes `upstream/master`, so no Fetch is needed). A failed auto-analyze is reported but does not undo Import | Optional — defaults to false |
| buildNetwork | Packages whose builds have the network in every run, not only while the sources are downloaded (§ Build → Build Environment, #522). For a package that needs it after downloading, such as one that fetches its dependencies in `build()`. Not part of the review: it holds across PKGBUILD updates | Optional — defaults to none |
| builderBackend | Builder implementation. `makepkg` is the only one, and it always runs in the bubblewrap sandbox (§ Build → Build Environment, #496); there is no unsandboxed value | Optional — defaults to `makepkg`; any other value is an error (#408) |

The activity record, the error log and the trace are one log since #601
(§ Workspace → Logs). `activityLogPath`, which placed the activity log,
was removed by #602: an old config that has it loads with the
unknown-key warning (§ Validation).

### Loading

`config.Load(path)` is a plain function returning a `WorkspaceConfig`; it
errors if a mandatory key is missing or empty and applies the defaults
above. There is no `ConfigurationProvider` interface: there is exactly one
config source, and an interface would add indirection with no second
implementation to justify it. `WorkspaceConfig` is passed as a constructor
argument, and `main` hands each dependency only the fields it needs
(`developer-guide.md`). Nothing re-reads the file while the application
runs — the Dashboard's `R` Refresh reloads package data, not config — so
a config change takes effect at the next start.

The config file is JSON with comments, decoded **directly into
`WorkspaceConfig` via its `json` tags** — there is no intermediate struct
to keep in sync. The tags are load-bearing: a field without one is never
loaded. A new field needs only a tag;
`TestLoad392_EveryFieldLoads` in `internal/config` fails if a field has no
tag or no fixture entry. (#392: `autoMerge`, and earlier
`autoAnalyzeAfterImport` (#146), were silently never loaded because a
separate hand-copied file struct lacked them.)

`analyzerConfig` and `uiPreferences` were opaque placeholders with no
design behind them and were never read; #408 removed them. They come back
when their shape is designed.

### Validation

`config.Load` checks the file before anything else runs. Errors stop the
program; warnings go to stderr and do not (#408).

**Comments.** `//` and `/* */`, outside strings. An unterminated `/*` is an
error: it would otherwise swallow the rest of the file, and the keys after
it would quietly fall back to their defaults.

**Keys.**

- A key that matches a known key only by case (`AutoMerge`) is an error.
  `encoding/json` matches keys case-insensitively, so such a key would be
  applied, not ignored; the user is made to fix the spelling instead.
- Any other unknown key is a **warning**, naming the key. A misspelling
  is caught without breaking a config that carries a key from another
  version, such as `activityLogPath` (removed by #602); its value is not
  checked.

**Values.** Every string value has leading and trailing whitespace removed
before it is checked or used.

| Key | Rule |
| --- | --- |
| rootPath, repositoryPath | Not empty. A leading `~` or `~/` is expanded to the home directory; the result must be absolute, and is cleaned (`filepath.Clean`) |
| repositoryPath | Not the same as `rootPath`, and neither inside the other. The catalog treats every subdirectory of `rootPath` as a package |
| giteaBaseURL | Not empty; parses as a URL with scheme `http` or `https` and a host. `http` only when the host is `localhost` or a loopback address (`127.0.0.0/8`, `::1`): every API request carries the token (§ Secret Handling, #505) |
| giteaOrg | Not empty; no `/` |
| giteaToken | See § Secret Handling: a blank value counts as not set |
| repoDBName | A plain file name (no `/`) ending in `.db.tar.gz`, with a name before `.db`. `repo-add` accepts other compressions, but `internal/repodb` reads gzip only |
| builderBackend | `makepkg` |
| buildNetwork | A list of strings; each, after trimming, matches the AUR's package-name rule (§ Package → Name, #504). A name listed twice counts once |

`check` reports a `buildNetwork` name that is not a curated package
(`workflow.md` § Check (Consistency)): it gives nothing the network, so
it is a finding, not an error.

**Not checked:** whether directories exist (Publish creates the repository
directory; the code that uses a path reports its errors), duplicate keys
(the last one wins), and a UTF-8 byte-order mark (rejected as invalid
JSON).

### Secret Handling: GiteaToken

1. **Precedence:** `AUR_CURATOR_GITEA_TOKEN`, if set, overrides the file's
   `giteaToken` key outright — a user who wants no secret on disk never
   sets the key at all. `config.Load` checks the env var first, and errors
   only if **both** sources are absent. A value that is empty or only
   whitespace counts as absent, in either source; `GiteaTokenSource`
   applies the same rule. (`giteaBaseURL` and `giteaOrg` have no
   alternate source and are checked against the file alone.)
2. **File permissions:** if the token comes from the file, `config.Load`
   warns — it does not refuse to start — if the file is group- or
   world-readable: highlight rather than block, as with other
   lower-certainty risk signals (`risk-analysis.md`). If the permissions
   cannot be read, the warning says that instead, with the reason.
3. **Type:** `giteaToken` is a `Secret`, not a `string`. `String()` and
   `GoString()` return `REDACTED`, so an accidental `%v`/`%+v` of
   `WorkspaceConfig` (including inside a wrapped error) cannot leak it.
   `MarshalJSON` is redacted too, because `encoding/json` ignores
   `String()`. There is deliberately no `UnmarshalJSON`: decoding a JSON
   string into `Secret` works natively, which is how `config.Load` reads
   the key. Deliberate access is always through `Value()`.
4. **No re-persistence:** the resolved value is never cached or written
   anywhere else.
5. **Transport:** the token is sent only in the `Authorization` header of
   Gitea API requests, so it crosses the network only over `https://`.
   `config.Load` refuses an `http://` `giteaBaseURL` unless the host is
   this machine (§ Validation, #505). A Gitea without TLS is reached
   through TLS or an SSH tunnel to `localhost`; there is no switch to
   send the token in clear.

### Ownership

Owned by the Workspace (§ Workspace) as a plain value — not a separately
identified, independently stored entity. It has no `id` and no
back-reference to the Workspace.

### Relationships

- embedded in one Workspace

---

## Workspace

### Purpose

Represents the user's managed aur-curator environment. Root aggregate for
the curated collection.

There is no `Workspace` struct; the application works with
`WorkspaceConfig` directly (§ Go Mapping → Concepts Without a Live Go
Type). The attributes below describe the concept. It has no identifier:
aur-curator manages exactly one workspace (§ PolicyConfig, the note on
`workspaceID`).

### Attributes

| Attribute | Purpose | Kind |
| --- | --- | --- |
| packageRepository | Local pacman repository | Built from `config.repositoryPath` at startup; not persisted (§ PackageRepository) |
| policyConfig | Severity override configuration | Passed to Policy Engine at startup; not persisted yet (§ PolicyConfig) |
| config | Workspace-scoped settings | `WorkspaceConfig`, loaded from the config file (§ WorkspaceConfig) |

The workspace root is `config.rootPath`, not a field of its own.

There is **no package list**. The curated set is always derived from the
filesystem by Package Catalog's live scan (`interfaces.md` § Package
Catalog) — including immediately after Import, whose last step puts
the package's directory in place (`workflow.md` § Import). "Contains many
Packages" is a true relationship, just not a stored one.

### Logs

One writer (`internal/applog`, #601) writes every log record as one JSON
object per line, with `log/slog`. Two files:

| File | Records | When |
| --- | --- | --- |
| `<rootPath>/.aur-curator/aur-curator.log` | INFO (the activity record), WARN and ERROR (the error log) | Always |
| The debug log, `<rootPath>/.aur-curator/debug.log` by default | Every level, DEBUG included, so it reads alone | Only when asked (below) |

The writer opens once per run, after the workspace lock (a process the
lock refuses touches no log), and in that order. Both files are appended
to, across runs: a session is several processes (an import, TUI
sessions, CLI commands), and its log reads as one. Each is rotated when
over 5 MiB at startup (`<file>.1.gz` to `.3.gz` are kept).
Before the writer opens, a record goes to stderr: none is dropped
silently. A log that cannot be opened ends the run with its error
(#518).

**A record** holds `time` (RFC 3339, local time with its offset),
`level`, `msg`, then what its context carries (#605): `trace` (the
trace ID), `op` (the action the trace started with: `fetch`, `build`,
`load`, `check1`, …) and `pkg` (the package, set where an operation,
load or check for one starts). A field the context does not carry is
left out, not written empty. Then the writer's fields, in the order the
caller gave them:

| Writer | Level | `msg` | Fields |
| --- | --- | --- | --- |
| `errorlog.Error` | ERROR | what failed | `source`, `cause`, `err`, the key/values, then the fields the error carries (a build's `hint`, `kept`), #607 |
| `errorlog.Warn` | WARN | what was degraded: carried on, nothing failed for the user | `source`; `cause` and `err` when there is an error; the key/values (#607) |
| `errorlog.Log`, `Logf` | ERROR | the message | `source` (the subsystem): a failure with no error value |
| `activitylog.Log` | INFO | the event (`import`, `approve`, `merge`, `build`, …): a material change only (below) | the event's fields (below); `pkg` is always there, the package it is given (over the context's); a `comment` over 200 runes is cut with `...` |
| `trace.Start` | DEBUG | `start` | none: the action is the record's `op` |
| `trace.Log` | DEBUG | the event | the key/values |
| `debug.Logf` | DEBUG | the formatted note | `tag` |

A value is written as JSON, except that a `time.Duration` and any
`fmt.Stringer` that is not an error are written as their `String()`,
and an error as its `Error()`: a record says what `%v` said. A caller's
key may not be one of the record's own fields (`time`, `level`, `msg`,
`trace`, `op`, `pkg`, `source`): `tools/tracecheck` refuses it, and only
`internal/applog` may import `log/slog`. A value that is not the
context's package or action takes another key (`step`, `kind`, `name`,
…).

**An error record** keeps the summary and the chain apart (#607): `msg`
says what failed (`state not read`), `cause` is the first `Cause()` in
the error's chain (git's stderr, makepkg's `==> ERROR:` line), else its
innermost error, and `err` is the whole chain as `Error()` gives it. A
caller that logs an error passes the error, never its text: the writer
cannot unwrap a string. `cause` and `err` are the record's own:
`tools/tracecheck` refuses them as a caller's keys. Each failure is logged once, where it is
handled; WARN means degraded and carried on, ERROR means failed.

**An activity record** is a material change, with what changed (#609).
A failure, a finding, a cancel, an abort, a fetch that found nothing new
and a step of a larger change are not activity: they are error records
(WARN, ERROR) or debug records. Keys are snake_case.

| Event | Fields |
| --- | --- |
| `import` | `source` (the upstream URL), `commit` (the initial upstream commit); `findings` when auto-analyze ran |
| `fetch` (upstream moved) | `from`, `to`; `review` when a review started |
| `approve`, `reject` | `commit` (the reviewed commit), `base`, `review` (its ID), `comment` |
| `merge` | `from` (master before), `to` (master after), `local_commits` |
| `build` | `build_id`, `status` (`success`, or `interrupted` from recovery), `version`, `commit` (built from), `local_commits`, `network`, `files` |
| `confirm` | `build_id`, `commit` |
| `publish` | `build_id`, `version`, `files`, `repo` |
| `review` (a missing review created) | `review`, `commit` |
| `remove` | `last_commit`, `published`, `installed`, and what was deleted: `remote`, `builds`, `review`, `build`, `artifacts`, `store`, `clone` |
| `check` (a deletion) | `deleted` (what kind), its `path` or ID |

**Trace IDs** are `<prefix>-<n>`: four random hex digits per process and
a counter (`a3f9-0`, `a3f9-1`, …), unique across the runs that append to
one log. A `trace.Log` whose context has no trace ID writes nothing.
`trace.Start` stores the action as `op`; `trace.WithPackage` stores the
package. One operation, load or check is one trace: Package Details'
load and its snapshot load share one, an operation keeps the one its key
press started, and a CLI command that goes through packages sets each
package in turn under its trace.

**The debug log**, `<rootPath>/.aur-curator/debug.log`, is on when
`--debug` is given or `AUR_CURATOR_DEBUG` is set to anything but empty or
`0` (#510). No flag or variable takes a path: every log lives in the
workspace, under its lock and § File Modes, and the build sandbox hides
it with `rootPath`.

**Reading the logs.** The Nav Menu's `5` and `6` show
`aur-curator.log` and its rotated copies as two views, newest first: the
error log (WARN and ERROR, every field) and the activity log (INFO, WARN and
ERROR together, grouped by run of aur-curator, #666)
(`tui-dashboard-wireframe.md` § 1, #611). The log has no record of a start: a
run is told by the prefix of its trace IDs, and one that wrote no record is
not seen. For the whole of either file,
`contrib/lnav/aur-curator.json` is a format for lnav.

The logs before #601 (`errors.log`, `activity.log`, `trace.log`) are left
where they are; nothing writes or reads them.

### File Modes

What aur-curator creates under `.aur-curator/` (review, build and
artifact records, persisted packages, build directories, the logs and
their rotated copies, the instance lock) is private to the user: files `0600`, directories `0750`. They hold git
output, paths and package contents that nothing else needs to read. The
package repository is the exception: its directory is `0755` and every
published package `0644`, because pacman and any web server read them
(`workflow.md` § Transition Matrix, #480).

Modes are set when a file or directory is created. A file written by an
earlier version keeps its mode; `chmod -R go-rwx <rootPath>/.aur-curator`
tightens it (#493).

### Writes

A review, build, last-success or artifact record is replaced as a
whole, never edited in place (#546):

1. It is written to a temporary file `.<name>.tmp-*` in the record's
   own directory (for example `.review.json.tmp-123456`).
2. The temporary file is synced to disk, then renamed over the record.
3. The directory is synced.

A reader, or a crash or power loss at any point, therefore sees either
the old record or the new one, never part of one. If any step fails,
the temporary file is removed and the old record stays. A save whose
last step, the directory sync, fails returns an error even though the
new record is already in place.

A temporary file left behind by a kill is never read: nothing lists the
files inside a record's directory, only the directories. It can simply
be deleted. Removing a package (`remove`) deletes its whole store
directory, and deleting an artifact record deletes any leftover
temporary files in its directory along with it.

Publish writes package files into the package repository the same way:
each through a synced temporary file renamed into place, then one
directory sync for all of them before `repo-add`. Since `repo-add`
syncs nothing it writes, Publish then syncs the whole filesystem the
repository is on (`workflow.md` note 14, #552).

A successful build writes its package files into its build directory,
`.aur-curator/builds/<build-id>/`, before any record names them: each
file is synced as it is copied there from the workspace, then the build
directory and `.aur-curator/builds/` are synced, and only then are the
artifact, build and last-success records saved (#558). No temporary file:
a build interrupted before its records are saved is marked failed on the
next start (§ Build › Interruption), so no successful build names a
partial file.

### Relationships

- contains many Packages
- contains one PackageRepository
- contains one PolicyConfig
- embeds one WorkspaceConfig

---

## Aggregate Relationships

```text
Workspace
 ├── Packages (discovered from the filesystem, not stored)
 │     ├── git clone: origin + upstream (not modelled — Git owns it)
 │     ├── Review (current only)
 │     │      ├── Findings
 │     │      └── RiskAssessment
 │     └── Builds (latest attempt + last success)
 │            └── Artifacts (last success only)
 ├── PackageRepository
 │     └── Published Artifacts
 ├── PolicyConfig
 └── WorkspaceConfig (embedded, not a separate store)
```

---

## Open Questions

- Should Artifact distinguish build output from published packages
  (related: deriving `published` from the repository, #317)?
- Should RiskAssessment support re-computation (e.g. a "what would this
  look like under current policy" view), or does its audit-snapshot nature
  make it strictly write-once?
- Does PolicyConfig need its own version history, or is `updatedAt`
  sufficient given RiskAssessment already freezes `policyVersion` at the
  point of use?
- Should `PolicyConfig.workspaceID` be dropped, following
  `WorkspaceConfig`'s precedent? Left until PolicyConfig is next touched
  (e.g. when it is first persisted).
