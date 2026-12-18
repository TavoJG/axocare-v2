//go:build !linux

package acquire

import "errors"

type LinuxBus struct{ Path string }

func (b *LinuxBus) Tx(uint16, []byte, []byte) error { return errors.New("I2C requires Linux") }
