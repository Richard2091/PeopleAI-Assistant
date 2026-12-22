package main

import "os/exec"

func quiet(c *exec.Cmd)     {}
func browse(u string) error { return exec.Command("/usr/bin/open", u).Start() }
