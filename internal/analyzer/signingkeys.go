package analyzer

// SigningKeys is what one PKGBUILD's validpgpkeys says, read as text
// (analyzer-specs.md § PKGBUILD Parsing): nothing is run or expanded.
type SigningKeys struct {
	// Entries are the values, in file order, without repeats: every
	// assignment counts, in any branch. A variable or $(…) is as written.
	Entries []string
	// Unreadable are the first lines of the assignments that could not be
	// read. The keys they name are in none of Entries.
	Unreadable []int
}

// ReadSigningKeys reads validpgpkeys from a PKGBUILD's text (#650).
// validpgpkeys_<arch> is left out: makepkg has no such array.
func ReadSigningKeys(pkgbuild string) SigningKeys {
	f := parsePKGBUILDFile(pkgbuild)
	var out SigningKeys
	seen := map[string]bool{}
	arr, _ := f.array("validpgpkeys", "")
	for _, e := range arr.values() {
		if !seen[e.Value] {
			seen[e.Value] = true
			out.Entries = append(out.Entries, e.Value)
		}
	}
	for _, u := range f.Unreadable {
		if u.Name == "validpgpkeys" && u.Arch == "" {
			out.Unreadable = append(out.Unreadable, u.First)
		}
	}
	return out
}
