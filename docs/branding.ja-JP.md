[English](branding.md) | [简体中文](branding.zh-CN.md) | 日本語

# 名称およびブランド使用

すべての言語において、製品名は **DSH Work** です（ウィンドウタイトル、インストーラー、メニュー、通知、ドキュメント、およびメタデータ）。スペースと大文字・小文字の表記を維持してください。

DSH Work は DeepSeek Harness (DSH) 向けのデスクトップホストです。その関係は互換性および統合として記述し、アップストリームのスポンサーシップや推奨として表現しないでください。製品名は法人格ではなく、契約や権利主張における権利者の法的名称を置き換えるものではありません。

## 製品名と技術識別子

| 文脈 | 正確な表記 |
|---|---|
| 製品名および公開文章 | `DSH Work` |
| 開発ビルド通知の表示名 | `DSH Work Dev` |
| リポジトリ | `dsh-work-dev/dsh-work` |
| 実行ファイルおよび CLI | `dsh-work.exe`、`dsh-work-cli.exe`（macOS/Linux では `.exe` なし） |
| Go モジュールおよびホストプラグインスコープ | `github.com/local/dsh-work`、`@dsh-work/*` |
| URL スキームおよびバンドル ID | `dsh-work://`、`com.local.dsh-work` |
| 管理下プロファイルおよびストレージキー | `dsh-work` |

表示テキストの変更によってユーザーデータやインストール先が移動しないよう、ファイル名、コマンド、URL、データパス、レジストリキー、パッケージ名、および IPC 識別子は正確に維持してください。

## ビジュアルアセット

ブランドマークはクジラ尾のシルエットです。提供されたアセットをそのまま使用し、描き直し、引き伸ばし、回転、トリミング、囲み図形の追加、またはエフェクト適用を行わないでください。

| 用途 | アセットパス |
|---|---|
| アプリケーションアイコン | `frontend/public/branding/dsh-work-appicon.png` |
| ライト背景用アプリケーションアイコン | `frontend/public/branding/dsh-work-appicon-light.png` |
| 単独マーク | `frontend/public/branding/dsh-work-mark.png`、`frontend/public/branding/dsh-work-mark-black.png` |
| トレイアイコン | `frontend/public/branding/dsh-work-tray.png`、`frontend/public/branding/dsh-work-tray-dark.png`、`frontend/public/branding/dsh-work-tray-template.png` |
| エージェントポインター（ロゴではなく操作アセット） | `frontend/public/branding/agent-pointer.json`、`frontend/public/branding/agent-pointer.svg` |

## フォーク、参照、および再配布

- 正確なテキスト参照、レビュー、チュートリアル、および互換性表記では、推奨を示唆しない範囲で DSH Work に言及できます。
- 改変されたフォークまたは独立して保守されるフォークは、必要な著作権表示、ライセンス表示、および帰属表示を保持しつつ、異なる製品名、アイコン、およびパブリッシャー識別子を使用する必要があります。
- 未改変の再配布物は、公式ステータスを示唆することなく、正確なバージョン、元のソース（`https://github.com/dsh-work-dev/dsh-work/releases`）、および実際の配布者を明記する必要があります。

## コードライセンスとブランド許諾

[LICENSE](../LICENSE) は著作権上の許諾のみを規律し、商標ライセンスや推奨は付与しません。ブランド使用許諾の申請は [ライセンス問い合わせチャネル](../COMMERCIAL.ja-JP.md#例外の申請) から行ってください。登録商標記号は権利者によって確認された場合にのみ使用してください。誤認を招くブランド使用については [enforcement.ja-JP.md](enforcement.ja-JP.md) に従って対応します。
