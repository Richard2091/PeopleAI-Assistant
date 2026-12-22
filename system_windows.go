package main

import (
	"os/exec"
	"syscall"
)

func quiet(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }
func browse(u string) error {
	c := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u)
	quiet(c)
	return c.Start()
}
