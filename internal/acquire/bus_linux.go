//go:build linux

package acquire

import (
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
)

type LinuxBus struct {
	Path string
	mu   sync.Mutex
}

func (b *LinuxBus) Tx(address uint16, write, read []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, e := os.OpenFile(b.Path, os.O_RDWR, 0)
	if e != nil {
		return e
	}
	defer f.Close()
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x0703, uintptr(address)); errno != 0 {
		return errno
	}
	if len(write) > 0 {
		n, e := f.Write(write)
		if e != nil {
			return e
		}
		if n != len(write) {
			return io.ErrShortWrite
		}
	}
	if len(read) > 0 {
		n, e := f.Read(read)
		if e != nil {
			return e
		}
		if n != len(read) {
			return fmt.Errorf("short I2C read: %d", n)
		}
	}
	return nil
}
