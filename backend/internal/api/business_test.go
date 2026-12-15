package api

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCommandContract(t *testing.T) {
	for _, body := range []string{"", "null", "[]", "{}{}", "{\"name\":\"a\",\"name\":\"b\"}", "{\"NAME\":\"a\"}", "{\"other\":true}", "{\"name\":\"\xff\"}", strings.Repeat(" ", 8192) + "{}"} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		var in struct {
			Name string `json:"name"`
		}
		if err := readJSON(httptest.NewRecorder(), r, &in); err == nil {
			t.Fatalf("应拒绝无效命令，长度 %d", len(body))
		}
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Add("X-CSRF-Token", "test")
	if !validCSRF(r, "test") {
		t.Fatal("有效令牌被拒绝")
	}
	r.Header.Add("X-CSRF-Token", "test")
	if validCSRF(r, "test") {
		t.Fatal("重复令牌应拒绝")
	}
}
