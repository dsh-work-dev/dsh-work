[English](ui-spec.md) | [简体中文](ui-spec.zh-CN.md) | 日本語

# UI 仕様

## ウィンドウサーフェスとマルチエントリーアーキテクチャ

各 DSH Work ウィンドウサーフェスは独自の Vite HTML エントリーポイントを読み込み、小型ネイティブウィンドウに不要なフレームワーク、スタイルシート、またはロケールペイロードが載らないようにします。

| エントリーポイント | ネイティブウィンドウ | 役割 |
|---|---|---|
| `index.html` | `workspace` | ワークベンチ Shell: カスタム 40 px トップバー、メニュー、ステータスピル、Startup サーフェス、Overview 2.0、Settings 2.0 パネル、およびフレーム内 DSH iframe。 |
| `permission.html` | `browser-permission` | ブラウザーアクセス、サイトルール、高リスク操作、およびコンピューターアクセス用の独立した高信頼承認ウィンドウ。閉じるとリクエストを拒否します。 |
| `computer-control.html` | `computer-control` | アクティブなコンピューター操作と即座に停止できる Stop ボタンを表示するフレームレス最前面ステータスバー。 |
| `computer-pointer.html` | `computer-pointer` | `branding/agent-pointer.svg` を描画するクリックスルー 56×56 透過オーバーレイ（UI フレームワークのオーバーヘッドなし）。 |
| `pet.html` | `pet` | Canvas/WebM 再生、ホバードラッグハンドル、およびコンパクトなアクティビティバブルを備えたフレームレス透過 Desktop Pet サーフェス。 |

信頼されたサーフェスは DSH の起動中、停止中、または障害時でも利用可能でなければなりません。DSH コンテンツはサンドボックス化された iframe 内で動作し、Host コントロールは注入されません。

## フロントエンドアーキテクチャ

フロントエンドはフレームワーク非依存のコアロジック（約 65%）と薄いリアクティブビュー層（約 35%）に分離しています。

- **コア（フレームワーク依存ゼロ）**:
  - `src/core/ipc/` — Wails 生成バインディングおよびデーモンイベントストリームに対する型付きラッパー。
  - `src/core/capabilities.ts` — `HostService.GetCapabilities` で初期化され `"capabilities"` ライブイベントで更新されるランタイム機能ストア。
  - `src/core/i18n/` — コンパイル時のキー型付けを備えたロケール別（`en`、`zh-CN`、`ja-JP`）ドメイン JSON カタログ。
  - `src/core/theme/` — 宣言的 `ThemeManifest` スキーマ、WCAG 4.5:1 コントラストガードレール付きランタイム Token Compiler、および `dsh-theme.ts` DSH iframe トークンマッパー。
  - `src/design-system/styles/` — 純粋な CSS カスケードレイヤー（`@layer reset, tokens, base, primitives, layout, features, themes`）。
  - そのまま維持する純粋 TS エンジン: `whale-sim.ts`（Startup Character Tide Canvas）、`pet_player.ts`（Pet Canvas/WebM）、および `SortableJS`（Overview レイアウト並び替え）。
- **ビュー層**: 複雑なオーバーレイ（`Dialog`、`Select`、`DropdownMenu`、`Tabs`、`Slider`、`Tooltip`）には **SolidJS 2.0** + ヘッドレス非スタイル化アクセシビリティプリミティブ（`@ark-ui/solid` または `@kobalte/core` v2）を使用します。標準コントロール（`Button`、`Input`、`Tag`、`ProgressBar`、`SettingRow`、`Notice`、`OperationLog`）はセマンティック HTML + CSS トークンを直接使用します。Solid 2.0 機能モジュールは `src/features/overview/`（`OverviewDashboard.tsx`、`ConversationTiles.tsx`、`UsageTiles.tsx`、`EnvironmentTiles.tsx`）および `src/features/settings/`（`CapabilityNotice.tsx`、`ThemesPage.tsx`、`PrivacyPage.tsx`、`pages/{NotificationsPage,DiagnosticsPage,AboutPage,RuntimesPage,ProfilesPage,PluginsPage,BrowserPage,ComputerPage,PetsPage,SplashPage,StoragePage}.tsx`）配下に配置します。

## デザインシステムと二層テーマエンジン

### CSS カスケードレイヤー

すべてのスタイルは厳密なレイヤー順で読み込みます。

```css
@layer reset, tokens, base, primitives, layout, features, themes;
```

ルール:
- 機能スタイルおよびプリミティブスタイルはセマンティック CSS トークンのみを消費し、ハードコードされた hex/RGB カラーや、明示的な透過ウィンドウサーフェスリセット以外の `!important` 上書きを禁止します。
- レイアウトがジオメトリ、リズム、余白、ブレークポイントを所有し、テーマは構造、文言、読み上げ順を変更しません。
- アイコンは 1 ファミリー（`lucide`、ツリーシェイクされた ES モジュール、トークン駆動の線幅とキャップ）に統一します。本番コントロールとして絵文字や即席グリフを使用しません。

### 二層テーマアーキテクチャ（組み込み 17 種＋カスタムテーマ）

1. **レイヤー 1 — 宣言的 `ThemeManifest`（JSON）+ ランタイム Token Compiler**:
   - メタデータ（`id`、`name`、`author`、`modes`: `["system" | "light" | "dark"]`）、コンパクトなパレット（`canvas`、`surface`、`text`、`muted`、`accent`、`danger`、`warning`、`success`、`line`）、およびジオメトリ（`radius`、`fontBody`、`fontMono`、`borderStyle`、`density`）を定義します。
   - Token Compiler は `color-mix()` と WCAG AA（≥ 4.5:1）テキストコントラストチェックを用いて 60 以上のセマンティック CSS カスタムプロパティ（`--hover`、`--selection`、`--status-*-soft`、`--agent-primary`、`--agent-secondary`、`--popover-*` など）を導出します。
   - 任意の CSS インジェクションを許すことなく、安全な JSON インポート／編集による将来のユーザー作成カスタムテーマを可能にします。
2. **レイヤー 2 — 任意 CSS オーナメント（`@layer themes`）**:
   - トークンだけでは表現できない装飾効果（`glass` のオーロラブラー、`classic` のベベル、`brutal` のオフセットシャドウ、`neon` のグローなど）にのみ使用します。
   - コンポーネントのレイアウトジオメトリは上書きしません。

### 組み込みテーマ（17 種）

`internal/settings/appearance.go` とフロントエンドの `ThemeRegistry` は完全に同一の順序付きリストを保持します。
- **既定**: `dsh`、`monochrome`
- **プロダクトスタイル**: `chatgpt`、`claude`、`github`、`lobehub`
- **日常**: `soft`、`swiss`、`paper`、`glass`
- **表現的／レトロ**: `ink`（ライト）、`classic`（ライト）、`terminal`（ダーク）、`neon`（ダーク）、`brutal`（ライト）、`bauhaus`（ライト）、`deco`（ダーク）

`dsh` では、DSH はネイティブ外観を維持し（ライト／ダークモードのみ受け取る）、DSH Work サーフェスが DSH のパレットに合わせます。その他すべてのテーマでは、`dsh-theme.ts` が `@dsh-work/shell` 経由で解決済みトークンを DSH の `--dsw-*` トークンおよびコントロールサンプルへマッピングし、DSH に保存された `ui-theme.preference` は変更しません。

## ワークベンチ Shell

- 左サイドバーとサーフェス色を共有し連続した L 字型フレームを構成する 40 px カスタムトップバーを備えたフレームレスウィンドウです（macOS は左側の信号機ボタンと右側の設定ギアボタンが上下中央で揃うコンパクト統合ハイブリッドタイトルバー）。右側メインペイン（`DSH`、`Settings`、`Overview`）は上・左ボーダーと統一された内側角丸（`--radius-group` / `--dsw-radius-panel`）を保持します。
- Windows/Linux の構成要素: ブランドアイコン、メニューバー（`File`、`View`、`Settings`、`Help`）、明示的な **Status Pill スロット**（アクティブなブラウザー制御インジケーター、更新ドット用 — 外部機能は `.shell-bar` DOM を直接変更せず Shell ストアへ状態を公開します）、ドラッグキャプション領域（`--wails-non-client-region: caption`）、およびネイティブヒットテストされた最小化／最大化／閉じるボタン。macOS ではウィンドウ内メニューバーの代わりにネイティブ macOS システムメニューバー（`internal/desktopapp/menu_darwin.go`: `DSH Work`、`Edit`、`View`、`Window`、`Help`）を使用します。
- DSH 内で入力中でも `Alt` または `F10` でメニューにフォーカスできます。DSH がモーダルダイアログを開くと、トップバーにも同じ減光マスクを適用します。
- Settings は、DSH を背面にマウントしたまま 40 px バーの下にオーバーレイパネルとして開きます。`Back to workbench` または `Esc` で閉じます。

## Startup サーフェス

- 現在のステップラベル、4 つの進捗セグメント（Node、DSH、プロファイル／プラグイン、起動）、およびアイコンアクション（Cancel、Settings、Logs、Quit）を表示する 56 px 下部ステータスバーの上に、ウィンドウ全面の差し替え可能なスプラッシュ（組み込みの Character Tide クジラアニメーション、またはユーザーインポート画像／動画）を表示します。
- 準備完了時は終了アニメーションを最大 1.2 秒待機し、300 ms かけてフェードアウト（`prefers-reduced-motion` 環境では即時）してシーンを解放します。
- 初回起動時、`frontend/src/startup.ts` はスプラッシュと進捗バーの下で Node.js と固定 DSH ランタイムを自動で準備します。`worker-url` が準備完了となり `SettingsService.GetQuickStartCompleted()` が `false` を返すと、`frontend/src/shell.ts` が独立した Solid 2.0 クイックスタートオーバーレイ（`frontend/src/features/quickstart/QuickStartOverlay.tsx`、`frontend/src/first-run-setup.ts` に裏打ち）をマウントし、**Apply & start**、**Skip for now**、および任意アドオン選択（`CEF_INSTALL_MISSING` 時の組み込みブラウザーオンデマンドダウンロード、コンピューター操作における排他的なベーシックモード（`"official"`、内蔵）とアドバンスモード（`"auv"`、詳細制御）、Desktop Pet）を提供します。`quickStartCompleted` を永続化してオーバーレイを閉じると、ログイン・モデル・ワークスペースのウィザードを重複させずに DSH のデスクトップログインおよびオンボーディング（`@dsh-work/account`、`globalThis.dshOnboarding = { setActive, hasApiKey }`）へ直接引き継ぎます。
- macOS では、クイックスタートや `Settings -> Automation -> Computer` でコンピューター操作を有効化したとき、有効中にコンピューターエンジンを切り替えたとき、または**権限を確認**をクリックしたときに、Accessibility または Screen Recording の権限が不足している場合、同一の権限ダイアログ（`frontend/src/features/permissions/MacPermissionDialog.tsx`）を表示します。各権限の最新状態を項目ごとに表示し、項目ごとにネイティブガイドを開き、閉じても周囲のフローは妨げません。
- 失敗または必須ダウンロード時はスプラッシュを減光し、Retry、Version Restore ダイアログ、失敗プロファイルのサードパーティプラグインの Disable/Remove（エラー出力に名前の出たプラグインを優先し、2 件以上有効な場合は Disable All を表示）、および Copy と Report Problem を備えた自動展開診断ログを含むリカバリーパネルを表示します。

## Settings 2.0

### ナビゲーションと拡張性

Settings は **5 つの単一概念グループ**と、宣言的な設定レジストリに裏打ちされたトップレベルの **Quick Search（`⌘K` / `Ctrl+K`）** を採用します。

| グループ | ページ | 将来の拡張先 |
|---|---|---|
| **Appearance** | Themes（モード選択、カテゴリフィルターと JSON 読み込みを備えたビジュアルギャラリー）、Splash、Pets | フォント、密度、レイアウト設定 |
| **Automation** | Browser（内蔵ブラウザー設定、内蔵ブラウザー利用可能時のリンクの開き方切り替え、ブラウザー自動化）、Computer | 追加のエージェントツールおよび連携 |
| **Environment** | Runtimes（DSH と Node、起動失敗時のロールバックポリシー）、Profiles（一覧 -> 詳細、バックアップ、Import from DSH）、Plugins（サードパーティ、Upgrade All、公式ローダーツリー、組み込みコンポーネント） | プロキシ、環境変数、モデルプロバイダー |
| **Security** | Permissions（ブラウザー／コンピューターのサイトおよびアプリルール、確認カテゴリ、許可期間、アクティビティ履歴）、Privacy（管理下プロファイルのプライバシー契約状態） | サンドボックス、監査制御 |
| **System** | 設定と通知（言語、デスクトップ通知）、Storage（App data および User data パス＋移行）、Diagnostics（7 日間の問題、詳細ログ、バンドルエクスポート）、About（バージョン、クイックスタート、更新チャネルおよびインストーラー） | CLI ツール、メンテナンス |

情報量の多いページ（`Browser`、`Computer`、`Plugins`）では長い縦スクロールを防ぐためページ内サブタブ（`Setup` / `Components` など）を使用します。セクション切り替え時は選択状態、スクロール位置、および復帰フォーカスを保持します。

### ページ文法

- すべてのページは `PageTitle` -> `SettingsSection`（見出し＋末尾のセクションアクション＋1 つの `SettingsGroup`）-> `SettingRow`（左側にタイトル＋補足テキスト、右側にコントロール）で構成します。単一グループページではセクション見出しを省略します。
- 真偽値コントロールは `Switch` に統一します（生のチェックボックスを混在させません）。
- すべてのモーダルは共通の `Dialog` / `ConfirmDialog` プリミティブを使用し、一貫したヘッダー、フッター、`Esc` での閉じる操作、およびフォーカス復元を備えます。
- 操作エラーはトリガーとなった操作の横に表示し、失敗した操作ログは自動展開します。一時的な成功通知は、アクティブなエラーや進捗を消すことなく 5 秒後にクリアされます。
- `features/settings/CapabilityNotice.tsx`（`core/capabilities.ts` 駆動）は、クリック時に生のプラットフォームエラーを出す代わりに、利用できない機能に対する平易な可用性および対処ガイダンスを表示します。
- 組み込みブラウザーが `CEF_INSTALL_MISSING` を報告した場合、インプレースランディングカード（`internal/desktopbridge/embedded_browser.js` + `frontend/src/embedded-browser.ts`）および Settings -> Browser のワンクリックインストール行（`frontend/src/features/settings/pages/BrowserPage.tsx`）が `EmbeddedBrowserService.GetComponentInstallState` / `InstallComponent` を呼び出し、`"embedded-browser-install"` 進捗をストリーム表示して準備完了時に `"capabilities"` を更新します。
- `features/settings/pages/` 配下の Solid 2.0 設定ページ（`NotificationsPage.tsx`、`DiagnosticsPage.tsx`、`AboutPage.tsx`、`RuntimesPage.tsx`、`ProfilesPage.tsx`、`PluginsPage.tsx`、`BrowserPage.tsx`、`ComputerPage.tsx`、`PetsPage.tsx`、`SplashPage.tsx`、`StoragePage.tsx`）は `ThemesPage.tsx` および `PrivacyPage.tsx` とともに `mountSettings2.tsx` 経由でマウントされます。

## Overview 2.0

`features/overview/OverviewDashboard.tsx`（`ConversationTiles.tsx`、`UsageTiles.tsx`、`EnvironmentTiles.tsx`）配下に Solid 2.0 で実装されています。DSH サイドバーアイコン（`sidebar.panellist`）または `View -> Overview` から開きます。読み取り専用の表示サーフェス（コンポーザーなし）であり、アクションから既存の会話、Settings ページ、または Environment ダイアログを開けます。

- ヘッダー: タイトル、日時、`Edit layout`、期間セグメントコントロール（`Today` / `Week` / `Month`）。
- 12 カラムグリッド（行単位 116 px）上の 3 グループで構成され、`SortableJS` によるドラッグ＆ドロップ並び替え結果を `dsh-work-overview-layout` に永続化します。
  - **Conversations**: `Orbit`（7×4）、`Output`（5×2）、`Recent results`（5×2）、`Timeline`（12×1）。
  - **Usage**: `Cost & balance`（3×2）、`Token usage`（5×2）、`Models & cache`（4×2）。
  - **Environment**: `DSH Work`（4×3 — Environment ダイアログ／クイックリカバリーを開く）、`DSH`（4×3 — Upgrade All / Manage Plugins）、`This computer`（4×3 — CPU／メモリ／ディスクゲージ、1 時間スパークライン、エージェントプロセス）、`Health`（12×1 — ステータスチップ）。
- 欠損データは `0` ではなく `—` で表示します。DSH 停止時に古いキャッシュ値を表示する場合は「Last synced at」バナーを表示します。タイル内部ではスクロールしません。

## Desktop Pet

- フレームレス透過ウィンドウ（`pet.html`）、任意で `alwaysOnTop`（既定はオフ）。
- Settings -> Appearance -> Pets のサイズスライダーは **50%〜300%** を 5% 刻みで調整可能です（100% 時の基準スプライトは 96×104 px、最小ウィンドウ幅 240 px、アクティビティバブル用に 64 px 確保、テキストはスプライトに合わせて拡大縮小しません）。
- アクティビティバブルは変化時 8 秒間（またはホバー中）に優先度の高い会話タイトルと状態を表示し、クリックでワークベンチ内の該当会話を開きます。
- 透過余白はアルファ値から導出したバウンディング領域によってポインター入力を透過させます（ヒットマップが 2 秒超古い場合は通常入力にフォールバック）。
- `$DSH_HOME/pets/<id>` 配下の Codex v1/v2 スプライトパッケージ（`pets/`、`avatars/`）、ネイティブ `dsh-pet.json`、およびコミュニティ `config.jsonc` + VP8/VP9 `webm/` パッケージ（音声トラックなし）をサポートします。

## 文言、ローカライゼーション、およびアクセシビリティ

- 文言はユーザーが必要とするアクション、状態、結果、または判断のみを記述し、内部 enum 名、ストレージキー、またはエージェントルールを露出しません。
- Host は `en`、`zh-CN`、`ja-JP` をサポートし、すべての信頼されたサーフェスおよびネイティブメニューで 100% のキー整合性を保ちます。Host が DSH コンテンツを翻訳することはありません。
- すべてのサーフェスは、初期、読み込み中、準備完了、ビジー、無効、待機中、キャンセル済み、回復可能な失敗、および終了失敗の各状態を名前付きステップで網羅します（ラベルなしスピナーや偽の進捗率は禁止）。
- すべてのコントロールはキーボード操作可能であり、視認可能なフォーカスリング、適切な ARIA ロール／状態、常時表示のラベル（プレースホルダーをラベル代わりにしない）、および完全な `prefers-reduced-motion` 対応を備えます。
