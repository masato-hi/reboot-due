# reboot-due

サーバーの uptime が指定した日数を超えると `503` を返す HTTP サーバーです。
再起動時期を過ぎたサーバーを外形監視などで検知できます。Linux 専用です (`/proc/uptime` を使用)。

## 使い方

```sh
go build
BASIC_AUTH_USER=admin BASIC_AUTH_PASSWORD=secret ./reboot-due --days 30 --port 8080
curl -i -u admin:secret http://localhost:8080/
```

| 引数 | 説明 | 既定値 |
| --- | --- | --- |
| `--days` | uptime の上限日数 (1 以上の整数) | 必須 |
| `--port` | 待ち受けポート | `8080` |
| `--check-reboot-required` | 更新の適用に再起動が必要な場合も `503` を返す | 無効 |

ベーシック認証の認証情報は環境変数で指定します。両方とも省略した場合、認証は無効です。

| 環境変数 | 説明 |
| --- | --- |
| `BASIC_AUTH_USER` | ユーザー名 |
| `BASIC_AUTH_PASSWORD` | パスワード |

## systemd で動かす

設定は `/etc/default/reboot-due` に置きます。
コマンドライン引数は `ARGS` にまとめて書き、認証情報は環境変数で渡します。

```sh
go build
sudo install -m 755 reboot-due /usr/local/bin/reboot-due
sudo install -m 600 -o root -g root deploy/reboot-due.default /etc/default/reboot-due
sudo install -m 644 deploy/reboot-due.service /etc/systemd/system/reboot-due.service
sudoedit /etc/default/reboot-due   # パスワードなどを設定
sudo systemctl daemon-reload
sudo systemctl enable --now reboot-due
```

設定を変更したら `sudo systemctl restart reboot-due` で反映します。
パスワードが空のままだと、認証なしで公開されるのを防ぐため起動に失敗します。

ビルド済みバイナリは [Releases](https://github.com/masato-hi/reboot-due/releases) から入手できます (Linux amd64 / arm64)。
アーカイブには `deploy/` も含まれるので、展開先で `go build` を除く上記の手順を実行してください。

## ステータスコード

| コード | 条件 |
| --- | --- |
| `200` | 下記のいずれにも該当しない |
| `503` | uptime が上限を超過、または更新の適用に再起動が必要 (`--check-reboot-required` 指定時) |
| `401` | 認証失敗 |
| `500` | uptime または再起動要否の取得に失敗 |

## 更新による再起動の検知

`--check-reboot-required` を付けると、`/run/reboot-required` がある場合も `503` を返します。
原因のパッケージ名が `/run/reboot-required.pkgs` に記録されていれば、レスポンスに表示します。

- Ubuntu / Debian 向けです。Ubuntu では主に `update-notifier-common` がこのファイルを作ります。ファイルを作る仕組みがない環境では検知できません。
- セキュリティ更新に限らず、再起動が必要な更新すべてが対象です。
- インストール済みで再起動待ちの更新だけを検知します。未適用の更新は検知しません。

## 注意

- ベーシック認証は暗号化されません。外部に公開する場合は HTTPS のリバースプロキシを経由してください。

## リリース

`v` で始まるタグをプッシュすると、GitHub Actions が GoReleaser でビルドし、GitHub Releases に公開します。

```sh
git tag v1.0.0
git push origin v1.0.0
```
