package main

import (
	"bytes"
	"errors"
	"io"
	"syscall"
	"time"
)

// terminal is the terminal tt runs in, for what the screen can't do.
type terminal interface {
	io.WriteCloser

	// supportsGraphics tells whether the terminal supports the graphics
	// protocol of kitty. It asks the terminal, so it must be called before a
	// screen starts reading, or the reply would be taken for keys.
	supportsGraphics() bool
	// cellSize returns the size of a cell in pixels, if known. It may ask the
	// terminal the first time, like supportsGraphics.
	cellSize() (width, height int, ok bool)
	// shapesCursor tells whether tt can change the shape of the cursor, and
	// put it back.
	shapesCursor() bool
}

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

// readReply reads the replies to graphicsQuery, or what came of them within
// replyTimeout.
func readReply(read func(p []byte) (int, error)) []byte {
	var reply []byte
	buf := make([]byte, 256)

	for deadline := time.Now().Add(replyTimeout); time.Now().Before(deadline); {
		n, err := read(buf)
		if errors.Is(err, syscall.EINTR) {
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
