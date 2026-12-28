package pgpkeys

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/pramod/aur-curator/internal/domain"
)

// fakeFiles serves one PKGBUILD and records what was asked for.
type fakeFiles struct {
	text string
	err  error
	got  *[3]string
}

func (f fakeFiles) FileAtCommit(_ context.Context, pkg domain.PackageName, commit, path string) (string, error) {
	if f.got != nil {
		*f.got = [3]string{string(pkg), commit, path}
	}
	return f.text, f.err
}

// fakeKeyring answers from a map and records the lookups.
type fakeKeyring struct {
	infos  map[string]Info
	err    error
	failAt string // the lookup err is for; "" for none
	asked  *[]string
}

func (k fakeKeyring) Lookup(_ context.Context, fpr string) (Info, error) {
	*k.asked = append(*k.asked, fpr)
	if fpr == k.failAt {
		return Info{}, k.err
	}
	return k.infos[fpr], nil
}

func TestLoad(t *testing.T) {
	present, missing := Info{State: Present, UserID: "A"}, Info{State: Missing}
	boom := &KeyringError{Detail: "boom", Err: errors.New("exit status 2")}
	pkgbuild := "validpgpkeys=(" + strings.ToLower(fprA) + " \"$_k\" " + fprB + ")\nvalidpgpkeys+=(<(x))\n"
	infos := map[string]Info{fprA: present, fprB: missing}

	t.Run("every kind of entry", func(t *testing.T) {
		var asked []string
		var got [3]string
		r := Load(context.Background(), fakeFiles{text: pkgbuild, got: &got}, fakeKeyring{infos: infos, asked: &asked}, "yay", "c1")
		want := Report{Commit: "c1", Unreadable: []int{2}, NothingSigned: true, Keys: []Key{
			{Text: strings.ToLower(fprA), Literal: true, Info: present},
			{Text: "$_k"},
			{Text: fprB, Literal: true, Info: missing},
		}}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("got  %+v\nwant %+v", r, want)
		}
		if !reflect.DeepEqual(asked, []string{fprA, fprB}) {
			t.Errorf("asked the keyring for %q", asked)
		}
		if got != [3]string{"yay", "c1", "PKGBUILD"} {
			t.Errorf("read %q", got)
		}
		if !r.Missing() {
			t.Error("Missing() = false with a missing key")
		}
	})
	t.Run("the keyring fails at the first key", func(t *testing.T) {
		var asked []string
		r := Load(context.Background(), fakeFiles{text: pkgbuild}, fakeKeyring{infos: infos, err: boom, failAt: fprA, asked: &asked}, "yay", "c1")
		if !errors.Is(r.KeyringErr, boom) || len(r.Keys) != 3 || r.Keys[2].Info.State != Unknown {
			t.Errorf("report %+v", r)
		}
		if len(asked) != 1 {
			t.Errorf("asked again after the failure: %q", asked)
		}
		if r.Missing() {
			t.Error("Missing() = true for a keyring that was not read")
		}
	})
	t.Run("gpg does not answer in time", func(t *testing.T) {
		var asked []string
		r := Load(context.Background(), fakeFiles{text: pkgbuild}, fakeKeyring{err: context.DeadlineExceeded, failAt: fprA, asked: &asked}, "yay", "c1")
		var ke *KeyringError
		if !errors.As(r.KeyringErr, &ke) || ke.Short() != "gpg did not answer in 10s" {
			t.Errorf("KeyringErr = %v", r.KeyringErr)
		}
	})
	t.Run("the PKGBUILD cannot be read", func(t *testing.T) {
		var asked []string
		gone := errors.New("no such commit")
		r := Load(context.Background(), fakeFiles{err: gone}, fakeKeyring{asked: &asked}, "yay", "c1")
		if !errors.Is(r.ReadErr, gone) || r.Keys != nil || len(asked) != 0 {
			t.Errorf("report %+v, asked %q", r, asked)
		}
	})
}
