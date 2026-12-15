[English](CONTRIBUTING.ja-JP.md) | [简体中文](CONTRIBUTING.zh-CN.md) | 日本語

# DSH Work へのコントリビューション

## コントリビューターライセンス

DSH Work は `AGPL-3.0-only` を採用しており、裁量による書面でのライセンス例外を留保しています。著作権の対象となるコードを提出する前に、[ライセンス問い合わせ](https://github.com/dsh-work-dev/dsh-work/issues) を起票し、AGPL 配布および商用再ライセンスの双方を対象とするコントリビューター合意を締結してください。

プルリクエストや sign-off のみでは商用再ライセンス権は付与されません。メンテナーは署名済み合意書が保管されるまで、外部からの著作権対象コントリビューションをマージしません。合意書は公開 PR ではなく非公開に保管されます。詳細は [docs/licensing.ja-JP.md](docs/licensing.ja-JP.md) を参照してください。

## ツールチェーン

`toolchain.lock.json` に固定されたバージョンを使用してください。

- Go `1.25.14`
- Wails CLI および Go モジュール `v3.0.0-beta.16`
- Node.js `^24.22.3 || >=26.13.1`
- npm `>= 11`（フロントエンド依存関係は `frontend/package-lock.json` で固定）

マシン上で解決された Go、Node、npm、および Wails 環境を使用してください。サンドボックスエラーを回避する目的で `GOPROXY`、`GOCACHE`、`GOMODCACHE`、npm キャッシュ、または pnpm ストアのパスを移動しないでください。

フロントエンド依存関係をインストールします。

```bash
wails3 task frontend:install
```

実 DSH スモークテスト用の固定ローカル DSH フィクスチャをインストールします（明示的な開発操作であり、通常のアプリ起動では実行されません）。

```bash
wails3 task setup:dsh
```

## 開発ワークフロー

Wails の開発ループを開始します。

```bash
wails3 task dev
```

マウスやキーボードを奪わずに実行中の UI を検査するには、[docs/verification.ja-JP.md](docs/verification.ja-JP.md) に従ってください。

PR を作成する前に、すべてのローカルチェックを実行します。

```bash
wails3 task verify
```

個別のチェック:

```bash
wails3 task format:check
wails3 task test
wails3 task frontend:test
wails3 task frontend:typecheck
wails3 task frontend:build
wails3 task docs:check
```

バイナリのビルドと実行:

```bash
wails3 task build
wails3 task build:dsh-work
wails3 task run
```

プラットフォーム固有のチェックおよびパッケージング:

- Windows 実 DSH トレーサーバレット: `wails3 task test:windows-real-dsh`
- Windows 統合デスクトップライフサイクル: `wails3 task test:desktop`
- Windows ユーザー単位 NSIS インストーラー（`PATH` または既定のインストール先に NSIS `3.12.0` が必要）: `wails3 task package:windows`
- macOS Apple Silicon アプリおよび DMG（`DSH_WORK_MAC_CEF_SDK` が必要）: `wails3 task package:darwin`

## マネージャー CLI

`bin/dsh-work-cli` はオンライン操作のために実行中のユーザー単位デーモンに接続します。デーモンに到達できない場合、マネージャーコマンドはロック付きのオフラインアクセスにフォールバックします（アクティブなロックをバイパスすることはありません）。`status` および `restart` には実行中のデーモンが必要です。`stop --wait` は停止済みの場合でも冪等です。CLI がデーモンを自動起動することはありません。

```bash
bin/dsh-work-cli status
bin/dsh-work-cli runtime list
bin/dsh-work-cli profile list
bin/dsh-work-cli use --runtime "<runtime-id>" --data-directory dsh-work --profile dsh-work
bin/dsh-work-cli plugin list --data-directory dsh-work --profile dsh-work
```

## リリースブランチ

- `main`: DSH リリース候補および安定版リリース。
- `dsh-preview`: DSH アルファリリース。通常の変更は `main` に取り込み、`dsh-preview` へマージします。ランタイムを切り替える前に、各ブランチで正確な DSH バージョンを固定して検証してください。

## エンジニアリングルール

- 一度に 1 つのエンドツーエンドスライスを出荷してください。
- OS、Wails、および DSH の詳細は薄いアダプターの背後に閉じ込め、ポリシーとライフサイクル状態はドメインモジュールに保持してください。
- 独自インフラよりも成熟し保守されている依存ライブラリを優先してください。独自コードが必要な場合はその理由を記録してください。
- 型付きの結果と安定した `lifecycle.ErrorCode` 値を返してください。表示テキストを制御プロトコルとしてパースしないでください。
- すべてのプロセス、goroutine、タイマー、サブスクリプション、およびバッファーに単一の所有者と有限のライフタイムを与えてください。キャンセルを伝播し、すべての終了経路でクリーンアップを検証してください。
- 既定でユーザー所有の DSH データを保持してください。永続化形式やワイヤーフォーマットを変更する場合は互換性契約を文書化してください。
- 任意のネイティブメソッドを WebView コンテンツに公開しないでください。また、認証情報、トークン、Cookie、機密フォーム入力、またはページ全文をログに出力しないでください。
- プラットフォーム差分はプラットフォームアダプター内に閉じ込め、未対応の動作は正直に報告してください。
- すべてのインターフェース変更では [docs/ui-spec.ja-JP.md](docs/ui-spec.ja-JP.md) に従ってください。

## RED ナレッジワークフロー

`red.toml` はリポジトリの Research、Evolve、および Document の配置先を定義します。

- `.research/records/` — 未解決の調査および根拠（ローカル専用、Git 追跡対象外）。
- `.evolve/` — 進行中または提案中の変更（ローカル専用、Git 追跡対象外）。
- Document パス（`README*.md`、`CONTRIBUTING.md`、`COMMERCIAL.md`、`AGENTS.md`、`docs/**`） — 受諾済みの最終状態仕様。

変更が受諾されたら Document パスを更新し、正式ドキュメントを `en`、`zh-CN`、`ja-JP` の 3 言語で同期させた上で、以下により検証してください。

```bash
red check --json
wails3 task docs:check
```

## レビューチェックリスト

レビューを依頼する前に、以下を確認してください。

- 観測可能な挙動が 3 言語すべての最終状態仕様と一致していること。
- 主要な境界決定や依存関係選定が該当する仕様セクションに記録されていること。
- キャンセル、失敗、およびクリーンアップ経路が契約テストまたは E2E テストでカバーされていること。
- ログ、診断情報、およびフィクスチャに秘密情報や個人データが含まれていないこと。
- `wails3 task verify` がエラーなく完了すること。
