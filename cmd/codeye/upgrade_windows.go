package main

import "os/exec"

// ignoreHangup: codeye upgrade is Linux only; nothing to ignore here.
func ignoreHangup() {}

// ownProcessGroup: nothing on Windows.
func ownProcessGroup(*exec.Cmd) {}
