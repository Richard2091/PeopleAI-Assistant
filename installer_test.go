package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSetupBoundary(t *testing.T) {
	p := &installer{previous: "0.4.2", path: "demo"}
	h := viewHandler(settings{}, "localhost", "aa", nil, p)
	for _, tc := range []struct {
		action string
		code   int
	}{{"info", 200}, {"choose", 409}, {"open", 409}, {"apply", 400}, {"zh", 400}, {"restore", 400}} {
		r := httptest.NewRequest("POST", "http://localhost/do", strings.NewReader(fmt.Sprintf(`{"action":"%s"}`, tc.action)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://localhost")
		r.Header.Set("X-Assistant", "aa")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc, w.Code)
		}
	}
	for _, v := range []string{"1.0.0", "0.10.0", "0.4.11"} {
		if c, e := compareVersion(v); c <= 0 || e != nil {
			t.Fatal(v)
		}
	}
	if c, e := compareVersion("0.4.2"); e != nil || c >= 0 {
		t.Fatal("升级")
	}
	if _, e := compareVersion("0.x.1"); e == nil {
		t.Fatal("无效版本")
	}
}
