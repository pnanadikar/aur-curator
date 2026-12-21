package widgets

import (
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// #616 — a new page size keeps the cursor on the same package, on
// whatever page it is, instead of going back to the first row.
func TestSetPageSize616_KeepsPackage(t *testing.T) {
	tests := []struct {
		name       string
		downs      int // CursorDown presses before the resize
		oldSize    int
		newSize    int
		want       domain.PackageName
		wantPage   int
		wantCursor int
	}{
		{"page 0, shrink", 2, 5, 3, "pkg02", 0, 2},
		{"page 0, shrink past the cursor", 4, 5, 3, "pkg04", 1, 1},
		{"later page, shrink", 7, 5, 4, "pkg07", 1, 3},
		{"later page, grow", 7, 3, 10, "pkg07", 0, 7},
		{"same size", 6, 4, 4, "pkg06", 1, 2},
		{"last package", 9, 4, 3, "pkg09", 3, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			l := pagedList(10, tc.oldSize)
			for range tc.downs {
				l.CursorDown()
			}
			l.SetPageSize(tc.newSize)
			if got := selected(t, l); got != tc.want {
				t.Errorf("selected %s, want %s", got, tc.want)
			}
			if l.page != tc.wantPage || l.Cursor() != tc.wantCursor {
				t.Errorf("page %d cursor %d, want page %d cursor %d", l.page, l.Cursor(), tc.wantPage, tc.wantCursor)
			}
		})
	}
}

// #616 — a page size of 0 or less leaves the cursor on the first row
// rather than dividing by zero.
func TestSetPageSize616_NonPositive(t *testing.T) {
	l := pagedList(10, 3)
	l.CursorDown()
	l.SetPageSize(0)
	if l.page != 0 || l.Cursor() != 0 {
		t.Errorf("page %d cursor %d, want 0 0", l.page, l.Cursor())
	}
}

// #616 — Select finds a package on any page of the filtered, sorted
// list, and leaves the cursor alone for one that is not there.
func TestSelect616(t *testing.T) {
	l := pagedList(10, 3) // pages: 0-2, 3-5, 6-8, 9
	for _, want := range []domain.PackageName{"pkg07", "pkg00", "pkg09", "pkg04"} {
		if !l.Select(want) {
			t.Fatalf("Select(%s) = false, want true", want)
		}
		if got := selected(t, l); got != want {
			t.Errorf("after Select(%s): selected %s", want, got)
		}
	}

	if l.Select("missing") {
		t.Error("Select(missing) = true, want false")
	}
	if got := selected(t, l); got != "pkg04" {
		t.Errorf("after Select(missing): selected %s, want pkg04 (unchanged)", got)
	}

	// Filtered out by the search: not found.
	l.SetSearch("pkg0")
	if l.Select("pkg09") != true {
		t.Error("Select(pkg09) with search pkg0 = false, want true")
	}
	l.SetSearch("pkg01")
	if l.Select("pkg09") {
		t.Error("Select(pkg09) with search pkg01 = true, want false")
	}
}
