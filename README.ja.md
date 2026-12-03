# Workkeel

コーディングエージェントのタスクを、リポジトリ内のファイルで管理する小さなフレームワーク。

承認した範囲や引き継ぎ、レビューの証跡は、Git コミットに結び付けてコードのそばに残します。
普段のコーディングツールをそのまま使えます。コアに必要なのはリポジトリ内のファイルと CLI だけです。

[English](README.md) · [繁體中文](README.zh-TW.md) · 日本語

[![CI](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml/badge.svg)](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml)

Workkeel 3.0.0（Go）· 2026-12-03 リリース、タグ [v3.0.0](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0) · [MIT](LICENSE)

どの部分が安定版・ベストエフォート・実験的機能かは、[互換性保証](docs/concepts/compatibility.md)（英語）にまとめています。

## Workkeel を使う理由

- **ツールを変えても再開できる：**会話が終わっても、別のコーディングツールに移っても、タスクの範囲、判断、途中の成果が残ります。
- **渡した変更そのものをレビューする：**別の Agent が提出コミットを確認し、その後に承認権限を持つ人が受け入れます。
- **リスクに応じてレビューする：**最初にリスク区分を合意し、ポリシーや変更内容に応じて引き上げます。やり直し回数にも上限があります。
- **コアを小さく保つ：**タスクの管理にサーバーやモデル呼び出し、グローバルなモデル設定の変更は要りません。

## 向かない用途

Workkeel はサンドボックスでもエージェントランタイムでもなく、デプロイも行いません。
普段のコーディングツールで権限を制御し、変更を実行します。Workkeel では、
タスクの権限と証跡をコミットに結び付けます。ここがタスクトラッカーとの違いです。
コーディングの実行ループは既存のツールに任せる点で、エージェントフレームワークとも異なります。

## タスクの流れ

<picture>
  <source media="(max-width: 640px)" srcset="docs/assets/workkeel-workflow-mobile.svg">
  <img src="docs/assets/workkeel-workflow.svg" alt="範囲とリスクを合意し、普段のツールで実装、別の Agent が提出コミットをレビューし、受け入れて完了。レビュー不合格でも test に留まり、承認者が task rework を実行して初めて同じ契約のまま intake に戻る。やり直しは low が 2 回、その他は 3 回まで。上限では停止して人に判断を求める。">
</picture>

範囲、権限、受け入れ条件、リスク区分を合意してからタスクを引き受け、
普段のツールで実装し、コミットを別の Agent に渡してレビューを受けます。
引き受ける前に作業をコミットしていた場合は、[タスクより前に始めた作業の引き受け方](docs/getting-started/workkeel.md#claim-work-that-started-before-the-task)（英語）を参照してください。
レビューが不合格なら、承認者が `task rework` を実行するまでタスクは `test` に留まります。
実行すると、不合格の記録を残して同じ契約のまま `intake` に戻ります。
builder が再び引き受け、新しいコミットを提出します。
やり直しは `low` が 2 回、その他は 3 回までで、上限に達したら停止して人に判断を求めます。
合格後は権限を持つ承認者が同じ候補をクローズします。`high` と `critical` では、
別のモデルファミリーによるレビューと所定の相互レビューを経て、元の承認者（Principal）がクローズします。

## 流れのプレビュー

ここでは 1 つのタスクで使うコマンドだけを示します。通しの手順は[最初のタスク](docs/getting-started/first-task.md)（英語）を参照してください。下の手順で CLI を用意したら、ベースラインのコミットがある Git プロジェクトで実行します。出力には JSON の一部のフィールドだけを載せています。
[最初のタスクの手順 3](docs/getting-started/first-task.md#3-register-the-identities-you) のポリシーファイルは、1 人の `owner` の下に `builder`、`reviewer`、`approver` を登録します。`init .` だけを実行した場合、登録されるのは `builder` と `reviewer` です。
owner がタスクと受け入れを承認し、2 つの Agent がそれぞれ実装とレビューを行い、`approver` が owner の判断を記録します。

```text
$ workkeel init . --policy task-policy.json
{"initialized":true,"mode":"task-first"}
# .workkeel/ を Git の対象から除外し、生成した設定ファイルをコミットしてから引き受ける。
$ workkeel task new --goal "Clarify the guide" --acceptance "The guide names its audience" --write docs --risk low --actor builder
{"id":"WK-0001","state":"intake"}
$ workkeel task claim --id WK-0001 --actor builder
{"id":"WK-0001","state":"build"}
# builder がガイドを編集、確認し、変更をコミットする。
$ workkeel task handoff --id WK-0001 --actor builder --summary "Guide updated"
{"id":"WK-0001","state":"test"}
# reviewer が提出されたコミットを受け入れ条件と照らし合わせる。
$ workkeel task review --id WK-0001 --actor reviewer --judgment pass --summary "Meets the criterion"
{"id":"WK-0001","state":"release_gate"}
# owner が受け入れ、承認する Principal に属する approver が記録する。
$ workkeel task close --id WK-0001 --actor approver --summary "Owner accepts" --rollback "Revert the guide commit"
{"id":"WK-0001","state":"done","external_release":"not-performed"}
```

`external_release` はタスクのクローズ記録のフィールドです。`not-performed` は、このプレビューのタスクがリポジトリの外に何もリリースしていないことを記録します。Workkeel 3.0.0 のリリースとは関係ありません。

この `low` の例では証跡ファイルを省略できます。他の区分の要件は下の表を参照してください。
CLI はライフサイクルを記録するだけで、編集やレビューは Agent が行います。
`.ai-org/` のタスク記録も、作業の変更と一緒に、またはタスクをクローズした後にコミットしてください。

## クイックスタート

Workkeel 3.0.0 は Go で書かれた単一のコマンド `workkeel` です。Git とコーディングツール、`go.mod` に書かれたバージョンの Go が必要です。
3.0 のリリースアーカイブ、Homebrew の formula、npm パッケージはないので、ソースからビルドします。

```sh
git clone https://github.com/zsz1210/workkeel.git
cd workkeel
go build -o workkeel ./cmd/workkeel
./workkeel version    # 3.0.0 と表示されます
```

ビルドした `workkeel` を `PATH` に置くか、clone の中で `workkeel` の代わりに `go run ./cmd/workkeel` を実行してください。

タスクを始める前に、リポジトリにはベースラインのコミットが必要です。新しいリポジトリでは、
含めるファイルを確認してから `git add -A && git commit -m baseline` を実行します。

自分のプロジェクトの Git リポジトリに移り、`workkeel start .` で書き込みを伴わないセットアップ案内を確認します。
`init` の後にもう一度 `workkeel start .` を実行すると、任意で使える[指示ファイルの連携](docs/extensions/workkeel-context.md#connect-native-instructions)の案内が出ます。
初期化、ポリシー、証跡、ロールバックは[クイックスタートガイド](docs/getting-started/workkeel.md)を参照してください。
Workkeel 自体を開発する場合は[貢献ガイド](CONTRIBUTING.md)に従ってください。

初めて使う場合は、[最初のタスク](docs/getting-started/first-task.md)（英語）のコマンドを順に実行してください。このガイドでは、練習用のリポジトリで 2 つの Agent が 1 つのタスクを終えるまでを進め、クローズが拒否されたときの戻し方も示します。
タスクの証跡がそれぞれ何を保証するかは、[証跡の保証範囲](docs/concepts/evidence-guarantees.md)（英語）にまとめています。

Workkeel には、実装用とレビュー用の 2 つの Agent ID が必要です。コーディングツールが 1 種類しかない場合も、`low` と `standard` の作業は 2 つの別々のセッションで進められます。[コーディングツールが 1 種類のとき](docs/getting-started/first-task.md#with-only-one-coding-tool)（英語）を参照してください。

## リスク区分

| 区分 | 主な用途 | クローズ前の要件 | やり直し上限 |
| --- | --- | --- | --- |
| `low` | ドキュメント、文言の変更 | 別の Agent によるレビュー。証跡ファイルは任意 | 2 |
| `standard` | 通常の機能と修正 | 引き継ぎの証跡、別の Agent によるレビュー | 3 |
| `high` | 認証、データ移行、機密データ | 別のモデルファミリー、レビュアー自身の報告書と相互レビュー。未解決事項なし。元の承認者がクローズ | 3 |
| `critical` | デプロイ、CI、本番環境の設定 | `high` の全要件に加え、引き継ぎ時のロールバック計画とコミット済みの承認記録 | 3 |

上限に達したら停止し、範囲の見直し、新しいタスクの承認、キャンセルのいずれかを人に判断してもらいます。
[QA 手順](docs/operations/workkeel-review-assessment.md#independent-qa-and-release-gate)では、
Must fix は進行を止める指摘、Consider／Note／Dismiss は記録する指摘として扱い、
`high` と `critical` には Codex／Claude による独立した相互レビューを求めます。
CLI は登録済みのモデルファミリーを検査しますが、それだけでは相互レビューの実施を証明できません。

## 以前のバージョンからのアップグレード

Workkeel 3.0.0 は、Workkeel 2.x でセットアップしたプロジェクトでも動きます。`workkeel.lock` で 2.x を固定したプロジェクトは互換として扱い、バージョンの警告なしでコマンドが動きます。Workkeel は固定バージョンを変更しません。
3.0.0 に移すには、`workkeel upgrade --actor <agent-id>` を実行します。`<agent-id>` には、承認権を持つ Principal の下に登録された Agent の ID を指定します。Principal 自身の ID ではありません。タスクの記録は変換しません。

Workkeel 3.0.0 では、`learning`、`skill-lifecycle`、`model-policy`、`retention`、`dispatch`、`usage`、`goal`、`autonomy` の各コマンドと、review recovery、Workkeel Loop を削除しました。
削除したコマンドは `command-removed` エラーで止まり、何も書き込まず、終了コード 1 で終わります。保存済みの記録はディスクに残ります。
これらが必要な場合は、npm で配布している以前の Node.js 版 CLI、Workkeel 2.1.0（`@zsz1210/workkeel`）を使ってください。Node.js 24.15+ が必要です。

`init` は `workkeelw.mjs` ランチャーを書き込まなくなりました。`workkeel` バイナリを直接実行してください。`upgrade` は 2.x のランチャーを残したまま `stale-launcher` の警告を出します。このファイルは削除してかまいません。
`WORKKEEL_NODE` と `WORKKEEL_NODE_ENTRY` は効果がなくなりました。詳しくは [3.0.0 の CHANGELOG](CHANGELOG.md#300) を参照してください。

`monitor`、`workspace`、`workflow`、`headroom` は Workkeel 2.0.0 で削除済みです。1.x を固定したままのプロジェクトは、[2.0.0 の CHANGELOG](CHANGELOG.md#200) の手順でアップグレードしてください。

## 任意の追加機能

- **[タスク計測](docs/operations/workkeel-usage.md)：**`workkeel task metrics` で記録済みのトークンと時間を読み取ります。Workkeel 2.x のプロジェクトが書き込んだホスト使用量の記録も読み取りますが、Workkeel 3 は新しい記録を収集しません。
- **[週次レポート](docs/operations/team-adoption-and-risk.md#review-scores-optional)：**`workkeel stats --report --cutoff <ISO-time> --timezone <IANA-zone>` が読み取り専用の週次レポートを生成します。モデル／API の費用はかかりません。`--project` を繰り返すと、複数のプロジェクトをまとめて集計できます。0.1.0-beta.1 のプロジェクトは読み取りません。その場合は Workkeel 2.x を使ってください。

これらの機能やその他の任意機能は、[ドキュメント一覧](docs/README.md)で確認できます。

## 制限

- あらゆる中断からの復旧や、新しいマシンへのインストールは十分に検証できていません。
- Principal と Agent は記録上の名前であり、認証済みアカウントではありません。Workkeel は 2 つの Principal が別人であることや、実際に使ったモデルを証明できません。
- ローカルロックは複数マシン間の調整には使えません。ネイティブホストの使用量データは、Workkeel 2.x のプロジェクトが記録した場合にだけ残ります。
- 証跡のチェックは、ファイルがどのコミットとダイジェストに対応するかを確かめるもので、報告の内容が正しいかどうかは確かめません。パスしか記録しない証跡もあります。[証跡の保証範囲](docs/concepts/evidence-guarantees.md)（英語）を参照してください。

## ドキュメントと貢献

[ドキュメント](docs/README.md) · [最初のタスク](docs/getting-started/first-task.md) · [証跡の保証範囲](docs/concepts/evidence-guarantees.md) · [アーキテクチャ](docs/concepts/architecture.md) · [テスト](docs/getting-started/testing.md) · [貢献ガイド](CONTRIBUTING.md) · [セキュリティ](SECURITY.md) · [MIT](LICENSE) · [サードパーティの表記](THIRD_PARTY_NOTICES.md)
