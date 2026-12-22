package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"sync"
	"time"
)

const bridgeAddr = "127.0.0.1:49372"

var keyPattern = regexp.MustCompile("^sk-[a-zA-Z0-9._-]{8,509}$")
var launchPattern = regexp.MustCompile("^peopleai://configure/([a-f0-9]{64})/?$")

type inbox struct {
	sync.Mutex
	challenge, key string
	until          time.Time
}

var incoming inbox

func (b *inbox) launch(raw string) bool {
	m := launchPattern.FindStringSubmatch(raw)
	if len(m) != 2 {
		return false
	}
	b.Lock()
	defer b.Unlock()
	b.challenge = m[1]
	b.key = ""
	b.until = time.Now().Add(90 * time.Second)
	return true
}

// 收到协议时先显示等待页。密钥送达前也允许用户取消本次请求。
func (b *inbox) status() (string, string) {
	b.Lock()
	defer b.Unlock()
	if b.challenge == "" || time.Now().After(b.until) {
		b.key, b.challenge = "", ""
		return "", ""
	}
	tag := hash([]byte(b.challenge + "-desktop"))
	if b.key == "" {
		return "", tag
	}
	return b.key[len(b.key)-4:], tag
}

func (b *inbox) take(id string) string {
	b.Lock()
	defer b.Unlock()
	if time.Now().After(b.until) {
		b.key, b.challenge = "", ""
	}
	if b.challenge == "" || id != hash([]byte(b.challenge+"-desktop")) {
		return ""
	}
	key := b.key
	b.key, b.challenge = "", ""
	return key
}

func (b *inbox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != bridgeAddr || r.Header.Get("Origin") != endpoint || r.URL.Path != "/configure" || r.URL.RawQuery != "" {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", endpoint)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method == "GET" {
		b.Lock()
		defer b.Unlock()
		if b.challenge == "" || b.key != "" || time.Now().After(b.until) {
			w.WriteHeader(409)
			return
		}
		io.WriteString(w, hash([]byte(b.challenge)))
		return
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
		w.WriteHeader(400)
		return
	}
	var p struct{ Challenge, Key string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&p) != nil || !validKey(p.Key) || !keyPattern.MatchString(p.Key) {
		w.WriteHeader(400)
		return
	}
	b.Lock()
	defer b.Unlock()
	if b.challenge == "" || b.key != "" || time.Now().After(b.until) || p.Challenge != b.challenge {
		w.WriteHeader(409)
		return
	}
	b.key = p.Key
	b.until = time.Now().Add(3 * time.Minute)
	w.WriteHeader(204)
}
func startBridge() (func(), error) {
	ln, e := net.Listen("tcp4", bridgeAddr)
	if e != nil {
		return func() {}, errors.New("请先退出已打开的助手，再从网站点一次打开。")
	}
	srv := &http.Server{Handler: &incoming, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	go srv.Serve(ln)
	return func() { srv.Close() }, nil
}
