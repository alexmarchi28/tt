//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package main

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestReadReply(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		reads []string // An empty read is one interrupted, "-" one without data.
		want  string
	}{
		{"graphics", []string{"\033_Gi=31;OK\033\\\033[?62;22c", "x"}, "\033_Gi=31;OK\033\\\033[?62;22c"},
		{"no graphics", []string{"\033[?1;2c", "x"}, "\033[?1;2c"},
		{"in pieces", []string{"-", "\033_Gi=31;", "", "OK\033\\\033[?6", "2c", "x"}, "\033_Gi=31;OK\033\\\033[?62c"},
	} {
		got := readReply(func(p []byte) (int, error) {
			r := tc.reads[0]
			tc.reads = tc.reads[1:]
			switch r {
			case "":
				return -1, unix.EINTR
			case "-":
				return 0, nil
			}
			return copy(p, r), nil
		})

		if string(got) != tc.want {
			t.Errorf("%s: reply %q, want %q", tc.name, got, tc.want)
		}
	}

	if got := readReply(func([]byte) (int, error) { return -1, unix.EIO }); len(got) != 0 {
		t.Errorf("reply %q after an error, want none", got)
	}
}
