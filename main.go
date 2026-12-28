// reboot-due は、サーバーの uptime が指定日数を超えると 503 を返す HTTP サーバーです。
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const secondsPerDay = 24 * 60 * 60

type config struct {
	days     float64
	port     int
	user     string
	password string
}

func (c config) validate() error {
	// NaN も弾くため、否定形で比較する。
	if !(c.days > 0) {
		return errors.New("--days には 0 より大きい日数を指定してください")
	}
	if c.port < 1 || c.port > 65535 {
		return errors.New("--port には 1 から 65535 を指定してください")
	}
	if (c.user == "") != (c.password == "") {
		return errors.New("ユーザー名とパスワードは両方指定してください (環境変数 BASIC_AUTH_USER / BASIC_AUTH_PASSWORD)")
	}
	if strings.Contains(c.user, ":") {
		return errors.New("ユーザー名にコロンは使用できません")
	}
	return nil
}

// parseUptime は /proc/uptime の内容から起動後の経過秒数を取り出す。
func parseUptime(s string) (float64, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0, errors.New("uptime が空です")
	}
	return strconv.ParseFloat(fields[0], 64)
}

func readUptime() (float64, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	return parseUptime(string(b))
}

func statusHandler(days float64, uptime func() (float64, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		seconds, err := uptime()
		if err != nil {
			log.Printf("uptime の取得に失敗しました: %v", err)
			http.Error(w, "failed to read uptime", http.StatusInternalServerError)
			return
		}
		status, message := http.StatusOK, "OK"
		if seconds > days*secondsPerDay {
			status, message = http.StatusServiceUnavailable, "REBOOT DUE"
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprintf(w, "%s: uptime %.2f days (limit %g days)\n", message, seconds/secondsPerDay, days)
	})
}

func basicAuth(user, password string, next http.Handler) http.Handler {
	// 長さの違いも漏らさないよう、ハッシュ同士を定数時間で比較する。
	wantUser := sha256.Sum256([]byte(user))
	wantPassword := sha256.Sum256([]byte(password))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		gotUser := sha256.Sum256([]byte(u))
		gotPassword := sha256.Sum256([]byte(p))
		match := subtle.ConstantTimeCompare(gotUser[:], wantUser[:]) &
			subtle.ConstantTimeCompare(gotPassword[:], wantPassword[:])
		if !ok || match != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="reboot-due", charset="UTF-8"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func newHandler(c config, uptime func() (float64, error)) http.Handler {
	h := statusHandler(c.days, uptime)
	if c.user != "" {
		h = basicAuth(c.user, c.password, h)
	}
	return h
}

// printUsage は flag 標準の表示と異なり、引数を "--" 付きで表示する。
func printUsage(fs *flag.FlagSet) {
	w := fs.Output()
	fmt.Fprintf(w, "Usage of %s:\n", fs.Name())
	fs.VisitAll(func(f *flag.Flag) {
		typeName, usage := flag.UnquoteUsage(f)
		fmt.Fprintf(w, "  --%s %s\n    \t%s\n", f.Name, typeName, usage)
	})
}

func main() {
	// 認証情報は ps で見えないよう、引数ではなく環境変数でのみ受け取る。
	c := config{
		user:     os.Getenv("BASIC_AUTH_USER"),
		password: os.Getenv("BASIC_AUTH_PASSWORD"),
	}
	flag.Float64Var(&c.days, "days", 0, "uptime の上限日数。超えると 503 を返す (必須)")
	flag.IntVar(&c.port, "port", 8080, "待ち受けポート (既定値 8080)")
	flag.Usage = func() { printUsage(flag.CommandLine) }
	flag.Parse()

	err := c.validate()
	if err == nil && flag.NArg() > 0 {
		err = fmt.Errorf("不明な引数です: %q", flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		flag.Usage()
		os.Exit(2)
	}

	server := &http.Server{
		Addr:         fmt.Sprintf(":%d", c.port),
		Handler:      newHandler(c, readUptime),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	log.Printf("ポート %d で待ち受けます (上限 %g 日, 認証 %t)", c.port, c.days, c.user != "")
	log.Fatal(server.ListenAndServe())
}
