package i18n

// japanese maps each English format to its Japanese translation.
//
// Verbs may be reordered with explicit indexes, %[2]s, but every argument the
// English uses must still be used: TestTranslationsTakeTheSameArguments
// renders each entry to make sure. Setting names, field names and the words a
// configuration file takes stay as they are, since they are what a person
// types; only the sentence around them is translated.
var japanese = map[string]string{
	// The command line: descriptions, flags and the help cobra adds.
	"Transfer files between a local directory and an FTP, FTPS, SFTP or SMB server, or another directory.\n\n" +
		"Without a command, goft runs every enabled job in its configuration and keeps\n" +
		"watching until it is stopped. --run-once runs the named jobs once instead.": "ローカルのディレクトリと FTP・FTPS・SFTP・SMB サーバー、または別のディレクトリとの間でファイルを転送します。\n\n" +
		"コマンドを付けずに実行すると、設定にある有効なジョブをすべて動かし、止められるまで監視を続けます。\n" +
		"--run-once を付けると、指定したジョブを1回だけ実行します。",
	"path to the configuration file":                                                                          "設定ファイルのパス",
	"override log.level of the service and every job (debug | info | warn | error)":                           "サービスと全ジョブの log.level を上書きする (debug | info | warn | error)",
	"run the named job once and exit; repeat it to run several, one after another":                            "指定したジョブを1回だけ実行して終了する。繰り返し指定すると順に実行する",
	"list what would be transferred without transferring anything; with no --run-once, for every enabled job": "転送はせずに、転送するファイルを一覧表示する。--run-once がなければ有効なジョブすべてが対象",
	"Print the JSON Schema of the configuration file":                                                         "設定ファイルの JSON Schema を出力する",
	"Print the JSON Schema (draft-07) of the configuration file: the schema goft\n" +
		"checks every file against when it starts. An editor that understands JSON\n" +
		"Schema can check the configuration with it as it is written, and this one\n" +
		"always matches the goft that printed it.\n\n" +
		"  goft schema > goft.schema.json": "設定ファイルの JSON Schema（draft-07）を出力します。goft が起動時にすべてのファイルを\n" +
		"検証するのと同じスキーマです。JSON Schema に対応したエディタで使うと、設定を書きながら\n" +
		"検証できます。出力したスキーマは、それを出力した goft と必ず一致します。\n\n" +
		"  goft schema > goft.schema.json",
	"List the jobs in the configuration, or show the settings of the named ones": "設定にあるジョブを一覧表示する。ジョブを指定すると、その設定を表示する",
	"List the jobs in the configuration: each one's name, direction, whether the\n" +
		"service runs it, how often or when it does, when the next scheduled run is, and\n" +
		"where it moves files from and to.\n\n" +
		"With jobs named, show every setting they run with instead, as it would be\n" +
		"written in the configuration, the defaults included. Passwords are not shown.\n\n" +
		"The configuration is checked first, as the service would check it.": "設定にあるジョブを一覧表示します。名前・方向・サービスが動かすかどうか・動かす間隔か日時・\n" +
		"予定の次の実行・どこからどこへ転送するかを表示します。\n\n" +
		"ジョブを指定すると、一覧の代わりに、そのジョブの設定を既定値も含めて、設定ファイルと\n" +
		"同じ書き方で表示します。パスワードは表示しません。\n\n" +
		"設定はサービスと同じように先に検査します。",
	"Check the configuration and each job's connection without transferring anything": "転送はせずに、設定と各ジョブの接続を確認する",
	"Check the configuration and each job's connection without transferring anything.\n\n" +
		"Each job is checked the way it uses each side: the side it takes files from\n" +
		"must be readable, the side it puts them on writable, and a side it deletes\n" +
		"from writable as well. With no job named, every enabled job is checked. A\n" +
		"job that cannot be used as configured makes goft test exit 2.": "転送はせずに、設定と各ジョブの接続を確認します。\n\n" +
		"各ジョブは、それぞれの側の使い方に合わせて確認します。ファイルを取る側は読めること、\n" +
		"置く側は書けること、削除する側も書けることが必要です。ジョブを指定しなければ有効な\n" +
		"ジョブをすべて確認します。設定どおりに使えないジョブがあると、goft test は 2 で終了します。",
	"NAME":         "名前",
	"DIRECTION":    "方向",
	"STATE":        "状態",
	"SCHEDULE":     "間隔・予定",
	"NEXT RUN":     "次の実行",
	"FROM -> TO":   "転送元 -> 転送先",
	"enabled":      "有効",
	"disabled":     "無効",
	"default":      "既定値",
	"next run: %s": "次の実行: %s",
	"Transfer files between a local directory and an FTP, FTPS, SFTP or SMB server, or another directory": "ローカルのディレクトリと FTP・FTPS・SFTP・SMB サーバー、または別のディレクトリとの間でファイルを転送する",
	"force human readable output on stdout":                                  "人が読む形式の出力を必ず標準出力に出す",
	"suppress human readable output on stdout":                               "人が読む形式の出力を標準出力に出さない",
	"language to write in, en or ja (default: from GOFT_LANG or the locale)": "表示する言語。en か ja（既定は GOFT_LANG かロケールで決まる）",
	"Print the goft version":                                                 "goft のバージョンを表示する",
	"help for %s":                                                            "%s のヘルプを表示する",
	"disable completion descriptions":                                        "補完候補の説明を表示しない",
	"Help about any command":                                                 "コマンドのヘルプを表示する",
	"Generate the autocompletion script for the specified shell":             "指定したシェル用の補完スクリプトを生成する",
	"Generate the autocompletion script for %s":                              "%s 用の補完スクリプトを生成する",
	"Help provides help for any command in the application.\n" +
		"Simply type %s help [path to command] for full details.": "任意のコマンドのヘルプを表示します。\n" +
		"詳しくは %s help [コマンドのパス] と入力してください。",
	"Generate the autocompletion script for %s for the specified shell.\n" +
		"See each sub-command's help for details on how to use the generated script.\n": "指定したシェル用に %s の補完スクリプトを生成します。\n" +
		"生成したスクリプトの使い方は、各サブコマンドのヘルプを参照してください。\n",
	"Generate the autocompletion script for the bash shell.\n\n" +
		"This script depends on the 'bash-completion' package.\n" +
		"If it is not installed already, you can install it via your OS's package manager.\n\n" +
		"To load completions in your current shell session:\n\n" +
		"\tsource <(%[1]s completion bash)\n\n" +
		"To load completions for every new session, execute once:\n\n" +
		"#### Linux:\n\n" +
		"\t%[1]s completion bash > /etc/bash_completion.d/%[1]s\n\n" +
		"#### macOS:\n\n" +
		"\t%[1]s completion bash > $(brew --prefix)/etc/bash_completion.d/%[1]s\n\n" +
		"You will need to start a new shell for this setup to take effect.\n": "bash 用の補完スクリプトを生成します。\n\n" +
		"このスクリプトには 'bash-completion' パッケージが必要です。\n" +
		"まだ入っていなければ、OS のパッケージマネージャーでインストールできます。\n\n" +
		"今のシェルで補完を読み込むには:\n\n" +
		"\tsource <(%[1]s completion bash)\n\n" +
		"新しいシェルで毎回読み込むには、次を一度実行します:\n\n" +
		"#### Linux:\n\n" +
		"\t%[1]s completion bash > /etc/bash_completion.d/%[1]s\n\n" +
		"#### macOS:\n\n" +
		"\t%[1]s completion bash > $(brew --prefix)/etc/bash_completion.d/%[1]s\n\n" +
		"設定を反映するには、新しいシェルを開いてください。\n",
	"Generate the autocompletion script for the zsh shell.\n\n" +
		"If shell completion is not already enabled in your environment you will need\n" +
		"to enable it.  You can execute the following once:\n\n" +
		"\techo \"autoload -U compinit; compinit\" >> ~/.zshrc\n\n" +
		"To load completions in your current shell session:\n\n" +
		"\tsource <(%[1]s completion zsh)\n\n" +
		"To load completions for every new session, execute once:\n\n" +
		"#### Linux:\n\n" +
		"\t%[1]s completion zsh > \"${fpath[1]}/_%[1]s\"\n\n" +
		"#### macOS:\n\n" +
		"\t%[1]s completion zsh > $(brew --prefix)/share/zsh/site-functions/_%[1]s\n\n" +
		"You will need to start a new shell for this setup to take effect.\n": "zsh 用の補完スクリプトを生成します。\n\n" +
		"シェルの補完がまだ有効になっていなければ、有効にする必要があります。\n" +
		"次を一度実行してください:\n\n" +
		"\techo \"autoload -U compinit; compinit\" >> ~/.zshrc\n\n" +
		"今のシェルで補完を読み込むには:\n\n" +
		"\tsource <(%[1]s completion zsh)\n\n" +
		"新しいシェルで毎回読み込むには、次を一度実行します:\n\n" +
		"#### Linux:\n\n" +
		"\t%[1]s completion zsh > \"${fpath[1]}/_%[1]s\"\n\n" +
		"#### macOS:\n\n" +
		"\t%[1]s completion zsh > $(brew --prefix)/share/zsh/site-functions/_%[1]s\n\n" +
		"設定を反映するには、新しいシェルを開いてください。\n",
	"Generate the autocompletion script for the fish shell.\n\n" +
		"To load completions in your current shell session:\n\n" +
		"\t%[1]s completion fish | source\n\n" +
		"To load completions for every new session, execute once:\n\n" +
		"\t%[1]s completion fish > ~/.config/fish/completions/%[1]s.fish\n\n" +
		"You will need to start a new shell for this setup to take effect.\n": "fish 用の補完スクリプトを生成します。\n\n" +
		"今のシェルで補完を読み込むには:\n\n" +
		"\t%[1]s completion fish | source\n\n" +
		"新しいシェルで毎回読み込むには、次を一度実行します:\n\n" +
		"\t%[1]s completion fish > ~/.config/fish/completions/%[1]s.fish\n\n" +
		"設定を反映するには、新しいシェルを開いてください。\n",
	"Generate the autocompletion script for powershell.\n\n" +
		"To load completions in your current shell session:\n\n" +
		"\t%[1]s completion powershell | Out-String | Invoke-Expression\n\n" +
		"To load completions for every new session, add the output of the above command\n" +
		"to your powershell profile.\n": "PowerShell 用の補完スクリプトを生成します。\n\n" +
		"今のシェルで補完を読み込むには:\n\n" +
		"\t%[1]s completion powershell | Out-String | Invoke-Expression\n\n" +
		"新しいシェルで毎回読み込むには、上のコマンドの出力を\n" +
		"PowerShell のプロファイルに追加してください。\n",

	// Choosing the language.
	"--lang: %w":    "--lang: %w",
	"GOFT_LANG: %w": "GOFT_LANG: %w",
	"%q is not a language goft speaks (%s | %s)": "%q は goft が使える言語ではありません (%s | %s)",

	// Starting a run.
	"no configuration found; looked at %v (use --config)": "設定ファイルが見つかりません。探した場所: %v（--config で指定してください）",
	"invalid configuration %s:\n%w":                       "設定 %s に誤りがあります:\n%w",
	"--log-level: %w":                                     "--log-level: %w",

	"no job is enabled in %s":                                        "%s で有効なジョブがありません",
	"job %q: not run, since the run was stopped":                     "ジョブ %q: 実行が止められたため、実行していません",
	"job %q: interrupted before the run was complete":                "ジョブ %q: 実行が終わる前に中断されました",
	"job %q: %d file(s) failed":                                      "ジョブ %q: %d 件のファイルが失敗しました",
	"job %q: %d file(s) or directories could not be deleted":         "ジョブ %q: %d 件のファイルまたはディレクトリを削除できませんでした",
	"job %q: %d file(s) not deleted, more than max_delete %d allows": "ジョブ %q: 削除対象の %d 件が max_delete %d を超えたため、削除しませんでした",
	"no job called %q is configured (goft jobs lists them)":          "%q というジョブは設定にありません（goft jobs で一覧を確認できます）",
	"job %q: %w": "ジョブ %q: %w",

	// The Windows service.
	"service.log.path is not set": "service.log.path が設定されていません",
	"job %s: log.path is not set": "ジョブ %s: log.path が設定されていません",
	"a Windows service has no console to log to, so every log needs a file:\n%w": "Windows サービスにはログを出すコンソールがないため、すべてのログにファイルが必要です:\n%w",

	"goft could not start: %s":      "goft を開始できませんでした: %s",
	"goft is running %d job(s): %s": "goft は %d 件のジョブを実行しています: %s",
	"goft stopped":                  "goft が停止しました",

	// goft test.
	"config":        "設定",
	"job":           "ジョブ",
	"recv (delete)": "受信（削除）",
	"send (times)":  "送信（更新日時）",
	"jobs that cannot be used as configured: %s":           "設定どおりに使えないジョブがあります: %s",
	"readable; not writable, which this job needs":         "読み取り可能。書き込みはできません（このジョブには必要です）",
	"readable; not writable, which this job does not need": "読み取り可能。書き込みはできません（このジョブには不要です）",
	"warning":      "警告",
	"local":        "ローカル",
	"resolve":      "解決",
	"connect":      "接続",
	"remote":       "リモート",
	"recv (list)":  "受信（一覧）",
	"send (write)": "送信（書込）",
	"OK":           "OK",
	"NG":           "NG",
	"FAILED":       "失敗",
	"writable":     "書き込み可能",
	"remote path does not exist and has no parent to check": "リモートのパスが存在せず、確かめられる親ディレクトリもありません",
	"cannot reach %s: %v": "%s に到達できません: %v",
	"%s is writable; %s will be created on first transfer": "%s に書き込めます。%s は最初の転送で作成されます",
	"probe directory left behind: %s":                      "確認用のディレクトリが残りました: %s",
	"probe file left behind: %s":                           "確認用のファイルが残りました: %s",
	"set %s, read back %s":                                 "%s を設定し、読み戻すと %s でした",
	"modification times are kept":                          "更新日時を保持できます",
	"readable and writable":                                "読み書き可能",
	"%d entries":                                           "%d 件",
	"remote path does not exist yet":                       "リモートのパスはまだ存在しません",

	// The console.
	"goft %s  %s  (dry-run)":      "goft %s  %s  （ドライラン）",
	"goft %s  %s  (%d files, %s)": "goft %s  %s  （%d 件、%s）",
	"(attempt %d)":                "（%d 回目）",
	"%d files, %s would be transferred (nothing was sent)":                                          "%d 件、%s を転送する予定です（何も送っていません）",
	"%d files: %d transferred (%s), %d skipped, %d failed, %d not started  interrupted after %.1fs": "%d 件: 転送 %d（%s）、スキップ %d、失敗 %d、未着手 %d  %.1f 秒で中断",
	"%d files: %d transferred (%s), %d skipped, %d failed  in %.1fs":                                "%d 件: 転送 %d（%s）、スキップ %d、失敗 %d  %.1f 秒",
	"ok":             "完了",
	"skipped":        "スキップ",
	"failed":         "失敗",
	"already_exists": "転送先に既にある",
	"identical":      "内容が同じ",
	"size_limit":     "サイズ上限を超過",
	"unchanged":      "変更なし",
	"delete":         "削除",
	"deleted":        "削除済み",
	"%d files to delete, more than max_delete %d allows: none would be deleted": "削除対象が %d 件あり max_delete %d を超えるため、1 件も削除しない予定です",
	"%d files to delete, more than max_delete %d allows: none was deleted":      "削除対象が %d 件あり max_delete %d を超えるため、1 件も削除しませんでした",
	"%d files and %d directories would be deleted":                              "ファイル %d 件とディレクトリ %d 件を削除する予定です",
	"%d files and %d directories deleted, %d could not be":                      "ファイル %d 件とディレクトリ %d 件を削除、%d 件は削除できませんでした",
	"%d files unchanged": "%d 件は変更なし",

	// Reading and checking the configuration.
	"%s is a job file from before goft ran several jobs at once: move its settings under jobs:, as one item with a name and a direction": "%s は、goft が複数のジョブを動かすようになる前の形式のジョブファイルです。設定を jobs: の下に、name と direction を持つ1つの項目として移してください",
	"the configuration schema is broken: %w": "設定のスキーマが壊れています: %w",
	"line %d: %w":                            "%d 行目: %w",
	"the file":                               "ファイル全体",
	"job %s":                                 "ジョブ %s",
	"%s is not a setting":                    "%s という設定はありません",
	"%s is not a setting (%s)":               "%s という設定はありません (%s)",
	"%s is not a setting (did you mean %s?)": "%s という設定はありません（%s の書き間違いではありませんか？）",
	"%s is required":                         "%s は必須です",
	"%s is required when %s":                 "%[2]s のときは %[1]s が必須です",
	"%s is not used when %s":                 "%[2]s のときは %[1]s を使いません",
	"%s is %s":                               "%s が %s",
	"%s is set":                              "%s が設定済み",
	"%s must be %s, not %s":                  "%s は%sで書いてください（%sになっています）",
	"%s must be %s, not %s: put the value in quotes":         "%s は%sで書いてください（%sになっています）。値を引用符で囲んでください",
	"%s must be a duration such as 30s, 5m or 1h30m, not %s": "%s は 30s、5m、1h30m のような時間で書いてください（%s になっています）",
	"%s is empty (%s)":      "%s が空です (%s)",
	"%s %s is invalid (%s)": "%s %s は無効です (%s)",
	"%s must be >= %s":      "%s は %s 以上にしてください",
	"%s must be <= %s":      "%s は %s 以下にしてください",
	"%s must not be empty":  "%s は空にできません",
	"%s: %s":                "%s: %s",
	"a section":             "セクション",
	"a list":                "リスト",
	"a string":              "文字列",
	"an integer":            "整数",
	"a number":              "数値",
	"true or false":         "真偽値（true か false）",
	"a boolean":             "真偽値",
	"%s or %s":              "%sか%s",
	"empty":                 "空",
	"job_files %q: %w":      "job_files %q: %w",
	"job_files: %w":         "job_files: %w",
	"%s: a job file holds jobs and nothing else, but it sets %s": "%s: ジョブファイルに書けるのは jobs だけですが、%s が書かれています",
	"%s.rotation %q is invalid (%s)":                             "%s.rotation %q は無効です (%s)",
	"%s.level: %v":                                               "%s.level: %v",
	"%s.%s must be >= 0":                                         "%s.%s は 0 以上にしてください",
	"%s.fields: %q is not a field (%s)":                          "%s.fields: %q という項目はありません (%s)",
	"no jobs are configured in %s":                               "%s にジョブが1つも設定されていません",
	"job %s: %w":                                                 "ジョブ %s: %w",
	"name is required":                                           "name は必須です",
	"name %q contains a control character":                       "name %q に制御文字が含まれています",
	"direction is required (%s)":                                 "direction は必須です (%s)",
	"direction %q is invalid (%s)":                               "direction %q は無効です (%s)",
	"job %q in %s has the same name as job %q in %s (names that differ only in case count as the same)":                                                  "%[2]s のジョブ %[1]q は、%[4]s のジョブ %[3]q と同じ名前です（大文字小文字だけが違う名前も同じとみなします）",
	"jobs %q and %q both take files from %s, and one of them deletes or moves what it sends, so the other would miss files or send them half gone":       "ジョブ %q と %q はどちらも %s からファイルを取り、一方は送ったファイルを削除または移動します。もう一方がファイルを取りこぼすか、途中まで消えたファイルを送ることになります",
	"jobs %q and %q both write to %s, and one of them deletes what its own source does not have there, which includes everything the other one writes":   "ジョブ %q と %q はどちらも %s に書き込み、一方は自分の送信元にないファイルをそこから削除します。もう一方が書き込むファイルはすべて削除の対象になります",
	"job %q moves what it has sent to %s, where job %q deletes everything its own source does not have":                                                  "ジョブ %q は送信済みのファイルを %s に移しますが、そこではジョブ %q が、自分の送信元にないものをすべて削除します",
	"log file %s is among the files job %q deletes or moves from %s: keep the log somewhere else, or leave it out with exclude (one of its names is %s)": "ログファイル %s は、ジョブ %q が %s から削除・移動するファイルに含まれます。ログを別の場所に置くか、exclude で除外してください（実際のファイル名の例: %s）",
	"jobs pass files round in a loop: %s": "ジョブがファイルを循環させています: %s",
	"log file %s is written by %s and %s with different rotation settings; one file is rotated one way": "ログファイル %s に %s と %s が異なるローテーション設定で書いています。1つのファイルのローテーション方法は1つにしてください",

	// Locks.
	"another goft process is running it":    "別の goft プロセスが実行中です",
	"another goft process is writing to it": "別の goft プロセスが書き込み中です",
	"log file %s: %w":                       "ログファイル %s: %w",
	"lock directory %s: %w":                 "ロックのディレクトリ %s: %w",
	"lock %s: %w":                           "ロック %s: %w",
	"lock directory %s is not a directory; set service.lock_dir":                                "ロックのディレクトリ %s はディレクトリではありません。service.lock_dir を設定してください",
	"lock directory %s belongs to another account; set service.lock_dir":                        "ロックのディレクトリ %s は別のアカウントのものです。service.lock_dir を設定してください",
	"lock directory %s is open to other accounts (%v); set service.lock_dir":                    "ロックのディレクトリ %s は他のアカウントにも開かれています（%v）。service.lock_dir を設定してください",
	"%w (accounts that share locks need a lock directory shared with a group they are both in)": "%w（複数のアカウントでロックを共有するには、両方が属するグループと共有したロック用ディレクトリが必要です）",
	"log file %s cannot be written: %w":                                                         "ログファイル %s に書き込めません: %w",
	"not an ordinary file":                                                                      "通常のファイルではありません",
	"the file has other names (hard links); remove it":                                          "このファイルには別の名前（ハードリンク）があります。削除してください",
	"%w (pid %s)":                                     "%w（pid %s）",
	"read config: %w":                                 "設定ファイルを読めません: %w",
	"parse config %s: %w":                             "設定ファイル %s を解析できません: %w",
	"config %s: %w":                                   "設定ファイル %s: %w",
	"decode config %s: %w":                            "設定ファイル %s の値を読み取れません: %w",
	"environment variables are not set: %s":           "環境変数が設定されていません: %s",
	"%q is invalid (debug | info | warn | error)":     "%q は無効です (debug | info | warn | error)",
	"local.path is required":                          "local.path は必須です",
	"local.path %q: %v":                               "local.path %q: %v",
	"local.path %q is not a directory":                "local.path %q はディレクトリではありません",
	"remote.path is required":                         "remote.path は必須です",
	"remote.port %d is out of range":                  "remote.port %d は範囲外です",
	"remote.protocol is required (%s)":                "remote.protocol は必須です (%s)",
	"remote.protocol %q is invalid (%s)":              "remote.protocol %q は無効です (%s)",
	"remote.share is required for protocol smb":       "protocol が smb のときは remote.share が必須です",
	"remote.host is required":                         "remote.host は必須です",
	"remote.connect_timeout must be > 0":              "remote.connect_timeout は 0 より大きくしてください",
	"remote.io_timeout must be >= 0 (0 turns it off)": "remote.io_timeout は 0 以上にしてください（0 で無効）",
	"remote.bandwidth_limit_mibs must be 0 or >= %v":  "remote.bandwidth_limit_mibs は 0（制限なし）か %v 以上にしてください",
	"remote.%s is not used with protocol local":       "protocol が local のときは remote.%s を使いません",
	"remote.%s is only used with protocol ftps":       "remote.%s を使うのは protocol が ftps のときだけです",
	"remote.path %q is not a directory":               "remote.path %q はディレクトリではありません",
	"remote.path %q: %v":                              "remote.path %q: %v",
	"remote.path %q is inside local.path %q: the two sides of a transfer must be separate directories": "remote.path %q が local.path %q の中にあります。転送の両側は別々のディレクトリにしてください",
	"local.path %q is inside remote.path %q: the two sides of a transfer must be separate directories": "local.path %q が remote.path %q の中にあります。転送の両側は別々のディレクトリにしてください",
	"verify %q is invalid (%s)":                    "verify %q は無効です (%s)",
	"on_exists %q is invalid (%s)":                 "on_exists %q は無効です (%s)",
	"post_action %q is invalid (%s)":               "post_action %q は無効です (%s)",
	"move_to is required when post_action is move": "post_action が move のときは move_to が必須です",
	"move_to %q: %v":                               "move_to %q: %v",
	"move_to %q must not be inside local.path %q: moved files would be picked up again on the next cycle":                                                            "move_to %q を local.path %q の中にはできません。移動したファイルを次の周期でまた拾ってしまいます",
	"remove_empty_dirs needs post_action delete or move: with none the source files stay where they are, so no directory ever becomes empty":                         "remove_empty_dirs には post_action の delete か move が必要です。none では送信元のファイルがその場に残るので、ディレクトリが空になることはありません",
	"on_exists: update needs post_action none: it keeps a copy in step with its source, and a source deleted or moved once sent leaves nothing to keep in step with": "on_exists の update には post_action の none が必要です。update は送信元に合わせて複製を保つ設定で、送信後に送信元を削除・移動すると合わせる相手がなくなります",
	"delete_extraneous needs post_action none: a source deleted or moved once sent would have its copy deleted on the next cycle":                                    "delete_extraneous には post_action の none が必要です。送信後に送信元を削除・移動すると、次の周期でその複製が削除されてしまいます",
	"max_delete must be >= 0 (0 means no limit)":                                    "max_delete は 0 以上にしてください（0 で上限なし）",
	"max_delete limits delete_extraneous, which is not set":                         "max_delete は delete_extraneous の上限ですが、delete_extraneous が設定されていません",
	"retry.max_attempts must be >= 1 (1 disables retrying)":                         "retry.max_attempts は 1 以上にしてください（1 で再試行しない）",
	"retry.interval must be >= 0":                                                   "retry.interval は 0 以上にしてください",
	"retry.backoff must be >= 1":                                                    "retry.backoff は 1 以上にしてください",
	"max_file_size_mb must be >= 0":                                                 "max_file_size_mb は 0 以上にしてください",
	"workers must be >= 1":                                                          "workers は 1 以上にしてください",
	"poll_interval must be > 0":                                                     "poll_interval は 0 より大きくしてください",
	"config %s: job %s: schedule must not be empty":                                 "設定ファイル %s: ジョブ %s: schedule を空にはできません",
	"schedule %q cannot be used: %w":                                                "schedule の %q は使えません: %w",
	"it is empty":                                                                   "空です",
	"a time zone cannot be given here: the times are those of this machine's clock": "ここではタイムゾーンを指定できません。時刻はこのマシンの時計のものです",
	"it is not one of %s":                                                           "%s のどれでもありません",
	"it has %d fields, not the five of a crontab: minute, hour, day of the month, month and day of the week":                                "項目が %d 個あります。crontab と同じ5個（分、時、日、月、曜日）で書いてください",
	"the days of the week are 0 to 6, or SUN to SAT: Sunday is 0":                                                                           "曜日は 0 から 6 か、SUN から SAT で書いてください。日曜日は 0 です",
	"there is no such date, so the job would never run":                                                                                     "該当する日付がないため、ジョブは一度も動きません",
	"%s: %q is not a valid pattern: a set of characters is written [0-9], and \\ goes before a character that stands for itself, as in \\[": "%s: %q はパターンとして正しくありません。文字の集合は [0-9] のように書き、[ などをそのままの文字として使うときは \\[ のように前に \\ を付けてください",
	"stable_duration must be >= 0":                                                                                                                 "stable_duration は 0 以上にしてください",
	"post_action: move is only supported for send; use none or delete for recv":                                                                    "post_action の move は send でしか使えません。recv では none か delete を使ってください",
	"stable_duration is 0: files that are still being written may be transferred":                                                                  "stable_duration が 0 です。書き込み中のファイルを転送するおそれがあります",
	"insecure_skip_host_key_check is enabled: the remote host key is not verified":                                                                 "insecure_skip_host_key_check が有効です。リモートのホスト鍵を検証しません",
	"remove_empty_dirs has nothing to do without recursive: only subdirectories are removed, and without recursion none are visited":               "recursive がないと remove_empty_dirs は何もしません。削除するのはサブディレクトリだけで、再帰しなければサブディレクトリを辿らないためです",
	"delete_extraneous has no max_delete: a source that only looks empty, an unmounted disk say, would have everything at the destination deleted": "delete_extraneous に max_delete がありません。マウントが外れたディスクなど、空に見えるだけの送信元でも、転送先のファイルがすべて削除されます",

	// Transferring.
	"the source changed while it was being transferred":                                                 "転送中に送信元が変わりました",
	"%s gives no modification time for %s, which on_exists: update compares":                            "%s は %s の更新日時を返しません。on_exists の update は更新日時を比較します",
	"%w: %s and %s differ only in case, which the destination does not distinguish, so neither is sent": "%w: %s と %s は大文字と小文字しか違わず、転送先では区別されないため、どちらも送りません",
	"%w: %d bytes when it settled, %d read":                                                             "%w: 安定した時点では %d バイト、読み取ったのは %d バイト",
	"%w: %d bytes when it settled, %d now":                                                              "%w: 安定した時点では %d バイト、現在は %d バイト",
	"%w: %s before it was read, %s now":                                                                 "%w: 読み取る前は %s、現在は %s",
	"%d bytes":                                                                                          "%d バイト",
	"%d bytes modified at %s":                                                                           "%d バイト（更新日時 %s）",
	"nothing was deleted, because this directory could not be listed: %w":                               "このディレクトリの一覧を取得できなかったため、何も削除しませんでした: %w",
	"list %s: %w": "%s の一覧: %w",
	"%q cannot be named over ftp, where a line break ends the command: %w":                            "%q は ftp では指定できません。改行でコマンドが終わってしまうためです: %w",
	"the server listed %q, which is not the name of a file in a directory; nothing it listed is used": "サーバーの一覧に、ディレクトリ内のファイルの名前ではない %q が含まれていました。この一覧は使いません",
	"%w (could not clear the destination first: %w)":                                                  "%w（先に転送先を消せませんでした: %w）",
	"unknown post_action %q":                           "post_action %q は不明です",
	"post_action: move requires a local sending side":  "post_action の move は、送信側がローカルのときしか使えません",
	"move target %s: %w":                               "移動先 %s: %w",
	"hash source: %w":                                  "送信元のハッシュを計算できません: %w",
	"hash destination: %w":                             "転送先のハッシュを計算できません: %w",
	"unknown verify method %q":                         "verify %q は不明な方式です",
	"size mismatch: sent %d bytes, destination has %d": "サイズが一致しません: 送ったのは %d バイト、転送先は %d バイト",
	"hash mismatch: sent %s, destination has %s":       "ハッシュが一致しません: 送ったのは %s、転送先は %s",

	// Connecting.
	"unsupported protocol %q":                                      "未対応のプロトコルです: %q",
	"no usable connection within connect_timeout %v: %w":           "connect_timeout %v 以内に接続を確立できませんでした: %w",
	"remote.path %s: %w":                                           "remote.path %s: %w",
	"the connection stalled":                                       "接続が止まりました",
	"%w: nothing moved for %v, so the connection was dropped":      "%w: %v のあいだデータが流れなかったため、接続を切りました",
	"%w: nothing moved for %v, so the connection was dropped (%v)": "%w: %v のあいだデータが流れなかったため、接続を切りました（%v）",
	"dial %s: %w": "%s に接続できません: %w",
	"no ftp credentials for %s: set remote.user and remote.password, or add a machine entry to ~/.netrc": "%s の ftp の資格情報がありません。remote.user と remote.password を設定するか、~/.netrc に machine の行を追加してください",
	"ftp login as %s on %s: %w":                  "%[2]s に %[1]s としてログインできません: %[3]w",
	"remote.ca_file: %w":                         "remote.ca_file: %w",
	"remote.ca_file %s holds no PEM certificate": "remote.ca_file %s に PEM 形式の証明書がありません",
	"%w: if a private CA signed the server's certificate, set remote.ca_file to that CA's certificate": "%w: サーバー証明書がプライベート CA の署名なら、remote.ca_file にその CA の証明書を指定してください",
	"%w: no CA in remote.ca_file %s signed the server's certificate":                                   "%w: サーバー証明書は remote.ca_file %s のどの CA の署名でもありません",
	"no smb credentials for %s: set remote.user and remote.password, or register %q with cmdkey":       "%s の smb の資格情報がありません。remote.user と remote.password を設定するか、cmdkey で %q を登録してください",
	"smb session with %s: %w":           "%s との SMB セッションを確立できません: %w",
	"mount share %q on %s: %w":          "%[2]s の共有 %[1]q をマウントできません: %[3]w",
	"%s is a file, not a directory: %w": "%s はディレクトリではなくファイルです: %w",
	"%w: the server offers neither MFMT nor MDTM to set a file's modification time": "%w: サーバーにはファイルの更新日時を設定する MFMT も MDTM もありません",
	"could not set the modification time: %w":                                       "更新日時を設定できません: %w",
	"no sftp authentication available: set remote.private_key or remote.password, provide an IdentityFile in ssh_config, or load a key into ssh-agent": "sftp の認証手段がありません。remote.private_key か remote.password を設定するか、ssh_config に IdentityFile を書くか、ssh-agent に鍵を読み込んでください",
	"ssh handshake with %s: %w":      "%s との SSH ハンドシェイクに失敗しました: %w",
	"start sftp subsystem on %s: %w": "%s で sftp サブシステムを開始できません: %w",
	"no known_hosts file to verify the host key against; set remote.known_hosts or remote.insecure_skip_host_key_check": "ホスト鍵を検証する known_hosts ファイルがありません。remote.known_hosts か remote.insecure_skip_host_key_check を設定してください",
	"read known_hosts %s: %w":   "known_hosts %s を読めません: %w",
	"record host key in %s: %w": "ホスト鍵を %s に記録できません: %w",
	"create known_hosts %s: %w": "known_hosts %s を作成できません: %w",

	// Names Windows cannot store.
	"%q cannot be stored on windows: %s: %w":                                          "%q は Windows に保存できません: %s: %w",
	`":" would open an NTFS alternate data stream rather than name a file`:            `":" は名前ではなく NTFS の代替データストリームを開いてしまいます`,
	`"\" separates directories here rather than being part of a name`:                 `"\" はここでは名前の一部ではなく、ディレクトリの区切りになります`,
	"%q is not allowed in a file name":                                                "%q はファイル名に使えません",
	"the control character %U is not allowed in a file name":                          "制御文字 %U はファイル名に使えません",
	"a trailing dot is dropped, so the file would be stored under a different name":   "末尾のドットは取り除かれるので、別の名前で保存されてしまいます",
	"a trailing space is dropped, so the file would be stored under a different name": "末尾の空白は取り除かれるので、別の名前で保存されてしまいます",
	"%q is a reserved device name, whatever extension follows it":                     "%q は予約されたデバイス名です（拡張子が付いていても同じです）",

	// Credentials and ssh_config.
	"open netrc %s: %w":  "netrc %s を開けません: %w",
	"parse netrc %s: %w": "netrc %s を解析できません: %w",
	"%s is readable by other users (mode %04o); chmod 600 it": "%s は他のユーザーから読めます（モード %04o）。chmod 600 してください",
	"open ssh_config %s: %w":                                  "ssh_config %s を開けません: %w",
	"parse ssh_config %s: %w":                                 "ssh_config %s を解析できません: %w",
	"ssh_config Port %q: %w":                                  "ssh_config の Port %q: %w",
	"%v; none of its settings apply (only Match host and Match all are understood, so put what the job needs in the job file)":                      "%v。このファイルの設定は一切適用しません（解釈できる Match は host と all だけなので、ジョブに必要な設定はジョブファイルに書いてください）",
	"ssh_config %s %q is not supported; connecting directly":                                                                                        "ssh_config の %s %q には対応していません。直接接続します",
	"ssh_config sets StrictHostKeyChecking %s: the host key will not be verified":                                                                   "ssh_config で StrictHostKeyChecking %s が設定されています。ホスト鍵を検証しません",
	"ssh_config sets StrictHostKeyChecking %s: the key of a host not yet in %s will be accepted and recorded there; a changed key is still refused": "ssh_config で StrictHostKeyChecking %s が設定されています。%s にまだ載っていないホストの鍵は受け入れてそこに記録します。鍵が変わったホストは引き続き拒否します",
	"skipping the key %s: %v": "鍵 %s を使いません: %v",
	"it is passphrase protected and private_key_passphrase is not set":                                  "パスフレーズで保護されており、private_key_passphrase が設定されていません",
	"it is passphrase protected, private_key_passphrase is not set, and the ssh-agent does not hold it": "パスフレーズで保護されており、private_key_passphrase が設定されておらず、ssh-agent も保持していません",
	"parse private key %s: %w": "秘密鍵 %s を読み取れません: %w",

	// ssh-agent.
	"the ssh-agent at %s cannot be used, so none of its keys are offered: %v": "%s の ssh-agent を使えないため、その鍵は使いません: %v",
	"holds 1 key":                                    "鍵を 1 本保持",
	"holds %d keys":                                  "鍵を %d 本保持",
	"offers %d of the 1 key it holds":                "保持する鍵 1 本のうち %d 本を使用",
	"offers %d of the %d keys it holds":              "保持する鍵 %[2]d 本のうち %[1]d 本を使用",
	"ssh-agent %s: %w":                               "ssh-agent %s: %w",
	"ssh-agent pipe %s will not take a deadline: %w": "ssh-agent のパイプ %s に期限を設定できません: %w",
	"%w (the agent of an MSYS or Cygwin shell listens on a socket Windows cannot connect to; the OpenSSH agent for Windows listens on %s)": "%w（MSYS や Cygwin のシェルのエージェントは、Windows から接続できないソケットで待ち受けています。Windows 用 OpenSSH のエージェントは %s で待ち受けています）",
}
