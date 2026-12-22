// Package git runs git for aur-curator: Import's clone, Fetch, the
// review's diff, Merge, the build's clone, the AUR check's ls-remote,
// and the Gitea API for repositories (Forge). Every command runs through
// ExecRunner, in its own process group, so a cancel or timeout stops git
// and its children, and with git's terminal prompt turned off (#623).
// Provider is the interface the rest of the code uses.
package git
