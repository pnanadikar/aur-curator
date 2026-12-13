# Glossary

This document defines the primary architectural vocabulary used throughout AUR Curator. The terms here are conceptual rather than implementation-specific.

---

## Workspace


A Workspace encompasses:

- the directory hierarchy containing the local Git repositories for curated packages;
- the application's persisted state, including reviews, build history, configuration, and other metadata; and
- the configured binary pacman repository to which approved packages are published.

The binary pacman repository is an external resource referenced by the Workspace rather than owned by it.
All packages, reviews, builds, and configuration belong to exactly one Workspace.

See: `domain.md`

---

## Package

An AUR package under curation.
A Package is the primary object that progresses through the review, build and publication workflow.

---

## GitRepository

The Git repository associated with a Package, including the local repository and its configured remotes.
Represents repository identity and long-lived configuration. Operational repository state remains authoritative in Git.

---

## Git Provider

Application service responsible for performing Git operations required by the workflow.
Examples include Import, Fetch, Diff, Merge, Status and Metadata.

---

## Review

The current human review of a specific upstream repository state.
Only the current review is retained.

---

## Finding

An observation produced by an analyzer.
Findings are inputs to policy evaluation and are never reviewer decisions.

---

## RiskAssessment

The policy engine's evaluation of a collection of Findings.
Represents an objective assessment rather than a human decision.

---

## Build

A build execution corresponding to an approved reviewed commit.

A build runs inside the **build sandbox** (bubblewrap): it sees only the system's read-only trees (`/usr`, `/etc`, `/opt`), writes only its own workspace, and cannot reach the user's home directory, other packages, the local repository or the session's sockets (`domain.md` § Build → Build Environment).

---

## Artifact

Represents the binary package produced by a successful build that can be published to the PackageRepository and installed using pacman.

---

## PackageRepository

A binary pacman repository into which AUR Curator publishes approved packages.
The PackageRepository is an external resource referenced by the Workspace from which pacman installs published packages.
See: `domain.md`

---

## PolicyConfig

Workspace configuration controlling policy evaluation.

---

## Analyzer

A component that examines repository changes and produces Findings.

---

## Policy Engine

A component that evaluates Findings and produces a RiskAssessment.

---

## Lifecycle State

Where a Package stands in the workflow: Not Reviewed, Review Pending,
Approved, Rejected, Merged, Built, Confirmed or Published. It is derived
from the Review, Git and the last successful Build, and never stored.

See: `domain.md` § Package → Lifecycle

---

## Operation

One unit of background work for one Package: Fetch, Analyze, Merge,
Build, Confirm or Publish. Operations run one at a time, in order,
through the operations queue; a Package has at most one queued.

See: `developer-guide.md` § Operations Queue

---

## Operations Panel

The panel at the bottom of the TUI. Its four lanes (Fetch, Analyze,
Build, Publish) each show the last Operation of their kinds, its status
and its last log line; Merge reports in the Fetch lane, Confirm in the
Publish lane. The Status Bar below it shows the active Operation and
how many are pending.

See: `tui-dashboard-wireframe.md`

---

## Writer

Anything that changes a Package's stored state: an Operation, or a
review decision (Approve or Reject). At most one writer changes a
Package at a time. A Writer is in progress from the moment the App starts
it (the Operation becomes the active one, or the decision's save begins)
until the App handles its result; a queued Operation is not yet a
Writer.

See: `workflow.md` note 16

---

## Snapshot

Everything the screens need about one Package, read in one load: the
Review, the merge check, local HEAD, the last successful and latest
Builds, and the versions and commit counts the screens show. Each read
keeps its error beside its value. A screen shows a Package, and enables
its actions, from the same Snapshot.

See: `developer-guide.md` § Package Snapshots and Action Availability

---

## Action Availability

Whether an action (Merge, Build, Confirm, Publish, Open Review, Analyze,
Approve, Reject) can be taken now: available, or unavailable with a
reason. It is derived from a Snapshot by one mapping that every screen
uses. An unavailable action stays visible, dimmed.

See: `workflow.md` § State Transitions and Action Availability

---

## Generation

A per-Package counter of writes, bumped when a Writer starts. No load
starts while a Writer is in progress, and a load whose Generation is out
of date when its result arrives is dropped before any screen sees it, so
no screen shows a Snapshot taken while a Writer was changing the
Package.

See: `developer-guide.md` § Package Snapshots and Action Availability

---

## Command

In these documents, a CLI command: `import`, `update`, `check`,
`remove`, `outdated`. Bubble Tea's commands are written `tea.Cmd`, and
processes that aur-curator runs are "git commands" or "shell commands".

See: `README.md`, `developer-guide.md`
