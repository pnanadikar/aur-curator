// Package analyzer reads a review's changes and reports findings: shell
// execution and network access in added PKGBUILD and .install lines, new
// source URLs, removed checksums and PGP checks, changed keys and added
// dependencies (analyzer-specs.md). The analyzers read text only; nothing
// is executed. Severities come from internal/policy.
package analyzer
