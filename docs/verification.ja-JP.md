[English](verification.md) | [简体中文](verification.zh-CN.md) | 日本語

# 検証および安全性基準

## 1. 安全性および信頼性契約

### 権限
- Go デーモンの Host がネイティブ作用の唯一の権限主体です。Worker メッセージ、WebView コンテンツ、プロセス出力、および永続化ファイルはすべて信頼できない入力として扱います。
- フロントエンドは生成された許可リスト済みの `internal/desktopclient` バインディングのみを呼び出します。DSH Workspace コンテンツはプロセス、ファイルシステム、またはネイティブ操作への直接権限を一切持ちません。
- Worker およびチャネルからのメッセージは、Host 状態を変更する前にアクティブな世代に対して検証します。
- 制御 IPC は現在ユーザーで認証された OS トランスポート（Windows では `go-winio` 名前付きパイプ、macOS では Unix ソケット＋Mach 認証）を使用します。

### データとプライバシー
- 管理下の `dsh-work` プロファイルは、アナリティクス、テレメトリ、セッションログ提供、およびプラグインインベントリ報告を無効に固定します。
- アプリケーションデータ、ランタイム、管理下 DSH ホーム、ユーザー登録済み DSH ホーム、および Workspace は個別の所有権ドメインとして維持し、ユーザー所有の DSH データは既定で保持します。
- 秘密情報はログがディスクに書き込まれる前にスクラブされ、エクスポート時にホームパスとホスト名が匿名化されます。認証情報、トークン、Cookie、機密フォーム入力、またはページ全文をログに出力してはなりません。ユーザーの明示的な操作なしに診断情報がマシン外へ送信されることはありません。

### ライフサイクルの信頼性
- 各ライフサイクル状態機械は単一の所有者が直列化し、すべての試行は成功、キャンセル、または分類済みの `lifecycle.ErrorCode` で終了します。
- 起動、終了、待機、再試行、バッファー、およびログはすべて有界です。停止／終了を報告する前にクリーンアップを検証し、クリーンアップ失敗時は明示的に通知します。
- WebView のリフレッシュやレンダラークラッシュによって Worker が再起動したり Host ライフサイクル状態が破損したりすることはありません。

---

## 2. ローカル検証ゲート

マージ前に統合検証スイートを実行してください。

```bash
wails3 task verify
```

`verify` は以下をチェックします。
- 固定ツールチェーン（`scripts/verify-toolchain.ps1` / `scripts/verify-node.mjs`）およびバージョン同期（`scripts/sync-version.mjs --check`）。
- Go フォーマット（`scripts/format-go.mjs`）および Go ユニット／契約／E2E テスト（`task test`）。
- ドキュメントおよび公開コンテンツの健全性（`scripts/check-public-content.mjs`、`scripts/check-docs.mjs`、`red check --json`）。
- フロントエンド型チェック（`npm run typecheck`）、lint/stylelint、テーマ／i18n 契約テスト、ユニット／コンポーネントテスト（`npm test`）、および本番マルチエントリービルド（`npm run build`）。
- デスクトップおよび CLI バイナリビルド（`task build`、`task build:dsh-work`）。

---

## 3. CDP による実行中アプリの検証

UI の挙動は開発ビルドの WebView DevTools ポート（`DSH_WORK_WEBVIEW_DEBUG_PORT`）と `scripts/dev-cdp.mjs` を通じて確認します。ユーザーのマウス、キーボード、または画面を奪ってはなりません。画面操作ツールはフォーカスを奪い合い、Windows WebView2 のコンポジションホストされたコンテンツを視認できません。

### チャネル

| サーフェス | チャネル | 用途 |
|---|---|---|
| ワークベンチ Shell および DSH フレーム | `DSH_WORK_WEBVIEW_DEBUG_PORT` 上の CDP（例: `9333`） | `eval`、合成 `click`/`type`、`shot` スクリーンショット、コンソールエラー |
| デーモン WebView（権限ウィンドウ） | `port + 1` 上の CDP（例: `9334`、`DSH_WORK_CDP_PORT=9334` を設定） | 表示中の権限ダイアログ検査（許可なしに自動承認しないこと） |
| デーモンおよびランタイム | `bin/dsh-work-cli` | ステータス、ランタイムインストール、Run context 切り替え |
| Windows 通知 | WinRT `ToastNotificationManager.History.GetHistory('dsh-work-dev')` | 配信済み通知ペイロードの検証 |

### ワークフロー
1. 通常のターミナルから `wails3 task dev` を起動します（`HKCU\Software\Classes` や AppData を仮想化する Codex デスクトップアプリなどの MSIX パッケージコンテキスト内からは起動しないでください）。
   ```powershell
   $env:DSH_WORK_WEBVIEW_DEBUG_PORT = '9333'; wails3 task dev
   ```
2. オリジンでコンテキストを指定します: Shell（`wails.localhost:9245`）と DSH フレーム（`wails.localhost:48217`、ウィンドウ上端から 40 px 下）。
3. 固定座標ではなく、ARIA ロール、`aria-label`、またはテキストでコントロールを特定します。
4. テーマ検証では、各テーマとモードに対して `SettingsService.SetAppearance` を反復し、合成後のテキストコントラスト（≥ 4.5:1）を検証してスクリーンショットを取得します。
5. 確認後は変更した状態（外観、Pet 表示、Run context、下書き）をすべて元に戻します。

### ブラウザーアクションインジケーターの検証
生の CDP マウスイベントではなく実際の MCP ツールを使って隔離ブラウザープロファイルを操作し、次を確認します。未操作のドキュメントにはポインターが表示されないこと、初回ターゲット時に `(24, 24)` に現れ曲線経路で移動すること、タブ切り替え時にドキュメント単位の位置が維持されること、ナビゲーション時に該当ドキュメントのみリセットされること、遠距離クリックでは `mousedown` の前に到達しターゲット変更やナビゲーション時にキャンセルされること、reduced-motion では即座に配置されること、解放時にサイトのファビコンが復元されること。

### PC ワークフロー

`pc.yml` は毎回、公開内容とドキュメントを確認します。ドキュメントのみの変更はここで終了します。コードに変更がある場合は、3 プラットフォームでの Go テスト、Linux でのフロントエンドテストと型チェック、アプリの軽量ビルドも実行します。

プルリクエストでは `.github/workflows/pc-scope.sh` がベースコミットとの差分全体を削除済みのパスも含めて分類します。コンピューター操作の変更にはネイティブプレビューの検証を、Windows に影響するブラウザーの変更には同梱 CEF のビルドとテストを追加します。IPC テストは `platform-ipc.yml` が別途選択します。`main` へのコードのプッシュと手動のフルビルドでは Windows インストーラーと macOS ディスクイメージも作成します。比較元を取得できない場合はフルビルドを実行します。

共通のチェックには `gh workflow run pc.yml --ref BRANCH -f profile=quick` を実行します。`profile=changes` は直近のコミットだけを対象にチェックを選び、`profile=full` は既定のフルビルドを実行します。`windows_computer_views=true` を指定するとフルビルドになり、インストーラーの受け入れ時に Windows の操作パネルと両エンジンを 1 回検証します。

### コンピュータービューの受け入れテスト

macOS と Windows のネイティブプレビューの検証では Agent の入力を送りません。必須のケースをスキップするとジョブは失敗します。結果の保存期間は 7 日間です。

Windows のバックグラウンド入力と Full インストーラーも調べるには `gh workflow run pc.yml --ref BRANCH -f windows_computer_views=true` を実行します。ローカルではロックを解除した x64 デスクトップで PowerShell 7 から `./scripts/test-windows-computer-views.ps1` を実行します。スクリプトで制御する Agent がモデルサービスを使わず、公式 CUA と AUV で別々のテストウィンドウを操作します。`bin/computer-views/` のログとカウンターで、クリック、スクロール、フォーカス、停止後の追加入力の有無を確認します。

使い捨ての Windows ランナーでは一時的な標準ユーザーがテストウィンドウを起動します。公式 CUA は UI Automation でリストを読み取る必要があります。スクリーンショットのエラー `0x80070057` は個別に警告します。リリース前に Windows のローカルスクリプトを実行し、900 × 600 の画像を取得できることも確認します。

macOS での実操作には、ロックを解除した Apple シリコン搭載 Mac、Google Chrome、画面収録とアクセシビリティを許可したテストホストが必要です。単体ホストでは `DSH_WORK_CEF_MAC_PUBLICATION=/path/to/publication.json scripts/test-macos-computer-views.sh both` を実行します。各エンジンを Chrome の CDP と WKWebView で検証します。

macOS 版のリリース前に、ローカルで候補コミットをチェックアウトし、Full イメージに対して `scripts/test-macos-computer-views.sh --dmg "/path/to/DSH Work.dmg"` を実行します。読み取り専用のイメージからアプリをコピーし、ボリュームを取り出してからコピーの署名と CEF を検証します。同梱の AUV ホスト、アニメーター、IPC ブリッジを候補コミットからビルドした操作ページと組み合わせます。コマンドの末尾に `official` または `auv` を付けると、個別に診断できます。コミット、イメージのダイジェスト、4 件の結果を記録した `bin/computer-views.log` を保存します。

### 制限
- デバッグポートは `!production` ビルドにのみ存在します。
- Windows トーストバナーは WebView 外にあるため、ページ側の処理は `dsh-work/answer-approval` `postMessage` で直接テストします。
- OS セッションがロックされている間は画面キャプチャが失敗します。
- Windows で AppData に対して `bin/dsh-work.exe` を実行する際は、Low-integrity チェックアウトサンドボックスを避けてください。
