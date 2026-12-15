package git

import "testing"

func TestShortHash407(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"abc", "abc"},
		{"abcdef1", "abcdef1"},
		{"abcdef12", "abcdef1"},
		{"635e8660a1b2c3d4e5f60718293a4b5c6d7e8f90", "635e866"},
	}
	for _, tc := range cases {
		if got := ShortHash(tc.in); got != tc.want {
			t.Errorf("ShortHash(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
