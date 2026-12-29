# yonsh をビルドする
build:
    @go build -o yonsh .

# 入力を yonsh に渡す（省略時は履歴を表示）
[positional-arguments]
run input='@': build
    @./yonsh -c "$1"

# テストを実行する
test:
    go test ./...

# Go のソースを整形する
fmt:
    hk -q fix --all --step go_fmt

# 整形、静的解析、データ競合を検査する
check:
    hk -q check --all
    # テストが別途ビルドする CLI にも Race Detector を適用する
    GOFLAGS=-race GORACE=atexit_sleep_ms=0 go test ./...
