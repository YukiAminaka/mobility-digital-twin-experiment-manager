//go:build !windows

package unity

import "os"

func requestClose(proc *os.Process) error { return proc.Signal(os.Interrupt) }
