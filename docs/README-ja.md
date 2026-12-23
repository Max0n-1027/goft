# goft のドキュメント

[English](README.md)

goft の概要、インストール方法、最初の転送までは [README](../README-ja.md) にあります。

## 準備する

- [設定](configuration-ja.md): 全設定と既定値、設定ファイルの探し方と検査、エディタでの検証、バージョンアップ
- [サーバーへの接続](connections-ja.md): 資格情報の取り方、FTP、FTPS、SMB、ローカルのディレクトリ間のコピー、タイムアウト、帯域
- [SFTP](sftp-ja.md): 鍵、ssh-agent、ホスト鍵、`~/.ssh/config`
- [サービスとして動かす](service-ja.md): systemd、Windows、ロック、停止
- [決まった時刻に動かす](schedule-ja.md): cron 式、cron、systemd timer、Windows のタスク スケジューラ

## 動作を理解する

- [コマンドと出力](commands-ja.md): コマンド、フラグ、終了コード、画面の表示
- [ファイルが転送される流れ](transfer-ja.md): 対象の選び方、検証、名前の変更、再試行
- [転送先を同じ状態に保つ](sync-ja.md): 変わったものだけを送り、なくなったものを削除する
- [ログ](logging-ja.md): レコード、項目、レベル、ローテーション、検索
- [困ったときは](troubleshooting-ja.md): 症状ごとの原因と対処

## goft を開発する

- [開発](development-ja.md): ビルド、テスト、リリース、ドキュメントの保守

[goft.example.yaml](../goft.example.yaml) は注釈付きの設定例、[schema/goft.schema.json](../schema/goft.schema.json) は設定の形式をエディタに伝えるための JSON Schema です。

どのページにも英語版があり、日本語版は名前の最後に `-ja` が付いています。出力の例は実際に実行して得たもので、パス・ホスト名・ポート・ユーザー名だけを書き換えています。
