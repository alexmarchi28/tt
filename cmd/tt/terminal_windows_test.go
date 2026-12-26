package main

import (
	"testing"
	"unsafe"
)

func TestParseSizeReply(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		reply         string
		width, height int
	}{
		{"\033[6;20;10t\033_Gi=31;OK\033\\\033[?62;22;52c", 10, 20},
		{"\033_Gi=31;OK\033\\\033[?62c", 0, 0},
		{"\033[4;600;800t\033[?62c", 0, 0}, //The size of the window.
		{"\033[6;99999999999999999999;10t", 0, 0},
		{"", 0, 0},
	} {
		if w, h := parseSizeReply([]byte(tc.reply)); w != tc.width || h != tc.height {
			t.Errorf("reply %q: cells of %dx%d, want %dx%d", tc.reply, w, h, tc.width, tc.height)
		}
	}
}

func TestTypedBytes(t *testing.T) {
	t.Parallel()

	if size := unsafe.Sizeof(inputRecord{}); size != 20 {
		t.Fatalf("input records of %d bytes, windows has them of 20", size)
	}

	key := func(char uint16, down int32) inputRecord {
		return inputRecord{eventType: keyEvent, keyDown: down, char: char}
	}
	records := []inputRecord{
		key('\r', 0), //Enter released, after running tt.
		key('\033', 1), key('[', 1),
		{eventType: 16, keyDown: 1, char: 'x'}, //Not a key.
		key(0, 1),                              //A key without a character, such as shift.
		key('è', 1), key('c', 1), key('c', 0),
	}

	p := make([]byte, len(records))
	if got := string(p[:typedBytes(p, records)]); got != "\033[c" {
		t.Errorf("typed %q, want %q", got, "\033[c")
	}
}
