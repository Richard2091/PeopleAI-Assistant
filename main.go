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
	"runtime"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

//go:embed index.html
var page []byte

//go:embed resize.js
var resizeJS []byte

//go:embed logo.svg
var logo []byte

//go:embed THIRD_PARTY.txt
var licenses []byte

type request struct{ Action, Key, Model, ID string }

var startupError string
var installErr = errors.New("安装未完成，请检查目录权限和可用空间后重试。")
var conflictErr = errors.New("已有其他程序或同名文件，未覆盖。请检查安装位置和快捷方式。")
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
	if in.Action == "test" && in.Key == "" {
		if _, e := os.Stat(s.state()); e == nil {
			key, e := keyring.Get(service, s.account())
			if e != nil {
				return "", errors.New("未能读取已保存的密钥，请重新填写。")
			}
			in.Key = key
		}
	}
	if (in.Action == "test" || in.Action == "apply") && !validKey(in.Key) {
		return "", errors.New("请输入有效的人民的AI密钥。")
	}
	switch in.Action {
	case "cancel":
		incoming.take(in.ID)
		return "", nil
	case "update":
		if !modelPattern.MatchString(in.Model) {
			return "", errors.New("请检查模型名称。")
		}
		return "已更新配置，请重新打开 ChatGPT。", s.update(in.Key, in.Model)
	case "accept":
		key := incoming.take(in.ID)
		if !validKey(key) {
			return "", errors.New("本次请求已失效，请回到网站重新打开。")
		}
		if _, e := testConnection(key); e != nil {
			return "", e
		}
		return "导入成功，请重新打开 ChatGPT。", s.importKey(key)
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
	return viewHandler(s, host, nonce, quit, nil)
}
func viewHandler(s settings, host, nonce string, quit chan struct{}, setup *installer) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+hash([]byte(nonce))+"'; style-src 'unsafe-inline'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/logo.svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			w.Write(logo)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/licenses" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Write(licenses)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			html := page
			if setup != nil {
				html = setupHTML
			}
			html = bytes.Replace(html, []byte("</script></html>"), append(append([]byte("\n"), resizeJS...), []byte("\n</script></html>")...), 1)
			w.Write(bytes.ReplaceAll(html, []byte("NONCE_HERE"), []byte(hash([]byte(nonce)))))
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
		if setup != nil {
			setup.serve(w, in.Action)
			return
		}
		if in.Action != "status" {
			if !mu.TryLock() {
				w.WriteHeader(409)
				return
			}
			defer mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		if in.Action == "profile" {
			json.NewEncoder(w).Encode(map[string]string{"model": s.currentModel()})
			return
		}
		if in.Action == "status" {
			suffix, id := incoming.status()
			_, e := os.Stat(s.state())
			json.NewEncoder(w).Encode(map[string]any{"suffix": suffix, "id": id, "configured": e == nil, "problem": startupError})
			return
		}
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
func init() { runtime.LockOSThread() }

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
	if handled, err := manage(s); handled {
		if err != nil {
			os.Exit(1)
		}
		return
	}
	preview := len(os.Args) == 2 && os.Args[1] == "--preview"
	raw := launchURL()
	if raw != "" && !incoming.launch(raw) {
		return
	}
	var setup *installer
	if !preview {
		if raw == "" && len(os.Args) != 1 {
			return
		}
		if raw == "" {
			plan, err := planInstall()
			if err != nil {
				showProblem(err)
				return
			}
			if plan != nil {
				if plan.previous == version && currentMatches(plan.path) {
					if err := openInstalled(plan.path); err != nil {
						showProblem(err)
					}
					return
				}
				release, ok := claimInstaller()
				if !ok {
					focusSetup()
					return
				}
				defer release()
				setup = plan
			}
		}
		if setup == nil {
			if raw == "" && legacyRunning() && forward("") {
				return
			}
			stop, err := startBridge()
			if err != nil {
				if !forward(raw) {
					showProblem(err)
				}
				return
			}
			defer stop()
			if raw == "" {
				if err := registerInstalled(); err != nil {
					startupError = err.Error()
				}
			}
		}
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		os.Exit(1)
	}
	host := ln.Addr().String()
	q := make(chan struct{}, 1)
	id := make([]byte, 24)
	rand.Read(id)
	server := http.Server{Handler: viewHandler(s, host, hex.EncodeToString(id), q, setup), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 12 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8192}
	go server.Serve(ln)
	u := "http://" + host + "/#" + hex.EncodeToString(id)
	if preview {
		fmt.Println(u)
		select {
		case <-q:
		case <-time.After(30 * time.Minute):
		}
	} else {
		desktop(u, setup != nil)
		if setup != nil {
			setup.wait()
		}
	}
	server.Shutdown(context.Background())
}
