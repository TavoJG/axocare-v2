//go:build !linux

package service

func synchronized() bool { return false }
