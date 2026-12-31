# aur-curator

aur-curator keeps a personally reviewed copy of the AUR packages you rely
on, and builds them into a local pacman repository.

It is **not** an AUR helper. An AUR helper trusts whatever the AUR serves
at install time. aur-curator treats the AUR as an upstream source of
package recipes: every change is shown to you as a diff, and nothing is
merged, built or published until you have approved it.

```text
AUR upstream
     │  fetch
     ▼
Review the changes  ──►  Reject: nothing happens
     │  approve
     ▼
Merge into your own Git repository (on your Gitea)
     │
     ▼
Build locally with makepkg  ──►  Confirm  ──►  Publish to a local pacman repo
                                                        │
                                                        ▼
                                              pacman -S / pacman -Syu
```

Guiding principle: **automate the mechanics, never automate trust.**
aur-curator fetches, diffs, analyzes, builds and publishes for you. Every
trust decision is yours.

aur-curator never installs or uninstalls packages. Once a package is
published, you install and upgrade it with plain pacman.

## Features

- Terminal UI dashboard showing every curated package, its lifecycle state
  and the next action to take.
- Review screen with diffs of `PKGBUILD`, `.SRCINFO`, `.install` and
  patches, compared against the last commit you reviewed.
- Analyzers that flag risky changes (new download URLs, removed checksum
  or PGP verification, shell execution) as findings. Findings are
  highlighted, never blocking: you decide. Help (§ Review findings) says
  what each analyzer reads and what it cannot see.
- The PGP keys a package's sources may be signed with, and whether your
  own keyring has them, shown before you approve or build it.
- A personal Gitea repository per package, so your reviewed history is an
  audit trail independent of the AUR.
- Local builds with `makepkg`, an explicit Confirm step, then publishing
  to a local pacman repository that any of your machines can use.
- CLI commands for import, update checks, consistency checks and removal.

## Requirements

- Arch Linux (or a derivative with pacman).
- `base-devel` (for `makepkg`), `git` and `pacman` (for `repo-add`).
- `bubblewrap` 0.8 or newer, and a kernel that lets an unprivileged
  user create user namespaces (Arch's stock kernel does): every build
  runs in a bubblewrap sandbox, and there is no way to build without
  it. `aur-curator <config-file> check` says whether the sandbox works.
- Go 1.26 or newer, to build aur-curator.
- A [Gitea](https://about.gitea.com/) instance, an organization on it to
  hold the curated package repositories, and an account that can create
  and delete repositories in that organization.

## Install

```sh
git clone https://github.com/pnanadikar/aur-curator.git
cd aur-curator
make install
```

This builds the binary and installs it to `~/.local/bin/aur-curator`
(make sure `~/.local/bin` is on your `PATH`). If fish is installed, it also
installs a fish completion to `~/.config/fish/completions/` (or under
`$XDG_CONFIG_HOME`). To install elsewhere:

```sh
sudo make install PREFIX=/usr/local
```

As root, the fish completion is not installed; copy
`contrib/completions/aur-curator.fish` to `~/.config/fish/completions/`
yourself.

Check it works:

```sh
aur-curator --version
```

## Configure

### 1. Gitea API token

In Gitea, go to **Settings → Applications** and create an access token
with these scopes:

| Scope | Used for |
| --- | --- |
| `write:organization` | Import: creating a package repository in your organization; `check`: listing its repositories |
| `write:repository` | Remove: deleting a package repository |

Provide the token through the environment rather than the config file:

```sh
export AUR_CURATOR_GITEA_TOKEN=<your-token>          # bash/zsh
set -x AUR_CURATOR_GITEA_TOKEN <your-token>          # fish
```

The environment variable always takes precedence. A `giteaToken` key in
the config file also works; if you use it, keep the file private
(`chmod 600`). aur-curator warns at startup if the file is readable by
other users.

If Gitea rejects the token (401) or it lacks a scope or permission (403),
Import and Remove say so, include Gitea's own message, and name where the
token came from: the environment variable or the config file.

### 2. Git credentials for pushing

The API token above is used only for creating, deleting and listing
repositories.
When aur-curator merges a reviewed update, it pushes to your Gitea
repository with plain `git push` over HTTPS, so **git** must be able to
authenticate to your Gitea host without prompting.

Configure a git credential helper for the host, for example:

```sh
git config --global credential.helper libsecret   # or store, gopass, …
```

Then push once by hand to any repository on that host, so the helper
stores your credentials. Gitea accepts an access token as the password.

aur-curator never lets git ask for a user name or password: a prompt
could not be answered from inside the TUI. If no helper has your
credentials, Merge fails at once with git's own line, for example
`fatal: could not read Username for 'https://gitserver.example':
terminal prompts disabled`. Set up the helper as above, push once by
hand, and run Merge again. A helper that asks for a passphrase itself
(gopass, pass and others, through gpg's pinentry) still works when it
opens a window.

If your Gitea uses a self-signed or private CA certificate, add the CA to
the system trust store (`trust anchor <ca.crt>`), so both git and
aur-curator can connect.

### 3. The config file

Copy the example and edit it:

```sh
mkdir -p ~/.config/aur-curator
cp aur-curator.example.jsonc ~/.config/aur-curator/aur-curator.jsonc
```

Required settings:

| Key | Meaning |
| --- | --- |
| `rootPath` | Workspace: one Git repository per curated package, plus aur-curator's own state in `<rootPath>/.aur-curator/`. |
| `repositoryPath` | The local pacman repository that packages are published to. |
| `giteaBaseURL` | Your Gitea instance, e.g. `https://gitea.example.com`. `http://` is refused unless the host is `localhost` or a loopback address, because every request carries your token. |
| `giteaOrg` | The Gitea organization that holds the package repositories. |

Optional settings:

| Key | Default | Meaning |
| --- | --- | --- |
| `repoDBName` | `custom.db.tar.gz` | Repository database file name. The part before `.db` is the repository name in `pacman.conf`. |
| `builderBackend` | `makepkg` | Build backend. `makepkg`, always in the bubblewrap sandbox, is the only one; any other value is an error. |
| `autoMerge` | `false` | Merge as soon as you Approve a review, instead of waiting for you to press Merge. Nothing is ever merged without an Approve. |
| `autoAnalyzeAfterImport` | `false` | Run the analyzers right after an Import. |
| `buildNetwork` | none | Packages that keep the network for their whole build, not only while their sources are downloaded, e.g. `["yay"]`. List one only after checking in its PKGBUILD why it needs the network. |

The file is JSON with comments (`//` and `/* */`). Trailing commas are not
allowed. Paths must be absolute or start with `~/`. `repoDBName` must end
in `.db.tar.gz`, and `repositoryPath` must not be inside `rootPath` (or
the other way round). aur-curator warns about keys it does not know, and
refuses to start if a key differs from a known one only in case
(`AutoMerge`).

### 4. The local pacman repository

Create the repository directory. pacman downloads packages as an
unprivileged user, so the directory, and every directory above it, must
be readable by that user. A path outside your home directory avoids
problems:

```sh
sudo mkdir -p /srv/aur-curator/repo
sudo chown $USER: /srv/aur-curator/repo
```

Add the repository to `/etc/pacman.conf`. The section name must match
`repoDBName` without `.db.tar.gz` (`custom` by default), and must come
**before** the official repositories if you want your curated builds to
take precedence:

```ini
[custom]
SigLevel = Optional TrustAll
Server = file:///aur-curator/repo
```

`SigLevel = Optional TrustAll` is needed because aur-curator does not sign
packages yet. Your trust in these packages comes from your own review,
not from a signature.

Other machines can use the same repository, for example over HTTP or a
shared mount, with plain pacman. aur-curator only needs to run on the
machine that builds.

## Usage

```text
aur-curator [flags] <config-file>                        start the TUI
aur-curator [flags] <config-file> import <package-name>  curate a new package
aur-curator [flags] <config-file> update                 check curated packages against the AUR
aur-curator [flags] <config-file> outdated               list packages the AUR has a new commit for
aur-curator [flags] <config-file> check                  run consistency checks
aur-curator [flags] <config-file> remove <package-name>  stop curating a package
```

`aur-curator --help` lists the commands, flags and environment variables;
`aur-curator --help=full` (or `4` in the TUI) opens the full guide in your
pager (`$PAGER`, else `less -R`), where you can search it. Piped or
redirected, it is printed as plain text. Set `NO_COLOR=1` for a guide
without colours.

### Curating your first package

1. **Import** it:

   ```sh
   aur-curator ~/.config/aur-curator/aur-curator.jsonc import <package-name>
   ```

   This downloads the AUR package into your workspace, creates its Gitea
   repository and opens a review. Nothing is pushed to Gitea yet. You can
   stop it with `Ctrl-C`; it says what is left to clean up, if anything.

2. **Start the TUI** and open the package:

   ```sh
   aur-curator ~/.config/aur-curator/aur-curator.jsonc
   ```

   The action bar at the bottom of each screen shows the available keys.
   Actions that are not possible in the package's current state are
   dimmed. Press `4` for Help.

3. **Review.** For a newly imported package the whole package is shown as
   added. Run the analyzers, read the diff and the findings, then
   **Approve** or **Reject**. Rejecting records the decision and does
   nothing else.

4. **Merge** the approved review (automatic if `autoMerge` is on). This
   commits the reviewed upstream state to your local repository and
   pushes it to Gitea.

5. **Build.** aur-curator builds the package with `makepkg` from a clean
   copy of exactly the commit you merged, in a sandbox that sees only
   the system (`/usr`, `/etc`, `/opt`, the pacman database) and the
   build's own directory: not your home directory, other disks, your
   other packages, the repository or your session's sockets. It has the
   network only while makepkg downloads the sources; `prepare()`,
   `build()` and `package()` run without it. A package that needs the
   network after that (one that downloads its Go, Rust or npm
   dependencies while building, or reads its checksums from upstream)
   fails, saying so, until you list it in `buildNetwork`. Toolchains installed
   only under your home directory (`~/.cargo/bin`, `~/go/bin`) are not
   visible to it, and language caches there are not reused.

6. **Confirm** the build. This is an explicit acknowledgement that the
   built package is what you want to publish; aur-curator does not
   publish anything you have not confirmed.

7. **Publish.** The package is copied into your local pacman repository
   and the repository database is updated.

8. **Install** it with pacman:

   ```sh
   sudo pacman -Sy <package-name>
   ```

### Day to day

- Run `aur-curator <config> update`, or Fetch in the TUI, to pick up new
  AUR commits. Each update opens a new review showing exactly what changed
  since the last one you reviewed.
- `update` ends with a one-line summary, and names every package it could
  not check or fetch, with the reason. Its exit status says whether there
  is anything to do:

  | Exit | Meaning |
  | --- | --- |
  | 0 | Nothing to review |
  | 10 | At least one review is pending — open the TUI |
  | 1 | A check or fetch failed (named above the summary) |

- `outdated` lists the packages the AUR has a new commit for, one per
  line, without fetching or changing anything. A new commit that keeps the
  version shows the two short commit hashes instead:

  ```text
  pfetch 1.11.0-1 -> 1.12.0-1
  yay 12.4.1-1 -> 12.4.2-1 (older review pending)
  rua 0.19.10-1 (6e572fa -> 9b1c2d3)
  ```

  It exits 0 whether or not anything is listed, and 1 when a check failed
  or the AUR could not be reached; errors go to stderr. Like every
  command, it does not run while the TUI is open. A status bar can count
  its lines, for example a waybar module:

  ```jsonc
  "custom/aur": {
    "exec": "aur-curator ~/.config/aur-curator/aur-curator.jsonc outdated | wc -l",
    "interval": 1800,
    "format": "AUR {}"
  }
  ```

  or a fish function for a shell greeting:

  ```fish
  function aur_outdated
      aur-curator ~/.config/aur-curator/aur-curator.jsonc outdated 2>/dev/null
  end
  ```

- Review, merge, build, confirm and publish as above.
- Upgrade with `sudo pacman -Syu`, as for any other repository.
- To stop curating a package, run `aur-curator <config> remove
  <package-name>`. This deletes its Gitea repository, its local clone and
  its aur-curator records. It does not uninstall the package and does not
  remove it from the local pacman repository. If Gitea cannot be reached,
  nothing is removed. If a removal does not finish, aur-curator says so;
  run `remove` again to finish it.

### Keeping your own changes

Sometimes you want a package built your way: a patch to the PKGBUILD,
extra configure flags, an option the maintainer does not enable. You can
keep such a change as a commit of your own on the package's `master`, and
carry it across AUR updates.

aur-curator never reviews your own commits. It points them out, and asks
before building them, but checking that your change still fits each new
version of the recipe is up to you.

**The first time.** After the package's first Merge, make the change in
`<rootPath>/<package>`, commit it on `master` and push it to Gitea:

```sh
cd <rootPath>/<package>
$EDITOR PKGBUILD
git commit -am 'Build with --enable-foo'
git push origin master
```

Then Build, Confirm and Publish as usual. Work on `master`, or switch back
to it when you are done on another branch: Build reads `master`, and Merge
refuses while the clone is on anything else.

**On each AUR update:**

1. In aur-curator: Fetch, Review, Approve. Do **not** Merge: Merge only
   fast-forwards, so with your commit on `master` it fails, saying how many
   local commits are in the way, and changes nothing. With `autoMerge` on,
   Approve tries the Merge itself; the approval is kept and the failed
   merge is reported.
2. Move your commit onto the commit you just approved:

   ```sh
   cd <rootPath>/<package>
   git rebase <reviewed-commit>
   ```

   Use the reviewed commit, not `upstream/master`: if the repository is
   ever fetched outside aur-curator, `upstream/master` can be ahead of what
   you reviewed. To find the reviewed commit, open the package's review:
   the summary line reads `<base> → <reviewed>`, and the second hash is
   the one (a short hash is enough). The full hash is in the review record:

   ```sh
   sed -n 's/.*"upstreamCommit": *"\([0-9a-f]*\)".*/\1/p' \
       <rootPath>/.aur-curator/packages/<package>/review.json
   ```

   If your change and the update touch the same lines, the rebase stops
   on a conflict: fix the files, then `git add` them and
   `git rebase --continue`, or give up with `git rebase --abort`.
3. Check that your change still makes sense with the new recipe, then
   update Gitea. The rebase rewrote a commit you had already pushed, so
   the push needs force:

   ```sh
   git push --force-with-lease origin master
   ```

4. In aur-curator the package is now Merged, without pressing Merge:
   `master` contains the reviewed commit. Build, Confirm and Publish.

**What you see while you carry a change.** The Dashboard's Local column
shows how many commits on `master` are not on the AUR, and Package
Details says "N local commit(s) not on upstream". Every Build asks first:
"This build includes N local commit(s) not on upstream. Build anyway?".
The build is of your `master`, your change included. After each rebase
the package is Merged again until you rebuild it. Your commit never
counts as an AUR update: `update` and `outdated` compare the AUR's commit
with the one you reviewed.

**Installing it.** Your change keeps the AUR's version, so a build with it
and a build without it have the same version and the same file name.
pacman sees nothing to upgrade, and its cache may still hold the other
build under that name (which it would report as corrupted). After
publishing a build that adds or drops your change, remove the cached file
and reinstall:

```sh
sudo rm /var/cache/pacman/pkg/<package>-<version>-*.pkg.tar.zst*
sudo pacman -Sy <package>
```

Raising `pkgrel` in your change (`1.1`) would make it an upgrade, but every
AUR update sets `pkgrel` too, so your commit would conflict on each rebase.

**Dropping the change.** Reset `master` to the reviewed commit and push:

```sh
cd <rootPath>/<package>
git reset --hard <reviewed-commit>
git push --force-with-lease origin master
```

The package is Merged with no local commits, Build no longer asks, and
the next AUR update merges as usual. Build, Confirm and Publish to
replace your build in the repository, then reinstall as above.

### When a build needs a PGP key

Many upstreams sign their releases, and a PKGBUILD names the keys
allowed to sign them in `validpgpkeys`. A build gets only those keys,
copied from your own GnuPG keyring. Review (the Findings tab) and Package
Details (Summary) list them, with whose key each is, or that it is not in
your keyring.

You don't need them all. The list names every key that *may* sign; the
build needs only the one that signed this release. It goes on with the
keys you have, and makepkg checks each signature once the sources are
downloaded. If the key that signed is one you don't have, the build fails
there, before anything is built:

```text
[kgamma] build failed: downloading the sources: One or more PGP signatures could not be verified!; signed by a key not in your keyring: check it, then import it (see the Build Log)
```

Some packages name keys although no source is signed. makepkg then checks no
signature, and the list says that the keys do nothing.

aur-curator never imports a key for you: importing a key means trusting
whoever holds it, so that step is yours. The Build Log names the key that
signed, says whether the package ships it in `keys/pgp/`, and gives the
commands to look at it and import it. A signature made with a subkey does
not say which key it belongs to: the Build Log then lists every key you
don't have, and the signer is perhaps one of them.

Before importing a key, check that it belongs to whoever signs the
sources. Strongest first:

1. **The upstream's own list:** its website, release announcements or
   published keyring names the fingerprint.
2. **A distribution that packages the same upstream** lists it, such as
   Arch's own packaging when the package is also in Arch's repositories.
3. **A key you already imported for another package:** you checked it
   then.

The package's `keys/pgp/` files and the comments in its PKGBUILD come
from its AUR maintainer, the person who wrote the PKGBUILD. They help you
find a key; they do not confirm it.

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

Once checked, import it (`gpg --import <file>` or `gpg --recv-keys
<fingerprint>`, as the Build Log gives them) and build again. You don't
need to sign the key or set its trust: makepkg accepts a key listed in
`validpgpkeys` once it is in your keyring. Leave the screen and come back
to see it there.

In the Build Log these lines start with `»`. The last ones (the package,
its upstream, the signed sources, the keys) are for pasting into a
search, or an assistant, to find the upstream's list; check what it
points you to yourself.

### Reading a review in your own tools

On the Review screen, `d` opens the change in your own diff tool through
`git difftool`: the reviewed range, every file of the tab you are on, one
after another, with git's usual prompt. Your git configuration decides
which tool (`diff.tool`): git runs in the package's clone under
`rootPath`, so it reads your global configuration (`git config --global
diff.tool vimdiff`) or that clone's own, never the directory you started
aur-curator from. `v`, on Review and Package Details, opens the
tab's content in `$PAGER` (`less -R` if unset); `PAGER=bat` highlights
diffs. Quit the tool to return to aur-curator.

**These files are untrusted.** They come from the AUR, and the point of
reviewing them is that they may be hostile. Tools can run code from the
files they open:

- **vim and vimdiff modelines** (a line like `# vim: …`) set options when
  a file is opened, and have been exploited to run commands
  (CVE-2019-12735). Turn them off for the diff tool. The option must be
  given with `--cmd`, which vim applies before reading the files; with
  `-c` it comes too late and the modeline still applies:

  ```sh
  git config --global difftool.vimdiff.cmd 'vimdiff --cmd "set nomodeline" "$LOCAL" "$REMOTE"'
  ```

  For nvim, `nvimdiff` takes the same `--cmd`.
- **Editor plugins** (language servers, linters) may run code or tools
  on a file they open. Use a plain diff tool, or a profile without them.
- **`LESSOPEN`** (lesspipe) runs a program on every file `less` opens.
  aur-curator removes `LESSOPEN` and `LESSCLOSE` from the pager's
  environment: the file `v` writes is plain text and needs no filter.
  Other pagers' own filters are your configuration.

git does not report a diff tool's own exit status unless
`difftool.trustExitCode` is set, so a tool that fails may simply return
you to aur-curator.

### Files aur-curator creates

- `<rootPath>/<package>/`: the package's Git repository. `origin` is your
  Gitea repository, `upstream` is the AUR.
- `<rootPath>/.aur-curator/`: reviews, build records, build logs and the
  logs described below. Do not edit these by hand. A lock file here
  allows only one aur-curator to run per workspace at a time.
- `<repositoryPath>/`: published packages and the repository database.

## Logs and troubleshooting

aur-curator keeps one log all the time,
`<rootPath>/.aur-curator/aur-curator.log`: one JSON record per line, read
in two views.

- **The error log**: failures (ERROR) and things that were degraded but
  carried on (WARN), each with what failed, its cause and the whole
  error. Look here first when an operation fails.
- **The activity log**: everything that happened, in one list: every
  change (import, review decision, merge, build, confirm, publish, remove,
  and a fetch that brought something new) with what changed (commits,
  version, files), and the failures among them, marked `ERROR` or `WARN`,
  with their cause. It is grouped by run of aur-curator, this session first.
  This is your record of what was decided and done, similar to
  `/var/log/pacman.log`. Look here to see how a batch of builds went.

In the TUI, the Nav Menu opens them in your pager (`$PAGER`, else
`less -R`): `5` the error log, `6` the activity log, newest first, one
line per record. Messages that have more in the error log say so:
`(see the error log, menu 5)`. The log is rotated at startup once it is
over 5 MiB, keeping three gzip'd copies (`aur-curator.log.1.gz` to
`.3.gz`); both views read those too.

To investigate or report a problem, turn on the debug log and reproduce
it:

```sh
aur-curator --debug <config-file>
```

or set `AUR_CURATOR_DEBUG=1`. The debug log,
`<rootPath>/.aur-curator/debug.log`, holds every record, the step-by-step
trace of each operation included: records belonging to one operation
share a `trace` ID, so you can follow a single Fetch or Build through the
file. With [lnav](https://lnav.org), `lnav -i
contrib/lnav/aur-curator.json` installs a format for both files.

**Publish says the repository is locked.** `repo-add` keeps a lock file
beside the repository database while it works, and Publish says which of
these it found:

- *no repo-add is running*: a power loss or a `kill -9` left the lock.
  Delete the file, `<repositoryPath>/<repoDBName>.lck`, and publish again.
- *locked by repo-add (process N)*: wait for it, then publish again. If it
  hangs, `kill -- -N` stops it and removes its lock; publish again
  afterwards.

Cancelling a publish (`^T`) works until `repo-add` starts. From then on
the publish finishes, even if you quit.

The logs of v1 (`errors.log`, `activity.log`, `trace.log`) are left where
they were; nothing reads them, and you can delete them.

## Versioning

aur-curator uses [semantic versioning](https://semver.org/). The public
interface is the config file, the CLI and the on-disk state in
`.aur-curator/`:

- **Major**: a config key or CLI command changed incompatibly, or on-disk
  state that needs migrating.
- **Minor**: new features, config keys or commands.
- **Patch**: bug fixes.

`aur-curator --version` prints the version. A build from a commit after a
release looks like `v1.0.0-5-g1a2b3c4`; `-dirty` means it was built from
uncommitted changes.

## For developers

To build from source for development, run the tests, or contribute, start
with [DEVELOPMENT.md](DEVELOPMENT.md).

## License

MIT. See [LICENSE](LICENSE).
