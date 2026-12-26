package main

import (
	"bytes"
	"os"
	"regexp"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// sizeQuery asks for the size of a cell in pixels, which the console doesn't
// know: it belongs to the terminal showing it.
const sizeQuery = "\033[16t"

var sizeReply = regexp.MustCompile(`\x1b\[6;(\d+);(\d+)t`)

// readInterval is how long a read of the console waits for input, in
// milliseconds.
const readInterval = 100

// Not in golang.org/x/sys/windows.
var procReadConsoleInput = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleInputW")

// tty is the console of the process. Terminals show it through ConPTY, whose
// version shipped with Windows drops the graphics protocol: only the terminals
// with a later one of their own, such as noctty, can support it.
type tty struct {
	*os.File

	// What the terminal replied, once asked. The size of a cell can't be
	// asked again while a screen reads the keys, so changing the size of the
	// font only affects the caret from the next run.
	asked        bool
	graphics     bool
	cellW, cellH int
}

// openTTY opens the console of the process.
func openTTY() (terminal, error) {
	f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0) //Its mode can't be read if write only.
	if err != nil {
		return nil, err
	}

	return &tty{File: f}, nil
}

// shapesCursor returns false, the shape set in the terminal is kept: unlike
// elsewhere it is seldom a block.
func (t *tty) shapesCursor() bool { return false }

func (t *tty) supportsGraphics() bool {
	t.ask()
	return t.graphics
}

func (t *tty) cellSize() (width, height int, ok bool) {
	t.ask()
	return t.cellW, t.cellH, t.cellW > 0 && t.cellH > 0
}

// Write writes p with the escape sequences enabled, which they may not be: the
// screen only does so if it uses true colour.
func (t *tty) Write(p []byte) (int, error) {
	out := windows.Handle(t.Fd())

	var mode uint32
	if err := windows.GetConsoleMode(out, &mode); err != nil {
		return 0, err
	}
	if mode&windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING == 0 {
		vt := mode | windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
		if err := windows.SetConsoleMode(out, vt); err != nil { //As before Windows 10.
			return 0, err
		}
		defer func() { _ = windows.SetConsoleMode(out, mode) }()
	}

	return t.File.Write(p)
}

// ask asks the terminal what it supports, the first time it is called.
func (t *tty) ask() {
	if t.asked {
		return
	}
	t.asked = true

	f, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	in := windows.Handle(f.Fd())

	var saved uint32
	if err := windows.GetConsoleMode(in, &saved); err != nil {
		return
	}

	//The console only hands over the replies as they are to who reads escape
	//sequences. They come at once rather than after a line, and aren't echoed.
	//C-c doesn't kill tt before the console is restored.
	raw := saved&^(windows.ENABLE_LINE_INPUT|windows.ENABLE_ECHO_INPUT|windows.ENABLE_PROCESSED_INPUT) |
		windows.ENABLE_VIRTUAL_TERMINAL_INPUT
	if err := windows.SetConsoleMode(in, raw); err != nil {
		return
	}
	defer func() { _ = windows.SetConsoleMode(in, saved) }()

	if _, err := t.Write([]byte(sizeQuery + graphicsQuery)); err != nil {
		return
	}

	reply := readReply(func(p []byte) (int, error) { return readConsole(in, p) })
	t.graphics = bytes.Contains(reply, []byte(graphicsReply))
	t.cellW, t.cellH = parseSizeReply(reply)
}

// parseSizeReply returns the size of a cell from the replies to sizeQuery and
// graphicsQuery, or zeros without one.
func parseSizeReply(reply []byte) (width, height int) {
	m := sizeReply.FindSubmatch(reply)
	if m == nil {
		return 0, 0
	}

	height, errH := strconv.Atoi(string(m[1]))
	width, errW := strconv.Atoi(string(m[2]))
	if errH != nil || errW != nil {
		return 0, 0
	}

	return width, height
}

// inputRecord is an INPUT_RECORD with a KEY_EVENT_RECORD, the largest event.
type inputRecord struct {
	eventType uint16
	_         uint16
	keyDown   int32
	repeat    uint16
	keyCode   uint16
	scanCode  uint16
	char      uint16
	modifiers uint32
}

const keyEvent = 1 // The eventType of keys.

// readConsole reads what was typed on the console, or replied by the terminal,
// into p. It returns nothing after readInterval.
//
// It reads events since reading characters would wait for one, without a
// timeout, whenever there is another event such as a key being released.
func readConsole(in windows.Handle, p []byte) (int, error) {
	event, err := windows.WaitForSingleObject(in, readInterval)
	if err != nil || event != windows.WAIT_OBJECT_0 {
		return 0, err
	}

	records := make([]inputRecord, len(p))
	var n uint32
	ok, _, err := procReadConsoleInput.Call(uintptr(in), uintptr(unsafe.Pointer(&records[0])),
		uintptr(len(records)), uintptr(unsafe.Pointer(&n)))
	if ok == 0 {
		return 0, err
	}

	return typedBytes(p, records[:n]), nil
}

// typedBytes puts the ASCII characters typed by the given events into p, and
// returns how many. The replies of a terminal have no others.
func typedBytes(p []byte, records []inputRecord) int {
	n := 0
	for _, r := range records {
		if r.eventType == keyEvent && r.keyDown != 0 && r.char != 0 && r.char < 0x80 {
			p[n] = byte(r.char)
			n++
		}
	}

	return n
}
