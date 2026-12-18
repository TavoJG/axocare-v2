//go:build linux

package service

import "syscall"

func synchronized() bool {
	var t syscall.Timex
	state, e := syscall.Adjtimex(&t)
	return e == nil && state != 5 && t.Status&0x0040 == 0
}
