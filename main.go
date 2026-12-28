// reboot-due は、サーバーの uptime が指定日数を超えると 503 を返す HTTP サーバーです。
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	secondsPerDay      = 24 * 60 * 60
	rebootRequiredPath = "/run/reboot-required"
)

type config struct {
	days     int
	port     int
	user     string
	password string

	checkRebootRequired bool
	rebootRequiredPath  string
}

func (c config) validate() error {
	if c.days < 1 {
		return errors.New("--days には 1 以上の整数を指定してください")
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

// readRebootRequired は、更新の適用に再起動が必要かどうかと、その原因のパッケージ名を返す。
// path は Debian 系で再起動が必要なときに作られるファイルで、パッケージ名は path + ".pkgs" に記録される。
func readRebootRequired(path string) (bool, []string, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil, nil
	} else if err != nil {
		return false, nil, err
	}
	b, err := os.ReadFile(path + ".pkgs")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// パッケージ名は補足情報なので、読めなくても判定は続ける。
		log.Printf("パッケージ名の取得に失敗しました: %v", err)
	}
	// 更新のたびに追記されるため、重複を除く。
	pkgs := strings.Fields(string(b))
	slices.Sort(pkgs)
	return true, slices.Compact(pkgs), nil
}

func statusHandler(c config, uptime func() (float64, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		seconds, err := uptime()
		if err != nil {
			log.Printf("uptime の取得に失敗しました: %v", err)
			http.Error(w, "failed to read uptime", http.StatusInternalServerError)
			return
		}
		var required bool
		var pkgs []string
		if c.checkRebootRequired {
			required, pkgs, err = readRebootRequired(c.rebootRequiredPath)
			if err != nil {
				log.Printf("再起動要否の取得に失敗しました: %v", err)
				http.Error(w, "failed to check reboot-required", http.StatusInternalServerError)
				return
			}
		}

		status, message := http.StatusOK, "OK"
		if seconds > float64(c.days)*secondsPerDay {
			status, message = http.StatusServiceUnavailable, "REBOOT DUE"
		}
		body := fmt.Sprintf("%s: uptime %.2f days (limit %d days)\n", message, seconds/secondsPerDay, c.days)
		if required {
			line := "REBOOT REQUIRED"
			if len(pkgs) > 0 {
				line += ": " + strings.Join(pkgs, ", ")
			}
			// 日数も超過していれば、両方の理由を表示する。
			if status == http.StatusOK {
				body = ""
			}
			status = http.StatusServiceUnavailable
			body = line + "\n" + body
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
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
	h := statusHandler(c, uptime)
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
		if typeName != "" {
			typeName = " " + typeName
		}
		fmt.Fprintf(w, "  --%s%s\n    \t%s\n", f.Name, typeName, usage)
	})
}

func main() {
	// 認証情報は ps で見えないよう、引数ではなく環境変数でのみ受け取る。
	c := config{
		user:     os.Getenv("BASIC_AUTH_USER"),
		password: os.Getenv("BASIC_AUTH_PASSWORD"),

		rebootRequiredPath: rebootRequiredPath,
	}
	flag.IntVar(&c.days, "days", 0, "uptime の上限日数。超えると 503 を返す (必須)")
	flag.IntVar(&c.port, "port", 8080, "待ち受けポート (既定値 8080)")
	flag.BoolVar(&c.checkRebootRequired, "check-reboot-required", false, "更新の適用に再起動が必要な場合 ("+rebootRequiredPath+" がある場合) も 503 を返す")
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
	log.Printf("ポート %d で待ち受けます (上限 %d 日, 認証 %t)", c.port, c.days, c.user != "")
	log.Fatal(server.ListenAndServe())
}
