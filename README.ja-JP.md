[English](README.md) | [简体中文](README.zh-CN.md) | 日本語

# DSH Work

DSH Work は [DeepSeek Harness (DSH)](https://github.com/deepseek-ai/deepseek-harness) 向けのローカルファーストなデスクトップホストです。エージェント、会話、プラグイン、Workspace の所有権を DSH 側に保ったまま、バージョン管理された DSH ランタイムをマネージドなデスクトップアプリケーションとして実行します。

## 主な機能

- **ローカルファーストなプライバシー**: 管理下の `dsh-work` プロファイルでは、プロダクトアナリティクス、デスクトップおよびフィードバックテレメトリ、セッションログ提供、プラグインインベントリ報告を無効化します。機能上の通信は、ユーザーが有効にしたモデルプロバイダー、Web ツール、またはブラウザー連携先のみに送信されます。
- **プロセス分離**: ユーザー単位のバックグラウンドデーモンが DSH Worker、トレイ、Desktop Pet、通知、および自動化リースを所有します。UI ウィンドウを閉じたりクラッシュしたりしても、バックグラウンドタスクは継続して実行されます。
- **ランタイムおよびプロファイル管理**: DSH および Node ランタイム、プロファイル、サードパーティおよび公式プラグイン、バージョンスナップショット、ならびに自動・手動リカバリーを管理します。
- **デスクトップおよびブラウザー自動化**: パッケージ化されていない拡張機能経由での Chrome/Edge 制御、組み込み CEF ブラウザー、または独立した権限ウィンドウで制御されるスコープ付きコンピューター操作（Windows では Cua Driver、Windows/macOS では AUV）を実行できます。
- **統合ワークベンチ**: カスタムトップバー、差し替え可能な起動スプラッシュ、DSH 同期対応のマルチテーマ外観エンジン、Desktop Pet オーバーレイ、および DSH 停止中でも利用可能な Overview ダッシュボードを備えています。

## クイックスタート

固定されたツールバージョン（Go 1.25.14、Wails v3.0.0-beta.16、Node.js >= 24.9.0、npm >= 11）は `toolchain.lock.json` を確認してください。

```bash
wails3 task frontend:install
wails3 task dev
```

ローカル検証スイートを実行します。

```bash
wails3 task verify
```

デスクトップアプリとマネージャー CLI をビルドします。

```bash
wails3 task build
wails3 task build:dsh-work
```

## ドキュメント

仕様全体は [docs/ja-JP/README.md](docs/ja-JP/README.md) を参照してください。

- [プロダクト仕様](docs/ja-JP/product.md) — 目的、用語集、所有権境界、およびプラットフォーム対応状況
- [アーキテクチャ](docs/ja-JP/architecture.md) — プロセストポロジー、IPC、ホストプラグイン、ストレージ、およびランタイム不変条件
- [UI 仕様](docs/ja-JP/ui-spec.md) — マルチサーフェスレイアウト、デザインシステム、テーマ、Settings、Overview、および Desktop Pet
- [自動化](docs/ja-JP/automation.md) — ブラウザー制御、組み込みブラウザー、コンピューター操作、およびコンポーネント管理
- [リカバリーとリリース](docs/ja-JP/recovery-and-releases.md) — バージョンスナップショット、リカバリーポリシー、リリースチャネル、および更新フィード
- [検証と安全性](docs/ja-JP/verification.md) — セキュリティ境界、ローカル検証、および CDP UI チェック
- [コントリビューション](docs/ja-JP/CONTRIBUTING.md) — ツールチェーン、ワークフロー、CLI の使い方、およびエンジニアリングルール

## ライセンスとブランド

DSH Work は、別ライセンスを宣言するコンポーネント（Apache-2.0 の `browser-extension/` など）を除き、[AGPL-3.0-only](LICENSE) でライセンスされています。AGPL-3.0-only の下での商用利用は許可されています。裁量による書面での例外については [COMMERCIAL.md](docs/ja-JP/COMMERCIAL.md) を参照してください。ライセンス、帰属表示、およびブランドルールについては [docs/ja-JP/licensing.md](docs/ja-JP/licensing.md) および [docs/ja-JP/branding.md](docs/ja-JP/branding.md) を参照してください。
