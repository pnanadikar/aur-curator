// Package pgpkeys says which PGP keys a package's sources may be signed
// with, and what the user's own GnuPG keyring knows about each (#650).
//
// Lookup asks gpg about one key; the build uses it too, before it copies
// the keys into the build's keybox. Load reads the keys a PKGBUILD names
// at one commit, as text, and looks each up, for the screens.
//
// Nothing here imports, fetches or refreshes a key, or reads a key file
// the package ships: importing a key is the user's decision to trust it
// (#621).
package pgpkeys
