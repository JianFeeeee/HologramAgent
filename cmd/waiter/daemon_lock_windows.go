//go:build windows

package main

import "os"

func acquireDaemonLock() (*os.File, error) {
	return nil, nil
}
