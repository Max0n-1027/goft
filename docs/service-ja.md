# サービスとして動かす

[English](service.md) · [ドキュメント](README-ja.md)

`--run-once` を付けずに `goft` を実行すると、有効なジョブをすべて並行して動かし、止めるまで続けます。1台のマシンのジョブは、1つのプロセスと1つの設定でまとめて動かせます。

## サービスの動作

**全部のジョブを始めるか、1つも始めないかのどちらかです。** 別のプロセスが実行している、`ssh_config_file` を読めないなど、始められないジョブが1つでもあれば、どのジョブも始めずに終了コード 2 で終わります。サーバーに接続できないだけなら、これには当たりません。ジョブを始めて、接続を試し続けます。

**ジョブごとに周期を繰り返します。** 1つの周期は、ファイルを探し、転送すれば終わりです。次の周期は `poll_interval` の後に始まります。`schedule` を設定したジョブでは、[決まった時刻](schedule-ja.md)に始まります。同じジョブの周期が重なることはなく、遅いサーバーで待たされるのもそのジョブだけです。

**周期全体が失敗したときは、間隔を広げながら試し続けます。** サーバーが止まっているなどで周期全体が失敗すると、次の周期までの間隔が2倍ずつ延びます。上限は 5 分です（`poll_interval` のほうが長ければその値）。一度でも成功すれば `poll_interval` に戻ります。`schedule` を設定したジョブは、[1 時間まで試し続けます](schedule-ja.md#動作)。

**止めるときは、始めた転送を終わらせます。** Ctrl+C、SIGTERM、Windows のサービスの停止を受けると、新しいファイルは始めず、転送中のファイルを送り終えてから終了コード 0 で終わります。止まった接続は `io_timeout`（既定は 5 分）で切るので、停止にそれだけかかることがあります。`bandwidth_limit_mibs` で帯域を絞っていて大きなファイルを送っている途中なら、さらにかかります。プロセスを強制終了すると転送先に `.goft.tmp` が残ることがありますが、次に起動したときにそのファイルを送り直します。

**サービスは自分のログを持ちます。** `service.log` で設定し、開始、停止、起動の失敗を記録します。各ジョブの動作は、そのジョブのログに書きます。

```jsonl
{"time":"2026-12-22T06:02:41.837193221+09:00","level":"INFO","msg":"service starting","event":"service","config":"/etc/goft/goft.yaml","job_files":["/etc/goft/jobs.d/archive.yaml"],"jobs":["invoice-upload"],"lock_dir":"/var/lib/goft/locks"}
{"time":"2026-12-22T06:02:51.886012185+09:00","level":"INFO","msg":"service stopping","event":"service"}
{"time":"2026-12-22T06:02:51.886036124+09:00","level":"INFO","msg":"service stopped","event":"service"}
```

## ロック

ジョブは実行している間ロックを持つので、2つのプロセスが同じジョブを同時に実行することはありません。後から実行したほうは、終了コード 2 で拒否されます。

```console
$ goft --run-once invoice-upload
goft: ジョブ "invoice-upload": 別の goft プロセスが実行中です（pid 4242）
```

ログファイルも、プロセスが書く可能性のある間はロックします。2つのプロセスが同じファイルに書くと、互いのレコードを壊すためです。ジョブのログだけでなく `service.log` も対象なので、同じ設定で `goft` をもう1つ起動すると拒否されます。

```console
$ goft
goft: ログファイル /var/log/goft/goft.log: 別の goft プロセスが書き込み中です（pid 4242）
```

拒否された実行は、そのログに何も書きません。サービスでは動かしていないジョブを、サービスの稼働中に実行したいときは、サービスのどのジョブも使っていない `log.path` を設定してください。

プロセスがどのように終わっても、OS がロックを解放します。ディレクトリに残ったロックファイルに害はありません。

ロックを置く場所は `service.lock_dir` で、既定では次のとおりです。

- Windows では `%ProgramData%\goft\locks`。すべてのアカウントで共通です。
- それ以外では `/tmp/goft-<uid>`。goft を動かすアカウント専用です。別のアカウントのものだったり、ほかのアカウントに開かれていたりすれば、goft は使わずにエラーにします。

同じディレクトリを使わないプロセス同士は、互いのロックに気づきません。サービスと人が別のアカウントで実行する場合や、systemd の `PrivateTmp` を使う場合は、`lock_dir` を設定してください。

サービスのジョブを手動で実行するときは、サービスと同じアカウントを使うのが簡単です。ロックも鍵もログも同じものを使えます。

```bash
sudo -u svc-transfer goft -c /etc/goft/goft.yaml --run-once invoice-upload
```

Linux と macOS で、別々のアカウントがロックを共有するには、全員が属するグループをディレクトリに設定し、そのグループに書き込みを許可します。goft は、ロックファイルをそのグループにも開きます。スティッキービットは付けないでください。

```bash
sudo install -d -o svc-transfer -g goft -m 2770 /var/lib/goft/locks
```

この方法で共有できるのはロックだけです。ログファイルは、最初に書いたアカウントのものになります。ログを書けないジョブは動かないので、ロックを共有するアカウントには、それぞれ別のログファイルを設定してください。

ジョブは、名前と、それを書いたファイルで区別します。別々のファイルにある同じ名前のジョブは、別のジョブです。

## Linux: systemd

```ini
# /etc/systemd/system/goft.service
[Unit]
Description=goft file transfer
Wants=network-online.target
After=network-online.target

[Service]
ExecStart=/usr/local/bin/goft -c /etc/goft/goft.yaml
User=svc-transfer
Restart=always
RestartSec=60
# 転送を終えてから止まれるように、io_timeout より長くする
TimeoutStopSec=330

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl enable --now goft
```

```bash
sudo systemctl restart goft
```

`service.log.path` がなければ、サービスのログはジャーナルに入ります。`journalctl -u goft` で読めます。

ログインしたときの環境変数は、サービスには渡りません。設定で使う変数は `Environment=` か `EnvironmentFile=` で渡してください。エージェントで認証するジョブがあるなら、[ssh-agent](sftp-ja.md#ssh-agent) も参照してください。

## Windows

goft は Windows のサービスとして動きます。管理者として開いたコマンドプロンプトから、`sc.exe` で登録します。

```
sc.exe create goft binpath= "C:\goft\goft.exe -c C:\ProgramData\goft\goft.yaml" start= auto
sc.exe failure goft reset= 86400 actions= restart/60000/restart/60000/restart/60000
sc.exe failureflag goft 1
sc.exe start goft
```

- `sc.exe` では、`=` の後の空白が必要です。
- パスはどちらもフルパスで書きます。サービスは `C:\Windows\System32` で始まるためです。
- `failure` は、失敗したサービスを 1 分後に再起動する設定です。`failureflag 1` を付けると、設定の誤りなどで goft が自分から起動をやめたときにも再起動します。
- 空白を含むパスは、バックスラッシュを付けた引用符で囲みます。例: `binpath= "\"C:\Program Files\goft\goft.exe\" -c C:\ProgramData\goft\goft.yaml"`

PowerShell では `sc` が別のコマンドなので、`sc.exe` と省略せずに書きます。`New-Service` も使えます。

```powershell
New-Service goft -BinaryPathName '"C:\Program Files\goft\goft.exe" -c C:\ProgramData\goft\goft.yaml' -StartupType Automatic
```

**ログはすべてファイルに出します。** サービスにはコンソールがないので、`service.log.path` と、有効なすべてのジョブの `log.path` が必須です。

**起動に失敗した理由はイベントログにあります。** goft は、サービスの名前をソースとして「アプリケーション」ログに書きます。

| イベント | 意味 |
|---|---|
| 1 | すべてのジョブを始めた |
| 2 | サービスが止まった |
| 3 | サービスを始められなかった。理由も書く |

イベントソースは、サービスを最初に始めたときに goft が登録します。登録には管理者の権限が必要で、LocalSystem にはそれがあります。権限のないアカウントでもイベントは書きますが、イベント ビューアーには、説明が見つからないという注記が付きます。

**LocalSystem のホームディレクトリは別の場所です。** `C:\Windows\System32\config\systemprofile` なので、自分の `~\.ssh`、`.netrc`、資格情報マネージャーのエントリは見えません。鍵と `known_hosts` をフルパスで書くか、サービスを別のアカウントで動かしてください。

```
sc.exe config goft obj= .\svc-transfer password= <password>
```

**`goft.exe` を入れ替えるとき**は、先にサービスを止めます。**サービスを削除するには**、次のようにします。

```
sc.exe stop goft
sc.exe delete goft
```

以前のイベントを読めるように、イベントソースは残ります。消すには `reg delete HKLM\SYSTEM\CurrentControlSet\Services\EventLog\Application\goft /f` を実行します。
