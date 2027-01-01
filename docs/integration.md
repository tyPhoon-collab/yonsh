# エージェントとの統合と運用

yonsh を AI コーディングエージェントの実行環境に組み込む方法は、大きく次の 2 系統に分かれる。

1. **シェル差し替え型（Pi 等）**：ハーネスの実行シェル自体を `yonsh` に差し替える。
2. **MCP サーバー型（AGY 系 / Codex 系等）**：`yonsh mcp` を MCP ツールとして登録する。

どちらも [skills/yonsh/SKILL.md](../skills/yonsh/SKILL.md) をあわせて配置すると、記号の使い分けと `@ ID` の読み戻しが安定する。

## 1. シェル差し替え型

### Pi

`~/.pi/agent/settings.json` の `shellPath` に `yonsh` を指定し、`skills` にスキルディレクトリを追加する。

```json
{
  "shellPath": "yonsh",
  "skills": [
    "/path/to/yonsh/skills/yonsh"
  ]
}
```

`shellPath` を差し替えると、エージェントは外側の `yonsh -c` を付けず `? git status` のように直接入力する。
記号のない内部コマンドも拒否されるため、差し替え前にハーネスの呼び出し方を確認する。

## 2. MCP サーバー型

`yonsh mcp` は標準入出力（stdio）で MCP サーバーを起動し、`yonsh` ツール（`mode`, `command`, `cwd`）を提供する。

MCP を登録するだけではエージェントが標準のシェル実行ツールを使い続けることがある。
グローバルルールや `AGENTS.md` に「`yonsh` MCP が使える環境では原則 `yonsh` ツールを使う」旨を添え、[skills/yonsh/SKILL.md](../skills/yonsh/SKILL.md) をハーネスのスキルディレクトリ（例：`~/.agents/skills/yonsh/`）に配置する。

### AGY 系（Antigravity 等 / JSON 設定）

`~/.gemini/antigravity/mcp_config.json` などの MCP 設定ファイルに追加する。

```json
{
  "mcpServers": {
    "yonsh": {
      "command": "yonsh",
      "args": ["mcp"]
    }
  }
}
```

### Codex 系（TOML 設定）

CLI から登録する。

```sh
codex mcp add yonsh -- yonsh mcp
```

または `~/.codex/config.toml` に直接追記する。

```toml
[mcp_servers.yonsh]
command = "yonsh"
args = ["mcp"]
```

## 3. 既存シェルからの明示呼び出し

シェル差し替えや MCP を使わない環境では、`yonsh -c '? git status'` のように明示的に呼び出す。
yonsh を通したコマンドだけが出力制限と履歴保存の対象になる。

## 他のコマンドから履歴を読む

`yonsh history` は履歴一覧を、`yonsh read ID [--stdout|--stderr]` は保存した出力を返す。
どちらも新しい履歴を作らず、表示用の整形や 4 KiB の上限を適用しない。
参照に失敗すると非ゼロで終了し、単独で呼び出した場合は標準エラー出力に理由を示す。

```sh
yonsh history | head
yonsh read ID --stdout | grep error
yonsh -c '! @ ID --stdout | grep -q error'
yonsh -c '? diff <(yonsh read ID1) <(yonsh read ID2)'
```

`-c` では入力の先頭、または `?`、`!`、`&` の直後にある独立した `@` だけが短縮記法になる。
コマンドの途中では `yonsh read` や `yonsh history` を明示する。

## 履歴の保存先と適用範囲

- コマンド、開始時の作業ディレクトリ、委譲先シェル、出力は `$XDG_CACHE_HOME/yonsh/history.sqlite3`（既定は `~/.cache/yonsh/history.sqlite3`）に平文で残る。
- 同じ履歴を共有する OS ユーザーは、別の作業ディレクトリのログも読め、継続実行を停止できる。
- 停止とキャンセルの対象は管理するプロセスグループ内に限る。
- Bash のファイル記述子 3 は参照失敗の通知に使う。
