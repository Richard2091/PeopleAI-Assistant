package main

import (
	"bytes"
	"github.com/pelletier/go-toml/v2"
	"github.com/zalando/go-keyring"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrepareDesktop(t *testing.T) {
	calls := 0
	install := func() error { calls++; return installErr }
	for _, args := range [][]string{{"app", "--provider-auth"}, {"app", "--preview"}, {"app", "--configure", "peopleai://configure/" + strings.Repeat("b", 64)}, {"app", "--other"}} {
		if prepareDesktop(args, install) != nil || calls != 0 {
			t.Fatal("非普通启动触发安装")
		}
	}
	if prepareDesktop([]string{"app"}, install) != installErr || calls != 1 {
		t.Fatal("普通启动未执行安装或未报告失败")
	}
	if strings.Contains(string(page), "开启网页唤起") || !strings.Contains(string(page), "一键导入") {
		t.Fatal("仍显示旧的安装流程")
	}
}

func TestSingleImportPage(t *testing.T) {
	html := string(page)
	start := strings.Index(html, `<section id="import"`)
	more := strings.Index(html, `id="extra" hidden`)
	if start < 0 || strings.Count(html, "<section ") != 1 || strings.Contains(html, `id="home"`) || strings.Contains(html, "接入配置") {
		t.Fatal("普通启动和协议唤起应共用一个导入页")
	}
	if more <= start || !strings.Contains(html[start:more], `id="primary" hidden disabled`) || !strings.Contains(html[start:more], `id="cancel" hidden`) {
		t.Fatal("收到请求前应隐藏导入操作")
	}
	if !strings.Contains(html[:more], `data-run="zh"`) || !strings.Contains(html[more:], `id="key"`) || !strings.Contains(html[more:], `id="model"`) {
		t.Fatal("启用中文应在外层，手动配置应收在更多设置中")
	}
}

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
		if bytes.Contains(b, []byte("sample-for-tests-only")) || !bytes.Contains(b, []byte("peopleai_desktop.auth")) {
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
		if _, e := configure([]byte(v), "helper", "demo"); e == nil {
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
func TestZH(t *testing.T) {
	tool := os.Getenv("TEST_ZH")
	if tool == "" {
		t.Skip("optional upstream executable")
	}
	d := filepath.Join(t.TempDir(), "leveldb")
	os.Mkdir(d, 0700)
	if e := runZH(tool, d); e != nil {
		t.Fatal(e)
	}
	b, _ := filepath.Glob(d + ".bak.*")
	if len(b) != 1 {
		t.Fatal("missing cache backup")
	}
	if _, e := os.Stat(filepath.Join(d, "CURRENT")); e != nil {
		t.Fatal(e)
	}
}
func TestOfficialConfig(t *testing.T) {
	cli := os.Getenv("TEST_CODEX")
	if cli == "" {
		t.Skip("optional client")
	}
	d := t.TempDir()
	b, e := configure(nil, filepath.Join(d, "helper"), "gpt-6.3-astra")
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
	if out, e := c.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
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
		if !bytes.Equal(backup, original) || !bytes.Contains(curr, []byte("# keep")) || bytes.Contains(curr, []byte("sk-demo")) {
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
	for _, tc := range [][2]string{{"first", "foreign"}, {endpoint, "https://example.invalid"}, {"--provider-auth", "--other"}, {"# header", "# altered"}} {
		write(bytes.Replace(edit(current), []byte(tc[0]), []byte(tc[1]), 1))
		if s.importKey("sk-demo-only-5678") == nil || s.restore() == nil {
			t.Fatal("接入冲突未拦截", tc[0])
		}
	}
	write(edit(current))
	if err := s.importKey("sk-demo-only-5678"); err != nil {
		t.Fatal(err)
	}
	keyring.MockInitWithError(os.ErrPermission)
	if s.update("sk-demo-only-9999", "second") == nil {
		t.Fatal("凭据库故障未报告")
	}
	if b, _ := read(s.config()); !bytes.Equal(b, edit(current)) {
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
