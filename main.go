package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"time"

	"github.com/zalando/go-keyring"
)

//go:embed all:frontend/dist
var ui embed.FS

func assets() fs.FS { f, _ := fs.Sub(ui, "frontend/dist"); return f }

//go:embed THIRD_PARTY.txt
var licenses []byte

type request struct {
	Action, Key, Model, ID string
	Images                 bool
}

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
		return "已更新配置，请重新打开 ChatGPT。", s.update(in.Key, in.Model, in.Images)
	case "accept":
		key := incoming.take(in.ID)
		if !validKey(key) {
			return "", errors.New("本次请求已失效，请回到网站重新打开。")
		}
		if _, e := testConnection(key); e != nil {
			return "", e
		}
		return "导入成功，请重新打开 ChatGPT。", s.importKey(key, in.Images)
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
		return "已保存并备份配置。请重新打开客户端，发送一条测试消息。", s.apply(in.Key, in.Model, in.Images)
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
	d := Desktop{s: s, setup: setup}
	static := http.FileServer(http.FS(assets()))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host {
			w.WriteHeader(403)
			return
		}
		if r.Method == "GET" {
			static.ServeHTTP(w, r)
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
		if setup == nil && in.Action == "quit" {
			select {
			case quit <- struct{}{}:
			default:
			}
			io.WriteString(w, `{}`)
			return
		}
		resp, e := d.Call(in.Action, in.Key, in.Model, in.ID, in.Images)
		if e != nil {
			if errors.Is(e, busyErr) {
				w.WriteHeader(409)
			} else {
				w.WriteHeader(400)
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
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
	if preview {
		serveLocal(s, nil, true, nil)
	} else {
		runDesktop(s, setup)
	}
	if setup != nil {
		setup.wait()
	}
}
func serveLocal(s settings, setup *installer, preview bool, display func(string, bool)) {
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
		display(u, setup != nil)
	}
	server.Shutdown(context.Background())
}
