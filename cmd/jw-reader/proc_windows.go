//go:build windows
// +build windows

package main

import (
	"log"
	"os"
	"os/exec"
	"syscall"
)

func configureHiddenCmd(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

func setupLogging(logPath string) *os.File {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	// On Windows GUI builds (-H=windowsgui), os.Stderr may be invalid; write directly to app.log.
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags)
	return f
}
