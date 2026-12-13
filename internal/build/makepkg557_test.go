package build

import (
	"strings"
	"testing"
)

// Tests for #557: before a build without the network, the log says so and
// names buildNetwork, so the way out is in the log while the build runs.

const wantOfflineLine557 = "aur-curator: if the build needs the network: add rua to buildNetwork in the config (check why first: prepare(), build(), check(); cargo, go, npm)"

// TestOfflineBuildLine557: the exact text (domain.md § Build Environment).
func TestOfflineBuildLine557(t *testing.T) {
	if got := "aur-curator: " + offlineBuildLine("rua"); got != wantOfflineLine557 {
		t.Errorf("line = %q", got)
	}
}

// TestMakepkgBuilder557_OfflineLineHint: a build without the network has
// #522's line, then the hint naming the package, before the build's
// makepkg run starts.
func TestMakepkgBuilder557_OfflineLineHint(t *testing.T) {
	f := newFixture(t)
	log, err := f.buildWith(t, BuildOptions{Package: "rua"})
	if err != nil {
		t.Fatalf("Build: %v\n%s", err, log)
	}
	want := "aur-curator: sources downloaded; building without network\n" + wantOfflineLine557 + "\n"
	line := strings.Index(log, want)
	if line < 0 {
		t.Fatalf("log lacks %q:\n%s", want, log)
	}
	if run := strings.Index(log, "RUN --holdver"); run < 0 || run < line {
		t.Errorf("the line is not before the build's makepkg run:\n%s", log)
	}
}
