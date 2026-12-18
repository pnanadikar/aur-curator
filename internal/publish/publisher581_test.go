package publish

import (
	"context"
	"strings"
	"testing"
)

// TestPublishErrorsNameNeither581: Publish's errors name neither the
// package nor "publish": the App's lane and banner name both
// ("[mypkg] publish failed: no confirmed build artifacts found",
// messages.md P4, #581).
func TestPublishErrorsNameNeither581(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		p    *impl
		want string
	}{
		{"no artifacts", func() *impl { p, _ := newPublisher379(t, "true"); return p }(), "no confirmed build artifacts found"},
		{"no record", func() *impl {
			p, _ := newPublisher379(t, "true")
			p.buildStore = &fakeBuildStoreForPublish{}
			return p
		}(), "no last-success build record"},
	}
	for _, tt := range tests {
		err := tt.p.Publish(context.Background(), "mypkg")
		if err == nil || err.Error() != tt.want {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
		if err != nil && (strings.Contains(err.Error(), "mypkg") || strings.Contains(err.Error(), "publish")) {
			t.Errorf("%s: err = %q names the package or the kind", tt.name, err)
		}
	}
}
