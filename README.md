# 走行実験マネージャー

iPhone から「実験開始」を押すと自宅の Windows PC で Unity が起動し、ログの開始を確認して OBS 録画を始めます。「実験終了」を押すと遅延データを待ち、録画停止、Unity の正常終了、ファイル検査を順に行います。スマートフォンをロックしたりページを閉じたりしても、受理済みの処理と記録は PC 上で継続します。

[設計と参照仕様](docs/design.md) ・ [Unity のログ仕様](https://github.com/YukiAminaka/mobility-digital-twin-client/blob/main/docs/experiment-logging.md)

## 1. ビルド

フロントエンドは実行ファイルに同梱されます。

```sh
go mod download
go test ./...
go test -race ./...
go vet ./...
mkdir -p bin
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o bin/experiment-manager.exe ./cmd/experiment-manager
```

Windows には `bin/experiment-manager.exe` だけをコピーできます。Windows x64 で直接作る場合はプロジェクト直下で次を実行します。

```powershell
go test ./...
go build -trimpath -o .\bin\experiment-manager.exe .\cmd\experiment-manager
```

## 2. Windows PC の準備

1. Windows にログインしたデスクトップで起動します。実験中は PC のスリープや自動再起動を避け、十分な空き容量を確保します。Unity、OBS、管理アプリは同じユーザーと権限で実行します。
2. Unity で `mobility-digital-twin-client` を開き、**File → Build Profiles** で Windows（x86-64）を選んで **Build** します。Windows 版の出力先はプロジェクト直下の `Build\Windows\mdt-client.exe` を推奨します。生成された `mdt-client_Data` や `UnityPlayer.dll` は exe と同じフォルダに残します。Editor の Play は停止し、Windows 版の起動は管理アプリに任せます。
3. OBS Studio で実験専用のプロファイルとシーンを用意します。Unity を対象にしたウィンドウキャプチャまたはゲームキャプチャを設定し、再起動後も対象を捕捉できるか確認します。録画は標準出力モードの単一ファイル（例 MKV）とし、自動ファイル分割、別フォルダへの出力、自動再多重化を無効にします。元の保存先も実在するフォルダにします。
4. OBS の「ツール」→「WebSocket サーバー設定」でサーバーと認証を有効にします。既定のポートは 4455 です。保存先変更には [SetRecordDirectory 対応の obs-websocket v5.3.0 以降](https://github.com/obsproject/obs-websocket/blob/master/docs/generated/protocol.md#setrecorddirectory) が必要です。OBS は録画していない状態で起動したままにします。
5. 以下は両リポジトリがユーザーフォルダ直下にある場合の起動例です。Windows 版を別名でビルドした場合は `UNITY_EXE` を変更してください。OBS のパスワードは未設定のときだけ入力します。

```powershell
Set-Location -LiteralPath (Join-Path $env:USERPROFILE 'mobility-digital-twin-experiment-manager')
$env:UNITY_EXE = Join-Path $env:USERPROFILE 'mobility-digital-twin-client\Build\Windows\mdt-client.exe'
$env:EXPERIMENT_ROOT = Join-Path $env:USERPROFILE 'AppData\LocalLow\DefaultCompany\mobility-digital-twin-client\experiments'
$env:SERVER_URL = 'aws-dev'
$env:OBS_PORT = '4455'
if (-not (Test-Path -LiteralPath $env:UNITY_EXE -PathType Leaf)) {
    throw "Unity の Windows 版をビルドしてください。指定先は $env:UNITY_EXE です。"
}
$promptForPassword = -not $env:OBS_PASSWORD
try {
    if ($promptForPassword) {
        $env:OBS_PASSWORD = [System.Net.NetworkCredential]::new('', (Read-Host 'OBS WebSocket password' -AsSecureString)).Password
    }
    .\bin\experiment-manager.exe
} finally {
    if ($promptForPassword) { Remove-Item Env:OBS_PASSWORD -ErrorAction SilentlyContinue }
}
```

`EXPERIMENT_ROOT` は Unity の既存ログの親フォルダです。末尾に実験 ID を付ける必要はありません。OBS の通常の録画先は `%USERPROFILE%\Videos` のままで構いません。管理アプリが録画時だけ新しい実験 ID のフォルダに切り替え、停止後に元へ戻します。

別の PowerShell で `Invoke-RestMethod http://127.0.0.1:8080/api/status` を実行します。数秒後に `state = idle`、`obs.connected = true`、`obs.recording = false` を確認します。PC のブラウザーでも [管理画面](http://127.0.0.1:8080/) を開けます。

| 環境変数 | 既定値 | 意味 |
| --- | --- | --- |
| UNITY_EXE | 必須 | Unity の実行ファイル |
| EXPERIMENT_ROOT | 起動時の作業フォルダ直下の experiments | 試行をまとめる親ディレクトリ |
| SERVER_URL | aws-dev | Unity に渡す接続先の名前または URL。認証情報を含めない |
| OBS_PASSWORD | 空 | OBS の認証用。設定ファイル、API、Unity の環境には含めない |
| OBS_PORT | 4455 | PC 内の OBS WebSocket |
| PORT | 8080 | 管理画面と API。待受は 127.0.0.1 固定 |
| UNITY_READY_TIMEOUT | 60s | session_start を待つ上限 |
| UNITY_CLOSE_TIMEOUT | 20s | WM_CLOSE 後にプロセス終了を待つ上限 |
| DRAIN_DELAY | 5s | 終了を受理してから録画を止めるまでの時間。0s も可 |

時間は `1500ms`、`10s`、`1m` などで指定します。補間遅延と実測した通信遅延に応じて DRAIN_DELAY を調整してください。条件欄への記入はメタデータの保存のみで、デバイスや Unity の設定は変わりません。

## 3. iPhone から操作する

両端末を同じ tailnet に接続します。アプリ自体にはログイン機能がありません。tailnet のアクセス制御でこの PC の HTTPS に到達できる利用者を実験担当者に限定してください。OBS ポートを外部に公開する必要はありません。

Windows 上で [Tailscale Serve](https://tailscale.com/docs/reference/tailscale-cli/serve) の既存設定を確認し、HTTPS のルートが未使用なら次のように設定します。初回に HTTPS の有効化を求められたら案内に従います。インターネット公開用の Funnel は使いません。

```powershell
tailscale serve status
tailscale serve --bg http://127.0.0.1:8080
tailscale serve status
```

iPhone の Safari で表示された `https://…ts.net/` を開きます。終了後にこの転送を解除する場合は `tailscale serve --https=443 off` を実行し、`tailscale serve status` で確認します。

1. 停車中に任意のメモと条件を入力し、**実験開始**をタップします。「記録中」、実験 ID、Unity 起動中、OBS 録画中を確認します。開始直後の「準備中」は録画開始前です。
2. 走行後に停車して**実験終了**をタップし、「保存完了」を確認します。記録中断などのエラーが出た場合は下記の復旧手順を参照してください。

PC との通信が途切れると操作が無効になります。再接続時には現在の状態を取得します。ボタン送信中に切れた場合も自動で再送しないため、復帰後に ID と状態を確認してください。

## 記録内容

```text
%USERPROFILE%\AppData\LocalLow\DefaultCompany\mobility-digital-twin-client\experiments\
  exp-20261231-011500Z-0123456789\
    config.json
    unity-20261231-011502Z.jsonl
    2026-12-31 10-15-04.mkv
```

Unity には `EXPERIMENT_ROOT` を渡し、Unity 自身が ID を付加します。録画ファイル名は OBS が決めます。終了時に StopRecord の返却パス、実験フォルダ直下にあること、通常ファイルでサイズが正であることを検査します。映像の再生可否や内容は別途確認してください。

`config.json` は UTC の RFC 3339 形式で時刻を保存します。以下の時刻は異なる意味を持ちます。

| 項目 | 意味 |
| --- | --- |
| createdAt | 開始受付 |
| startedAt | Unity の準備後に OBS の録画中を確認した時刻 |
| endedAt | 終了受付。画面の経過時間はここで止まる |
| recordingStoppedAt | 待機後に OBS の停止を確認した時刻 |
| completedAt | 後始末と成果物の検査を終えた時刻 |
| rideStartedAt / rideEndedAt | 実際の走行区間。初期値は null。必要に応じて試行終了後に外部の走行記録と照合し UTC で追記する |

Unity の記録区間は JSONL の `session_start` から `log_summary` までです。ログの開始確認だけではサーバーへの接続やデータ受信までは分かりません。ログの検査は ID、JSON 形式、開始・終了イベント、件数と欠損を対象とし、走行データがない予備試行でも通ります。ログには位置情報や rider_id が含まれるため、共有前にマスクしてください。

## HTTP API

| リクエスト | 内容 |
| --- | --- |
| GET /api/status | 状態、実験 ID、メモ、条件、Unity・OBS 状態、経過秒数、canStart、canStop、エラー |
| POST /api/experiments/start | 任意の memo と文字列の辞書 conditions。空なら `{}` |
| POST /api/experiments/stop | experimentId で対象を照合。`{}` は現在の実験を対象にする |

POST は `Content-Type: application/json` で 16 KiB 以内のオブジェクトを送ります。202 は受付を示します。必ず GET で `starting → running`、`stopping → idle` または `error` を確認してください。競合や古い ID は 409 です。

```powershell
$api = 'http://127.0.0.1:8080/api'
$run = Invoke-RestMethod "$api/experiments/start" -Method Post -ContentType 'application/json' -Body '{"memo":"trial A","conditions":{"frequency":"10 Hz"}}'
Invoke-RestMethod "$api/status"
# running を確認して試行を行い、終了時に次を実行
$body = @{experimentId = $run.experimentId} | ConvertTo-Json
Invoke-RestMethod "$api/experiments/stop" -Method Post -ContentType 'application/json' -Body $body
Invoke-RestMethod "$api/status"
```

## エラーと復旧

- OBS の既存録画は開始前に検出します。管理中は OBS の手動録画、保存先やプロファイルの切り替えを避けてください。監視間隔内に停止・再開始すると別の録画を識別できない場合があります。
- `error` で終了ボタンが有効なら、OBS の接続、Unity のダイアログ、空き容量、保存先を確認し、終了を再試行します。録画の開始元を確認できない場合は、OBS 側で該当録画を確認してから手動停止します。Unity は強制終了せず、必要ならウィンドウを閉じます。
- 後始末が終わると次の試行を開始できます。途中で失敗した試行は再試行で保存できても `error` と原因を残します。`unityLog.verified`、`recording.verified`、各パスを確認してください。
- 管理アプリを終了するときは記録終了後に Ctrl+C を押します。実験中の Ctrl+C では進行中の処理を待って終了処理を試みます。スマートフォンの切断とは異なります。
- 異常終了後に親フォルダの `.active` が残ると開始をブロックします。別の管理アプリが動いていないことを確認し、管理アプリを停止します。`.active` の ID と対応する config.json を読み、OBS の録画と Unity を順に正常終了し、保存先を previousRecordDirectory に戻します。録画とログを確認してから `.active` を該当の ID フォルダ内に退避し、管理アプリを再起動します。中断した試行は未完了として扱ってください。

## 検証状況と実機チェックリスト

Windows x64 と WSL の Ubuntu 24.04 で Go テストを実行し、Linux から Windows x64 へのクロスビルドを確認しました。Linux の結合テストは模擬 Unity と模擬 WebSocket サーバーで goobs と HTTP API を通します。Arch Linux、実際の Unity・OBS を組み合わせた Windows 録画、Safari と Tailscale Serve を通した遠隔操作は未検証です。

本番前に短い予備試行で次を確認してください。

- [ ] PC の画面から開始する。実験 ID が1つだけ作られ、同じ ID の JSONL ができ、OBS が録画を始める。Unity の映像が見えていることを OBS プレビューで確認する。
- [ ] 実デバイスから送信し、受信・反映イベントが残ることを確認する。終了を押した後も DRAIN_DELAY の間は録画が続き、OBS 停止後に Unity のウィンドウが閉じる。OBS 本体は起動したままで元の保存先に戻る。
- [ ] 下記のコマンドでログ先頭と末尾を確認する。ID が一致し、末尾が log_summary、recorded と written が等しく dropped_logs と write_errors が 0 である。config.json は state が idle、両方の verified が true である。映像を再生して黒画面や末尾の欠落がないか確認する。
- [ ] OBS で別のテスト録画を開始してから API で開始を試す。既存録画が継続し、新しい Unity が起動しないことを確認する。テスト録画は OBS 側から停止する。
- [ ] iPhone のモバイル回線から開始し、Safari を閉じるか Tailscale を一時切断する。30秒以上経ってから再接続し、同じ ID で経過時間が進んでいること、終了と保存ができることを確認する。
- [ ] 連続して2回試行し、別の ID と各1組の成果物になることを確認する。最初の試行を上書きしないことも確認する。

```powershell
# 管理アプリとは別の PowerShell で、実際の親フォルダを指定
$root = Join-Path $env:USERPROFILE 'AppData\LocalLow\DefaultCompany\mobility-digital-twin-client\experiments'
$id = (Invoke-RestMethod http://127.0.0.1:8080/api/status).experimentId
$dir = Join-Path $root $id
$result = Get-Content -LiteralPath (Join-Path $dir 'config.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$result
Get-Content -LiteralPath $result.unityLog.path -Encoding UTF8 -TotalCount 1
Get-Content -LiteralPath $result.unityLog.path -Encoding UTF8 -Tail 1
Get-Item -LiteralPath $result.recording.path
```
