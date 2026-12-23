[English](recovery-and-releases.md) | [简体中文](recovery-and-releases.zh-CN.md) | 日本語

# バージョンリカバリーとリリースチャネル

## 1. バージョンスナップショットとリカバリー

バージョンレコード（内部 API ではスナップショット）は、プロファイルを以前検証済みの DSH ランタイムおよびプラグイン依存セットへ復元します。デーモンがマネージャーロック、リカバリートランザクション、および Worker プロセスを所有するため、UI を閉じても実行中のリカバリーはキャンセルされません。

### 記録と保持
- 通常起動では Worker 起動前に依存入力を採取し、準備完了後に再度検証します。入力が一致した場合、プロファイルの自動 `last-successful` ポイントおよびアプリレベルの `last-running` リカバリーポインターを更新します。
- 同一内容の場合は既存ポイントを更新します。自動保持ではプロファイルごとに最新 2 件のポイントと参照中のポイントを保持します。手動ポイントは削除されるまで保持され、アクティブなポインターまたは進行中のリカバリーから参照されているポイントは保護されます。
- 記録に失敗した場合、健全な Worker を停止したり以前の検証済みポイントを上書きしたりすることなく UI に通知します。復元時には記録された DSH バージョンを再インストールするため、インストール済みランタイムを削除してもバージョンレコードは無効化されません。

### ストレージ契約
- プロファイル単位のポイントは `<profile>/.dsh-work/recovery.json` に保存し、`state.json` には `last-running` ポインターと進行中のリカバリーステージ（`versionRecovery` スキーマバージョン 1）のみを保存します。
- 各ポイントは ID、種別、ラベル、タイムスタンプ、Run context、正確な DSH バージョン、プラグインのバージョン／ソース／グループ、順序付きバンドル一覧、`pnpm-lock.yaml`、必須の `pnpm-workspace.yaml`、Node およびパッケージマネージャーバージョン、プラットフォーム、コンテンツダイジェスト、および任意の自動化ロック識別子を記録します（プロファイルデータ、会話履歴、認証情報、`node_modules` は含みません）。
- 上限: ファイルあたり最大 64 MiB、入力ファイルあたり最大 4 MiB、合計入力最大 32 MiB、手動ポイント最大 128 件、検証済みエントリ最大 1,024 件。認識可能な認証情報を含む入力は拒否されます。

### 復元トランザクション
1. プレビューでポイントの整合性、ダイジェスト、プラットフォーム、一致する Node バージョン、アダプター可用性、自動化契約互換性、および対象プロファイルを検証します。
2. 現在の Worker を停止し、クリーンアップを検証します。
3. リカバリーステージを永続化し、記録された DSH バージョンを管理下ランタイムディレクトリへ強制インストールします。
4. DSH のプラグイン CLI 経由で直接プロファイル依存関係を削除し、スナップショット入力を再適用して強制インストールします（`pnpm --force --frozen-lockfile --config.optimistic-repeat-install=false`）。Host コードが `node_modules` を直接削除することはありません。
5. インストール済みバージョン／入力を再採取し、ダイジェストを検証して Worker を起動し、準備完了チェック通過後にのみコミットします。

### 障害ポリシーと制限
- `automaticRuntimeRollback`（`true` = 自動リカバリー、`false` = ユーザー選択）: コールドスタート失敗時はプロファイルの `last-successful` ポイントを対象とし、切り替え失敗時は `last-running` を対象とします。
- 自動フォールバックは 1 回に制限されます（自動モード有効時、中断されたリカバリーは 1 回だけ再開できます）。それ以上の失敗にはユーザーの明示的な操作が必要です。
- **制限**: 一致する Node バージョンを持つ pnpm レジストリ依存関係をサポートします（Node 自体は再インストールしません）。ローカル／Git ソース、カスタムオーバーライド、およびロックなし npm プロファイルは自動再構築されません。古い DSH バージョンへ復元しても、会話データや DSH Work／拡張機能バイナリはダウングレードされません。

---

## 2. リリースチャネルと更新フィード

DSH Work は `.github/workflows/release.yml` 経由で 3 つの独立した Windows（`amd64`）リリースチャネルを公開しています。

| チャネル | バージョン形式 | ソース | トリガー |
|---|---|---|---|
| `stable` | `X.Y.Z` | タグコミット | タグ `vX.Y.Z` のプッシュ（`.github/workflows/stable.yml`） |
| `beta` | `X.Y.Z-beta.N` | タグコミット | タグ `vX.Y.Z-beta.N` のプッシュ（`.github/workflows/beta.yml`） |
| `nightly` | `X.Y.Z-nightly.YYYYMMDD.<run id>` | `main` | `main` に変更がある場合毎日 `19:17 UTC`、または手動ディスパッチ（`.github/workflows/nightly.yml`） |

`scripts/release-version.mjs`（`internal/release`）がリリース識別子 `{version, channel, base, sourceSha, date, runId, fileVersion}` を算出する唯一の正本です。`build/config.yml` がすでに高いバージョンでない限り、Nightly のベースは公開済み最新 stable リリースより 1 パッチ自動的に繰り上がります。チャネル間で SemVer の優先順位は共有せず、各ビルドはコンパイル時に組み込まれたチャネルに従います。

### リンカー注入識別子と更新の信頼性

`scripts/build-windows.ps1` は 4 つの `internal/version` シンボル `Value`、`BuildChannel`、`DistributionFeed`、`DistributionPublisher`（未署名リリースでは空）を注入し検証します。ローカルビルドはこれらを省略し、更新不可のまま維持します。

更新インストーラーを実行する前に、`internal/selfupdate` は以下を強制します。
1. ダウンロードしたバイト列がフィードの `sha512` ダイジェストおよび `size` と一致すること。
2. インストーラーに埋め込まれたバージョンメタデータがフィードの公開バージョンと一致すること。
3. `DistributionPublisher` がコンパイル時に組み込まれている場合、インストーラーの Authenticode 署名が信頼された Windows ルートへチェーンすること（`WinVerifyTrust`、キャッシュのみの失効確認）および署名者 CN が `DistributionPublisher` と完全一致すること。

任意の GitHub 署名設定（`WINDOWS_SIGNING_CERTIFICATE`、`WINDOWS_SIGNING_CERTIFICATE_PASSWORD`、`WINDOWS_PUBLISHER`、任意の `WINDOWS_SIGNING_TIMESTAMP_URL`）: 証明書とパブリッシャーは必ずセットで設定する必要があり、部分設定はフェイルクローズして公開をブロックします。

### フィードと昇格

各チャネルは、`updater-<channel>` タグの付いたプレリリース上に 1 つの Wails schema-v1 `update.json` アセットを公開します。

```text
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-stable/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-beta/update.json
https://github.com/dsh-work-dev/dsh-work/releases/download/updater-nightly/update.json
```

パイプラインステージ（すべて `cancel-in-progress: false`）:
1. **plan**（`ubuntu-latest`）: リリース識別子と公開適格性を算出。
2. **build**（`windows-latest`）: メタデータ同期（`scripts/sync-version.mjs`）、バイナリおよび NSIS インストーラーのビルド＋任意署名、チェックサムとバージョンメタデータの検証。公開可能なビルドでは使い捨てランナーに Full 候補版をインストールし、バイナリをビルド成果物と照合して CEF を検証します。ビルドしたフロントエンドとアニメーターを使うテストに両方のコンピューター操作エンジンが合格する必要があります。
3. **publish**（`ubuntu-latest`）: インストーラーバイト列検証、`wails3 updater manifest` の生成／検証、GitHub Release の作成（公開済みリリースへの上書きは拒否）。
4. **promote**（`ubuntu-latest`、同時実行グループ `feed-promotion`）: ライブ `update.json` に対して `.github/workflows/promote-feed.sh` を実行。未存在または厳密に新しい場合のみ昇格し、同一バージョン＋ダイジェストでは `idempotent` を返し、古い候補、チャネル不一致、ダイジェスト競合、または不正なフィードは拒否します。
5. **verify-feed**（`windows-latest`）: HTTPS 経由でライブフィードとインストーラーを取得し、チャネル＋ダイジェストを検証。

### ローカル検証と手動フィード修復

```bash
node scripts/release-version.mjs --channel beta --version v0.1.0-beta.1 --source-sha deadbeef
bash .github/workflows/promote-feed.test.sh .github/workflows/promote-feed.sh
actionlint .github/workflows/*.yml
```

リリースは公開されたがフィード昇格に失敗した場合は、リリースマニフェストとインストーラーをダウンロードして `wails3 updater verify -manifest <manifest> -dir <dir>` を実行し、ライブ `update.json` に対して `.github/workflows/promote-feed.sh` を実行して、`promote` の場合にのみアップロードしてください。

### パッケージングエディション（Base と Full）

両エディションは同一の Core Host バイナリおよび Managed Component Store（ダイジェストおよび署名検証付きの `<CacheRoot>/components/<component>/current.json`）を共有します。

- **Base（`base`）**: 組み込み CEF を同梱せず Core Host のみを出荷します（互換エイリアスとして `lite` を維持）。初回セットアップとオートブートストラップが不足している Node および DSH ランタイムを取得し、任意コンポーネントはオンデマンドで Managed Component Store へインストールされ、**Full** と完全に同一のランタイム動作に到達します。
- **Full（`full`）**: 即時利用できるよう Core Host とともに組み込み CEF を事前同梱します。

パッケージングエントリーポイント:
- **macOS**: `scripts/package-macos.mjs --edition base|full`（Full は `wails3 task package:darwin`、Base は `wails3 task package:darwin:base`。`lite` と `package:darwin:lite` は互換エイリアスとして維持）。ローカル macOS 開発（`wails3 task dev`）では、`scripts/wrap-macos-dev-app.mjs` が `bin/dsh-work` をアドホック署名付き `bin/DSH Work Dev.app` バンドル（`build/darwin/Info.dev.plist`）へラップし、リリースバンドルなしで `UNUserNotificationCenter`、TCC 権限、および Dock 識別子が動作するようにします。
- **Windows**: `scripts/build-windows.ps1 -Edition base|full` および `scripts/package-windows.ps1 -Edition base|full`（互換エイリアスとして `lite` を受理）。

### 再開可能なダウンロードとミラーフェイルオーバー

- **検証付き HTTP ダウンロード**（`internal/acquisition/verified_download.go`）: `VerifiedHTTPDownloader` および `VerifiedArchive` は `<destination>.part` と `<destination>.part.json` サイドカーへ書き込み、中断された転送を HTTP `Range` および `If-Range` で再開します（`206` で追記、`200` で全量再開始、`416` でファイル全体 SHA-256 検証またはクリーン再試行）。最終パスへのアトミックリネーム前にファイル全体の SHA-256 検証を実行します。転送が `StallTimeout`（既定 `20s`）を超えて停滞すると試行をキャンセルし、`acquisition.Acquire` が `.part` データを保持したままミラー候補へフェイルオーバーします。
- **自動化パッケージレジストリのフォールバック**（`internal/platform/automationpackages/installer.go`）: 最初に `https://registry.npmjs.org/` を試し、失敗時は `https://registry.npmmirror.com/` へフォールバックします。ミラーインストール中は `package-lock.json` の URL を一時的に書き換え、アトミック公開前に正規の `package-lock.json` を復元します。

### 現在のリリース制限
- 自動リリースフィードは Windows `amd64` インストーラーのみを公開します。macOS パッケージング（`task package:darwin` / `task package:darwin:base`）は別途ビルドされ、アプリ内更新フィードはまだ備えていません。
- Nightly の保持期限クリーンアップは自動化されていません。
- フィードはミラー構成なしで GitHub Releases から直接配信されます。
