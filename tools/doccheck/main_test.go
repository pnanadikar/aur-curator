package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestScanFixture checks the scanner against testdata/fixture: every
// identifier named *Missing is reported, and the packages sub and
// doctestonly, which have no package comment in a non-test file (#577);
// nothing else is, and the test file and hidden directory are not
// scanned.
func TestScanFixture(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	_, missing, err := scan(filepath.Join("testdata", "fixture"), &out)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}

	var got []string
	for _, m := range regexp.MustCompile(`(?m): \S+ (\S+)$`).FindAllStringSubmatch(out.String(), -1) {
		got = append(got, m[1])
	}
	sort.Strings(got)
	want := []string{
		"ConstMissing",
		"Documented.MethodMissing",
		"Documented.PointerMethodMissing",
		"FuncMissing",
		"Generic.GenericMethodMissing",
		"GroupedTypeMissing",
		"Pair.PairMethodMissing",
		"SingleMissing",
		"SubFuncMissing",
		"TypeMissing",
		"VarAlsoMissing",
		"VarMissing",
		"doctestonly",
		"sub",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("reported:\n  %s\nwant:\n  %s\noutput:\n%s", strings.Join(got, "\n  "), strings.Join(want, "\n  "), out.String())
	}
	if missing != len(want) {
		t.Errorf("missing = %d, want %d", missing, len(want))
	}
}

// TestScanSkipsTestdata ensures a scan from a parent directory never
// descends into testdata/, so the fixture can't fail `make doccheck` on
// the real repository.
func TestScanSkipsTestdata(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	_, missing, err := scan(".", &out)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if missing != 0 {
		t.Errorf("missing = %d, want 0: testdata/ was scanned\noutput:\n%s", missing, out.String())
	}
}
