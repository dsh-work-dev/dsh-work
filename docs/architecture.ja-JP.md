[English](architecture.md) | [简体中文](architecture.zh-CN.md) | 日本語

# アーキテクチャ

## プロセストポロジー

```text
User
  |
  v
Desktop UI client (Go + Wails, same executable)
  |-- workbench window: trusted shell (top bar, menus, startup, Overview, Settings)
  |     `-- DSH frame (http://wails.localhost:48217) --> Wails asset handler / byte streams
  `-- current-user local IPC ------------------------+
Manager CLI (dsh-work-cli) --> current-user IPC -----|
                                                     v
Per-user daemon (Go + Wails, --daemon)
  |-- Host & runtime manager --> Supervisor --> DSH Worker (authenticated pipe)
  |-- Tray, Desktop Pet overlay, native notifications
  |-- Automation service (Chrome/Edge MCP/CDP, embedded CEF, Cua/AUV computer control)
  |-- Independent permission & computer-control native windows
  `-- Loopback OAuth callback listener (127.0.0.1 ephemeral port)
```

デーモンは Host の権限、マネージャー状態、Worker のライフタイム、トレイ、Pet、通知、および自動化リースを所有します。UI クライアントはデーモン状態を投影します。UI がクラッシュしたりウィンドウを閉じたりしても、バックグラウンドタスクは継続して実行されます。デーモンはユーザー単位のプロセスであり、リモートサービスやシステム全体の Windows サービスになることはありません。

## モジュール構成

| モジュール | 責務 |
|---|---|
| `main.go` | 組み込みフロントエンドアセットおよびデスクトップエントリーポイント |
| `cmd/dsh-work` | オンラインデーモン接続またはロック付きオフライン制御を行うマネージャー CLI（`dsh-work-cli`） |
| `cmd/dsh-cef-owner-mac` | macOS 組み込み CEF ブラウザーオーナーヘルパー |
| `internal/desktopapp` | デーモン／UI プロセス組み立て、ウィンドウ／メニューライフタイム、デーモンストリームリーダー、ウィンドウ単位ディスパッチ |
| `internal/daemon` | ユーザー単位 IPC サーバー、`/control` ディスパッチ、`/stream` NDJSON プッシュ、Worker HTTP 転送 |
| `internal/hostevents` | トランスポート非依存の状態トピックおよび期限付きワンショットコマンド |
| `internal/presence` | 通知抑制およびナビゲーション用のサーフェス単位フォーカストラッキング |
| `internal/desktopclient` | 信頼された UI サーフェスからデーモンへの型付き Wails サービスプロキシ |
| `internal/app` | Host コマンド、マネージャーオーケストレーション、リカバリートランザクション、プロセスロック |
| `internal/lifecycle` | ウィンドウクローズ／終了ポリシー、終了前検査、`Capabilities` マトリクス、型付き `ErrorCode` 語彙 |
| `internal/supervisor` | プラットフォーム非依存の Worker プロセス監視契約 |
| `internal/platform` | OS アダプター（`windows`: Job Objects、名前付きパイプ、アトミック置換、`mac`: Unix ソケット、Mach ピア認証、LaunchAgent、`supervisor_darwin.go` / `runtime_darwin.go` による直接プロセスグループ監視、`linux`: 共通契約） |
| `internal/dshadapter` | DSH 起動（`MinimumVersion` = `0.2.0-rc.2`）、Node 下限チェック（`0.2.2-rc.1+` では `>= 24.9.0`）、準備完了判定、プロファイル／プラグイン CLI 文法、失敗原因特定 |
| `internal/dshmanager` | ランタイムカタログ、プロファイル、プラグイン操作、バージョンスナップショット、`state.json` および `.dsh-work/` 永続化 |
| `internal/acquisition` | 再開可能な HTTP `Range`/`If-Range` `.part` ダウンロード（`verified_download.go`）、SHA-256 検証、`StallTimeout` ミラーフェイルオーバー、ステージング、およびアトミック公開 |
| `internal/workspacecontext` | 世代単位の DSH Workspace コンテキスト |
| `internal/workerchannel` | 世代単位の Worker パイプチャネル、認証 Cookie ジャー、アクティビティライフタイム |
| `internal/workeripc` | 上流 HTTP バイト列を運ぶユーザー単位の認証付き OS パイプ（世代ごとの HMAC） |
| `internal/desktopbridge` | Worker アセット／HTTP プロキシ、`/api/remote.mux` WebSocket キャリア、アップロード／エクスポートバイトストリーム、外部リンクポリシー |
| `internal/accountcallback` | デーモン所有のループバック OAuth コールバックリスナー（`127.0.0.1`）および結果ページ |
| `internal/hostplugins` | 起動ごとに `--patch` でマウントされる組み込み DSH プラグイン（`shell`、`account`、`pet`、`overview`、`automation`） |
| `internal/dshactivity` | `@dsh-work/pet` からの SSE アクティビティ投影および会話ナビゲーション |
| `internal/dshinteraction` | ワークベンチウィンドウごとに報告される保留中の DSH 質問、承認、およびプランレビュー |
| `internal/overviewpc` | Overview 向けの読み取り専用 5 秒間隔マシンサンプリング（CPU、メモリ、ディスク、Worker Job ツリーロール） |
| `internal/settings` | バージョン付き Host 設定（`settings.json`: ロケール、外観、リカバリー、Pet、通知、ウィンドウジオメトリ） |
| `internal/storagepaths` | `config.toml` によるストレージルート解決および移行 |
| `internal/splash` | UI 所有のスプラッシュカタログ、メディアインポート（<= 200 MiB）、閉じ込められた `/__splash/<id>` 配信 |
| `internal/automation` | ブラウザー／コンピューター機能状態、バインディング、ポリシー、単回許可証、`browserruntime`、`browsernative`、`computerruntime`、`computeruia` |
| `internal/browserhost` | Chrome/Edge ネイティブホスト登録、親プロセス許可判定、非パッケージ拡張機能の公開 |
| `internal/embeddedbrowser` | アプリケーション管理の CEF ブラウザー、`distribution`、`downloads`、および `macowner` 監視 |
| `internal/notifications` | 通知語彙、ポリシー評価、ルーティング、有界重複排除（1,024 ID） |
| `internal/nativeui` | ネイティブメニュー、トーストアクティベーター登録、ウィンドウジオメトリ永続化、Pet ヒットテスト |
| `internal/pet` | データ専用の Pet カタログアダプター（Codex v1/v2、`dsh-pet.json`、コミュニティ `config.jsonc`+WebM）、キャッシュ、タイムライン |
| `internal/redact` | Worker 出力とログで共有する秘密情報スクラビング |
| `internal/logging` | プロセス単位の構造化 JSONL ログ（`slog` + `lumberjack.v2`）、ローテーション、クラッシュ捕捉 |
| `internal/diagnostics` | 7 日間の問題集約、匿名化 Markdown レポート（<= 12 KB）、診断 ZIP バンドル（<= 24 MB） |
| `internal/release` & `internal/selfupdate` | リリースバージョン算出、フィード検証、SHA-512／バージョン／Authenticode による更新インストール |
| `frontend` | マルチエントリーの Solid 2.0 + フレームワーク非依存 UI サーフェス |

## 依存方向

ドメインおよびポリシーパッケージは値と狭いインターフェースのみに依存します。Wails、DSH、OS、およびファイルシステムのプリミティブは境界層に配置します。フロントエンドは生成された許可リスト済みの `internal/desktopclient` バインディングのみを呼び出します。`DSH` iframe コンテンツは Host やファイルシステムへの直接権限を一切持ちません。

## デスクトップと Worker 間の通信

- **UI <-> デーモン IPC**: Windows では現在ユーザー SID の ACL を設定しリモートクライアントを拒否する `go-winio` 名前付きパイプを使用します。macOS ではユーザー専用の非公開ディレクトリに配置した Unix ドメインソケットと Mach ピア認証を使用します。制御 IPC のために TCP/UDP リスナーを開くことはありません。
- **状態プッシュ（`GET /stream`）**: デーモンは NDJSON 状態トピック（`lifecycle`、`worker-url`、`update`、`preferences`、`acquisition`、および `daemon.Snapshot.Capabilities`）、期限付きワンショットコマンド、および 10 秒間隔の ping をプッシュします。再接続した UI は完全なトピック状態と最大 64 件のステージ済みコマンドを受け取ります。ダウンロード進捗は 250 ms にスロットルされます。遅延クライアント（256 メッセージ超の滞留）または 30 秒間無音のストリームはクローズされ、UI クライアントを正常終了させます。UI は `HostService.GetCapabilities` で機能マトリクスを読み取り、`"capabilities"` ライブイベントを購読します。
- **Worker トランスポート**: 各 Worker 世代は起動ごとの HMAC 認証情報を備えた新しい認証付き OS パイプを作成します。Node キャリアは選択されたランタイム実行ファイルから DSH の `WebServer`/`Service` を直接解決し、論理オーソリティ `http://127.0.0.1:1` を用いてパイプ上で待ち受けます（TCP リスナーなし）。
- **WebView <-> Worker キャリア**:
  - 有限 HTTP（`/api`、RPC、アセット）: Wails アセットハンドラー経由のネイティブ `fetch`。
  - DSH Gateway `/api/remote.mux`: Wails バイトストリーム（`worker-websocket`、この同一オリジンルートのみ許可）。
  - 添付ファイルアップロード `/api/session/uploadFileBinary`: Wails バイトストリーム（`worker-fetch`、バックプレッシャー付き 64 KiB チャンク）。
  - セッションエクスポート `/api/session.export`: Host が保存先を尋ねて ZIP を直接書き出します（アーカイブは WebView に入りません）。
- **オリジン分離**: 信頼された Shell は `http://wails.localhost` 上で `Content-Security-Policy: frame-ancestors 'none'` を付与して動作します。DSH は `http://wails.localhost:48217` の iframe 内で動作します（再起動をまたいでブラウザーストレージを保持するための固定ラベル）。Host ヘッダーが `wails.localhost:48217` のリクエストに Worker ロールを割り当て、DSH フレームから Shell ルートや `/wails/*` 管理バインディングへのクロスオリジンリクエストは拒否します。
- **OAuth コールバック**: デーモンは 1 つの `127.0.0.1` エフェメラルポート HTTP リスナー（唯一の TCP リスナー）を所有し、アクティブな Worker 世代向けに `GET /` および `GET /oauth/callback` を提供して、`dsh-work://open` へのリンクを含む結果ページを返します。

## ホストプラグイン

5 つの組み込み DSH プラグインがアプリケーションバージョン＋ダイジェストごとに展開され、ユーザープロファイル外で起動ごとに `--patch` 経由でマウントされます。
- `@dsh-work/shell` — `__DSH_TRANSPORT__`（`ownsHost: true`）を注入し、メニューコマンド、ショートカット、リンクポリシー、モーダルマスク、およびライブ DSH テーマ同期を橋渡しします。
- `@dsh-work/account` — DSH のデスクトップログインおよびオンボーディングへシームレスに引き継ぐために `dshDesktop` および `globalThis.dshOnboarding = { setActive, hasApiKey }`（`internal/hostplugins/account/client.js`）を注入し、システムブラウザーで OAuth URL を開き、サインアウト状態を報告します。
- `@dsh-work/pet` — SSE 経由でセッションアクティビティスナップショットをストリーム配信し、保留中の対話を報告し、対象会話を開き（`dsh-open-session`）、`/__dshwork/quit-inspection` を提供します。
- `@dsh-work/overview` — Worker チャネル上で `GET /__dshwork/overview` を提供し、`sidebar.panellist` の Overview ボタンを登録します。
- `@dsh-work/automation` — `exec.agent` をトップレベルセッションへマッピングし、認証済み Host ゲートウェイ経由でツール呼び出しを転送します。

macOS または Windows でコンピューター操作が `"official"` モードで実行され、解決された DSH ランタイムが `@deepseek-ai/dsh-cua-bundle` を提供している場合、`internal/hostplugins/overlay.go`（`OfficialCUAEntries`）が同じ起動オーバーレイに公式 CUA Cordis エントリ（`@deepseek-ai/dsh-computer-use`、プラットフォームプロバイダーパッケージ、`@deepseek-ai/dsh-cua`）を追加します。macOS プロバイダーパッケージは DSH `0.2.3-alpha` 以降は `@deepseek-ai/dsh-cua-macos`、`0.2.2` 系では `@deepseek-ai/dsh-experimental-cua-macos` です。オーバーレイはランタイムが同梱するパッケージをマウントし、そのランタイム自身の `dsh-cua-bundle` パッチから Cordis ノード id と inject を取得するため、プロバイダー改名によって公式 CUA が黙って未マウントになることはありません。

## ストレージ配置

`config.toml`（移動しません）が App data と User data を独立して指定します（`Settings -> System -> Storage` からいずれかを移行可能です）。

| ルート | Windows | macOS | Linux |
|---|---|---|---|
| `config.toml` | `%LOCALAPPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_CONFIG_HOME/dsh-work` |
| App data | `%APPDATA%\dsh-work` | `~/Library/Application Support/dsh-work` | `$XDG_DATA_HOME/dsh-work` |
| User data（管理下 DSH ホーム） | `%USERPROFILE%\.dsh-work` | `~/.dsh-work` | `~/.dsh-work` |
| キャッシュおよびログ | `%LOCALAPPDATA%\dsh-work` | `~/Library/Caches`, `~/Library/Logs` | `$XDG_CACHE_HOME`, `$XDG_STATE_HOME` |

- **User data** は公式の `$DSH_HOME` レイアウトに一致し、プロファイルごとの `.dsh-work/`（`recovery.json`、`provenance.json`、バックアップ）を持ちます。
- **App data** は再構築可能な状態を保持します。ランタイム、Node、ホストプラグイン、`settings.json`、`state.json`、`overview-journal.json`、`overview-cache.json`、`splash/catalog.json`、`browser-native/`、および更新ファイルが含まれます。
- **永続化契約**: `state.json` はトップレベルのスキーママーカーなしでフィールド互換を維持します（アトミック置換、未知フィールド無視、必須識別子検証）。`settings.json` は明示的にバージョン管理されます。Windows では、パストラバーサル安全性を保ちつつリダイレクトされた AppData 上の `os.Root` リパースポイントエラーを避けるため、データルート配下の閉じ込められたバージョンファイル読み取りに `google/safeopen` を使用します。

## ランタイム、プロファイル、およびプラグイン契約

- **ランタイムカタログ**: 観測された `--version` が正本であり、`MinimumVersion`（`0.2.0-rc.2`）未満のランタイムは拒否されます。ロックされたネイティブモジュールが他ランタイムを固定しないよう、pnpm インストールでは `package-import-method=clone-or-copy` を使用します。削除時は先に別名へリネームしてからベストエフォートで削除します。
- **管理下 `dsh-work` プロファイル**: `internal/dshadapter`（`@deepseek-ai/dsh-base`、`@deepseek-ai/dsh-web-app`）によって保守され、カスタム行やコメントを保持しつつ `cordis.patch.yml` でプライバシー契約を強制します。リネームや削除はできません。`Import from DSH` は、競合時に DSH Work 側を優先する追記的かつ非破壊的なマージを実行します。
- **プラグイン有効化**: Ready 状態でのプラグイン／ローダーエントリの切り替えは DSH の `setBundleEnabled`/`setPluginEnabled` を呼び出します。起動失敗時（Worker 非稼働時）は、Host が失敗プロファイルのサードパーティバンドルを `dsh.profile.bundles` から永続的に無効化または削除できます（破損した DSH セッションデータに起因する失敗を除く）。
- **初回起動オートブートストラップと機能マトリクス**: `RuntimeInstaller` と `NodeInstaller` の双方が利用可能な場合、デーモンは `BootstrapDSHVersion`（`desktopbridge.EmbeddedBrowserRuntime`）を設定し、全プラットフォームで初回インストール時に不足している Node および DSH ランタイムを自動取得して管理下 `dsh-work` プロファイルを準備します。実行時の機能可用性は `lifecycle.Capabilities`（`runtimeInstall`、`embeddedBrowser`、`externalBrowser`、`computerControl`、`notifications`、`pet`。各項目に `available`、`reason`、`remediation` を保持）として `HostService.GetCapabilities`、`daemon.Snapshot.Capabilities`、および `"capabilities"` ライブイベント経由で公開されます。
- **macOS Worker 監視**: 署名済み CEF ホストパブリケーションが存在する場合、`internal/platform/mac/runtime_darwin.go` は `macowner.RestrictedDSHAdapter` を使用し、Base ビルドや非パッケージ開発環境では直接プロセスグループ監視（`internal/platform/mac/supervisor_darwin.go`）にフォールバックします。
- **組み込み CEF 解決とオンデマンドインストール**: 組み込み CEF は 3 段階（`bundled` -> `<CacheRoot>/components/embedded-cef/current.json` の `managed` -> `missing`）で解決され、`distribution.InspectManaged` および `macowner.OpenManagedPublication` によって厳格なダイジェストおよびコード署名検証を行います。オンデマンドインストールは `internal/embeddedbrowser/distribution/installer.go`（`ManagedInstaller`、`ResolveComponentRelease`、`DSH_WORK_CEF_COMPONENT_MANIFEST`）で実行され、`EmbeddedBrowserService.GetComponentInstallState` および `EmbeddedBrowserService.InstallComponent` を通じて公開され、`"embedded-browser-install"` 進捗イベントをプッシュし、完了時に `"capabilities"` のライブ更新を発火します。
- **再開可能なダウンロードとミラーフェイルオーバー**: `internal/acquisition/verified_download.go`（`VerifiedHTTPDownloader` / `VerifiedArchive`）は `<destination>.part` と `.part.json` サイドカーへ書き込み、HTTP `Range` / `If-Range`（`206`/`200`/`416`）で再開し、アトミックリネーム前にファイル全体の SHA-256 を検証し、`StallTimeout` 発生時にミラー候補へフェイルオーバーします。`internal/platform/automationpackages/installer.go` は `registry.npmjs.org` から `registry.npmmirror.com` へフォールバックし、公開前に正規の `package-lock.json` を復元します。

## インストーラー、パッケージング、および通知

- **Windows NSIS インストーラー**（`build/windows/nsis/project.nsi`）: `Global\dsh-work-installer-<SID>` で保護されたアトミックディレクトリスワップ（`<dir>.new` / `<dir>.recovery`）によるユーザー単位インストールを行います。`dsh://`（既存ハンドラーをバックアップ）および `dsh-work://` を登録します。アンインストーラーは既定でユーザーデータを保持し、「Delete user data」をチェックした場合に `dsh-work-cli data purge --yes --during-uninstall` を呼び出します。
- **macOS バンドル**（`DSH Work.dmg` -> `DSH Work.app`）: 署名済み `dsh-work` 実行ファイル（`com.local.dsh-work`）に、組み込み CEF ブローカー（`dev.dsh.embeddedbrowser.broker`）、ヘルパー、および専用 Keychain 項目（`DSH Work Browser Safe Storage`）を同梱します。
- **通知**: 固定の Windows AppUserModelID および CLSID（リリース版は `dsh-work` / `{ca84fd06-433b-4c75-84ba-c74220f1f290}`、開発版は `dsh-work-dev` / `{2b99be78-db90-4fa9-9880-9221bd0a6cb8}`）を使用します。保留中の DSH 対話は、所有ウィンドウがフォーカスされており該当セッションを閲覧中である場合を除き通知されます。承認ボタンは `dsh-answer-approval`（TTL 30 秒）を DSH の `PendingApproval.answer()` へディスパッチします。

## ログと診断

3 層の単方向パイプラインで構成されます: `redact` -> `logging` -> `diagnostics` -> daemon -> `desktopclient` -> frontend。
- ログは移行対象外のローカルログルート（ディレクトリ `0700`、ファイル `0600`）に保持され、`lumberjack.v2` でローテーションされます: `daemon.log`（5 MB × 5、14 日）、`worker.log`（10 MB × 3、7 日）、`ui.log`（2 MB × 3、14 日）、`crash/`（最新 10 件、30 日）。
- 秘密情報は書き込み時にスクラブされ、問題サマリー／レポート／バンドルのエクスポート時にホームパス（`~`）およびホスト名（`<host>`）が匿名化されます。
- `verboseLogging` はデーモンと UI の双方の `slog.LevelVar` を `DEBUG` に切り替えます。フロントエンドエラーは `LogService.Write` へバッチ送信されます（上限 50 件／分）。

## ランタイム不変条件

1. デーモンは可変状態を公開する前に、単一インスタンスロックおよびマネージャーロックを取得します。
2. 通常起動はローカルファイルのみを使用します。スナップショットリカバリーは明示的またはポリシーで制御された別経路です。
3. Worker は実行前に OS プロセス境界（Windows Job Object / macOS プロセスグループ）に入ります。
4. 世代 ID が起動、準備完了、IPC、およびイベントのスコープを規定し、古い世代は無視されます。
5. 直列化された Run context 切り替え中に、候補世代と前世代の Worker が重複することはありません。
6. 準備完了には、認証済みチャネルチェックに加え、60 秒以内に `data-dsh-boot` を置き換える WebView 起動完了レポートが必要です。
7. ウィンドウを閉じると非表示になり WebView を保持します。明示的な Quit（`HostService.RequestQuit`）は Worker ツリーを停止する前に `/__dshwork/quit-inspection` でアクティブなタスクやスケジュールを確認します。
8. ウィンドウジオメトリは通常時の `X`/`Y`/サイズおよび最大化状態を永続化し（300 ms デバウンス）、40 px のタイトル帯がいずれの画面作業領域とも 100×40 px 以上重ならない場合は中央に開きます。
