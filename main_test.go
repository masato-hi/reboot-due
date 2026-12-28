package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestHandler(t *testing.T) {
	auth := config{days: 30, user: "admin", password: "secret"}
	open := config{days: 30}
	tests := []struct {
		name       string
		c          config
		uptime     float64
		err        error
		user, pass string
		want       int
	}{
		{"上限内", open, 29 * secondsPerDay, nil, "", "", 200},
		{"ちょうど上限", open, 30 * secondsPerDay, nil, "", "", 200},
		{"上限超過", open, 30*secondsPerDay + 1, nil, "", "", 503},
		{"取得失敗", open, 0, errors.New("fail"), "", "", 500},
		{"認証成功", auth, 1, nil, "admin", "secret", 200},
		{"認証成功で超過", auth, 31 * secondsPerDay, nil, "admin", "secret", 503},
		{"認証情報なし", auth, 31 * secondsPerDay, nil, "", "", 401},
		{"ユーザー名誤り", auth, 1, nil, "other", "secret", 401},
		{"パスワード誤り", auth, 1, nil, "admin", "wrong", 401},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.user != "" {
				r.SetBasicAuth(tt.user, tt.pass)
			}
			w := httptest.NewRecorder()
			newHandler(tt.c, func() (float64, error) { return tt.uptime, tt.err }).ServeHTTP(w, r)
			if w.Code != tt.want {
				t.Errorf("status = %d, want %d", w.Code, tt.want)
			}
		})
	}
}

func TestCheckRebootRequired(t *testing.T) {
	const under, over = 1 * secondsPerDay, 31 * secondsPerDay
	tests := []struct {
		name    string
		enabled bool
		flag    bool
		pkgs    string
		uptime  float64
		want    int
		body    string
	}{
		{"無効なら無視", false, true, "linux-base\n", under, 200, "OK: uptime 1.00 days (limit 30 days)\n"},
		{"再起動不要", true, false, "", under, 200, "OK: uptime 1.00 days (limit 30 days)\n"},
		{"パッケージ名なし", true, true, "", under, 503, "REBOOT REQUIRED\n"},
		{"重複を除く", true, true, "linux-base\nlibc6\nlinux-base\n", under, 503, "REBOOT REQUIRED: libc6, linux-base\n"},
		{"日数だけ超過", true, false, "", over, 503, "REBOOT DUE: uptime 31.00 days (limit 30 days)\n"},
		{"両方", true, true, "libc6\n", over, 503, "REBOOT REQUIRED: libc6\nREBOOT DUE: uptime 31.00 days (limit 30 days)\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "reboot-required")
			if tt.flag {
				writeFile(t, path, "")
			}
			if tt.pkgs != "" {
				writeFile(t, path+".pkgs", tt.pkgs)
			}
			c := config{days: 30, checkRebootRequired: tt.enabled, rebootRequiredPath: path}
			w := httptest.NewRecorder()
			newHandler(c, func() (float64, error) { return tt.uptime, nil }).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			if w.Code != tt.want || w.Body.String() != tt.body {
				t.Errorf("got %d %q, want %d %q", w.Code, w.Body.String(), tt.want, tt.body)
			}
		})
	}
}

func TestCheckRebootRequiredError(t *testing.T) {
	// 通常ファイルをディレクトリとして参照させ、「存在しない」以外のエラーを起こす。
	file := filepath.Join(t.TempDir(), "file")
	writeFile(t, file, "")
	c := config{days: 30, checkRebootRequired: true, rebootRequiredPath: filepath.Join(file, "reboot-required")}
	w := httptest.NewRecorder()
	newHandler(c, func() (float64, error) { return 1, nil }).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseUptime(t *testing.T) {
	if got, err := parseUptime("123.45 678.90\n"); err != nil || got != 123.45 {
		t.Errorf("got %v, %v", got, err)
	}
	for _, s := range []string{"", "abc 1"} {
		if _, err := parseUptime(s); err == nil {
			t.Errorf("parseUptime(%q) はエラーになるべき", s)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := (config{days: 30, port: 8080, user: "a", password: "b"}).validate(); err != nil {
		t.Error(err)
	}
	for _, c := range []config{
		{port: 8080},
		{days: -1, port: 8080},
		{days: 30, port: 0},
		{days: 30, port: 65536},
		{days: 30, port: 8080, user: "a"},
		{days: 30, port: 8080, password: "b"},
		{days: 30, port: 8080, user: "a:b", password: "b"},
	} {
		if c.validate() == nil {
			t.Errorf("%+v はエラーになるべき", c)
		}
	}
}
