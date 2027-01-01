# 走行実験マネージャーの設計

屋外からの操作を開始と終了の各1回に抑え、Windows PC 上で Unity のログ、OBS の録画、実験条件を同じ実験 ID に結び付ける。1台の PC で同時に管理する試行は1件とする。

この文書は実装の構成、処理の順序、失敗時の判断を説明する。ビルド、環境変数、OBS の設定、実機確認と復旧の手順は [README](../README.md) にまとめている。

## システム構成

```mermaid
flowchart TB
    Phone["iPhone / Safari"]
    Stream["走行データ配信サーバー"]
    subgraph PC["Windows PC（ログイン中のデスクトップ）"]
        Serve["Tailscale Serve"]
        HTTP["Go HTTP サーバー / Web UI"]
        Manager["実験マネージャー"]
        Unity["Unity クライアント"]
        OBS["OBS Studio"]
        Files[("実験 ID ごとのフォルダ")]
        Serve -->|HTTP 127.0.0.1| HTTP
        HTTP -->|開始・終了・状態取得| Manager
        Manager -->|プロセス制御| Unity
        Manager -->|goobs / WebSocket| OBS
        Unity -.->|ウィンドウの映像| OBS
        Unity -->|JSONL| Files
        OBS -->|録画ファイル| Files
        Manager -->|config.json の保存・成果物の検査| Files
    end
    Phone <-->|tailnet / HTTPS| Serve
    Stream -->|走行データ| Unity
```

- **遠隔操作**　Go の HTTP サーバーは `127.0.0.1` だけで待ち受ける。Web UI と API は同一オリジンで提供する。アプリ独自のログイン機能はなく、遠隔からのアクセス制限は tailnet 側で行う。
- **記録の継続**　開始・終了の受付と実行を分ける。PC 上のワーカーが HTTP リクエストの寿命に依存せず処理を続けるため、iPhone のロックや回線切断で記録は止まらない。
- **録画対象**　OBS は常駐し、シーンとソースは利用者が事前に設定する。管理アプリは保存先と録画を制御する。シーンの自動選択や、映像が黒画面かどうかの判定は行わない。
- **認証情報**　OBS 接続には環境変数 `OBS_PASSWORD` を使用する。パスワードは HTTP 応答や実験ファイルに含めず、Unity の子プロセスにも引き継がない。

## ディレクトリ構成と責務

```text
cmd/experiment-manager/
└── main.go                  起動、設定の読み込み、ロガーの初期化
internal/
├── config/
│   └── config.go            環境変数の解析、入力検査、パスの絶対化
├── experiment/
│   ├── manager.go           試行の排他制御、状態遷移、監視、終了処理
│   └── store.go             ID 生成、保存先の確保、メタデータとファイルの検査
├── obs/
│   └── client.go            goobs による接続、事前確認、保存先変更、録画制御
├── server/
│   ├── server.go            HTTP サーバーと監視処理の起動・終了
│   ├── routes.go            HTTP メソッド、パス、ハンドラの対応付け
│   ├── handler.go           静的ファイルの配信、JSON の検査と応答
│   ├── middleware.go        アクセスログと panic からの復旧
│   └── web/
│       ├── index.html       操作画面
│       ├── style.css        スマートフォン向けのレイアウト
│       └── app.js           状態取得、表示更新、開始・終了の送信
└── unity/
    ├── process.go           子プロセスの起動、準備確認、終了待ち
    ├── log.go               JSONL の先頭行確認と終了後の全行検査
    ├── close_windows.go     対象 PID のウィンドウに WM_CLOSE を送信
    └── close_other.go       Windows 以外での割り込み通知
```

[experiment.Manager](../internal/experiment/manager.go) が処理順序を決め、Unity と OBS の操作をそれぞれ `Player` と `Recorder` インターフェースに分ける。この境界でテスト用の実装に差し替え、Windows 固有の処理を使わずに失敗時の遷移を検証できる。テストファイルは各パッケージ内に置く。

## 実験開始

以下の図は正常時の流れを示す。開始を受け付けた時点で ID が確定する。録画開始の確認はその後に行う。

```mermaid
sequenceDiagram
    participant UI as iPhone
    participant M as 管理アプリ
    participant F as 保存先
    participant U as Unity
    participant O as OBS
    UI->>M: POST /api/experiments/start
    M->>M: 開始可否を検査し ID を生成
    M-->>UI: 202 starting と実験 ID
    M->>F: .active、ID フォルダ、初期 config.json を作成
    M->>O: 対応 API、録画状態、保存先を確認
    M->>U: ID、親フォルダ、接続先を指定して起動
    U->>F: JSONL に session_start を記録
    M->>F: 先頭行のイベントと ID を照合
    M->>O: 録画状態と保存先を再確認
    M->>F: 元の録画保存先を保存
    M->>O: SetRecordDirectory と設定の読み戻し
    M->>O: StartRecord
    M->>O: GetRecordStatus
    O-->>M: 録画中かつ一時停止なし
    M->>F: startedAt と running を保存
    UI->>M: GET /api/status
    M-->>UI: 200 running
```

### Unity の準備条件

`os/exec` で `-experimentId`、`-experimentLogDir`、`-serverUrl` を個別の引数として渡す。Unity が親フォルダに ID を付加するため、`-experimentLogDir` には `EXPERIMENT_ROOT` の絶対パスを指定する。

子プロセスが生存し、試行フォルダ内の唯一の `unity-*.jsonl` の先頭行に同じ ID の `session_start` が書き出されるまで、200 ミリ秒間隔で確認する。既定の上限は60秒。走行前にも記録を開始できるよう、走行データの受信は待たない。この判定で確認できるのはロガーの起動までで、配信接続や初回描画は保証しない。

### OBS の事前確認

保存先変更には [obs-websocket v5.3.0 以降の SetRecordDirectory](https://github.com/obsproject/obs-websocket/blob/master/docs/generated/protocol.md#setrecorddirectory) が必要になる。[OBS クライアント](../internal/obs/client.go) は `GetVersion` の対応リクエスト一覧で `GetRecordStatus`、`GetRecordDirectory`、`SetRecordDirectory`、`StartRecord`、`StopRecord` を確認する。

Unity の準備中にほかの録画が始まる可能性があるため、起動前と準備完了後の2回、既存録画がなく保存先を取得できることを確かめる。変更前の保存先を `previousRecordDirectory` に記録し、変更後と復元後には設定を読み戻す。

## 実験終了

```mermaid
sequenceDiagram
    participant UI as iPhone
    participant M as 管理アプリ
    participant F as 保存先
    participant U as Unity
    participant O as OBS
    UI->>M: POST /api/experiments/stop と実験 ID
    M->>M: ID を照合し endedAt を確定
    M-->>UI: 202 stopping
    M->>F: endedAt と stopping を保存
    Note over M,O: 遅延データと補間の反映を待つ（既定5秒）
    M->>O: 録画状態を確認し StopRecord
    O-->>M: outputPath
    M->>O: 停止を確認し元の保存先を復元
    M->>U: WM_CLOSE
    U->>F: log_summary を書き込みログを閉じる
    U-->>M: プロセス終了を検知
    M->>F: JSONL と録画を検査
    M->>F: 結果と idle を保存し .active を削除
    UI->>M: GET /api/status
    M-->>UI: 200 idle と直近の実験 ID
```

- 終了受付後も `DRAIN_DELAY` の間は Unity と OBS の両方を動かす。既定の5秒は Unity の既定の補間遅延1.2秒に通信遅延の余裕を加えた値で、全データの到着を保証するものではない。初回の終了時に記録が開始済みの場合だけ待機する。
- Windows では起動した PID に属する可視ウィンドウに `WM_CLOSE` を送り、プロセスの終了を既定で20秒待つ。Unity 側のログ終了処理は最大5秒の書き込み待ちを含む。管理アプリはタイムアウト時にも強制終了しない。
- OBS の停止や復元に失敗しても Unity の終了を試みる。Unity のログはプロセスの終了を確認してから検査する。

## 状態遷移と障害対応

```mermaid
stateDiagram-v2
    [*] --> idle : 通常起動
    [*] --> error : 起動時に .active が残存
    idle --> starting : 開始受付
    starting --> running : ログと録画の開始を確認
    starting --> error : 保存先を確保できない
    starting --> stopping : 準備失敗による後始末
    running --> stopping : 終了受付
    running --> error : Unity または OBS の異常を検出
    stopping --> idle : 検査と保存が成功
    stopping --> error : エラーあり、または後始末が未完了
    error --> stopping : canStop が true で終了受付
    error --> starting : canStart が true で次の試行を受付
```

`Manager` は mutex で開始・終了の受付と公開状態を保護する。遷移中はワーカーが試行を更新し、HTTP は公開済みの状態を読む。監視はブラウザーからのアクセスに依存せず、原則2秒ごとに行う。監視中に ID または状態が変わった場合、その結果は破棄する。

### エラー後に許可する操作

| `canStart` | `canStop` | `error` の意味と次の操作 |
| --- | --- | --- |
| false | true | 実行中に異常を検知したか、停止・復元・保存などが残っている。原因を確認し、同じ ID で終了または終了の再試行を行う。 |
| true | false | 試行の管理を終了した。検査失敗などのエラーは残るが、次の試行を受け付けられる。 |
| false | false | 起動時に `.active` が残っていた。PC で前回の試行を確認し、[復旧手順](../README.md#エラーと復旧) に従う。 |

- **二重開始と異常終了**　同一プロセスでは管理中の試行がある間、新規開始を拒む。保存先の親直下では `.active` を排他的に新規作成し、実験 ID を書く。後始末と最終保存が済んだら削除する。再起動時に残っていても、以前のプロセスや録画を自動で停止しない。
- **録画の識別**　`StartRecord` の成功応答を受けた録画だけを停止対象とする。応答を失った場合は自動再送しない。停止を一度観測した後に再開された録画も自動停止しない。監視の合間に停止と再開が両方起きると区別できないため、実験中の手動操作は避ける。
- **再試行**　最初の `endedAt` とエラー履歴を保持する。後始末に成功しても、その試行の最終状態は `error` のまま残す。保存先自体を確保できない場合など、ファイルに書けないエラーは API の状態と管理アプリのログで確認する。
- **管理アプリの終了**　Ctrl+C では HTTP 受付と監視を止め、進行中のワーカーを待つ。終了可能な試行が残っていれば終了処理を試みる。iPhone の切断ではこの処理は走らない。

## HTTP API と Web UI

[ルート一覧](../internal/server/routes.go) に Web UI の3ルートと API の3ルートを集約する。[ハンドラ](../internal/server/handler.go) は入力を検査し、実験の操作を `Manager` に委ねる。静的ファイルは `go:embed` で実行ファイルに同梱する。

| メソッドとパス | ハンドラ | 入力と応答 |
| --- | --- | --- |
| `GET /` | `handleAsset` | `index.html`。ルートだけに一致する `/{$}` で登録する |
| `GET /app.js` | `handleAsset` | 画面の制御スクリプト |
| `GET /style.css` | `handleAsset` | スタイルシート |
| `GET /api/status` | `handleStatus` | 200 と現在の状態 |
| `POST /api/experiments/start` | `handleStartExperiment` | 任意の `memo` と文字列の辞書 `conditions`。受付時は 202 と `starting` の状態 |
| `POST /api/experiments/stop` | `handleStopExperiment` | `experimentId` を指定すると現在の ID と照合する。`{}` は現在の試行を対象にする。受付時は 202 と `stopping` の状態 |

### リクエストと応答

POST は `Content-Type: application/json`、本文は 16 KiB 以内の単一の JSON オブジェクトとする。開始時の入力例を示す。条件は試行の記録に使い、Unity やデバイスの設定は変更しない。

```json
{
  "memo": "河川敷の往路",
  "conditions": {"frequency": "10 Hz", "devices": "1 台", "interpolation": "1.2 秒"}
}
```

**202 は操作を受け付けた時点の応答**である。実際の開始・終了の結果は状態 API で確認する。次は開始処理が完了した後の応答例。

```json
{
  "state": "running",
  "experimentId": "exp-20261231-011500Z-0123456789",
  "memo": "河川敷の往路",
  "conditions": {"frequency": "10 Hz", "devices": "1 台", "interpolation": "1.2 秒"},
  "startedAt": "2026-12-31T01:15:04Z",
  "endedAt": null,
  "elapsedSeconds": 38,
  "unityRunning": true,
  "obs": {"connected": true, "recording": true, "paused": false},
  "canStart": false,
  "canStop": true
}
```

終了時は画面に表示中の ID を送る。古いタブから別の試行を終了するのを防ぐため、Web UI では ID を省略しない。

```json
{"experimentId": "exp-20261231-011500Z-0123456789"}
```

| HTTP ステータス | 原因 |
| --- | --- |
| 400 | JSON の形式、型、未知のフィールド、複数のオブジェクトなど入力の不備 |
| 403 | サーバーのクロスオリジン保護による拒否 |
| 409 | 二重開始、終了できない状態、実験 ID の不一致 |
| 413 | リクエスト本文のサイズ上限超過を検出 |
| 415 | JSON 以外の Content-Type、または指定なし |

受付後の障害は状態 API の `error`、OBS の接続エラーは `obs.error` に表示する。正常終了後の `idle` では直近の ID と所要時間を保持する。管理アプリの再起動後に過去の試行を一覧・復元する API はない。

### 端末の切断と再接続

[Web UI](../internal/server/web/app.js) は通常約1秒間隔で状態を取得する。開始には `canStart` に加え、OBS が接続済みかつ録画停止中であることを求める。通信失敗時は操作を無効にして約2.5秒後に再取得し、画面復帰時にも状態を更新する。応答が届かなかった POST を自動再送しない。

## 実験データと時刻

[保存処理](../internal/experiment/store.go) は UTC の日時と5バイトの乱数から `exp-YYYYMMDD-HHMMSSZ-xxxxxxxxxx` 形式の ID を生成する。Unity の ID 制約（先頭は英数字、全体は英数字と `-_.` の64文字以内）を満たす。試行ごとに新しいディレクトリを作り、既存の試行を上書きしない。

| 保存先 | 書き込む主体 | 内容 |
| --- | --- | --- |
| `EXPERIMENT_ROOT/.active` | 管理アプリ | 未完了の試行 ID |
| `EXPERIMENT_ROOT/<ID>/config.json` | 管理アプリ | ID、状態、時刻、接続先、待機時間、メモ、条件、元の録画先、検査結果、エラー |
| `EXPERIMENT_ROOT/<ID>/unity-*.jsonl` | Unity | 既存のイベント形式を維持。管理アプリは読み取りのみ |
| `EXPERIMENT_ROOT/<ID>/<OBS のファイル名>` | OBS | `StopRecord` が返したパスを採用 |

`config.json` の更新では、同じディレクトリに一時ファイルを作成し、書き込み、同期、クローズが成功してから置き換える。時刻は UTC の RFC 3339 形式で保存し、未確定の項目は `null` とする。

| 項目 | 確定するタイミング |
| --- | --- |
| `createdAt` | 管理アプリが開始を受け付けた時点 |
| `startedAt` | OBS の録画開始と Unity の生存を確認した時点 |
| `endedAt` | 初回の終了受付時点。画面の経過時間はここで止まる |
| `recordingStoppedAt` | OBS への停止要求後、録画停止を確認した時点 |
| `completedAt` | 後始末と検査を終え、最終結果を保存する直前 |
| `rideStartedAt`、`rideEndedAt` | 外部の走行記録と照合して補う実走行区間。管理アプリは自動推定しない |

### 保存結果の判定

`unityLog` と `recording` はそれぞれ `path`、`bytes`、`verified` を持つ。検査対象は試行フォルダ直下のサイズが正の通常ファイルとする。

- [Unity ログ検査](../internal/unity/log.go) は JSONL を全行読み、各行の ID とイベント名、先頭の `session_start`、末尾の `log_summary` を確認する。`recorded` と `written` は末尾の集計行を除く行数と一致し、`dropped_logs` と `write_errors` はともに 0 であることを求める。
- 録画の検査はパス、ファイル種別、サイズを対象とする。両方の `verified` が true でも、走行データの受信、映像の内容、再生可否は別途確認する。

### 研究データとの対応

Unity の受信時刻 t₄ と反映時刻 t₅ は `unity_received` と `pose_applied` から取得する。補間条件は `presenter_config`、時計のずれは `clock_check` で照合する。画面の経過時間は記録操作の区間を示す。

[配信サーバー](https://github.com/YukiAminaka/mobility-digital-twin) は試行ごとに再起動せず、管理アプリから ID も注入しない。`mqtt_received` と `ws_write_start` は対象の時刻範囲、`rider_id`、`sequence` で照合する。端末再起動による `sequence` のリセットを考慮する。

## 実装と検証の範囲

環境設定、Unity 制御、OBS 制御、試行管理、HTTP API、Web UI、Windows 向けビルドを実装済み。検証済みの範囲と、実際の機器が必要な項目を以下に分ける。

| 検証対象 | 状況 |
| --- | --- |
| 設定、ログ検査、排他制御、停止再試行、HTTP 入力検査 | Windows x64 と WSL の Ubuntu 24.04 で Go テストを実行済み |
| [Linux 結合テスト](../internal/server/integration_linux_test.go) | 模擬 Unity と模擬 OBS を使用し、HTTP から goobs 通信、切断後の継続、終了までを確認済み |
| 静的解析、競合検査、ビルド | Windows と Linux で `go vet`、Linux で `go test -race` と Windows x64 向けクロスビルドを確認済み |
| Arch Linux、Windows 版 Unity と実際の OBS、iPhone と Tailscale Serve | 未検証。特に WM_CLOSE 後のログ保存、Unity 再起動時の映像取得、実回線での再接続は [実機チェックリスト](../README.md#検証状況と実機チェックリスト) で確認する |
