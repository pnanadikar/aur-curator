package main

import (
	"context"
	"errors"
	"fmt"

	aurlog "github.com/pramod/aur-curator/internal/activitylog"
	"github.com/pramod/aur-curator/internal/domain"
	"github.com/pramod/aur-curator/internal/trace"
)

// unknownValue is an activity field whose value could not be read: the
// change happened, so its record is written, and says what it could not
// say (#609).
const unknownValue = "unknown"

// headCommitReader is the git read a removal's record needs.
type headCommitReader interface {
	LocalHeadCommit(ctx context.Context, pkg domain.PackageName) (string, error)
}

// removal is remove's one activity record (domain.md § Workspace → Logs,
// workflow.md § Remove Mechanics, #609): what the package was, and what
// was deleted. parts holds each single part's outcome ("deleted" or
// "failed"), in the order the steps ran.
type removal struct {
	lastCommit, published, installed string
	parts                            []string
	builds, artifacts                int
}

// newRemoval reads what the package was, before anything is deleted: its
// master HEAD and whether its last success was published. A read that
// fails leaves that field unknown.
func newRemoval(ctx context.Context, g headCommitReader, bs lastSuccessGetter, pkg domain.PackageName) *removal {
	r := &removal{lastCommit: unknownValue, published: unknownValue, installed: unknownValue}
	if head, err := g.LocalHeadCommit(ctx, pkg); err == nil && head != "" {
		r.lastCommit = head
	} else if err != nil {
		trace.Log(ctx, "remove", "read", "head", "status", "failed", "error", err.Error())
	}
	ls, err := bs.GetLastSuccess(pkg)
	switch {
	case errors.Is(err, domain.ErrNotFound), err == nil && ls == nil:
		r.published = "false"
	case err != nil:
		trace.Log(ctx, "remove", "read", "last-success", "status", "failed", "error", err.Error())
	default:
		r.published = fmt.Sprint(ls.Published)
	}
	return r
}

// step records one part's outcome, as the record's field and as a debug
// record.
func (r *removal) step(ctx context.Context, part string, deleted bool) {
	status := "failed"
	if deleted {
		status = "deleted"
	}
	r.parts = append(r.parts, part, status)
	trace.Log(ctx, "remove", "step", part, "status", status)
}

// deletedAny reports whether anything was deleted: a removal that deleted
// nothing changed nothing, and is not activity.
func (r *removal) deletedAny() bool {
	if r.builds > 0 || r.artifacts > 0 {
		return true
	}
	for i := 1; i < len(r.parts); i += 2 {
		if r.parts[i] == "deleted" {
			return true
		}
	}
	return false
}

// fields is the record's fields, in the order domain.md gives them.
func (r *removal) fields() []string {
	kv := []string{"last_commit", r.lastCommit, "published", r.published, "installed", r.installed}
	part := func(name string) {
		for i := 0; i+1 < len(r.parts); i += 2 {
			if r.parts[i] == name {
				kv = append(kv, name, r.parts[i+1])
			}
		}
	}
	part("remote")
	kv = append(kv, "builds", fmt.Sprint(r.builds))
	part("review")
	part("build")
	kv = append(kv, "artifacts", fmt.Sprint(r.artifacts))
	part("store")
	part("clone")
	return kv
}

// log writes the record when anything was deleted, a partial removal
// too.
func (r *removal) log(ctx context.Context, name string) {
	if !r.deletedAny() {
		trace.Log(ctx, "remove", "status", "nothing-deleted")
		return
	}
	aurlog.Log(ctx, "remove", name, r.fields()...)
}
