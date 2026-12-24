package main

import (
	"github.com/zalando/go-keyring"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestImport(t *testing.T) {
	keyring.MockInit()
	d := t.TempDir()
	s := settings{d, filepath.Join(d, "assistant")}
	orig := []byte("model='test'\n# retain\n")
	os.WriteFile(s.config(), orig, 0600)
	for _, key := range []string{"sk-demo-only-1234", "sk-demo-only-5678"} {
		if e := s.importKey(key, false); e != nil {
			t.Fatal(e)
		}
		if k, e := keyring.Get(service, s.account()); e != nil || k != key {
			t.Fatal("credential mismatch")
		}
		b, _ := read(s.config())
		if !strings.Contains(string(b), "test") || strings.Contains(string(b), key) {
			t.Fatal("invalid configuration")
		}
	}
	if e := s.restore(); e != nil {
		t.Fatal(e)
	}
	if b, _ := read(s.config()); string(b) != string(orig) {
		t.Fatal("restore mismatch")
	}
}
func TestDesktopBridge(t *testing.T) {
	var box inbox
	c := strings.Repeat("a", 64)
	if box.launch("peopleai://configure/"+c+"?extra") || !box.launch("peopleai://configure/"+c) {
		t.Fatal("scheme")
	}
	call := func(method, origin, id string, want int) string {
		req := httptest.NewRequest(method, "http://"+bridgeAddr+"/configure", strings.NewReader(`{"key":"sk-demo-only-1234","challenge":"`+id+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		rr := httptest.NewRecorder()
		box.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatal(rr.Code, want)
		}
		return rr.Body.String()
	}
	if suffix, id := box.status(); suffix != "" || id == "" {
		t.Fatal("等待接收时状态错误")
	} else {
		box.take(id)
	}
	call("POST", endpoint, c, 409)
	if _, id := box.status(); id != "" {
		t.Fatal("未取消等待")
	}
	box.launch("peopleai://configure/" + c)
	call("OPTIONS", endpoint, c, 204)
	call("GET", "https://example.invalid", c, 403)
	if call("GET", endpoint, c, 200) != hash([]byte(c)) {
		t.Fatal("proof")
	}
	call("POST", endpoint, "other", 409)
	call("POST", endpoint, c, 204)
	call("POST", endpoint, c, 409)
	suffix, id := box.status()
	if suffix != "1234" {
		t.Fatal("suffix")
	}
	if k := box.take("wrong"); k != "" {
		t.Fatal("wrong request")
	}
	if k := box.take(id); k != "sk-demo-only-1234" {
		t.Fatal("missing")
	}
	call("POST", endpoint, c, 409)
	box.launch("peopleai://configure/" + c)
	box.until = time.Now().Add(-time.Second)
	call("POST", endpoint, c, 409)
}
