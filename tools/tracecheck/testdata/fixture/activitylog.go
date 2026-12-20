package fixture

import (
	"context"

	aurlog "fake/import/path/internal/activitylog"
)

type fakeActivitylogCtx context.Context

func activitylogCalls(ctx fakeActivitylogCtx, kv []string) {
	aurlog.Log(ctx, "import", "pkg", "status", "success")             // well-formed
	aurlog.Log(ctx, "import", "pkg", "status", "fail", "ACTIVITYLOG") // odd: bare label
	aurlog.Log(ctx, "import", "pkg", kv...)                           // spread: skipped
	aurlog.Log(ctx, "import", "pkg", "pkg", "RESERVED_PKG")           // "pkg" is the record's
}
