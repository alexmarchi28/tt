//go:build !(linux || darwin || dragonfly || freebsd || netbsd || openbsd)

package main

func (tty) supportsGraphics() bool { return false }

func (tty) cellSize() (width, height int, ok bool) { return 0, 0, false }
