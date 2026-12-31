//go:build !windows
// +build !windows

package main

import (
	"io"
	"log"
	"os"
	"os/exec"
)

func configureHiddenCmd(_ *exec.Cmd) {}

func setupLogging(logPath string) *os.File {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	log.SetFlags(log.LstdFlags)
	return f
}
