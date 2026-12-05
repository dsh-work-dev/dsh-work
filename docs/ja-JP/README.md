[English](../README.md) | [简体中文](../zh-CN/README.md) | 日本語

# DSH Work ドキュメント

このディレクトリには、DSH Work の受諾済み最終状態仕様を格納しています。各ドキュメントは現在のシステムの動作と、コードが維持すべき契約を記述します。

## 仕様一覧

| ドキュメント | 対象範囲 |
|---|---|
| [product.md](product.md) | 目的、ドメイン用語集、所有権境界、プライバシー契約、機能一覧、およびプラットフォーム対応状況 |
| [architecture.md](architecture.md) | プロセストポロジー、モジュール構成、IPC、ホストプラグイン、ストレージ配置、インストーラー、ログ、およびランタイム不変条件 |
| [ui-spec.md](ui-spec.md) | マルチサーフェス UI アーキテクチャ、Solid 2.0 + フレームワーク非依存コア、デザインシステム、二層テーマエンジン、Shell、Startup、Settings 2.0、Overview 2.0、および Desktop Pet |
| [automation.md](automation.md) | Chrome/Edge ブラウザー制御、組み込み CEF ブラウザー、Windows および macOS コンピューター操作、およびコンポーネント管理 |
| [recovery-and-releases.md](recovery-and-releases.md) | バージョンスナップショット、復元トランザクション、障害ポリシー、リリースチャネル、更新の信頼性、およびフィード昇格 |
| [verification.md](verification.md) | 安全性基準、ローカル検証ゲート、CDP UI 検査、およびテスト境界 |
| [branding.md](branding.md) | 製品名（`DSH Work`）と技術識別子（`dsh-work`）、ビジュアルアセット、フォーク、および商標境界 |
| [licensing.md](licensing.md) | `AGPL-3.0-only` の適用範囲、別ライセンスコンポーネント、コントリビューター合意、およびリリースチェックリスト |
| [enforcement.md](enforcement.md) | 所有権記録、証拠保全、侵害申立ての評価、是正通知、およびエスカレーション |

## ルートドキュメント

- [README.ja-JP.md](../../README.ja-JP.md) — 概要およびクイックスタート
- [CONTRIBUTING.md](CONTRIBUTING.md) — ツールチェーン、ビルド・テストワークフロー、CLI の使い方、およびエンジニアリングルール
- [COMMERCIAL.md](COMMERCIAL.md) — ライセンス例外および権利留保
- [AGENTS.md](../../AGENTS.md) — 自動コーディングエージェント向けのリポジトリルール（英語正本）

## 設計判断の保守

技術的な設計判断は該当する仕様セクション内に記載し、現在の選択、根拠、却下した選択肢、および再検討条件を明示します。判断が変わった場合は該当セクションをその場で書き換えます。履歴は Git で保持されます。
