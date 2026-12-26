//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package main

import (
	"bytes"
	"os"

	"golang.org/x/sys/unix"
)

// ttyPath is the terminal of the process.
const ttyPath = "/dev/tty"

// tty is the terminal of the process.
type tty struct{ *os.File }

// openTTY opens the terminal of the process.
func openTTY() (terminal, error) {
	f, err := os.OpenFile(ttyPath, os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}

	return tty{f}, nil
}

func (tty) shapesCursor() bool { return true }

func (t tty) cellSize() (width, height int, ok bool) {
	ws, err := unix.IoctlGetWinsize(int(t.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return 0, 0, false
	}

	width, height = int(ws.Xpixel/ws.Col), int(ws.Ypixel/ws.Row)
	return width, height, width > 0 && height > 0
}

func (t tty) supportsGraphics() bool {
	//Not an os.File, whose reads could ignore the timeout of the terminal.
	fd, err := unix.Open(ttyPath, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer func() { _ = unix.Close(fd) }()

	saved, err := unix.IoctlGetTermios(fd, ioctlGetTermios)
	if err != nil {
		return false
	}

	//The reply comes at once rather than after a line, and isn't echoed.
	//C-c doesn't kill tt before the terminal is restored. Reads return nothing
	//after a tenth of a second.
	raw := *saved
	raw.Lflag &^= unix.ICANON | unix.ECHO | unix.ISIG
	raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 0, 1
	if err := unix.IoctlSetTermios(fd, ioctlSetTermios, &raw); err != nil {
		return false
	}
	defer func() { _ = unix.IoctlSetTermios(fd, ioctlSetTermios, saved) }()

	if _, err := unix.Write(fd, []byte(graphicsQuery)); err != nil {
		return false
	}

	reply := readReply(func(p []byte) (int, error) { return unix.Read(fd, p) })
	supported := bytes.Contains(reply, []byte(graphicsReply))
	if !supported {
		//Terminals not knowing the query may have printed it.
		_, _ = unix.Write(fd, []byte("\r\033[K"))
	}

	return supported
}
