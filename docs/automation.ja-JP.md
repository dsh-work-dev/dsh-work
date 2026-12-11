[English](automation.md) | [简体中文](automation.zh-CN.md) | 日本語

# 自動化: ブラウザー、コンピューター操作、およびコンポーネント

すべての自動化機能は Go デーモン内の `internal/automation.Service` が所有および制御します。DSH エージェントからのツール引数がセッション、ライフタイム、ルート、ブラウザーバインディングを選択したり、Host 許可証をバイパスしたりすることはできません。

## 1. 外部ブラウザー制御（Windows Chrome / Edge）

### セットアップとバインディング
1. Node を備えた動作中の Run context が有効であることを確認します（`Settings -> Environment -> Runtimes`）。
2. `Settings -> Automation -> Browser` で **Browser control** および **Use default browser** を有効にし、Components 配下で **Playwright MCP** と **DSH Work extension** を明示的にインストールします。
3. **Open extension folder** をクリックし、対象ブラウザープロファイルで `chrome://extensions` または `edge://extensions` を開き、デベロッパーモードを有効にして、そのディレクトリから **Load unpacked** で読み込みます（更新のためディレクトリはその場に残します）。
4. 拡張機能のポップアップで **Connect to DSH Work** をクリックし、Settings に表示された短縮コードが一致することを確認してバインディングを確定します。
5. バインド済みプロファイルを選択します。オフラインの選択が別プロファイルへ自動フォールバックすることはありません。必要に応じて、後でそのプロファイルを再起動するための **Profile folder** 起動ヒントを設定できます。

### 権限とリソース分離
- 各トップレベル会話は 1 つの MCP リソース、1 つのループバック CDP エンドポイント（ランダムパス、単一クライアント、Origin チェック付き）、および 1 つのブラウザータブグループを所有します。子エージェントは親会話のリソースを共有します。
- アクセス確認、新規サイト確認、および高リスク操作確認は、独立したネイティブ `browser-permission` ウィンドウ（`permission.html`）に表示されます。初期フォーカスは **Deny** であり、ウィンドウを閉じるとリクエストは拒否されます。
- サイトルール（`allow` / `block`）、操作確認カテゴリ（payment、send、publish、delete、install、settings、submit、upload、unknown）、および許可期間（`conversation` / `turn`）は `Settings -> Security -> Permissions` で設定します。パスワードおよび OTP 入力は手動のまま維持されます。
- **Stop** はタブを開いたままその会話の自動化を解放し、タブグループを解除します。ブラウザー制御を無効化すると、アクティブなすべての会話が停止します。

### アクションインジケーター
- 拡張機能はクローズド Shadow Root を持つ隔離 CDP ワールド内に、クジラ尾ポインター（`branding/agent-pointer.svg` + `.json`、45×43.2 CSS px、ホットスポット `7.2, 7.2`）を描画します。
- 未操作のページにはポインターを表示しません。明示的な `browser_click` は `mousePressed` の前にポインター到達を 150〜350 ms（IPC を含めハード上限 400 ms）待機し、ターゲット変化、スクロール、またはナビゲーションが発生した場合はクリックをキャンセルします。`prefers-reduced-motion` 環境では即座に配置します。
- アクティブタブのファビコンにはアニメーション付きアクティビティバッジ（権限待機中は静的）を表示し、タブ切り替えまたは解放時に元へ戻します。

### バインディングを失わずに更新および修復する
- メンテナンス前にアクティブなブラウザータスクを停止し、保留中のリクエストを解決してください。
- 失敗したコンポーネントには **Repair** を使用します。修復に失敗しても前回の検証済みセットは利用可能なまま維持され、`repairFailure` が別途報告されます。
- DSH Work を更新した後は、拡張機能ディレクトリを準備し、ブラウザーの拡張機能カードで **Reload**（円形矢印）をクリックしてから、ポップアップで **Reconnect** をクリックします。ハンドシェイクではディスクファイルだけでなく、読み込まれているソースリビジョン（例: `0.2.0 · r14`）も検証します。

## 2. 組み込み CEF ブラウザー

`internal/embeddedbrowser` は、ワークベンチおよび自動化ゲートウェイと統合されたアプリケーション管理の Chromium Embedded Framework (CEF) ブラウザーサーフェスを提供します。
- **macOS** では、署名済み `DSH Work.app` が `org.cef.framework` に裏打ちされた `DSH Work` ブローカー（`dev.dsh.embeddedbrowser.broker`）およびロール接尾辞付きヘルパー（`Alerts`、`GPU`、`Plugin`、`Renderer`）を同梱します。
- すべての macOS 組み込み CEF プロファイルは専用 Keychain 項目（`DSH Work Browser Safe Storage`、アカウント `DSH Work Browser`）を使用し、`dsh-cef-engine.json` に CEF バージョンを記録します。
- ダウンロード（`internal/embeddedbrowser/downloads`）および macOS オーナー監視（`internal/embeddedbrowser/macowner`）は Host ライフサイクル制御下に置かれます。

## 3. コンピューター操作

エンジンのインストールと選択は分離されています。コンピューター操作の有効化やエンジン選択ではインストール済みコンポーネントを検査するだけであり、ダウンロードには `Settings -> Automation -> Computer` での明示的な操作が必要です。エンジン間の自動フォールバックは行いません。

### エンジンと投影ツール

| エンジン | プラットフォーム | 機能 |
|---|---|---|
| **Cua Driver**（`@modelcontextprotocol/client@2.2.0` 経由の `0.28.1`） | Windows | `computer_windows`、`computer_observe`（スクリーンショット＋インデックス付き UIA コントロール）、`computer_click`、`computer_type`（ネイティブ UIA の `IsPassword` + `RuntimeId` 二重検証後の追記専用入力）、`computer_key`（クリップボード／システムショートカットを制限）、`computer_scroll`、`computer_release`。 |
| **AUV**（`@auv-js/sdk@0.0.43` + CLI `0.0.43`） | Windows、macOS（Apple Silicon） | `computer_windows`、`computer_observe`（スクリーンショット）、`computer_click`（ウィンドウローカル座標）、`computer_scroll`、`computer_release`。専用ランチャートークン付き名前付きパイプ／LaunchAgent、`BACKGROUND_ONLY` 配信。 |

共通の実行ルール:
- 入力はフォアグラウンドフォーカスを奪わないバックグラウンド配信（`delivery_mode: "background"`）を使用します。未対応経路はエラーを返します。
- ネイティブブラウザーウィンドウのコンテンツおよび入力は常に拒否します（Web ページにはブラウザー用ツールを使用する必要があります）。
- 各アクションはその観測結果を消費します。スクリーンショットは `computer_observation` JSON レコードとともに DSH の `createMcpToolDefinition` 添付ファイルサービス経由で保存されます。
- **macOS 権限**: Screen & System Audio Recording（スクリーンショット用）および Accessibility（クリック用）が必要です。署名済みパッケージは、macOS が権限を **DSH Work** に帰属させるよう、ガードモードのメイン `dsh-work` 実行ファイル経由で AUV LaunchAgent を起動します。ベーシックモードでは権限は DSH ヘルパーアプリケーションに帰属します。

### macOS 権限ガイド
- クイックスタートと `Settings -> Automation -> Computer` は、選択中のエンジンに対して同一の権限ダイアログを開きます。Accessibility と Screen Recording の最新状態を項目ごとに表示し、項目ごとに対応するシステム設定のプライバシー項目を開き、両方が許可されるまで 1 秒間隔でポーリングします。ダイアログを閉じるとネイティブガイドも閉じます。
- **ベーシックモード（`"official"`）**: macOS は両方の権限を DSH ヘルパーアプリケーション（`DSH Computer Use.app`）に帰属させます。DSH Work は短命な stdio プロキシ接続で `permissionStatus` を検査して即座に閉じ（画面収録の切り替え時にヘルパーが起動中で macOS の「終了して再度開く」ダイアログが出るのを防ぐため）、DSH Work 自身のネイティブフローティングパネルで `DSH Computer Use.app` のドラッグガイドを提供し、ワークスペースがフォーカスを取り戻した際に状態を更新します。
- **アドバンスモード（`"auv"`）**: macOS は両方の権限を **DSH Work** に帰属させます。`internal/macpermissions` が自プロセスで `AXIsProcessTrusted` と `CGPreflightScreenCaptureAccess` を検査し、独自のネイティブパネルを表示します。システム設定ウィンドウに追従し、アプリカードが権限リストへドラッグされている間は隠れ、右クリックまたは Return で Finder に表示し、許可が有効になった時点で閉じます。
- ガイドを実行できない場合（非対応プラットフォーム、ヘルパー不在、.app バンドルでないアプリケーション、システム設定を開けない）、サービスは利用不可コードを返し、ワークスペースが自身の文言へマップします。この場合ダイアログはガイド操作を提供しません。

### アプリケーション識別、権限、およびデスクトップリース
- アプリの初回観測時には独立した権限ウィンドウで確認を求めます。パッケージ化された Windows アプリは Package Family Name で識別し、その他のバイナリは小文字の実行ファイル名＋検証済み Authenticode 署名者（または完全な小文字パス）で識別します。
- DSH Work とその子プロセス、パスワードマネージャー、セキュリティ／認証情報 UI、および昇格プロセスは観測前にブロックします。コードエディターおよびターミナルは既定でクリックのみ許可し、高リスク操作には DSH 承認と引数に紐づく単回 Host 許可証が必要です。
- **単一デスクトップオーナー**: Windows の `Local` 名前付きミューテックスにより、複数 DSH Work インスタンス間での同時コンピューター操作を防止します。エンジンプロセスは監視された Job Objects / プロセスグループ内で実行します。クリーンアップに失敗した場合は Stop バーをエラー状態で表示したまま維持し、解決されるまで後続ディスパッチをブロックします。
- **Stop バーおよびポインター**: `computer-control.html` と `computer-pointer.html` はターゲット探索から除外される Host 所有オーバーレイです。**Stop** をクリックすると現在のユーザーメッセージターンに対するディスパッチを取り消し、所有するエンジン処理を終了します。

## 4. コンポーネント管理と固定ロック

- コンポーネントバージョンは実行中の DSH Work リリースに固定されます。リリースメタデータの確認（1 時間キャッシュ、手動 **Check for updates**）でファイルがダウンロードされることはありません。新しいアップストリームリリースは互換性待ちとして表示されます。
- コンポーネントツリーは `current.json` をアトミックにスワップする前にステージングおよび検証を行います。公開失敗時のロールバック用に、以前の Cua ディレクトリ（`.driver-previous-*`）および拡張機能ディレクトリをバックアップします。
- ブラウザーリソース、保留中の権限確認、実行許可証、またはコンピューターデスクトップリースがアクティブな間はメンテナンス操作を拒否します。
