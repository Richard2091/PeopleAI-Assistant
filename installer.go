package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

//go:embed setup.html
var setupHTML []byte

const version = "0.4.4"

var setupDone = make(chan struct{})
var runningErr = errors.New("请先退出已打开的人民的AI助手，再点击重试。无需关闭正在使用的聊天客户端。")

type installer struct {
	path, previous  string
	mu              sync.Mutex
	ready, finished bool
}

func (p *installer) wait() { p.mu.Lock(); p.finished = true; p.mu.Unlock() }
func compareVersion(v string) (int, error) {
	a := strings.Split(v, ".")
	if len(a) != 3 {
		return 0, conflictErr
	}
	current := strings.Split(version, ".")
	cmp := 0
	for i, x := range a {
		n, e := strconv.ParseUint(x, 10, 16)
		if e != nil {
			return 0, conflictErr
		}
		m, _ := strconv.ParseUint(current[i], 10, 16)
		if cmp == 0 {
			cmp = int(n) - int(m)
		}
	}
	return cmp, nil
}
func (p *installer) run() error {
	guard, e := net.Listen("tcp4", bridgeAddr)
	if e != nil {
		return runningErr
	}
	defer guard.Close()
	if legacyRunning() {
		return runningErr
	}
	return installAt(p.path)
}
func (p *installer) serve(w http.ResponseWriter, action string) {
	if !p.mu.TryLock() {
		w.WriteHeader(409)
		return
	}
	defer p.mu.Unlock()
	if p.finished {
		w.WriteHeader(409)
		return
	}
	resp := map[string]any{"path": p.path, "old": p.previous, "version": version}
	var e error
	switch action {
	case "info":
	case "choose":
		if p.ready || p.previous != "" {
			w.WriteHeader(409)
			return
		}
		var dest string
		dest, e = chooseDestination()
		if e == nil && dest != "" {
			p.path = dest
		}
	case "install":
		if !p.ready {
			e = p.run()
			p.ready = e == nil
		}
	case "open":
		if !p.ready {
			w.WriteHeader(409)
			return
		}
		e = openInstalled(p.path)
		if e == nil {
			p.finished = true
			close(setupDone)
		}
	default:
		w.WriteHeader(400)
		return
	}
	resp["path"] = displayFolder(p.path)
	if e != nil {
		resp["problem"] = e.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}
