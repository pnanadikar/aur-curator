package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScanFixture checks the scanner against testdata/fixture, which holds
// well-formed calls, malformed calls, spread calls, an aliased import,
// activitylog.Log and procgroup.Run fixtures, a non-matching Log method
// as a decoy, reserved keys and an import of log/slog (#601).
func TestScanFixture(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	total, bad, _, err := scan(filepath.Join("testdata", "fixture"), &out)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	// well-formed + malformed + spread + aliased + activitylog + procgroup
	// + reserved; the decoy is not counted.
	if total != 18 {
		t.Errorf("total = %d, want 18", total)
	}
	// 5 odd, 6 reserved keys (op and pkg since #605, an error record's
	// cause and err since #607), 1 log/slog import.
	if bad != 12 {
		t.Errorf("bad = %d, want 12\noutput:\n%s", bad, out.String())
	}

	report := out.String()
	for _, want := range []string{"LABEL_PLAIN", "LABEL_ALIASED", "ACTIVITYLOG", "PROCGROUP",
		"RESERVED_PKG", "RESERVED_MSG", "RESERVED_OP", "RESERVED_PKG_TRACE", "RESERVED_CAUSE", "RESERVED_ERR", "ODD_WARN", "slogimport.go: imports log/slog"} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing malformed call %q\noutput:\n%s", want, report)
		}
	}
	for _, unwanted := range []string{`"name", "yay"`, "kv...", `"odd"`, `"kind", "fine"`} {
		if strings.Contains(report, unwanted) {
			t.Errorf("report flags a call it should not: %q\noutput:\n%s", unwanted, report)
		}
	}
}

// TestScanSkipsTestdata ensures a scan from a parent directory never
// descends into testdata/, so the deliberately malformed fixtures can't
// fail `make tracecheck` on the real repository.
func TestScanSkipsTestdata(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	_, bad, _, err := scan(".", &out)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if bad != 0 {
		t.Errorf("bad = %d, want 0 — testdata/ was scanned\noutput:\n%s", bad, out.String())
	}
}

// TestScanMissingRoot reports an error rather than a clean result.
func TestScanMissingRoot(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "does-not-exist")
	if _, err := os.Stat(missing); err == nil {
		t.Fatal("precondition: path unexpectedly exists")
	}
	if _, _, _, err := scan(missing, &bytes.Buffer{}); err == nil {
		t.Error("scan of a missing root returned nil error")
	}
}
