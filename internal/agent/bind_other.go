//go:build !linux

package agent

import (
	"errors"
	"net"
)

func bindWAN(_ *net.Dialer, wan string) error {
	if wan != "" {
		return errors.New("出口绑定需要 Linux")
	}
	return nil
}
