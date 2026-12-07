//go:build windows

package bindiscover

import (
	"os/exec"
	"syscall"
)

const createNoWindowFlag = 0x08000000

func prepareProbeCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindowFlag,
	}
}
