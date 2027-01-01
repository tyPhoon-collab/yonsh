# yonsh

Yon Shell（yonsh）は、AI コーディングエージェント向けの非対話シェルだ。
**コマンドの実行と、出力を読む操作を分ける。**
コマンドの解釈と実行は既存のシェルに任せ、yonsh は出力を保存し、エージェントに一度に返す量を制限する。

たとえば、テストの成否だけを知りたいときは `!` で実行する。
成功したら長いログをコンテキストに入れずに先へ進める。
あとから「追加したテストも走ったか」と気になったら、`@` で同じ実行のログを検索できる。

```sh
yonsh -c '! go test -v ./...'
# exit 0
# 1023 bytes omitted (@ a1b2c3d4e5f60708)

yonsh -c '@ a1b2c3d4e5f60708 | grep TestReplay'
# exit 0
# === RUN   TestReplay
# --- PASS: TestReplay (0.09s)
```

2 回目の呼び出しでは、実行 ID を使って保存済みのログを `grep` に渡す。
テストをやり直す必要はない。

## 三つの実行と一つの参照

名前の「yon」は、実行を指示する三つの記号と、結果を参照する一つの記号を合わせた「四（よん）」に由来する。
入力の先頭で、エージェントが何を受け取りたいかを指定する。

| 記号 | 目的 | 最初に返すもの |
| --- | --- | --- |
| `?` | 出力を読む | 終了状態と出力 |
| `!` | 成否を確かめる | 成功時は終了状態と、出力を伏せた場合は実行 ID。失敗時は `?` と同じ |
| `&` | 終了を待たずに起動する | ログの確認や停止に使える実行 ID |
| `@` | 履歴を調べる | 引数なしなら履歴一覧、ID を指定するとその実行の保存済み出力 |

出力を表示するときは、応答が 4 KiB に収まれば全文を返す。
超えたら先頭や末尾だけを抜き出さず、本文の代わりに実行 ID と出力サイズを返す。
この上限は最終応答だけに適用し、`grep` などのパイプ先には表示用に加工する前の保存済み出力を渡す。

## インストール

現在の対応環境は macOS（arm64）と Linux（amd64 / arm64）、委譲先は Bash のみ。

### mise

```sh
mise use -g github:tyPhoon-collab/yonsh
```

### GitHub Releases

[Releases](https://github.com/tyPhoon-collab/yonsh/releases) から対象 OS/Arch のアーカイブを展開し、`yonsh` を `PATH` の通った場所へ置く。

### go install

C コンパイラ（SQLite 用の cgo）が必要。

```sh
CGO_ENABLED=1 go install github.com/tyPhoon-collab/yonsh@latest
```

## 基本的な使い方

```sh
yonsh --version
yonsh -c '! printf hello'
yonsh -c '@'
yonsh -c '@ ID'
yonsh -c '@ ID --stdout | head -c 200'
yonsh -c '& sleep 60'
yonsh -c '! stop ID'
```

`&` で起動したプロセスは呼び出し元が終了しても動き続ける。
`! stop ID` は対象の実行に停止要求を記録し、新しい履歴は作らない。

MCP サーバー（`yonsh mcp`）、Pi の `shellPath` 差し替え、スキル [SKILL.md](skills/yonsh/SKILL.md) の配置は [エージェントとの統合と運用](docs/integration.md) を参照。
`yonsh read` や `yonsh history` の使い方も同じ文書にまとめている。

## ドキュメント

- [エージェントとの統合と運用](docs/integration.md)：MCP、Pi 差し替え、スキル配置、履歴参照、適用範囲。
- [製品仕様](docs/PRD.md)：入力の解釈、出力の上限、履歴の共有範囲。
- [実行履歴のスキーマ](docs/schema.md)：ER 図と状態遷移図。
- [MVP 検証](docs/MVP.md)：Bash やハーネスとの統合、容量の境界、障害時の挙動。

## 開発と検証

Unix 環境で mise を有効にし、Bash と C コンパイラを用意する。

```sh
mise trust
mise install
just test
just check
```

## ライセンス

[MIT](LICENSE)
