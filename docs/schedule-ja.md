# 決まった時刻に動かす

[English](schedule.md) · [ドキュメント](README-ja.md)

サービスのジョブは、普段は `poll_interval` ごとにファイルを探します。`schedule` を設定すると、代わりに決まった時刻に動きます。時刻は cron 式で書きます。

```yaml
jobs:
  - name: report-upload
    direction: send
    local:
      path: /data/out/report
    remote:
      protocol: sftp
      host: report-sftp
      path: /upload/report
    schedule: "0 2 * * 1-5"       # 月曜日から金曜日の 2:00
```

1つのジョブに書けるのは、`schedule` と `poll_interval` のどちらか一方です。同じサービスの中で、ジョブごとに使い分けられます。`goft jobs` で、次にいつ動くかを確かめられます。

サービスを使わずに、[OS のスケジューラー](#os-のスケジューラーを使う)からジョブを動かすこともできます。

## 書き方

5つの項目を、crontab と同じ順番で書きます。

| 項目 | 値 |
|---|---|
| 分 | `0`〜`59` |
| 時 | `0`〜`23` |
| 日 | `1`〜`31` |
| 月 | `1`〜`12` か `JAN`〜`DEC` |
| 曜日 | `0`〜`6` か `SUN`〜`SAT`。日曜日は 0 |

`*` はすべての値、`1-5` は範囲、`1,15` は列挙、`*/15` は 15 おきを表します。

| `schedule` | 動く時刻 |
|---|---|
| `"30 6 * * *"` | 毎日 6:30 |
| `"*/15 9-17 * * MON-FRI"` | 月曜日から金曜日の 9:00 から 17:45 まで、15 分ごと |
| `"0 0 1 * *"` | 毎月 1 日の 0:00 |
| `"@daily"` | 毎日 0:00。ほかに `@hourly`、`@weekly`（日曜日）、`@monthly`、`@yearly` がある |

- **必ず引用符で囲んでください。** 先頭の `*` と `@` は、YAML では別の意味になります。
- **日と曜日を両方指定すると、どちらかに当てはまれば動きます。** cron と同じです。`"0 0 13 * 5"` は、毎月 13 日と毎週金曜日に動きます。
- **一部の crontab で使える書き方の中には、使えないものがあります。** 日曜日を表す `7`、秒を表す6つ目の項目、`L`、`@reboot`、`@every`、`TZ=` は、起動時にエラーになります。2月30日のように存在しない日付も同じです。

## 動作

**サービスの起動時には動きません。** 最初の時刻まで待ちます。パスワードの誤りなどはその時刻まで分からないので、先に `goft test` で確かめるか、`--run-once` で一度動かしてください。`--run-once` は、`schedule` に関係なくすぐに実行します。

**ファイルが書き終わるのを、その回の中で待ちます。** `--run-once` と同じように、`stable_duration` の間を置いて2回調べます。まだ変わり続けているファイルは、次の回に回します。

**回全体が失敗したときは、最長 1 時間、試し続けます。** サーバーに接続できないときなどは、10 秒後にもう一度試し、その後は間隔を最大 5 分まで広げながら繰り返します。予定の時刻から 1 時間が過ぎるか、それより早く次の予定の時刻が来れば、あきらめます。

**1つのファイルだけが失敗したとき**は、[`retry`](transfer-ja.md#失敗と再試行) の設定に従って再試行します。それでも失敗すれば、次に試すのは次の回です。

**逃した回を後から実行することはありません。** goft が動いていなかった間や、前の回がまだ終わっていなかった間に予定の時刻が過ぎた場合です。マシンがスリープしていたときは、復帰した時点で実行しますが、予定の時刻から 1 時間以内の場合だけです。実行しなかった回は `scheduled run missed` として記録します。ただし、goft が動いていなかった間の回は記録に残りません。

**時刻はマシンの時計のもので、タイムゾーンもマシンの設定に従います。** 夏時間のある地域では、切り替えで飛ばされる時刻の回はその日は動かず、2回ある時刻の回は2回動きます。マシンのタイムゾーンを変えたときは、goft を再起動してください。

## ログ

することがなかった回も含めて、すべての回を記録します。次に動く時刻も記録します。次は、毎分動くジョブの例です。

```jsonl
{"time":"2026-12-23T20:10:00.027480847+09:00","level":"INFO","msg":"nothing to transfer","job":"report-upload","direction":"send","cycle_id":"01MAH9FZTVMB8KXEY1E7QGYW9S","event":"scan"}
{"time":"2026-12-23T20:10:00.027558188+09:00","level":"INFO","msg":"waiting for the next run","job":"report-upload","direction":"send","event":"lifecycle","next_run":"2026-12-23T20:11:00+09:00"}
```

サーバーに接続できない間は、いつもう一度試すかを `retry_in_ms` に記録します。あきらめたときの最後のレコードには、この項目がありません。

```jsonl
{"time":"2026-12-23T20:10:03.046089451+09:00","level":"ERROR","msg":"transfer cycle failed","job":"report-upload","direction":"send","cycle_id":"01MAH9FZTVMB8KXEY1EB9YK9EB","event":"summary","error":"dial report-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused","consecutive_failures":1,"retry_in_ms":10000}
{"time":"2026-12-23T20:10:13.054257219+09:00","level":"ERROR","msg":"transfer cycle failed","job":"report-upload","direction":"send","cycle_id":"01MAH9GCHPFAQ4FYVMWW5E3EWZ","event":"summary","error":"dial report-sftp:22: dial tcp 10.0.4.12:22: connect: connection refused","consecutive_failures":2,"retry_in_ms":20000}
```

## OS のスケジューラーを使う

cron、systemd timer、Windows のタスク スケジューラから `goft --run-once NAME` を実行する方法もあります。サービスは要りません。systemd timer とタスク スケジューラなら、マシンの電源が切れていて逃した回を後から実行することもできます。その代わり、サーバーに接続できないとき、goft は試し直さずに終了コード 2 で終わります。

3つに共通する注意点は次のとおりです。

- **ジョブに `log.path` を設定し、`--no-console` を付けます。** こうすると、問題が起きたときのほかは何も表示しません。`log.path` がなければ、ログそのものが標準出力に出ます。
- **結果は[終了コード](commands-ja.md#終了コード)で分かります。** すべて済めば 0、失敗したファイルがあれば 1、実行を始められないか最後まで続けられなければ 2 です。
- **同じジョブが重なって動くことはありません。** 前の回が終わらないうちに始まった回は、終了コード 2 で拒否されます。
- **サービスと同じ設定ファイルを使うとき**は、サービスが動かさないように、ジョブを `enabled: false` にします。ログには[専用の `log.path`](logging-ja.md#ファイルとローテーション) を設定してください。
- **ログインしたときの環境変数は渡りません。** 設定に `${NAME}` と書いた変数は、別に用意してください。

### cron

```
0 2 * * 1-5 /usr/local/bin/goft -c /etc/goft/goft.yaml --run-once report-upload --no-console
```

goft を動かすアカウントで `crontab -e` を実行し、この行を追加します。goft が表示した内容は cron がメールで送ります。届くのは問題が起きたときだけです。

### systemd timer

```ini
# /etc/systemd/system/goft-report.service
[Unit]
Description=goft: report-upload
Wants=network-online.target
After=network-online.target

[Service]
Type=oneshot
ExecStart=/usr/local/bin/goft -c /etc/goft/goft.yaml --run-once report-upload --no-console
User=svc-transfer
```

```ini
# /etc/systemd/system/goft-report.timer
[Unit]
Description=goft: report-upload at 2:00, Monday to Friday

[Timer]
OnCalendar=Mon..Fri 02:00
# 電源が切れていて逃した回を、後から実行する
Persistent=true

[Install]
WantedBy=timers.target
```

```bash
sudo systemctl enable --now goft-report.timer
```

次に動く時刻は `systemctl list-timers` で、問題が起きたときの内容は `journalctl -u goft-report` で確かめられます。

### Windows のタスク スケジューラ

管理者として開いたコマンドプロンプトで、次を1行で実行します。

```
schtasks /Create /TN goft-report /SC WEEKLY /D MON,TUE,WED,THU,FRI /ST 02:00 /RU svc-transfer /RP * /TR "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml --run-once report-upload --no-console"
```

- `/RP *` を付けると、アカウントのパスワードを尋ねられます。こうしておけば、誰もサインインしていなくても動きます。アカウントには「バッチ ジョブとしてログオン」の権限が必要です。
- ノート PC では、バッテリーで動いている間はタスクが始まりません。始まるようにするには、「条件」タブの「コンピューターを AC 電源で使用している場合のみタスクを開始する」を外します。
- 逃した回を後から実行するには、タスク スケジューラでタスクを開き、「設定」タブの「スケジュールされた時刻にタスクを開始できなかった場合、すぐにタスクを実行する」を選びます。
- goft の終了コードは、タスクの前回の結果として表示されます。

  ```
  schtasks /Query /TN goft-report /V /FO LIST
  ```
