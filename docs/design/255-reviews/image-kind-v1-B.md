# Review B — 255-image-kind-design-v1.md

Reviewer B（獨立、對抗式）。只讀；沒有連任何節點。所有引用都是 `C:\src\Batman-app` 裡的檔案與行號。

**判定：REJECT**（結構要改：閘門放的位置、對 App 的介面、與 tryboot-other 的交互、sysupgrade 第二階段。這幾項都是 design 類，修正會改變結構，所以要整份重審，不是凍結後在實作 PR 補。）

## 0. 從實際使用出發

實際會發生的情況：操作員在手機上挑錯檔案（把晶片版 payload 推到檔案節點，或反過來）。照 v1 的設計，接下來會這樣：

1. `update.check` 通過：簽章對、board 一樣（兩種映像都是 `ekh-bcm2711`），版本也合規（`node/update.go:315-325`）。
2. 整個 payload 經 Wi-Fi 上傳，要好幾分鐘。
3. worker 寫入另一槽。這一槽裡**原本的映像（唯一的退回對象）就此被蓋掉**。寫完驗過之後，這一槽成為「可選」狀態：Pi 4 上 `BOOT.IMG` 已改名啟用、`BATMAN-BAD` 已刪、`BATMAN-VERIFIED` 已寫（`batman-slot:1116-1131`）。
4. `update.apply` 時 `arm` 才回 rc 13，helper 轉成 `EReject` 原因 11（`node/updwork.go:704-720`、`node/update.go:56-57`）。
5. App 顯示原因 11 的句子：「更新檔內容與簽章不符 — 檔案可能不是同一份……或傳輸中被換掉；請重新選檔或重新上傳」，畫面上有「套用」和「重新整理」兩個按鈕（`app/rust/batman-proto/src/swupd.rs:127`、`:1347-1349`）。
6. 按「重新整理」：`update.status` 看到 pending 還有效，目標槽也是這次開機、這個 sha 的 VERIFIED，就回 phase 3（`node/updwork.go:851-852`）。App 於是顯示「節點上有一個已寫好、還沒套用的更新」，又給一個「套用」按鈕（`swupd.rs:1103-1104`）。按下去還是 rc 13。

擁有者得到的是錯的診斷（「檔案被換掉」），會被引導去重新上傳同一個錯的檔案，或者一直按「套用」。退回用的那一槽已經沒了。設計 §4、§10、§11 寫的「沒有新的讀者格式」「App 顯示更新失敗；一致」，從原始碼看並不成立。

## 1. Prior art

設計有 prior art 一節，四個來源都對：RAUC、SWUpdate、Mender、OpenWrt。專利：沒有遇到，我也沒有發現相關專利。但**設計說它照 RAUC 的 `compatible`，實際做法卻偏離了這個模型的重點**，見 MAJOR-3：
- RAUC 在**安裝前**比對**簽章 manifest 裡**的 `compatible`。
- 本設計在**寫入後、arm 前**比對 rootfs 裡的戳記。

設計排除「外層 metadata」的理由是「它不在 SHA256SUMS 裡」，這個理由成立。但它沒有討論**已簽章的 manifest S**。S 已經帶著 board 相容字串（S key 2），`update.check` 在上傳前就會比對它（`release/release.go:268`、`node/update.go:315-317`，不合回原因 3）。這正是 RAUC 模型在我們系統裡的對應位置。「現成平台對照」也漏了這一列：沒有說明為什麼不用它。依審查規則，這是 design MAJOR。

## 2. 發現

### BLOCKER-1（design：生命週期路徑漏了）sysupgrade 第二階段讀不到 `/rom/etc/batman-build`，每一次 root 的 sysupgrade 都會在寫完之後被拒

- **情境**：root 的 sysupgrade 走 `platform-ab.sh` 第二階段：先 `batman-slot stage-root`（清空目標槽的覆蓋層），再串流寫 rootfs，最後 `batman-slot apply`（`platform-ab.sh:370-385`）。設計 §5 把種類閘門加進 `apply`，閘門要讀正在跑的映像的 `/rom/etc/batman-build`。
- **證據**：第二階段在 ramfs 裡執行，沒有 `/rom`。`RAMFS_COPY_DATA` 只複製了 `/rom/usr/share/batman/ab-layout` 和 `eeprom-verified`，沒有 `/rom/etc/batman-build`（`platform-ab.sh:42-44`）。`batman-slot:532` 的註解也明寫「ramfs has no /rom」。設計的契約是「讀不到 → 拒絕」（§4），所以：
  - harness、daily-validation 用的 root OTA 全部失敗；
  - T6 自己的路徑（「經 root 的更新路徑送到 47ee」）在同種類時也會失敗；
  - 失敗發生在 stage-root 清空並寫完目標槽之後，目標槽留下 `BATMAN-BAD`。
- §7 生命週期表裡沒有「sysupgrade 第二階段」這一列。T1–T5 都是離線測試，抓不到這個問題。
- **修正**：
  - 把 `/rom/etc/batman-build` 加進 `RAMFS_COPY_DATA`，做法同 #405 的 ab-layout。或者在第一階段比對，把結果記在 `$RUNDIR`，做法同 `ota-gate.rc`、`eeprom-ok`。
  - 生命週期表加這一列。
  - 加一個真機測試：同種類的 root sysupgrade 照常成功。
  - 負對照：沒有複製戳記的版本會在第二階段被拒。

### MAJOR-2（design：介面）rc 13 到了 App 是錯的原因、錯的畫面，還會讓擁有者一直重按；原因 11 的意思變了，卻沒有列出讀者

- **證據**：
  - `arm` 的 rc 13 → `slotReason` 對應成 `ReasonBad`（11）→ `failR(EReject, 11)`（`updwork.go:715-720`）。
  - App 收到 11，顯示「簽章不符／傳輸中被換掉，請重新選檔或重新上傳」，並給「套用」按鈕（`swupd.rs:127`、`:1347-1349`）。
  - 之後讀 status 會回 phase 3（`updwork.go:851-852`），畫面是「已寫好、還沒套用」，又一個「套用」（`swupd.rs:1103-1104`、`:1161`）。
  - `failSha`／`failWhy` 只有 worker 會設（`updwork.go:289-291`），apply 被拒時不會設，所以 status 永遠不會把這次失敗當成失敗報出來。
- 設計 §4 說「沒有新的讀者格式」，§10 說「App：更新失敗；不會等重開」。實際上 wire format 沒變，但**原因 11 的意思變了**。依規則，改變既有介面的意思要列出每一個既有讀者，以及它們拿到新意思會怎麼做。設計沒有列。
- **後果**：
  - 擁有者會重新上傳同一個錯的檔案：每次幾分鐘的上傳加寫入。
  - 或在「套用」上無限重試。
  - 維修人員看到的是「檔案被竄改」這種錯的診斷。
- **修正**：
  - 種類不合用一個**獨立的 exit code**，helper 把它對應到 `ReasonBoard`（3）。App 已經有對的句子：「這個更新檔是給別種板子的」（`swupd.rs:122`）。
  - 被拒的槽必須變成「不可選」（見 MAJOR-4），這樣 bootinfo 回 `bad=1`，status 就不會再報 phase 3。
  - 最好是根本在 `update.check` 就拒絕（MAJOR-3）。
- **測試**：
  - Go：`updwork_test` 讓假的 `arm` 回新的 rc，斷言回應的原因，以及之後的 `update.status` 不是 phase 3。
  - Rust：`swupd.rs` 對這個原因顯示的畫面與按鈕。

### MAJOR-3（design：prior art、閘門位置）閘門在寫入之後：上傳、寫入白做，退回槽被毀；§5 的「不 arm = 沒有改變」不成立

- **情境**：見 §0。閘門在 `arm` 前，但 `write` 已經做完（`cmd_write` → `begin_write`、`clear_root`、`write_slot`，`batman-slot:785-800`）。目標槽原本的映像就是擁有者唯一的退回對象，已經沒了。§5 表的「能還原？不 arm = 沒有改變」是錯的。
- **和今天比**：今天裝反也會蓋掉另一槽，所以這不是退步。但設計宣稱「三列都擋」「在寫完、設成試用之前就拒絕」，同時自稱照 RAUC。RAUC 是在**安裝前**比對的。
- **已簽章的 manifest（#405 之後的 S）怎麼用**：
  - `update.check` 在上傳前已經比對 S key 2（board）和節點的 `BATMAN_BOARD`，不合回原因 3（`update.go:315-317`）。
  - 種類放進簽章，發佈者就能明確授權「這版給晶片節點」。這正好落實 R115「update 權限不給簽章者沒有授權的東西」（`255-threat-model.md:1227`）。今天簽章者並沒有對種類表態。
  - 錯種類在 check 階段就被拒：不上傳、不寫入、退回槽保住，App 顯示的句子也正確。
- **兩個要比較的選項（作者必須評估並寫出理由）**：
  - (a) S 新增一個 key。問題：舊 helper 用 `onlyKeys(1,2,3,4,6,7,8,9)` 會拒絕帶新 key 的 manifest，回原因 11（`release.go:262`）。所以晶片版的新 manifest 推不上還在舊映像的節點，舊映像要升級時會被擋住。要寫明這段過渡怎麼走。
  - (b) 種類編進 board 字串，例如晶片版 `BATMAN_BOARD=ekh-bcm2711-se`。好處是不改協定，舊節點也會用原因 3 擋下晶片版。代價是要逐一檢查 board 的讀者：
    - `batman-provd.init:19`、`batman-provd-test.init:39`（`case`）；
    - `cmd/batman-provd/main.go:81`（顯示）；
    - `batman-version:19`；
    - `scripts/daily-validation.sh:993`；
    - `build-board.sh` 的斷言；
    - payload 的 `metadata board=`（`batman-slot` 的 `soc_token` 用 `*bcm2711*`，還是會相符）。
  - 不論選哪一個，種類都要由發佈端從 rootfs 戳記讀出來，不另設第二個資料來源。這樣 firmware#52「helper 帶晶片後端 ⇔ 戳記寫 se」的建置閘門仍是唯一的源頭。
- **節點端的 rootfs 閘門**可以留著，當第二層（root sysupgrade 不經過 manifest）。但位置要改：放在 `write_slot` / `write_slot_405` **驗過之後、讓槽變成可選之前**，也就是改名 `BOOT.IMG`、寫回真 cmdline、刪 `BATMAN-BAD` 之前（`batman-slot:1116-1126`、`:712-716`）。不合就把槽留在 `BATMAN-BAD "wrong-kind"`。
- 這個選擇牽涉發佈與 firmware，設計 §2 寫「不改 firmware」。要交給擁有者決定，但設計必須先把選項和後果寫出來。

### MAJOR-4（design：功能 × 功能）tryboot-other 不經過種類閘門；這份設計自己就會產生「兩槽種類不同」的狀態

- **證據**：
  - §6 說 tryboot-other「不加」，理由是「兩槽在正常流程下同種類」。但本設計的拒絕路徑本身就會留下一個寫好、驗過、**可選**的錯種類槽（見 MAJOR-3 的步驟）。
  - autocommit 在 `f5 too-new / broken` 時會**自動**跑 `batman-slot tryboot-other`（`batman-autocommit:382`）。
  - tryboot-other 會檢查可選性、wbox、下限、版本順序，就是不檢查種類（`batman-slot:1469-1475`）。
  - 它只試一次，之後有標記擋住第二次（`:1466`）。
- **後果**：節點唯一一次自動救援，會花在一個已知不合的映像上。boot-tidy 也不處理這個槽（`tidy_405` 只看 BOOT.IMG、root head、下限）。
- **修正（擇一，偏好第一個）**：
  - 被拒的槽一律標成不可選（見 MAJOR-3）。一條規則就同時蓋住 rollback、tryboot-other、bootinfo 和 status。
  - 或在 `slot_info` 讀出種類，給 rollback 和 tryboot-other 共用。
- §9 的 dead end 寫「出路 = 重燒卡」不對：再做一次正確種類的 OTA 就會覆蓋這一槽。
- **測試**：離線測試讓 tryboot-other 面對一個錯種類的槽 → 拒絕；負對照是 main 上的版本會試。

### MAJOR-5（design：可追溯）App 和 helper 那幾列沒有驅動它們的測試

- §10 的 helper 列和 App 列，測試都寫 T6。但 T6 走的是「root 的更新路徑」（sysupgrade），**不經過 helper 的 `update.apply`，也不經過 App**。
- 依規則，跨元件邊界的讀者沒有對應測試，就要在可追溯表裡記為「missing」，並寫明補它的測試和 PR。
- **修正**：
  - 加 MAJOR-2 的 Go 測試和 Rust 測試；
  - 真機上用 App 路徑跑一次（47ee 用 S20），記錄畫面、`update.status`、boot_id 不變；
  - 確認第二槽之後的狀態（可選或不可選）。

### MINOR-6（implementation detail）殘留掛載不需要新的清理機制

- §12 說殘留的唯讀掛載「下次 write 要先卸掉 `/tmp/.rbkind.*`」。這是新機制，而且前提錯了：
  - `node_checks` 已經會拒絕「目標 root 已掛載」，回 rc 18 → 原因 21（`batman-slot:591`），是 fail-closed，不會寫壞。
  - helper 的呼叫在私有 mount namespace 裡（`node/update.go:30`），行程死了掛載也跟著消失。
- **修正**：不要加自動卸載。把這個掛載納入既有的 EXIT／TERM／INT／HUP／PIPE trap（`batman-slot:187-192`，做法同 `MOUNTED_HERE`）。`wbox_gate_target`、`slot_info` 有同樣的缺口，可以順便一起處理。T5 要包含「被 TERM 打斷 → 不留下掛載」。

### MINOR-7（design：威脅模型引用）R82 引錯

- §15 的「payload 要過簽章（R82、R115）」和 §17 的「R82 的延伸」都不對。R82 講的是「等同 root 的權利由誰授予」（`255-threat-model.md:1194`）。
- payload 的完整性是 B14（`:153`），相關要求是 R115、R77。請改正，基準文件的更新也一起改。

### MINOR-8（implementation detail）rollback 的 exit code

- 設計說 rollback 拒絕時回 rc 13。但 rollback 既有的閘門都用 `die`，回 rc 1（`batman-slot:1329-1330`、`:1342-1345`、`:1434-1436`）。
- 選一個並寫明，再列出讀 rollback rc 的呼叫者（harness、操作員），並測試。

### MINOR-9（design：生命週期）降回沒有這項改動的版本

- 閘門在**正在跑的**映像裡。節點一旦跑著沒有閘門的映像，就回到今天的行為。§7 應該寫明這一點，也寫明擁有者看到什麼（今天的試用、退回）。
- Pi 3：bcm2710 沒有晶片版（`255-chip-backend.md` §10 最後一列），所以閘門在 Pi 3 上永遠是檔案對檔案。但 BLOCKER-1 一樣適用於 Pi 3 的 `apply`。

### MINOR-10（design：契約）正在跑的映像值不認得時是 dead end

- 如果 `/rom` 的 `BATMAN_PROV_BACKEND` 是認不得的值，「其他種類」會和所有映像都不同，於是這台節點的每一次 OTA 都被拒，只能重燒卡。
- fail-closed 是對的，但要在 §9 的 dead end 列出來，也要說明擁有者看到什麼。建置閘門已經擋住這種值，引用它即可。

## 3. 行為者

| 行為者 | 結果 |
|---|---|
| 遠端攻擊者 | 只能經 B5 的 owner-op 送 payload；無法偽造 S。沒有新的攻擊面。 |
| 本機無特權行程 | 不能執行 `batman-slot`；`mktemp -d` 是 0700。沒有發現問題。 |
| 被攻破的 App／provd | 能送「種類不合但簽章有效」的 payload。照 v1，這會毀掉退回槽（今天也會），並讓 owner 看到錯的原因。如果種類放進 S（MAJOR-3），被攻破的 App 也沒辦法讓節點寫入錯種類。 |
| 被移除的成員 | 沒有 owner-op，不適用。 |
| 實體取得卡片（B8） | 能直接改兩槽，閘門沒有意義。設計寫明了，這一點同意。 |
| 供應鏈 | 戳記和 helper 的一致由 firmware#52 擋。選 manifest 方案時，種類要從戳記讀出來，不能手填（MAJOR-3）。 |
| 我們自己的錯 | 主要情境。v1 的代價：上傳加寫入、失去退回槽、錯的診斷、一直重按「套用」（MAJOR-2、3）。 |

## 4. STRIDE（每個邊界／流程）

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14／F14：payload 與 S | 不適用 | 改戳記會過不了 SHA256SUMS ✅。**但簽章者沒有對種類表態**，種類不在任何簽章欄位裡（MAJOR-3） | log 只在節點上；App 端記成「原因 11」，記錄是錯的（MAJOR-2） | 無 | 錯種類 payload → 上傳、寫入、退回槽被毀；App 一直「套用」（MAJOR-2、3） | 無 |
| B5／B6：apply 的回覆 | 不變 | 不變 | 原因被誤報（MAJOR-2） | 無 | 無限重按「套用」，每次要一次 owner 動作（有上限，但很糟） | 無 |
| 新元素 `kind_gate_target`（root） | 不適用 | 掛載點用 `mktemp -d` ✅；symlink 檢查同 `wbox_stamp` ✅ | log 行 ✅ | 無 | 殘留掛載 → rc 18，直到重開（MINOR-6）；ramfs 裡沒有 `/rom` → 所有 sysupgrade 被拒（BLOCKER-1） | 無 |
| autocommit → tryboot-other | — | — | — | — | 一次性的自動救援花在錯種類的槽上（MAJOR-4） | — |

## 5. R-n 覆蓋

| R | 維持／變弱／違反 | 說明 |
|---|---|---|
| R115（update 權限不超過簽章者授權的範圍） | 維持，但沒有加強 | 種類不在簽章裡，所以 R115 在種類這件事上沒有被落實。放進 S（MAJOR-3）才會加強它。 |
| R77（降版要同樣的授權） | 維持 | 2.0.2 之前的檔案版會被節點擋，但擋在寫入之後。 |
| R82 | 不相干 | 設計引錯了（MINOR-7）。 |
| R101（晶片不在等情況不得回到軟體身分） | 維持 | 錯種類不會被提交；但 tryboot-other 那條路仍會試一次（MAJOR-4，有上限）。 |
| §10 殘留風險（裝反靠作業規則） | 部分關閉 | 只有在修正 BLOCKER-1 之後才算；App 路徑的代價仍然很高（MAJOR-3）。 |

## 6. 結論

閘門應該往前移，放到 S 的 `update.check`，或至少放在「讓槽可選」之前。被拒的槽要變成不可選，對 App 要回原因 3。還要補 sysupgrade 第二階段的路徑，以及驅動 App 和 helper 的測試。這些改的是結構，改完要整份重審。
