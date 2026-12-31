package pager

import (
	"reflect"
	"strings"
	"testing"
)

// TestCommand: $PAGER split on whitespace without a shell, less -R when
// unset or blank; no file argument without a path; LESSOPEN and LESSCLOSE
// removed from its environment, the rest kept (#488).
func TestCommand(t *testing.T) {
	t.Setenv("LESSOPEN", "|lesspipe.sh %s")
	t.Setenv("LESSCLOSE", "lesspipe.sh %s %s")
	t.Setenv("KEEP_ME", "1")

	for _, tt := range []struct {
		pager, path string
		want        []string
	}{
		{"", "/tmp/f.diff", []string{"less", "-R", "/tmp/f.diff"}},
		{"   ", "/tmp/f.diff", []string{"less", "-R", "/tmp/f.diff"}},
		{"bat --paging=always", "/tmp/f.diff", []string{"bat", "--paging=always", "/tmp/f.diff"}},
		{"less", "/tmp/f.diff", []string{"less", "/tmp/f.diff"}},
		{"", "", []string{"less", "-R"}},
		{"bat --paging=always", "", []string{"bat", "--paging=always"}},
	} {
		t.Setenv("PAGER", tt.pager)
		cmd := Command(tt.path)
		if !reflect.DeepEqual(cmd.Args, tt.want) {
			t.Errorf("PAGER=%q, path %q: Args = %q, want %q", tt.pager, tt.path, cmd.Args, tt.want)
		}
		env := strings.Join(cmd.Env, "\n")
		if strings.Contains(env, "LESSOPEN=") || strings.Contains(env, "LESSCLOSE=") {
			t.Errorf("PAGER=%q: LESSOPEN or LESSCLOSE passed to the pager", tt.pager)
		}
		if !strings.Contains(env, "KEEP_ME=1") {
			t.Errorf("PAGER=%q: the rest of the environment was dropped", tt.pager)
		}
	}
}

// TestForGuide661: LESS=R for the guide when LESS is not set, the user's own
// when it is. The command for other texts never gets it: they are plain, and
// an escape in them must stay visible.
func TestForGuide661(t *testing.T) {
	t.Setenv("PAGER", "less")
	less := func(env []string) (got []string) {
		for _, kv := range env {
			if strings.HasPrefix(kv, "LESS=") {
				got = append(got, kv)
			}
		}
		return got
	}
	t.Setenv("LESS", "-FX")
	if got := less(ForGuide("").Env); !reflect.DeepEqual(got, []string{"LESS=-FX"}) {
		t.Errorf("LESS set: %q", got)
	}
	t.Setenv("LESS", "")
	if got := less(ForGuide("").Env); len(got) == 0 || got[len(got)-1] != "LESS=R" {
		t.Errorf("LESS not set: %q, want LESS=R last", got)
	}
	for _, kv := range Command("/tmp/f").Env {
		if kv == "LESS=R" {
			t.Error("LESS=R for a text that is not the guide")
		}
	}
	if args := ForGuide("/tmp/g").Args; !reflect.DeepEqual(args, []string{"less", "/tmp/g"}) {
		t.Errorf("Args = %q", args)
	}
}
