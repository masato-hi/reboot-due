package main

import (
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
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
		{days: math.NaN(), port: 8080},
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
