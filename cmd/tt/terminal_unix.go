//go:build linux || darwin || dragonfly || freebsd || netbsd || openbsd

package main

import (
	"bytes"
	"time"

	"golang.org/x/sys/unix"
)

const (
	// graphicsQuery asks whether an image could be shown, and then for the
	// attributes of the terminal. Every terminal replies to the latter, so
	// there is no need to wait for those which ignore the former.
	graphicsQuery = "\033_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\033\\\033[c"
	graphicsReply = "\033_Gi=31;OK"

	// replyTimeout is how long to wait for a terminal which doesn't reply,
	// long enough for a slow connection: a late reply would be typed.
	replyTimeout = time.Second
)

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

// readReply reads the replies to graphicsQuery, or what came of them within
// replyTimeout.
func readReply(read func(p []byte) (int, error)) []byte {
	var reply []byte
	buf := make([]byte, 256)

	for deadline := time.Now().Add(replyTimeout); time.Now().Before(deadline); {
		n, err := read(buf)
		if err == unix.EINTR {
			continue
		} else if err != nil {
			break
		}

		reply = append(reply, buf[:n]...)
		if i := bytes.Index(reply, []byte("\033[?")); i != -1 && bytes.IndexByte(reply[i:], 'c') != -1 {
			break
		}
	}

	return reply
}
