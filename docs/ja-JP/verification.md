[English](../verification.md) | [简体中文](../zh-CN/verification.md) | 日本語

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

### 制限
- デバッグポートは `!production` ビルドにのみ存在します。
- Windows トーストバナーは WebView 外にあるため、ページ側の処理は `dsh-work/answer-approval` `postMessage` で直接テストします。
- OS セッションがロックされている間は画面キャプチャが失敗します。
- Windows で AppData に対して `bin/dsh-work.exe` を実行する際は、Low-integrity チェックアウトサンドボックスを避けてください。
