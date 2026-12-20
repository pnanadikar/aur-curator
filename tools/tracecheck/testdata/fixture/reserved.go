package fixture

import (
	"context"

	"fake/import/path/internal/trace"
)

func reservedCalls(ctx context.Context) {
	trace.Log(ctx, "event", "msg", "RESERVED_MSG")       // "msg" is the record's own field
	trace.Log(ctx, "event", "op", "RESERVED_OP")         // the context's, #605
	trace.Log(ctx, "event", "pkg", "RESERVED_PKG_TRACE") // the context's, #605
	trace.Log(ctx, "event", "kind", "fine")              // not reserved
}
