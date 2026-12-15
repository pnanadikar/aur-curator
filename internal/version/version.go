// Package version holds the running program's version, set at build
// time from git describe (Makefile), "dev" otherwise.
package version

// Version is set at build time via -ldflags -X.
var Version = "dev"
