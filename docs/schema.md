# 実行履歴のスキーマ

yonsh は、シェルにコマンドの実行を委譲しようとした単位で `runs` に 1 行を作る。
パイプライン全体で 1 件とし、出力がなくても記録する。
先頭記号の欠落など、委譲を試みる前に拒否した入力は記録しない。

## 実行と出力の関係

```mermaid
erDiagram
    runs ||--o{ chunks : "出力を持つ"
    runs {
        TEXT id PK
        TEXT mode
        TEXT command
        TEXT state
        INTEGER exit_code
        INTEGER stop_requested
        TEXT source_issue
        TEXT output_issue
        INTEGER size_bytes
    }
    chunks {
        TEXT run_id PK, FK
        INTEGER seq PK
        INTEGER stream
        BLOB data
    }
    usage {
        INTEGER id PK
        INTEGER used_bytes
    }
```

図は主要なカラムを示す。
型、制約、インデックスの定義は [schema.sql](../internal/history/schema.sql) を参照。

`chunks` には、表示用に加工する前のバイト列を読み取った単位で追記する。
`seq` は同じ実行内で stdout と stderr を通して振るため、両方を読み取り順に再生できる。
片方だけを読むときは `stream` で絞る。
実行を削除すると、その出力も外部キーの制約で削除される。

`usage` は個々の実行に紐づかない。
出力を追記するたびに履歴全体を走査せずに済むよう、`runs.size_bytes` の合計を 1 行に保持する。
この合計は入力やメタデータを含む保存予算の使用量で、SQLite のファイルサイズとは異なる。

## 実行状態と終了コード

```mermaid
stateDiagram-v2
    [*] --> running : 起動に先立って履歴を作成
    running --> finished : 終了コードを取得
    running --> not_started : 起動に失敗
    running --> unknown : 監視を失い結果が不明
```

`running` はシェルの起動前から使うため、サービスが利用可能になったことを示さない。
`exit_code` に整数が入るのは `finished` のときだけで、それ以外は `NULL` になる。
たとえば、シェルを起動できなければ `not_started` だが、起動したシェルがコマンドを見つけられずに終了コード 127 を返せば `finished` になる。

停止要求を受け付けても、対象の実行が停止処理より先に自力で終了することがある。
そのため、受付時には `stop_requested` を 1 にし、`state` と `exit_code` は書き換えない。

## ログを検索してから停止する例

継続実行の ID を A、検索の ID を B とする。
A が `ready` と `error: retry` の 2 行を出力した後、次のようにログを調べる。

| 入力 | 履歴への反映 |
| --- | --- |
| `& npm run dev` | A を作成し、ログを A の出力として追記する |
| `@ A` | A の保存済みの 2 行を読む |
| `@ A \| grep error` | B を作成し、一致した `error: retry` の 1 行を B の出力として保存する |
| `! stop A` | 要求を受け付けたら A の `stop_requested` を 1 にする |
| `@ A`（終了後） | A の終了結果と停止要求の有無を確認し、ログを読み直す |

履歴に残るのは A と B の 2 件だ。
B の `command` には展開前の `@ A | grep error` が残るが、A への外部キーはない。
容量の都合で A が削除されても、B が残っていれば検索結果を読み直せる。

## 参照元の問題と出力保存の問題

検索結果を判断するには、検索対象と検索結果のどちらが欠けたのかを区別する必要がある。

- **`source_issue`**：参照に失敗した、または参照元の記録が不完全だったことを示す。
- **`output_issue`**：今回の出力を保存しきれなかった理由を示す。

たとえば A のログが保存上限で途切れていて、B の検索結果も容量不足で途切れた場合、B には `source_issue = 'source_incomplete'` と `output_issue = 'history_full'` が両方残る。
この場合も、B の終了コードはシェルが返した値のままだ。
各列の `NULL` は、その種類の問題が記録されていないことを示す。
