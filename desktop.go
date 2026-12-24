package main

import (
	"errors"
	"os"
	"runtime"
	"sync"
)

type Desktop struct {
	s     settings
	setup *installer
	mu    sync.Mutex
}

var busyErr = errors.New("操作正在进行，请稍后重试。")

func (d *Desktop) Call(action, key, model, id string, images bool) (map[string]any, error) {
	if action == "boot" {
		return map[string]any{"setup": d.setup != nil, "version": version, "platform": runtime.GOOS}, nil
	}
	if d.setup != nil {
		return d.setup.execute(action)
	}
	if action == "status" {
		suffix, tag := incoming.status()
		_, e := os.Stat(d.s.state())
		return map[string]any{"suffix": suffix, "id": tag, "configured": e == nil, "problem": startupError}, nil
	}
	if !d.mu.TryLock() {
		return nil, busyErr
	}
	defer d.mu.Unlock()
	switch action {
	case "profile":
		b, _ := read(d.s.config())
		return map[string]any{"model": d.s.currentModel(), "images": managedImageKey(b) != ""}, nil
	case "licenses":
		return map[string]any{"text": string(licenses)}, nil
	}
	msg, e := d.s.action(request{Action: action, Key: key, Model: model, ID: id, Images: images})
	if e != nil {
		msg = e.Error()
	}
	return map[string]any{"message": msg, "error": e != nil}, nil
}
