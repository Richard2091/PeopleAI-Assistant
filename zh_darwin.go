package main

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

// Chromium 的 POSIX 记录锁与数据库库使用的 flock 相互独立。
func lockChromium(dir string) (func(), error) {
	f, e := os.OpenFile(filepath.Join(dir, "LOCK"), os.O_RDWR, 0)
	if e != nil {
		return nil, e
	}
	if e = unix.FcntlFlock(f.Fd(), unix.F_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}); e != nil {
		f.Close()
		return nil, e
	}
	return func() { f.Close() }, nil
}
