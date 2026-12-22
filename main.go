package main

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

//go:embed index.html
var page []byte

type request struct{ Action, Key, Model string }

var modelPattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._/-]{0,99}$")

func testConnection(key string) (string, error) {
	client := http.Client{Timeout: 18 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", endpoint+"/v1/models", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	res, e := client.Do(req)
	if e != nil {
		return "", errors.New("连接失败，请检查网络和代理。")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("接口返回 %d，请检查密钥和账户权限。", res.StatusCode)
	}
	var result struct{ Data []struct{ ID string } }
	if json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&result) != nil || result.Data == nil {
		return "", errors.New("未收到有效模型列表。")
	}
	return fmt.Sprintf("连接成功，读到 %d 个模型。未发送对话。", len(result.Data)), nil
}
func (s settings) action(in request) (string, error) {
	if (in.Action == "test" || in.Action == "apply") && !validKey(in.Key) {
		return "", errors.New("请输入有效的人民的AI密钥。")
	}
	switch in.Action {
	case "check":
		_, e := os.Stat(s.state())
		status := "尚未接管配置"
		if e == nil {
			status = "已有恢复备份"
		}
		return fmt.Sprintf("%s · 检测到 %d 个中文缓存目录\n%s", status, len(caches()), s.config()), nil
	case "test":
		return testConnection(in.Key)
	case "apply":
		if !modelPattern.MatchString(in.Model) {
			return "", errors.New("请检查模型名称。")
		}
		return "已保存并备份配置。请重新打开客户端，发送一条测试消息。", s.apply(in.Key, in.Model)
	case "restore":
		return "原配置已恢复。请重新打开客户端。", s.restore()
	case "zh":
		return s.localize()
	}
	return "", errors.New("操作无效。")
}
func handler(s settings, host, nonce string, quit chan struct{}) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+hash([]byte(nonce))+"'; style-src 'unsafe-inline'; img-src data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(bytes.ReplaceAll(page, []byte("NONCE_HERE"), []byte(hash([]byte(nonce)))))
			return
		}
		if r.Method != "POST" || r.URL.Path != "/do" || r.Header.Get("Origin") != "http://"+host || r.Header.Get("X-Assistant") != nonce || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(403)
			return
		}
		var in request
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
			w.WriteHeader(400)
			return
		}
		if !mu.TryLock() {
			w.WriteHeader(409)
			return
		}
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if in.Action == "quit" {
			select {
			case quit <- struct{}{}:
			default:
			}
			io.WriteString(w, `{"message":"助手已退出，可以关闭本页。"}`)
			return
		}
		msg, e := s.action(in)
		if e != nil {
			msg = e.Error()
		}
		json.NewEncoder(w).Encode(map[string]any{"message": msg, "error": e != nil})
	})
}
func main() {
	s, e := paths()
	if e != nil {
		os.Exit(1)
	}
	if len(os.Args) == 2 && os.Args[1] == "--provider-auth" {
		st, e := os.Stdout.Stat()
		if e != nil || st.Mode()&os.ModeNamedPipe == 0 {
			os.Exit(1)
		}
		k, e := keyring.Get(service, s.account())
		if e != nil || !validKey(k) {
			os.Exit(1)
		}
		fmt.Fprintln(os.Stdout, k)
		return
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		os.Exit(1)
	}
	host := ln.Addr().String()
	q := make(chan struct{}, 1)
	id := make([]byte, 24)
	rand.Read(id)
	server := http.Server{Handler: handler(s, host, hex.EncodeToString(id), q), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	go server.Serve(ln)
	u := "http://" + host + "/#" + hex.EncodeToString(id)
	if len(os.Args) == 2 && os.Args[1] == "--preview" {
		fmt.Println(u)
	} else if browse(u) != nil {
		os.Exit(1)
	}
	select {
	case <-q:
	case <-time.After(30 * time.Minute):
	}
	server.Shutdown(context.Background())
}
