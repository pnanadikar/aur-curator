# aur-curator

aur-curator is a review-gated workflow tool for the Arch User Repository
(AUR). It provides a TUI dashboard to import, review, merge, build,
confirm, and publish curated packages into a local pacman repository.

aur-curator never installs or uninstalls packages. Once a package is
published, install and upgrade it with plain pacman from the local
repository (`pacman -S <pkg>`, `pacman -Syu`).

It also ships CLI subcommands for one-shot operations that do not require
the TUI.

## Keys on every screen

Letter keys work in either case: `r` and `R` both refresh.

- `^T`: cancel the running operation (shown as `^T Cancel` while one
  runs). If none can be cancelled, the queued operations are dropped. A
  publish that has begun to update the repository database finishes.
- `^C` or `^Q`: quit. With an operation running you are asked first:
  `y` quits; `n` or `Esc` stays.

The Nav Menu, on every screen except Review:

- `1` Packages (the Dashboard), `2` Repository (Repository Status);
  `3` Settings is not available yet
- `4` Help: open this guide in your pager (`$PAGER`, else `less -R`); in
  `less`, `/` searches and `q` comes back
- `5` Error Log and `6` Activity Log: open the log,
  `<rootPath>/.aur-curator/aur-curator.log`, in your pager, newest first;
  quit the pager to come back. `6` shows everything that happened, failures
  included, this session first; `5` only what went wrong, with every
  detail. An empty log opens nothing.
- `q`: quit, asked first as above

And:

- `?`: the screen's keys; `Esc` closes them
- `Esc`: back to the previous screen (not on the Dashboard), Nav Menu
  jumps included. The header's second line shows the way back, e.g.
  `Packages › yay › Repository`. A Nav Menu key for a screen already on
  that way goes back to it, so `1` returns to the Dashboard with nothing
  behind it.

Review is left with `Esc`; it has no Nav Menu.

## Dashboard

One row per curated package, under a header row naming the columns:

| Column | Shows |
| --- | --- |
| Package | The package name; `>` marks the selected row |
| State | The lifecycle state, then its versions (below); `⚠` first when a read failed |
| Next Action | What the state calls for next, or `—` |
| Available | The AUR's version, when it differs (below) |
| Published | `Yes`, `Older` (an older version is), `No`, or `?` (could not read) |
| Risk | Highest finding severity, `NONE`, `Not Run`, or `?` (could not read the review) |
| Local | Commits on your `master` not on the AUR (`?`: unknown) |
| Behind | `↑N`: AUR commits fetched, not merged yet |

State's versions:

| State | Example | Version |
| --- | --- | --- |
| Review Pending | `Review Pending 1.10.0-1 → 1.11.0-1` | before → reviewed |
| Review Pending, first review | `Review Pending → 1.11.0-1` | reviewed |
| Approved | `Approved 1.10.0-1 → 1.11.0-1` | before → reviewed |
| Approved, first review | `Approved → 1.11.0-1` | reviewed |
| Rejected | `Rejected 1.11.0-1` | reviewed |
| Merged to Published | `Merged 1.11.0-1` | on your `master` |

A version that cannot be read is left out.

When something about a package could not be read (its clone, its
review, a build record), State starts with `⚠`, and the status bar
names the package: `⚠ Could not read: …`. Open the package to see each
failure; the error log (menu 5) has the errors.

- `⚠ unknown`: a read the state depends on failed, so the state is not
  known. Merge, Build, Confirm and Publish are unavailable until a
  reload reads it; Fetch and `r` still work.
- `⚠ Review Pending` (or another state): the state is known, but
  another read failed.

Available:

| Value | Meaning |
| --- | --- |
| `y` | The AUR has `y`, not the version you reviewed |
| `—` | Up to date |
| `not on AUR` | Not on the AUR |
| `?` | Could not compare, or the check failed |
| `…` | Check still running |

Keys:

- `↑`/`↓` or `k`/`j`: move, and page through the list
- `Enter`: open the package
- `r`: reload every package. aur-curator updates a row after its own
  operations and decisions; a change made outside it (a commit in a
  package's clone, say) shows after `r`.
- `?`: list every key

## Review findings

Running the analyzers (`a` on the Review screen) reads the change being
reviewed and points at the parts most likely to matter. Nothing is run:
the PKGBUILD is read as text. Findings point at changes; they are not a
verdict. A change with no findings still has to be read: the diff is
the review.

| Analyzer | Reads | Reports (default severity) |
| --- | --- | --- |
| Shell | lines the change adds to the PKGBUILD and `.install` files | commands that run other code (`eval`, `bash -c`, `$(…)`, backticks, `source`, a pipe into `sh`) or use the network (`curl`, `wget`, `git clone`, `nc`, `/dev/tcp/`): High. The same on a line starting with `#`: Low, as "Comment line"; usually a comment, but such a line runs inside a multi-line string or heredoc, so read it in the diff. A `.install` file added or changed (pacman runs it as root): Medium |
| URL | `source` arrays of the old and new PKGBUILD | a download URL the old file did not have: High |
| Depends | dependency arrays of the old and new PKGBUILD | packages added to `depends`, `makedepends`, `checkdepends` or `optdepends`: Medium |
| Checksum | `validpgpkeys`, `source`, checksum arrays, `pkgver` and `pkgrel` of the old and new PKGBUILD | every PGP key removed, or a source's signature dropped: High; a key added or replaced: Medium; a checksum replaced by `SKIP` or emptied: High; checksums changed: Low; version changed: Low |
| Pkgbuild | arrays of the new PKGBUILD | an array the analyzers could not read: High. Check those lines in the diff |
| AUR | the package's AUR record, read while the analyzers run | the maintainer or co-maintainers differ from the last review that recorded them (a new maintainer, orphaned, adopted): Medium. An adoption can be legitimate; read the diff with it in mind |

The AUR check is skipped, and the Findings tab says why, when there is no
earlier record (a first review), when the AUR could not be read, or when
the earlier reviews were approved without analysis. A first review also
shows when the package was first submitted, its votes and popularity: a
days-old package with no votes deserves a slow read.

**A dropped signature.** makepkg checks a PGP signature only when `source`
has one: a `.sig`, `.sign` or `.asc` file, or a git source with `?signed`.
Without it the keys in `validpgpkeys` do nothing, although they are still
listed.

**"Cannot tell if a signature was dropped"** means the old `source` had a
signature, the new one shows none, and a new entry is a variable (or
`$(…)`), which is not expanded. Often it is harmless: the signature's
address has moved into the variable. But someone who took over the package
could hide a swapped download the same way, and makepkg would then build it
without checking who made it. In the diff, find where the variable is set:

- it ends in `.sig`, `.sign` or `.asc`, or is a git address with `?signed`:
  the source is still signed;
- it does not: the signature is gone. Look for the reason (the upstream
  stopped signing, say) before you approve.

Arrays are compared entry by entry, wherever they are in the file and
however they are quoted: moving or reformatting an entry is not a
finding. What they cannot see:

- Variables are not expanded. A `source` entry written as
  `${url}/x.tar.gz` reads the same when `url=` changes: check that line
  yourself. The same goes for a signature that was already in a
  variable: dropping it is not reported. Brace patterns
  (`qt5-{base,svg}`) are compared as one word.
- Every assignment counts, in any `if` or `package_*()` function, even
  where only one would run.
- Checksums are compared by position: when sources are added or
  removed, a changed checksum can read as removed or the other way
  round. A deleted checksum array is not reported (makepkg refuses to
  build sources no checksum verifies), so a switch to a weaker remaining
  algorithm shows only in the diff.

A control character (`\x1b`, `\r`, …) or an invisible bidi or zero-width
character (`\u202e`, `\u200b`, …) in the diff, a finding or a commit is
shown as a red escape, not passed to the terminal: such characters can
hide a line or show text over it. Treat one in a PKGBUILD as suspect.

## PGP keys

A PKGBUILD can name the only keys allowed to sign its sources, in
`validpgpkeys`. Package Details (Summary) and Review (Findings) list them
and say what your own GnuPG keyring has for each. You don't need them all:
the build needs only the one that signed this release, and makepkg checks
that once the sources are downloaded. If you don't have it, the build
fails there and the Build Log says which key to check.

| Shown | Meaning |
| --- | --- |
| in your keyring | you have it; the name is the one in your keyring |
| not in your keyring | needed only if it signed the sources; amber while you can use none of the keys |
| expired | makepkg accepts its signatures, with a warning |
| revoked | its owner withdrew it: makepkg refuses its signatures |
| a subkey of … | the PKGBUILD names the wrong fingerprint: makepkg refuses it |
| not a fingerprint | the PKGBUILD computes it: only the build can check it |

**"No source is signed"** means that the keys do nothing: makepkg checks a
signature only when `source` has one (a `.sig`, `.sign` or `.asc` file, or a
git source with `?signed`), and this PKGBUILD has none. So "in your keyring"
does not mean that the sources were verified, and you need none of the keys.
What protects the download then is its checksum, if it has one, and the AUR
maintainer wrote that. It is common, and no reason by itself to refuse a
package.

**"Cannot tell if a source is signed"** means that a `source` entry is a
variable (or `$(…)`), which is not expanded, or that `source` could not be
read. Find where the variable is set: the source is signed if it ends in
`.sig`, `.sign` or `.asc`, or is a git address with `?signed`.

aur-curator never imports a key: importing one means trusting whoever
holds it. First check that it belongs to whoever signs the sources.
Strongest first:

1. The upstream's own list names the fingerprint: its website, release
   announcements or published keyring.
2. A distribution that packages the same upstream lists it.
3. You already imported it for another package, and checked it then.

The package's `keys/pgp/` files and the PKGBUILD's comments come from its
AUR maintainer: they help you find a key, they do not confirm it.

To find such a page, search the web for the full fingerprint. Look for one
on the upstream's own site (the PKGBUILD's `url`, or where `source`
downloads from) that names it: many projects do on their release or
download page. A key server, the AUR or the key file itself does not
count: anyone can put a key there, under any name. If you find nothing,
do not import the key.

For example, kgamma names `0AAC775BB6437A8D9AF7A3ACFE0784117FBCE11D`. Its
sources come from kde.org, and KDE's page for the release,
`https://kde.org/info/plasma-6.5.3/`, lists the kgamma file and says who
signed it, with that fingerprint. That confirms the key.

Then import it by its fingerprint, so you get that key and no other,
`gpg --recv-keys <fingerprint>`, and open the screen
again. It needs no signing or trust setting.

## Confirm

Confirm (`c`) first reads the built package and shows what it installs
with special power, for each package file, with its sha256. Nothing is
checked against the PKGBUILD and nothing is blocked: you decide. While it
reads, only `Esc` works: it cancels.

| Shown | Entries |
| --- | --- |
| setuid / setgid | files that run with their owner's rights |
| not owned by root | anything whose owner or group is not root |
| install script | `.INSTALL`, run by pacman as root |
| pacman hook | pacman's hooks directories |
| systemd unit | systemd's unit directories |
| sudoers | `/etc/sudoers`, `/etc/sudoers.d` |
| sysusers / tmpfiles | `sysusers.d`, `tmpfiles.d` |
| udev rule | udev's rules directories |
| polkit rule | polkit's rules directories |
| under /etc | any other file under `/etc` |
| unusual entry | devices, FIFOs, sockets, odd paths |

Keys in the Confirm window:

- `y`: confirm; `n` or `Esc`: cancel
- `a`: cancel and open the full list (Package Details, Artifacts tab)
- `v`: read the install script in your pager

The Artifacts tab shows the same list in full.

## Usage

```
aur-curator [flags] <config-file>
aur-curator [flags] <config-file> import <package-name>
aur-curator [flags] <config-file> update
aur-curator [flags] <config-file> outdated
aur-curator [flags] <config-file> check
aur-curator [flags] <config-file> remove <package-name>
```

With no command, the TUI starts. A mistyped command or flag is reported
before the config file is read.

## Commands

**`import <package-name>`**
Import a package from upstream (AUR). Clones the repository into the
workspace, creates a Review record, and — if `AutoAnalyzeAfterImport` is
enabled — runs analyzers to produce findings. Exits after import. If
creating the review fails, the TUI creates it the next time it starts,
or Fetch does.

**`update`**
Check each package's reviewed commit against the AUR and offer a fetch
where the AUR has moved on. A package whose fetch would discard something
(a pending review, or an approved review not yet merged) is asked about
on its own, with a warning: y fetch, n skip, q skip all remaining.
Everything else with a new AUR commit (merged, or rejected) is offered
one at a time, after a list when there is more than one: y fetch, n skip,
a fetch this and all remaining, q skip all remaining. End of input counts
as q. Never installs anything.

Ends with a one-line summary. Every package that could not be checked or
fetched is named with the reason; so is every package not on the AUR. Exit
status: 0 nothing to review; 10 at least one review is pending; 1 a check
or fetch failed.

**`outdated`**
List the packages the AUR has a new commit for, one per line, and
change nothing: `<name> <reviewed> -> <aur>`, or
`<name> <version> (<reviewed> -> <aur>)` with short commit hashes when the
version did not change; marked
`(older review pending)` or `(approved, not merged)` when a fetch would
discard something. For status bars and scripts. Packages not on the AUR are left out;
a failed check is named on stderr. Exit status: 0 whether or not anything
is listed; 1 a check failed or the AUR could not be reached. Like every
command, it does not run while the TUI is open.

**`check`**
Run internal consistency checks: catalog ↔ store cross-validation,
dangling artifact references, orphaned artifacts, missing binaries, and
illegal lifecycle states. Auto-fixes what it can (orphan cleanup, dangling
refs); reports-only findings cause a non-zero exit.

**`remove <package-name>`**
Tear down a fully curated package. Prompts for confirmation, then deletes
the Gitea repository, removes build binaries, deletes store records
(reviews, builds, artifacts), and removes the local clone. Does not touch
the shared local pacman repository, and does not uninstall the package: if
it is installed, the summary says so and how to remove it
(`sudo pacman -Rs <package-name>`).

## Flags

| Flag | Description |
| --- | --- |
| `--debug`, `-debug` | Write the debug log, `<workspace>/.aur-curator/debug.log`: every record, the step-by-step trace of each operation included. |
| `--help`, `-h` | Show a short summary of the commands, flags and environment variables, and exit. |
| `--help=full` | Open this guide in your pager (`$PAGER`, else `less -R`) and exit; piped or redirected, print it as plain text. |
| `--version`, `-version` | Print version and exit. |

`make install` also installs a fish completion (flags, config files,
commands, and curated packages for `remove`) when fish is installed.

## Environment variables

**`AUR_CURATOR_DEBUG`**
Set to `1` (anything but empty or `0`): the same as `--debug`.
