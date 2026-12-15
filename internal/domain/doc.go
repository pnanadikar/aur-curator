// Package domain holds the project's types: packages, reviews, findings,
// builds, artifacts, IDs, the workspace config and the store interfaces.
// It holds no logic: lifecycle state is derived in internal/lifecycle,
// actions in internal/pkgstate (AGENTS.md § Architecture Rules). Its
// JSON form is on-disk state, a public interface.
package domain
