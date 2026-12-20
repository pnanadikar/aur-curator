package fixture

import (
	"context"
	"errors"

	"fake/import/path/internal/errorlog"
)

func errorlogCalls(ctx context.Context) {
	err := errors.New("boom")
	errorlog.Error(ctx, "src", "failed", err, "file", "a.pkg")           // well-formed
	errorlog.Error(ctx, "src", "failed", err, "cause", "RESERVED_CAUSE") // the record's own, #607
	errorlog.Warn(ctx, "src", "degraded", nil, "err", "RESERVED_ERR")    // the record's own, #607
	errorlog.Warn(ctx, "src", "degraded", err, "ODD_WARN")               // odd
}
