# Workkeel

用儲存庫檔案協調 coding agents 任務的小型框架。

把核准範圍、交接與審查證據留在程式碼旁，綁定 Git commit。
你可以沿用現有的 coding tool，核心只需要儲存庫檔案和 CLI。

[English](README.md) · 繁體中文 · [日本語](README.ja.md)

[![CI](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml/badge.svg)](https://github.com/zsz1210/workkeel/actions/workflows/ci.yml)

Workkeel 3.0.0（Go）· 2026-12-03 發布，標籤 [v3.0.0](https://github.com/zsz1210/workkeel/releases/tag/v3.0.0) · [MIT](LICENSE)

哪些部分穩定、盡力維護或屬於實驗性功能，見 [相容性保證](docs/concepts/compatibility.md)（英文）。

## 為什麼用 Workkeel

- **換工具也能接著做：**對話結束或切換 coding tool 後，任務範圍、決策與部分成果仍在。
- **審查確切變更：**由不同 Agent 檢查交付的 commit，再由 approver 驗收。
- **依風險決定審查要求：**先約定風險等級，政策與實際變更可提高等級；重做次數設有上限。
- **核心保持小巧：**協調任務不需要伺服器、模型呼叫或修改全域模型設定。

## 哪些情況不適合

Workkeel 不是 sandbox，也不是 agent runtime，不會替你部署。
你的 coding tool 負責限制權限、執行變更。和任務追蹤器相比，Workkeel 把任務授權和證據
綁到 commit；和 agent framework 相比，它把寫程式的執行迴圈留給你現有的工具。

## 一個任務怎麼走

<picture>
  <source media="(max-width: 640px)" srcset="docs/assets/workkeel-workflow-mobile.svg">
  <img src="docs/assets/workkeel-workflow.svg" alt="約定範圍與風險，以現有 coding tool 實作，由不同 Agent 審查確切 commit，再驗收、完成。審查失敗仍停在 test，直到 approver 執行 task rework，才沿用同一份契約回到 intake；low 最多重做 2 次，其餘 3 次，達上限就停下來問人。">
</picture>

先約定範圍、權限、驗收條件和風險等級，再認領任務，用 coding tool 實作，
交付 commit 給另一個 Agent 審查。
如果認領前就已經提交了實作，見[認領任務前就開始的工作](docs/getting-started/workkeel.md#claim-work-that-started-before-the-task)（英文）。
審查失敗後，任務會停在 `test`，直到 approver 執行 `task rework`。
這個指令會保存失敗紀錄，並沿用同一份契約把任務送回 `intake`。接著由 builder 重新認領，交付新的 commit。
`low` 最多重做兩次，其餘等級三次，達上限就停下來問人。
審查通過後，由有權限的 approver 結案；`high` 與 `critical` 須由不同模型家族審查，
完成規定的交叉審查，再由原核准人（Principal）結案。

## 流程預覽

這裡只列出一個任務會用到的指令，完整走一次請看[第一次任務](docs/getting-started/first-task.md)（英文）。依下方步驟安裝 CLI，再到已有 baseline commit 的 Git 專案執行。輸出只列出部分 JSON 欄位。
[第一次任務第 3 步](docs/getting-started/first-task.md#3-register-the-identities-you)的政策檔會在同一位 `owner` 下註冊 `builder`、`reviewer` 和 `approver`；只執行 `init .` 的話，只會註冊 `builder` 和 `reviewer`。
owner 核准任務與驗收，兩個 Agent 各自完成實作和審查，再由 `approver` 記錄 owner 的決定。

```text
$ workkeel init . --policy task-policy.json
{"initialized":true,"mode":"task-first"}
# 忽略 .workkeel/，並在認領前提交產生的設定檔。
$ workkeel task new --goal "Clarify the guide" --acceptance "The guide names its audience" --write docs --risk low --actor builder
{"id":"WK-0001","state":"intake"}
$ workkeel task claim --id WK-0001 --actor builder
{"id":"WK-0001","state":"build"}
# builder 修改指南、檢查內容並提交變更。
$ workkeel task handoff --id WK-0001 --actor builder --summary "Guide updated"
{"id":"WK-0001","state":"test"}
# reviewer 依驗收條件檢查交付的確切 commit。
$ workkeel task review --id WK-0001 --actor reviewer --judgment pass --summary "Meets the criterion"
{"id":"WK-0001","state":"release_gate"}
# owner 驗收；由核准 Principal 底下的 approver 記錄。
$ workkeel task close --id WK-0001 --actor approver --summary "Owner accepts" --rollback "Revert the guide commit"
{"id":"WK-0001","state":"done","external_release":"not-performed"}
```

`external_release` 是任務結案紀錄的欄位。`not-performed` 表示這個預覽任務沒有在儲存庫以外發布任何東西，和 Workkeel 3.0.0 的發布無關。

這個 `low` 範例不需要證據檔，其他等級的要求見下表。
CLI 只記錄生命週期，修改和審查由你的 Agent 完成。
`.ai-org/` 的任務紀錄也要提交，可以跟工作成果一起，或在結案後提交。

## 快速開始

Workkeel 3.0.0 是用 Go 寫的單一指令 `workkeel`。你需要 Git、coding tool，以及 `go.mod` 指定的 Go 版本。
3.0 沒有發布用的壓縮檔、Homebrew formula 或 npm 套件，請從原始碼建置：

```sh
git clone https://github.com/zsz1210/workkeel.git
cd workkeel
go build -o workkeel ./cmd/workkeel
./workkeel version    # 會印出 3.0.0
```

把建置好的 `workkeel` 放進 `PATH`，或在 clone 裡用 `go run ./cmd/workkeel` 代替 `workkeel`。

開始任務前，儲存庫需要一個 baseline commit。如果是新的儲存庫，先確認要納入哪些檔案，
再執行 `git add -A && git commit -m baseline`。

切換到你自己的專案 Git 儲存庫，執行 `workkeel start .` 預覽設定步驟，不會寫入檔案。
完成 `init` 後再執行一次 `workkeel start .`，會看到選用的[指示檔橋接](docs/extensions/workkeel-context.md#connect-native-instructions)建議。
初始化、政策、證據與回復方式見[快速入門指南](docs/getting-started/workkeel.md)。
要開發 Workkeel 本身，請照[貢獻指南](CONTRIBUTING.md)操作。

第一次用 Workkeel，可以先照[第一次任務](docs/getting-started/first-task.md)（英文）做一遍：在練習用的儲存庫裡讓兩個 Agent 走完一個任務，中間會故意碰到一次結案被拒，再示範怎麼復原。
各種任務證據分別能證明什麼，見[證據保證對照表](docs/concepts/evidence-guarantees.md)（英文）。

Workkeel 需要兩個 Agent 身分，一個負責實作，一個負責審查。如果只有一種 coding tool，`low` 和 `standard` 風險的工作可以用兩個分開的會話處理，見[只有一種 coding tool 時](docs/getting-started/first-task.md#with-only-one-coding-tool)（英文）。

## 從 README 往下讀

README 有三種語言，更深入的文件只有英文。建議照這個順序讀：

1. 本頁：用途、任務流程、風險等級和限制。
2. [第一次任務](docs/getting-started/first-task.md)：從建置到結案，每一步都寫了由誰執行、哪些檔案要提交。可以直接照著指令做。
3. [證據保證對照表](docs/concepts/evidence-guarantees.md)：看懂 summary 裡的 `committed`、`present` 和 digest 各代表什麼，哪些只是作者自己的說法。
4. [快速入門指南](docs/getting-started/workkeel.md)：完整的指令和 request 檔格式，以及怎麼把認領前就做的工作納入任務。
5. [團隊導入與風險等級](docs/operations/team-adoption-and-risk.md)：自訂政策，以及 `high`、`critical` 多了哪些要求。
6. 其他主題查[文件索引](docs/README.md)。

## 風險等級

| 等級 | 常見用途 | 結案前要求 | 重做上限 |
| --- | --- | --- | --- |
| `low` | 文件、文字調整 | 不同 Agent 審查；證據檔可省略 | 2 |
| `standard` | 一般功能與修正 | 交付證據、不同 Agent 審查 | 3 |
| `high` | 認證、資料遷移、敏感資料 | 不同模型家族、審查者自己的報告及交叉審查；無未解問題；原核准人結案 | 3 |
| `critical` | 部署、CI、正式環境設定 | `high` 的全部要求，加上交付時的回復計畫與已提交的核准紀錄 | 3 |

達上限就停下來，請人決定重訂範圍、核准新任務或取消。
[QA 流程](docs/operations/workkeel-review-assessment.md#independent-qa-and-release-gate)
將問題分為 Must fix（阻擋）及 Consider／Note／Dismiss（留存紀錄），
並要求 `high`、`critical` 由 Codex／Claude 獨立交叉審查；
CLI 會檢查已註冊的模型家族，但這項檢查本身不能證明交叉審查已完成。

## 從舊版升級

用 Workkeel 2.x 設定好的專案，可以直接用 Workkeel 3.0.0。`workkeel.lock` 鎖定 2.x 的專案視為相容：指令照常執行，不會出現版本警告，Workkeel 也不會改動鎖定版本。
要把鎖定版本移到 3.0.0，請執行 `workkeel upgrade --actor <agent-id>`。`<agent-id>` 要填有核准權的 Principal 底下已註冊的 Agent，不是 Principal 本身的 ID。這個指令不會轉換任務紀錄。

Workkeel 3.0.0 移除了 `learning`、`skill-lifecycle`、`model-policy`、`retention`、`dispatch`、`usage`、`goal`、`autonomy` 這些指令，以及 review recovery 和 Workkeel Loop。
執行已移除的指令會以 `command-removed` 錯誤停止，不寫入任何東西，結束碼為 1。既有紀錄留在磁碟上。
需要這些功能時，請用 Workkeel 2.1.0，也就是 npm 上的舊版 Node.js CLI（`@zsz1210/workkeel`），需要 Node.js 24.15+。

`init` 不再寫入 `workkeelw.mjs` 啟動器，請直接執行 `workkeel` 執行檔。`upgrade` 會保留 2.x 留下的啟動器並發出 `stale-launcher` 警告，這個檔案可以刪掉。
`WORKKEEL_NODE` 和 `WORKKEEL_NODE_ENTRY` 已經沒有作用。詳見 [3.0.0 CHANGELOG](CHANGELOG.md#300)。

Workkeel 2.0.0 已經移除 `monitor`、`workspace`、`workflow` 和 `headroom`。仍鎖定 1.x 的專案，請照 [2.0.0 CHANGELOG](CHANGELOG.md#200) 的升級方式處理。

## 選用功能

- **[任務量測](docs/operations/workkeel-usage.md)：**`workkeel task metrics` 讀取已記錄的 token 與時間。Workkeel 2.x 專案已經寫下的 host 用量紀錄也讀得到；Workkeel 3 不會再收集新的紀錄。
- **[每週報告](docs/operations/team-adoption-and-risk.md#review-scores-optional)：**`workkeel stats --report --cutoff <ISO-time> --timezone <IANA-zone>` 產生每週唯讀報告，模型／API 花費為零。重複 `--project` 可以一次統計多個專案。它不讀 0.1.0-beta.1 的專案，這類專案請用 Workkeel 2.x。

到[文件索引](docs/README.md)查看這些功能與其他選用功能。

## 限制

- 尚未完整驗證所有中斷復原情境及全新機器安裝。
- Principal 與 Agent 是署名，不是經過身分驗證的帳號。Workkeel 無法證明兩個 Principal 就是兩個人，也無法證明實際用了哪個模型。
- 本機鎖無法協調多台機器。原生 host 用量資料只來自 Workkeel 2.x 專案留下的紀錄。
- 證據檢查只確認檔案對到哪個 commit、哪個 digest，不檢查報告內容是否屬實；有些證據只記路徑。見[證據保證對照表](docs/concepts/evidence-guarantees.md)（英文）。

## 文件與貢獻

[文件](docs/README.md) · [第一次任務](docs/getting-started/first-task.md) · [證據保證](docs/concepts/evidence-guarantees.md) · [架構](docs/concepts/architecture.md) · [測試](docs/getting-started/testing.md) · [貢獻指南](CONTRIBUTING.md) · [安全性](SECURITY.md) · [MIT](LICENSE) · [第三方聲明](THIRD_PARTY_NOTICES.md)
