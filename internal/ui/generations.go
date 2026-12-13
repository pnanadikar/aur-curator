package ui

import "github.com/pramod/aur-curator/internal/domain"

// generations numbers each package's writers, so a snapshot load that
// may have overlapped a writer is dropped before any screen sees it
// (#404, developer-guide.md § Generations).
//
// The rule:
//
//   - When a writer for a package starts, the App bumps the package's
//     generation: in drainQueueCmd (an operation becomes the active one)
//     and in startDecision (a decision's save begins). A queued operation
//     or a held decision is not a writer yet. The bump is at the start,
//     not the end: the stores have no transactions, so a writer's writes
//     become visible one by one (§ Why the Bump Is at the Writer's Start).
//   - A load records Current when its tea.Cmd is created, and its result
//     carries that number.
//   - When the result arrives, App.Update calls Accept before forwarding
//     it: a result whose generation is no longer current is dropped,
//     since a writer started after the load began.
//
// Two loads with no writer between them record the same generation and
// are both accepted, whatever order they arrive in: they read the same
// state, as far as aur-curator's writers go.
//
// Like OperationsQueue and decisionSlot, generations is a value with a
// map inside: copies of App share it, which is safe because only the
// newest App is used. The zero value has every package at generation 0.
type generations struct {
	gen map[domain.PackageName]uint64
}

// Current returns pkg's generation, for a load to record when it is
// created.
func (g generations) Current(pkg domain.PackageName) uint64 {
	return g.gen[pkg]
}

// Bump advances pkg's generation, when a writer for pkg starts. Callers
// keep the returned value: a.gens = a.gens.Bump(pkg).
func (g generations) Bump(pkg domain.PackageName) generations {
	if g.gen == nil {
		g.gen = make(map[domain.PackageName]uint64)
	}
	g.gen[pkg]++
	return g
}

// Accept reports whether a load of pkg that recorded gen is still
// current: no writer for pkg has started since the load was created.
func (g generations) Accept(pkg domain.PackageName, gen uint64) bool {
	return gen == g.gen[pkg]
}
