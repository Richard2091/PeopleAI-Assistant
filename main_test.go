package main

import (
	"bytes"
	"encoding/json"
	"github.com/pelletier/go-toml/v2"
	"github.com/zalando/go-keyring"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	keyring.MockInit()
	for _, data := range []string{"", "# hello\r\nmodel = 'first' # keep\r\nmodel_provider = \"other\"\r\n[model_providers.other]\r\nname='示例'\r\n", "\ufeffmodel='first'\n[projects.'试验']\ntrust_level='trusted'\n", "x = '''\nmodel='untouched'\n'''\n"} {
		d := t.TempDir()
		s := settings{d, filepath.Join(d, "助手")}
		if data != "" {
			os.WriteFile(s.config(), []byte(data), 0600)
		}
		if e := s.apply("sample-for-tests-only", "gpt-6.3-astra"); e != nil {
			t.Fatal(e)
		}
		b, _ := os.ReadFile(s.config())
		if managedImageKey(b) != "sample-for-tests-only" || bytes.Contains(b, []byte("peopleai_desktop.auth")) {
			t.Fatal("unexpected config")
		}
		if strings.Contains(data, "# keep") && !bytes.Contains(b, []byte("# keep")) {
			t.Fatal("comment lost")
		}
		if s.apply("sample-for-tests-only", "other") == nil {
			t.Fatal("overwrote backup")
		}
		os.WriteFile(s.config(), append(b, '#'), 0600)
		if s.restore() == nil {
			t.Fatal("overwrote changed file")
		}
		os.WriteFile(s.config(), b, 0600)
		if e := s.restore(); e != nil {
			t.Fatal(e)
		}
		restored, e := os.ReadFile(s.config())
		if string(restored) != data || (data == "" && !os.IsNotExist(e)) {
			t.Fatal("restore failed")
		}
		if _, e = keyring.Get(service, s.account()); e == nil {
			t.Fatal("credential retained")
		}
	}
}
func TestReject(t *testing.T) {
	for _, v := range []string{"model = [", "[model_providers.peopleai_desktop]", "model=3"} {
		if _, e := configure([]byte(v), "helper", "demo", ""); e == nil {
			t.Error("accepted malformed or conflicting configuration")
		}
	}
}
func TestAccess(t *testing.T) {
	h := handler(settings{}, "127.0.0.1:7890", "testnonce", make(chan struct{}, 1))
	for _, origin := range []string{"http://other", "http://127.0.0.1:7890"} {
		r := httptest.NewRequest("POST", "http://127.0.0.1:7890/do", strings.NewReader(`{"action":"quit"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Assistant", "testnonce")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if (w.Code == 200) != (origin == "http://127.0.0.1:7890") {
			t.Fatal(w.Code)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:7890/", nil))
	if strings.Contains(w.Body.String(), "testnonce") {
		t.Fatal("exposed request token")
	}
}
func TestOfficialConfig(t *testing.T) {
	cli := os.Getenv("TEST_CODEX")
	if cli == "" {
		t.Skip("optional client")
	}
	d := t.TempDir()
	b, e := configure(nil, filepath.Join(d, "helper"), "gpt-6.3-astra", "synthetic-image-test")
	if e != nil {
		t.Fatal(e)
	}
	var obj map[string]any
	if toml.Unmarshal(b, &obj) != nil {
		t.Fatal("parse")
	}
	os.WriteFile(filepath.Join(d, "config.toml"), bytes.ReplaceAll(b, []byte(endpoint), []byte("http://127.0.0.1:1")), 0600)
	c := exec.Command(cli, "features", "list")
	c.Dir = d
	c.Env = []string{"CODEX_HOME=" + d, "HOME=" + d, "USERPROFILE=" + d, "SystemRoot=" + os.Getenv("SystemRoot"), "PATH=" + os.Getenv("PATH"), "TEMP=" + d, "TMP=" + d}
	if e := c.Run(); e != nil {
		t.Fatal(e)
	}
}

func TestEditConfiguration(t *testing.T) {
	keyring.MockInit()
	d := t.TempDir()
	s := settings{d, filepath.Join(d, "app")}
	original := []byte("\ufeffmodel = 'first' # keep\r\n[unrelated]\nvalue=1\n")
	if err := os.WriteFile(s.config(), original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.apply("sk-demo-only-1234", "first"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ model, key, expect string }{
		{"next-model", "", "sk-demo-only-1234"},
		{"final-model", "sk-demo-only-5678", "sk-demo-only-5678"},
	} {
		if _, err := s.action(request{Action: "update", Model: tc.model, Key: tc.key}); err != nil {
			t.Fatal(err)
		}
		if s.currentModel() != tc.model {
			t.Fatal("默认模型没有生效")
		}
		if key, err := keyring.Get(service, s.account()); err != nil || key != tc.expect {
			t.Fatal("密钥保留或更换失败")
		}
		curr, _ := read(s.config())
		backup, _ := read(s.backup())
		if !bytes.Equal(backup, original) || !bytes.Contains(curr, []byte("# keep")) || managedImageKey(curr) != tc.expect {
			t.Fatal("备份或配置内容异常")
		}
	}
	if _, err := s.action(request{Action: "update", Model: "bad model"}); err == nil {
		t.Fatal("错误的模型名称未拦截")
	}
	good, _ := read(s.config())
	if err := os.WriteFile(s.config(), append(good, '#'), 0600); err != nil {
		t.Fatal(err)
	}
	if s.update("sk-demo-only-9999", "another") == nil {
		t.Fatal("未保护外部编辑")
	}
	if key, _ := keyring.Get(service, s.account()); key != "sk-demo-only-5678" {
		t.Fatal("意外更换密钥")
	}
	if err := os.WriteFile(s.config(), good, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	if b, _ := read(s.config()); !bytes.Equal(b, original) {
		t.Fatal("未能恢复最初配置")
	}
}

func TestKeepOtherSettings(t *testing.T) {
	keyring.MockInit()
	d := t.TempDir()
	s := settings{d, filepath.Join(d, "app")}
	original := []byte("model = \"first\"\n# header\n[mcp_servers.demo]\nenabled = true\n")
	if err := os.WriteFile(s.config(), original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.apply("sk-demo-only-1234", "first"); err != nil {
		t.Fatal(err)
	}
	current, _ := read(s.config())
	edit := func(b []byte) []byte {
		return bytes.Replace(b, []byte("enabled = true"), []byte("enabled = false\n# retain"), 1)
	}
	write := func(b []byte) {
		if err := os.WriteFile(s.config(), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range [][2]string{{"first", "foreign"}, {endpoint, "https://example.invalid"}, {"local-image-extension", "changed"}, {"# header", "# altered"}} {
		write(bytes.Replace(edit(current), []byte(tc[0]), []byte(tc[1]), 1))
		if s.importKey("sk-demo-only-5678") == nil || s.restore() == nil {
			t.Fatal("接入冲突未拦截", tc[0])
		}
	}
	write(edit(current))
	if err := s.importKey("sk-demo-only-5678"); err != nil {
		t.Fatal(err)
	}
	afterImport, _ := read(s.config())
	if !bytes.Equal(afterImport, bytes.Replace(edit(current), []byte("sk-demo-only-1234"), []byte("sk-demo-only-5678"), 1)) {
		t.Fatal("更换密钥未保留外部修改")
	}
	keyring.MockInitWithError(os.ErrPermission)
	if s.update("sk-demo-only-9999", "second") == nil {
		t.Fatal("凭据库故障未报告")
	}
	if b, _ := read(s.config()); !bytes.Equal(b, afterImport) {
		t.Fatal("模型未回滚")
	}
	keyring.MockInit()
	if err := s.update("sk-demo-only-5678", "next"); err != nil {
		t.Fatal(err)
	}
	if s.currentModel() != "next" {
		t.Fatal("模型未更新")
	}
	if b, _ := read(s.backup()); !bytes.Equal(b, original) {
		t.Fatal("原始备份发生变化")
	}
	keyring.MockInitWithError(os.ErrPermission)
	if s.restore() == nil {
		t.Fatal("凭据清理错误未报告")
	}
	if b, _ := read(s.config()); !bytes.Equal(b, edit(original)) {
		t.Fatal("外部设置被覆盖")
	}
	keyring.MockInit()
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
}
func TestImageExtensionLifecycle(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	s := settings{dir, filepath.Join(dir, "app")}
	d := Desktop{s: s}
	original := []byte("[model_providers.other]\nname='other'\n[projects.demo]\nvalue=1\n")
	if err := os.WriteFile(s.config(), original, 0600); err != nil {
		t.Fatal(err)
	}
	const first = "test-image-only-1234"
	const second = "test-image-only-5678"
	check := func(want string) {
		t.Helper()
		b, _ := read(s.config())
		var doc struct {
			Providers map[string]map[string]any `toml:"model_providers"`
		}
		if toml.Unmarshal(b, &doc) != nil {
			t.Fatal("配置无法解析")
		}
		p := doc.Providers[provider]
		headers, _ := p["http_headers"].(map[string]any)
		if p["requires_openai_auth"] != false || p["experimental_bearer_token"] != want || headers["x-openai-actor-authorization"] != "local-image-extension" || p["supports_websockets"] != true || p["auth"] != nil {
			t.Fatal("生图配置错误")
		}
		profile, err := d.Call("profile", "", "", "")
		if err != nil || len(profile) != 1 || profile["model"] != "demo" {
			t.Fatal("设置回显错误")
		}
		for _, path := range []string{s.state(), s.backup()} {
			data, _ := read(path)
			if bytes.Contains(data, []byte(first)) || bytes.Contains(data, []byte(second)) {
				t.Fatal("备份或恢复记录含新密钥")
			}
		}
	}
	if res, err := d.Call("apply", first, "demo", ""); err != nil || res["error"] != false {
		t.Fatal("启用失败")
	}
	check(first)
	edit := func(b []byte) []byte { return bytes.Replace(b, []byte("value=1"), []byte("value=2"), 1) }
	b, _ := read(s.config())
	if err := os.WriteFile(s.config(), edit(b), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.importKey(second); err != nil {
		t.Fatal(err)
	}
	check(second)
	if err := s.update("", "demo"); err != nil {
		t.Fatal(err)
	}
	check(second)
	keyring.MockInitWithError(os.ErrPermission)
	if s.update(first, "demo") == nil {
		t.Fatal("未报告凭据库错误")
	}
	check(second)
	keyring.MockInit()
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	if got, _ := read(s.config()); !bytes.Equal(got, edit(original)) {
		t.Fatal("恢复未保留独立修改")
	}
}

func TestUpgradeCommandAuth(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	s := settings{dir, filepath.Join(dir, "app")}
	const key = "synthetic-migration-key"
	if err := s.apply(key, "demo"); err != nil {
		t.Fatal(err)
	}
	legacy, err := configure(nil, s.helper(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	state, _ := read(s.state())
	cur, _ := read(s.config())
	state = bytes.Replace(state, []byte(hash(cur)), []byte(hash(legacy)), 1)
	if atomic(s.config(), legacy, 0600) != nil || atomic(s.state(), state, 0600) != nil {
		t.Fatal("旧版配置准备失败")
	}
	if err := s.update("", "demo"); err != nil {
		t.Fatal(err)
	}
	b, _ := read(s.config())
	if managedImageKey(b) != key || bytes.Contains(b, []byte("--provider-auth")) {
		t.Fatal("旧版配置未迁移")
	}
	if err := s.restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.config()); !os.IsNotExist(err) {
		t.Fatal("恢复失败")
	}
}

func TestUpgradeWebSocketsFlag(t *testing.T) {
	keyring.MockInit()
	dir := t.TempDir()
	s := settings{dir, filepath.Join(dir, "app")}
	original := []byte("model = \"other\"\n\n[projects.a]\nvalue = 1\n")
	const key = "synthetic-ws-migration-key"
	makeLegacy := func() {
		t.Helper()
		if err := os.WriteFile(s.config(), original, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(s.Data, 0700); err != nil {
			t.Fatal(err)
		}
		legacy, err := configureWithWebSockets(original, s.helper(), "demo", key, false)
		if err != nil {
			t.Fatal(err)
		}
		rec, _ := json.Marshal(snapshot{Before: hash(original), After: hash(legacy)})
		edited := bytes.Replace(legacy, []byte("value = 1"), []byte("value = 2"), 1)
		if atomic(s.backup(), original, 0600) != nil || atomic(s.state(), rec, 0600) != nil || atomic(s.config(), edited, 0600) != nil {
			t.Fatal("准备旧版 WS=false 配置失败")
		}
		if err := keyring.Set(service, s.account(), key); err != nil {
			t.Fatal(err)
		}
	}

	// a) 旧版 WS=false 且存在外部独立表编辑时直接恢复应无损还原。
	makeLegacy()
	if err := s.restore(); err != nil {
		t.Fatalf("直接恢复失败: %v", err)
	}
	wantRestored := bytes.Replace(original, []byte("value = 1"), []byte("value = 2"), 1)
	if got, _ := read(s.config()); !bytes.Equal(got, wantRestored) {
		t.Fatal("直接恢复未保留外部修改")
	}

	// b) 密钥和模型不变时 update 应自动将 supports_websockets 升级为 true，且仍可无损恢复。
	makeLegacy()
	if err := s.update("", "demo"); err != nil {
		t.Fatalf("升级 WS 开关失败: %v", err)
	}
	cur, _ := read(s.config())
	if !managedWebSockets(cur) || !bytes.Contains(cur, []byte("value = 2")) {
		t.Fatal("supports_websockets 未升级为 true 或外部修改丢失")
	}
	if err := s.restore(); err != nil {
		t.Fatalf("升级后恢复失败: %v", err)
	}
	if got, _ := read(s.config()); !bytes.Equal(got, wantRestored) {
		t.Fatal("升级后恢复未保留外部修改")
	}
}
