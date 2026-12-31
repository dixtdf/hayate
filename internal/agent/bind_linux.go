package agent

import (
	"fmt"
	"net"
	"syscall"
)

func bindWAN(d *net.Dialer, wan string) error {
	if wan == "" {
		return nil
	}
	if _, err := net.InterfaceByName(wan); err != nil {
		return fmt.Errorf("找不到出口 %s", wan)
	}
	d.Control = func(network, address string, raw syscall.RawConn) error {
		var sockErr error
		err := raw.Control(func(fd uintptr) {
			sockErr = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, wan)
		})
		if err != nil {
			return err
		}
		return sockErr
	}
	return nil
}
