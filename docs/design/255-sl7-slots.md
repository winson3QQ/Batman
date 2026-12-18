# #255 ⑤ SL-7：換槽、版本下限、OTA 閘門 — 設計補充 v3（凍結）

> **凍結 2026-12-04。** 兩輪審查（各兩位）後沒有 design 的 BLOCKER / MAJOR；第 2 輪兩位都判可以凍結。使用者決定（2026-12-04）：觸發原因縮成 too-new、broken（「縮」）；接受「被停用的槽被開機程式誤開時沒有確定的次數上限」這項殘餘（「接受」；量測 私有 repo 的 `sl7/probes/bad-slot-result.md`）。之後只有實作發現 design 層的問題才重開。

2026-12-04。基準：`docs/design/255-state-layout.md` §11（凍結，不重審）、#405「防降版」三項、#133「換槽試一次」、節點狀態圖 `lifecycle-states-v3.md` §3 / §4（S-slot、S-ota）、威脅模型 `255-threat-model.md`。
本文只補基準沒寫到的實作結構：誰觸發、檢查的先後、下限放哪裡、既有程式要改哪幾處。
時間預算 2.5 工作天（1.25 天時回報）。這是公開版；私有版（含 §1 第 4 點的探查細節、審查紀錄、量測原始紀錄、專利對照）在私有 repo `evidence/v20/state-layout/sl7/`。

## 0. v1 → v2 變更（第 1 輪審查，紀錄 私有 repo 的 `sl7/review-r1-summary.md`；兩位都 APPROVE-WITH-CHANGES，無 BLOCKER）

| 第 1 輪 | v2 的處置 |
|---|---|
| R1 被停用的 A 槽 + 重開落到 A：沒有上限（A-M1、B-M2） | 真機量測 2026-12-04（§12 A4）：02 上 A 槽停用後一般重開 20 次落到 A 0 次；強制核心 panic 16 次落到 A 1 次，約一分鐘後自己回到 B（pstore 存下的是 A 槽核心的 panic，有證據）。沿用既有的停用做法，不加機制；沒有確定上限這一點寫明為殘餘（§4.2「停用的做法」、§8a）。紀錄 私有 repo 的 `sl7/probes/bad-slot-result.md` |
| R2 比不出先後也當成低於，會停用備援槽（A-M2、B-M1） | §4.2：規則 3 只在明確「低於」時動作 |
| R3 暫時性故障被變成永久換槽、可能換到較舊的版本（A-M3） | §4.1：觸發原因縮成 too-new、broken 兩種（使用者 2026-12-04：「縮」）；加條件「另一槽版本不低於這一槽」；換槽留紀錄 |
| R4 唯一的一次被無關的事用掉（A-M4、B-M3） | §4.1：這種試用不要求 mesh 鄰居（沿用 `ota-armed.mesh` 的 radio 模式）；先設旗標再寫標記；試用中斷電仍會用掉，v2.0 接受（§16） |
| R5 基準 §14 的跨 R 格式 rollback 限制沒處理（A-M5） | §4.2 末：不另做 `r-format-max`，由 §4.1 自動開回；測項 S7-D8 |
| R6 初始下限沒有作用，「取代」與 R71 / R77 在 merge 當下不成立（A-M6、B-m7） | §4.2、§14 改寫：本單交付機制與測試，保護在第一次調高下限時生效（#256 檢查項） |
| R7 下限檔格式沒定到通道（B-M4） | §4.2：只放 `X.Y.Z`；檔名與位置同基準：`/rom/usr/share/batman/release-min-version`，用既有的 `readKeyFile` 讀 |
| MINOR 9 項 | 逐項改進本文（boot-tidy 自己驗前提、dry run 排除、STRIDE 刪一格、表補列、A6 改已驗證等） |

## 0b. v2 → v3 變更（第 2 輪審查，最後一輪；紀錄 私有 repo 的 `sl7/review-r2-summary.md`）

兩位都是 APPROVE-WITH-CHANGES，BLOCKER 0、MAJOR 0；第 1 輪的 7 項 MAJOR 都判關閉。MINOR 22 項（design 13、實作細節 9），design 類全部是改文字或補表列，已改進本文：
- `--version-ge` 的契約列與 §4.2 對齊；下限的比較改成**只比 REL**（`X.Y.Z` 對 `X.Y.Z`，不看通道），同 REL 的候選版不會被自己的下限擋住。
- `ota-armed.mesh` 補進擁有權、契約、指令 × 欄位、DFD；格式照既有的 `<boot_id 前 8 碼> <槽> radio`。
- p6 不可用時不試；順序改成 p6 的檔 → 旗標 → 標記 → 重開（標記是重開前最後一步）。
- autocommit 呼叫時判定還沒定案：有上限地等。
- §4.2 寫明「自動開回」開不回去的四種情況；§8、§8a、§9 補列；§13、§14 補「下限調高後才生效」。
- S7-D2 改成強制開進被停用的槽，要有「確實落到那一槽」的證據，否則 FAIL。
- 實作細節 9 項進實作清單（§15 末）。

## 1. 問題（現況，實查 main 89466d1 與兩台 bench 節點，2026-12-04）

1. **已認定的槽判定失敗時不會自己換槽。** 舊映像讀到較新格式的 R → F5，只有在試用開機時靠 autocommit 逾時退回（追溯表 §11.2 N17，真機 2026-12-03）。已認定的槽遇到同樣情況就停在上鎖。`batman-slot` 沒有 `tryboot-other`（`batman-slot:994-1017` 的子命令表）。
2. **沒有版本下限。** 程式、build、rom 都沒有 `release-min-version`。更新驗證已經拒絕降版（`release/release.go:384-411`，除非發行者在簽章清單 key 6 列出），但 A/B 的另一槽不經更新驗證：`rollback`、`commit`、開機程式開錯槽都到得了舊槽。
3. **手動 `batman-slot commit` 不看判定。** 狀態圖 S-slot 要求「所有手動 commit 路徑都不准提交判成 F5 的槽」；autocommit 有做（`batman-autocommit:487-496`），`cmd_commit`（`batman-slot:848-860`）沒有，`batman-slot` 全檔沒有讀 `verdict`。
4. **`batman-slot rollback` 原有的「退回前檢查」讀的是 v1.6 的紀錄。** #255 映像沒有那些紀錄，所以由 §4.2 的規則 1 取代（細節與真機探查在私有 repo）。
5. **OTA 閘門的規則散在四處**（`batman-slot node_checks`、`ota_gate`、helper `OTAGate`、`cmd_arm` 的供電檢查），沒有一張表，也沒有逐列對到測試。
6. R 的解碼是嚴格的（鍵集合要完全相符，`rstore/authcfg.go:5-24`）：新版只要多一個欄位就得升檔內 schema，舊映像一律判 too-new（S7 之前的映像判 broken）。所以「另一槽是舊版、讀不懂」在每次加欄位的更新之後都成立，不是罕見的格式大改才有。

## 2. Prior art

調查全文：私有 repo 的 `sl7/platform-survey.md`（2026-12-04，獨立代理做，來源逐項附 URL）。主要來源：Android AVB https://android.googlesource.com/platform/external/avb/+/refs/heads/main/README.md 、ChromeOS vboot https://chromium.googlesource.com/chromiumos/platform/vboot_reference/+/refs/heads/main/firmware/2lib/2load_kernel.c 、RAUC https://rauc.readthedocs.io/en/latest/reference.html 、U-Boot bootcount https://docs.u-boot.org/en/latest/api/bootcount.html 、systemd-boot https://systemd.io/AUTOMATIC_BOOT_ASSESSMENT/ 、SWUpdate https://sbabic.github.io/swupdate/swupdate.html 。

- 開機計數加備援：U-Boot bootcount / altbootcmd、RAUC 的 BOOT_x_LEFT、systemd-boot 的 Automatic Boot Assessment、Android 的 tries_remaining。共同點：次數用完才換槽，換槽本身有上限。
- 防降版：Android AVB 的 rollback index、ChromeOS vboot 存在 TPM 的版本、RAUC `min-bundle-version`、SWUpdate `-N`。共同點：下限在新版確認成功之後才前進；低於下限的槽標成不可開機，沒有自動例外。
- 樹莓派開機程式：tryboot 是一次性旗標，用過即清；沒有系統層的回滾計數。
- NIST SP 800-193：支援回滾的裝置要有控制防未授權利用；可要求人在場。
- 本設計照的模式：Android / ChromeOS 的「確認後才前進、低於下限的槽作廢」加 RAUC 的 `prevent-late-fallback`；換槽試一次用平台的一次性 tryboot，不自己做計數器。
- 不同處與理由：下限放在唯讀映像裡而不是防竄改硬體（樹莓派平台沒有；608B 只在 bench，量產晶片未定 #426；有 root 或拿到卡的人屬 S-A，由 v2.3 #115 處理）。

專利（調查時順帶出現，只看到標題，未讀請求項，未判斷相關性；交使用者決定要不要請人看）：US8543839、US11216597、US9910659、US11347858、US11921860。
凍結後補（2026-12-04，使用者要求讀請求項）：六件（含同族 US 12,670,260）逐要件對照在 私有 repo 的 `sl7/patents.md`。每一件都至少有一個獨立項要件不存在於本設計（多數是 OTP、TPM、secure element、加密的版本標頭、開機時驗章）。這是事實對照，不是法律意見；請求項是轉述，交律師前要對照原文。不改設計。本設計用的是公開標準與開源實作共有的通用做法（單調下限、作廢舊槽、一次性試開機），沒有照任何一個專利的特定方法做。

## 3. 現成平台對照

| 平台 / 標準 | 它怎麼做 | 我們 | 結論 |
|---|---|---|---|
| Android A/B + AVB | 下限只從已成功的槽前進；低於下限的槽標不可開機 | §4.2 規則 3 | 沿用做法 |
| ChromeOS vboot | 同上；復原模式（人在場）可繞過 | 出路 = 到場重燒卡 | 沿用做法 |
| RAUC | `min-bundle-version` 只擋安裝；`prevent-late-fallback` 在確認後把另一槽標壞 | §4.2 規則 3、4 | 沿用做法 |
| Raspberry Pi 開機程式 | 一次性 tryboot、autoboot.txt | §4.1 用它做「試一次」 | 採用平台功能 |
| U-Boot bootcount、systemd-boot | 開機計數 | 不適用：節點的開機程式是樹莓派的，不是這兩個；用它的一次性旗標 | 不採用（平台不同） |
| NIST SP 800-193 | 回滾要授權，可要求人在場 | 自動路徑不能越過下限；手動也不行 | 沿用 |

來源：https://android.googlesource.com/platform/external/avb/+/refs/heads/main/README.md 、 https://rauc.readthedocs.io/en/latest/reference.html 、 https://www.raspberrypi.com/documentation/computers/config_txt.html 、 https://nvlpubs.nist.gov/nistpubs/SpecialPublications/NIST.SP.800-193.pdf （其餘在調查檔）。

結論：沿用（follow）上列平台的做法，並採用（adopt）樹莓派開機程式的一次性 tryboot；不新增機制。程式上的改動是把這些規則接進既有的 `batman-slot` 與 `release.Decide`。平台沒有提供、因此由映像自己帶的只有一項：系統層的版本下限 —— 具名需求是 #405「防降版」與 `255-threat-model.md` 的 R77，樹莓派開機程式沒有這個功能（調查檔 Raspberry Pi 列）。#256 的 SL-7 對照列已填。

使用者決定（2026-12-04）：看過調查後說「寫補充設計吧」，照凍結的結構（成功即前進、舊槽作廢）往下寫；另一種模式（下限取兩槽最小值）已說明、未採用。

## 4. 設計

### 4.1 試另一槽一次（`batman-slot tryboot-other`）

**誰觸發**：`batman-autocommit`（它在 S99 啟動；這時判定可能還沒定案 —— 等到定案為止，上限 120 秒，逾時就不試）。它本來就是每次開機決定槽去留的那支程式，在「這一槽已經是認定的預設槽」的分支（`batman-autocommit:361-362`）現在直接結束；改成先讀這次開機已定案的判定，是 F5 且原因在下表「試」的那幾列，就呼叫 `batman-slot tryboot-other`。

> **2026-12-18 改（#405，`405-tidy-lock-design-v5.md` §4.1–4.2）**：autocommit 不再呼叫 `tryboot-other`。它只呼叫 `batman-slot boot-tidy`；boot-tidy 在同一次拿鎖內先整理，裁決是 F5 too-new／broken 時再呼叫同一套檢查（`try_other`）試另一槽。拒絕時寫 `SLOT TRYOTHER-REFUSED`、rc 0。`tryboot-other` 指令保留給操作員與每日驗證。原因：開機時 helper 的 `bootinfo` 拿著鎖，boot-tidy 只等 3 秒就 rc 14（45d7 開機 5／5 重現）。階梯圖見 `405-ladders.mmd` L4、L4a。

- 狀態圖 S-slot 寫的是「由 helper 經 batman-slot 執行」。改由 autocommit 的理由：autocommit 本來就是決定槽去留的程式、每次開機都跑、不依賴 helper 在服務；而且這條路不能走 procd 同步路徑（`power_ok` 會問 procd，2026-12-02 的互等事故，`batman-slot:568-571`）。autocommit 是 procd 的一般服務，以 root 跑，不在同步路徑上。狀態圖這一句隨本設計更新。

**哪些原因試、哪些不試**（照狀態圖 §3，不新增）：

| 判定原因 | 試另一槽 | 理由 |
|---|---|---|
| too-new | 試 | 另一槽較新就讀得懂；這是主要用途 |
| broken | 試 | S7 之前的映像把較新格式判成 broken；真的壞掉時另一槽也一樣，試一次就停 |
| unreadable、missing、identity-lost | **不試**（v2；使用者 2026-12-04） | 兩槽讀的是同一份 R 與同一個身分來源，換槽多半沒用；判定每次開機重做，暫時性的故障（欠壓、晶片一時沒回應 —— 程式裡晶片沒回應就是 `identity-lost`，`rstore.go:216-218`）下次開機自己會好。狀態圖 §3 這三列的出路改成「重開重試；不行就重燒」 |
| identity（不符）、p6-broken、出廠不可信、內部錯誤、not-converged | 不試 | 換槽不會變對，或有產生第二個身分、蓋掉證據的風險 |

**`batman-slot tryboot-other` 自己檢查（不信任呼叫者傳的任何東西）**，依序：

1. 取 slot lock；`assert_fw_sane`；版面是 pi4（pi3 不支援，直接拒絕）；`[tryboot]` 指向另一槽（同 `node_checks` 的檢查）。
2. 這次開機不是 tryboot（DT `tryboot` = 0），執行中的槽就是 `[all]`，沒有 `batman-fw-override`。
3. 自己讀 RUNDIR 的 `verdict` 與 `converged`（同一個 boot_id、已定案），是 `f5` 且原因在上表。
4. p1 沒有 `BATMAN-TRYOTHER` 標記（防迴圈）。
5. 另一槽沒有 `BATMAN-BAD`。
6. 另一槽的建置戳記讀得到、不是 wbox 測試映像（既有的 `wbox_gate_target`）。
7. 另一槽的版本不低於執行中映像的下限（§4.2 規則 1），**而且不低於執行中映像自己的版本**（v2：自動換槽只往同版或較新的去，不會把節點帶到較舊的版本）。
8. 供電足夠（`power_ok`）。
9. p6 掛著而且可寫（v3）：p6 不可用的試用一定不會被認定（`batman-autocommit:504-507`），試了也是白白用掉那一次。

全過才做，順序（v3）：寫 p6 的 `ota-armed.mesh`（radio 模式，見下）→ 設一次性 tryboot 並讀回（既有的 `arm_tryboot`）→ 寫 p1 的 `BATMAN-TRYOTHER`（內容：來源槽、原因、boot_id）並讀回 → 記一筆 otalog → 重開。p6 的檔寫不進去 → 不試，什麼都沒用掉。
- 先設旗標、再寫標記：兩步之間斷電，旗標若隨斷電消失就是重走一遍；若沒消失就是多一次沒有標記的試用，回來後再走一遍時才寫上標記。兩種都不會變成「沒試過卻記成試過」。
- 標記寫不進去或讀不回 → 解除旗標（既有的 `disarm_tryboot`）並結束，不重開。解除也失敗 → 記 crit，仍不重開（之後由人重開時會多一次沒有標記的試用，次數受限於人的操作）。
- **這種試用不要求 mesh 鄰居**：成員節點的試用預設要看到鄰居才認定（`batman-autocommit:450-455`），單獨一台或整隊同時遇到時 600 秒內不會有鄰居。沿用更新流程的契約：寫 `ota-armed.mesh` 為 radio 模式（`platform-ab.sh:85-106` 的 `_ab_arm_mesh`），autocommit 就只要求無線起來。

**另一槽開起來之後**（都是既有行為，不新增）：那是一次真的 tryboot 試用。判定有效且健康 → autocommit 認定它，它成為預設槽；否則到期（最多 600 秒）退回原槽。回到原槽仍是 F5，標記還在 → 不再試，節點停在上鎖，等人處理。換槽成功並認定時，`halow-status` 顯示一行「這個槽是因為另一槽讀不懂紀錄而自動換過來的」（讀 otalog 的那一筆），到下一次更新為止。

**清標記**：只有 `batman-slot` 清（它是 p1 的擁有者）。兩個時機，同一個函式：`cmd_commit` 成功後；以及 §4.2 規則 3 的開機整理在「已認定的槽、判定是 valid 或 f1」時（未認領的節點也算恢復）。autocommit 的 dry run（每日驗證用）走同一個分支（`batman-autocommit:362-365`）：`DRY=1` 時不呼叫 `tryboot-other` 與 `boot-tidy`。

### 4.2 版本下限

**值放哪裡**（v2，對齊基準與既有的 `release-min-serial`）：repo 裡一個檔，裝進唯讀映像的 `/rom/usr/share/batman/release-min-version`，和 `release-root.pub`、`release-min-serial` 同一個目錄；helper 用既有的 `readKeyFile` 讀（`release/release.go:82`，一行、一般檔），`batman-slot` 用同 `wbox_stamp` 的讀法（一般檔、不跟隨 symlink）。**格式只准 `X.Y.Z`**，不帶通道後綴：帶 `-CH.N` 會讓其他通道的 build 和它排不出先後（`release.go:369-374`）；`X.Y.Z` 和任何通道、不同 REL 的版本都排得出先後。所以下限的意思是「REL 低於它的都不行」。初始值 `1.5.0`。

**初始值沒有作用，這要說清楚**（v2）：bench 的映像全是 `1.5.14-wsl.N`，REL 相同，下限分不出其中哪些是 #255 之前的。所以本單 merge 之後，下限的四條規則都在、都測過，但不擋任何現有映像；R71 / R77 要求的保護，要到第一次把下限調高才生效。調高的時機是第一個對外版本（那一版的 REL 會提高），寫成 #256 的檢查項：「發行前把 `release-min-version` 設成這一版的 REL」。在那之前不對外發布（使用者 2026-12-01），所以沒有空窗。

**誰能改**：發行者，經 PR。兩道檢查擋失誤：
- CI lint：檔案存在、形狀是 `X.Y.Z`、不低於 `origin/main` 上的值（PR 把它改小就紅）。
- `scripts/build-ab-payload.sh`：rootfs 裡沒有這個檔，或它高於這個映像自己的版本、或兩者排不出先後 → build 失敗。

**版本比較只有一份實作**：Go 的 `release.Compare`（`release/release.go:357`）。新增 `batman-provhelper --version-ge A B`（純函式，不連 socket；0 = A 不低於 B，1 = 低於，2 = 解析不了或排不出先後）。比的是 REL（`X.Y.Z`）對下限的 `X.Y.Z`，不看通道與 `+meta`（v3：`release.Compare` 把同 REL 帶通道的版本排在不帶通道的之前，直接用它會讓 `2.0.0-rel.3` 低於下限 `2.0.0`；所以這個子命令先取兩邊的 REL 再比）。`batman-slot` 用它。rc 的用法依規則分（v2）：規則 1、2、4 是「不過就拒絕」，rc 不是 0 一律拒絕（fail-closed）；規則 3 是「低於才停用」，**只有 rc = 1 才動作**，2 或執行不了都不動（否則比不出先後時會把備援槽停用掉）。

**規則**（F = 執行中映像的下限）：

| # | 何時 | 檢查 | 不過時 |
|---|---|---|---|
| 1 | `rollback`、`tryboot-other` | 目標槽的版本 ≥ F；F 或目標版本讀不到 → 拒絕 | 拒絕，不改 autoboot、不設旗標 |
| 2 | `commit`（含 autocommit 呼叫的） | 另一槽沒有 BAD、讀得到它的下限 F' 時：執行中的版本 ≥ F'。另外：這次開機的判定是 f5 → 拒絕（§1 第 3 點） | 拒絕 |
| 3 | 每次開機，執行中的槽已認定（`boot-tidy` 自己驗：非試用、沒開錯槽、執行中的槽 = `[all]`；絕不對 `[all]` 指向的槽動作） | 另一槽的版本明確低於 F（rc = 1）→ 停用另一槽（做法見下「停用的做法」）。同一步：判定是 valid 或 f1 時清 `BATMAN-TRYOTHER` | 供電不足、另一槽讀不到、比不出先後 → 這次不做，記一行，下次開機再做。拿鎖最多等 180 秒（2026-12-18 起，`405-tidy-lock-design-v5.md` §4.1），等不到 rc 14、下次開機再做 |
| 4 | 更新驗證 `release.Decide` | 目標版本 ≥ F；清單 key 6 的「允許降版」不能越過它 | 回既有的降版拒絕碼（6） |

- 規則 3 由新的 `batman-slot boot-tidy` 做，autocommit 只在「這次開機一開始就已經是認定的預設槽」的分支呼叫，認定當下不呼叫（基準 §11：「執行中的槽已提交時，每次開機」）。注意這**不是**為了保住退路：規則 1 在新版一認定就擋住退回低於下限的舊槽了。延後到下一次開機只是因為那是 autocommit 自然會走到的地方。在那之前若開機程式開錯槽落到舊槽，由既有的修正重開處理（上限 2 次，舊槽不會被認定）。
- **停用的做法**：沿用既有的 `invalidate_slot`（cmdline 指向不存在的 root + `BATMAN-BAD`；今天寫入驗證失敗的槽就是這樣標的）。它的代價：重開若被開機程式帶到第 1 分割區而那正是被停用的 A 槽，核心找不到 root → panic → 再重開，直到落回預設槽；這段在核心階段，使用者空間的修正重開（`95-batman-storage:431-470`）管不到。**真機量測（02，2026-12-04，私有 repo 的 `sl7/probes/bad-slot-result.md`）**：A 槽停用時一般重開 20 次落到 A 0 次；強制核心 panic 16 次落到 A 1 次，多花約 68 秒後自己回到 B，R 與 p6 無異狀。沒有確定的上限（每次重開各自獨立），連續多輪的機率等比下降。v2.0 接受這個殘餘，理由：另一種做法（讓被停用的槽開得起來、只做「重開到預設槽」）等於讓低於下限的核心繼續可開機，而且是新機制；量到的頻率不足以支持它。測項 S7-D2 把它做成可重跑的單元：不靠機率，直接指定分割區重開進被停用的槽（既有的 `batman-reboot <分割區>`），通過條件是 pstore 留下那一槽核心的 panic（沒有這個證據就 FAIL）而且 5 分鐘內回到預設槽；負向對照：同一步驟但那一槽沒被停用 → 它會開起來，不是 panic。和 #209 當時「10 次有 5 次」的出入 ❓ 未歸因，記在量測紀錄。
  〔#405：`405-signed-boot-design-v3.md`，2026-12-12 凍結、程式未寫〕新格式下停用改成：① `BOOT.IMG` 改名成 `BOOTOFF.IMG`（開機程式就略過這個槽，真機 E4a、E4b）② 清 root 開頭 ③ 寫 `BATMAN-BAD`；外層有兩個映像檔名時跳過 ①；EEPROM 讀到而不在已驗證清單上時只做 ②③。「讀不到 → 不動作」多兩個例外（root 讀成功而不是 squashfs → 寫 B；原因是 `below-floor` 而 EEPROM 之後在清單上 → 補 ①），見該設計 §3.2。上面那一圈殘餘只剩「有 `BOOT.IMG` 而 root 不可用」的槽才會遇到。S7-D2 對「沒有 `BOOT.IMG`」的槽改用下一次開機的 DT `partition` 與 cmdline 當證據（pstore 不會有 panic），對「I – B」仍用原條件。新格式 100 次暖開機：0 次開錯槽（E7）。
- 規則 2 的第一句擋的是：執行中的是舊槽（開錯槽、或有人手動切過去），而另一槽是下限較高的新版，這時不准把舊槽認定成預設。正常更新不受影響（新版的版本一定不低於舊版的下限）。
- 規則 3 之後到下一次更新寫入另一槽之前，節點只有一槽（基準 §11 已寫明）。下一次 `apply` 成功寫入會重建那一槽並拿掉 BAD（既有行為，§12 假設 A6 要驗）。
- 拿掉 `rollback_lock_gate`、它在 `cmd_rollback` 的呼叫、`tests/prov-p1/batman-slot-rollback-gate.sh`，以及引用它的測試與 CI 行（A 審查列了 5 處，含 `scripts/dv/claim-lock-254.sh:34`；實作時逐一改）。它今天在 #255 映像上已經不做事（§1 第 4 點），拿掉不損失保護；它原本的目的（已認領的節點不退回到鎖不住它的映像）之後由規則 1 加上調高的下限達成。`prov-lock.sh` 的其他使用者不動。
- **跨 R 格式的 rollback（基準 §14 的 `r-format-max`）不另做**：`rollback` 到一個讀不懂現有 R 的舊槽，那一槽開機判 too-new / broken → §4.1 自動開回較新的原槽並認定。結果是白繞一圈（約兩次開機）。開不回去、停在 F5 的情況有四種，都不比今天差（今天是一律停在 F5）：退到的是沒有 SL-7 的舊映像（它不會自己開回）；開回的那次試用中斷電；供電檢查不過；靜默中的成員（無線不起來，試用不會被認定，`batman-autocommit:588`）。理由：不必讓每個映像多帶一個值、也不必讓 `batman-slot` 去問 R 現在的格式。測項 S7-D8。

### 4.3 OTA 閘門表

不新增檢查（除了 §4.2 規則 4）；把既有的整理成表，每列對到一個測試，沒有測試的補上。

| 節點狀態 | 收不收 | 由誰擋、回什麼 | 測試 |
|---|---|---|---|
| F3 / F4、維護模式中、沒有待回報的變更、沒有靜默、供電足夠、非試用、沒開錯槽 | 收 | — | 既有（N26） |
| F3 / F4、不在維護模式 | 不收 | helper `OTAGate` → `batman-slot` rc 19；App 理由 26 | 既有 |
| 有變更等重開回報 | 不收 | 同上 | 既有 |
| 靜默中 | 不收 | 同上（進維護模式時就拒，理由 28） | 既有 |
| 供電不足 | 不收 | `cmd_arm` 的 `power_ok`，rc 20 / 理由 27 | 既有 |
| 試用開機中 | 不收 | `node_checks` rc 10 | 既有 |
| 開機程式開錯槽 | 不收 | `node_checks` rc 17 | 既有 |
| F1（未認領）、factory-pending | 不收 | `OTAGate`：判定不是 valid | 新（S7-G1） |
| F5 | 不收 | 同上 | 新（S7-G2） |
| helper 沒在跑 | 不收 | `ota_gate`（N72） | 既有 |
| sysupgrade 第二階段沒有第一階段的答案，或答案超過 600 秒 | 不收 | `ota_gate` | 既有 |
| 目標版本低於下限 | 不收 | `release.Decide` 規則 4 | 新（S7-F4） |
| bench rom 的 `NO_MAINT` 覆寫 | 收（只有 bench rom） | `ota_gate_refused` | 既有；量產 rom 上失效只有離線（#255 ⑧） |

這張表回寫到 `docs/design/255-state-layout.md` §7，之後改閘門先改表。

### 4.4 文字

`halow-status` 多兩行：p1 有 `BATMAN-TRYOTHER` 時說「已試過另一槽、沒有用」；另一槽是 `below-floor` 時說「另一槽低於版本下限，已停用，下一次更新會重建」。App 的顯示在 #255 ⑦。

### 4.6 設旗標時記下 mesh 狀態（凍結後補，2026-12-04；實作發現的設計問題，使用者決定「修」）

**發現**：v3 的 §4.1 寫「換槽試用寫 radio 模式的 `ota-armed.mesh`，autocommit 就不要求鄰居」，依據是 autocommit 的成員規則（§12 A11）。真機 D9 推翻了它：#255 映像的 helper 不寫 `prov-state`，autocommit 等 60 秒拿不到，就只看「曾經入網」標記（`mesh-joined`），**根本不讀 `ota-armed.mesh`**。結果不只換槽：一台曾經有過鄰居的節點，**單獨時用 App 更新也會在試用到期時被退回**（02 重現，2026-12-04：TRIAL-REVERTED 571 s，「mesh not joined/reachable」）。這是 SL-3 拿掉 v1 寫入者之後的退化：v1.6 的設計是「設旗標時沒連上 mesh → 試用只要求無線起來」。另外 App 的更新路徑本來就不寫這筆紀錄，只有 root 的 sysupgrade 寫。

**做法**（恢復 v1.6 的規則，套到 #255 的兩條路）：
- `batman-slot arm_mesh_record <槽>`：寫 `/opt/batdata/state/ota-armed.mesh` = `<這次開機 boot_id 前 8 碼> <槽> <joined|radio>`（格式與 `platform-ab.sh` `_ab_arm_mesh` 相同；0600、先寫暫存再改名、讀回）。看的是**設旗標當下**的 mesh 狀態：入網監看程式每次檢查都寫的 `$RUNDIR/joinwatch.state`（`JOINED|NOT_JOINED <開機秒數> …`）在 60 秒內 → 照它；沒有新鮮的狀態時才看「這次開機曾經連上過」（`joinwatch.lastjoined`，保守的一邊）。第一版只看後者，真機 D10 抓到：鄰居在這次開機稍早離開、節點單獨一段時間後才更新，仍被判 joined、試用被退回（使用者 2026-12-04 描述的情境）。p6 沒掛 → 不寫、回 1。
- `cmd_arm`（App 更新路徑）在設旗標前呼叫；寫不進去只警告（試用就照舊要求鄰居，fail-closed）。`tryboot-other` 也改用它（寫不進去就不試）；判定失敗的開機沒有連上 mesh，所以一定是 radio。
- autocommit：在 #255 映像上、這次開機沒有 `prov-state`、而標記要求鄰居時，用這筆紀錄判斷：指名上一次開機（設旗標的那次）和這一槽、而且是 radio → 不要求鄰居、要求無線起來；joined、沒有、別次開機的、別槽的、格式不對 → 要求鄰居。v1.6 的成員分支與舊映像的規則不變（`tests/wbox` 的突變對照照舊適用）。

**擋得住 / 擋不住**：試用仍要判定有效、服務健康、S11 確認過無線；放寬的只有「有鄰居」這一項，只在設旗標時本來就沒連上時。被干擾到連不上的節點更新，會用 radio 模式認定 —— 和 v1.6 接受的一樣：單獨一台驗不出 mesh 的好壞。`ota-armed.mesh` 只有 root 寫得到（p6 `state/` 0700）、只對緊接的那一次開機有效。

**測試**：`tests/sl7/arm-mesh-255.sh` M1–M4（寫入的三種情況、`cmd_arm` 的呼叫順序、autocommit 的八種組合；修正前 9 項失敗）；真機：修正前重現（上面）、修正後同一步驟要認定、對照「設旗標時連著 mesh → joined → 單獨試用要退回」；D9 重做。

## 5. 擁有權

| 資源 | 唯一的寫入者 | 讀的人 |
|---|---|---|
| p1 `autoboot.txt`、`BATMAN-BAD`、新的 `BATMAN-TRYOTHER` | `batman-slot` | 開機程式、halow-status |
| tryboot 旗標 | `batman-slot`（`arm_tryboot`、`disarm_tryboot`） | 開機程式 |
| `/rom/etc/batman-min-version` | build（唯讀映像） | `batman-slot`、helper |
| RUNDIR `verdict`、`converged` | converge（helper） | `batman-slot`、autocommit、閘門 |
| p6 `state/ota-armed.mesh` | 設旗標的那一方：sysupgrade 第一階段（既有）或 `batman-slot tryboot-other`（新增）；同一個函式 `_ab_arm_mesh` 的格式 | autocommit |
| 「要不要試另一槽」的決定 | `batman-slot`（autocommit 只是呼叫） | — |

沒有新增第二個寫入者。autocommit 不直接碰 p1。

## 6. 契約

| 介面 | 寫 / 讀 | 格式與有效期 | 缺、舊、壞 | 誰寫得到 |
|---|---|---|---|---|
| `BATMAN-TRYOTHER`（p1） | batman-slot / batman-slot、halow-status | 一行：`<槽> <原因> <boot_id>`；存在即有效，內容只供人看 | 讀不到 p1 → `tryboot-other` 拒絕（fail-closed：不試） | root（p1 掛載只有 root 可寫） |
| `batman-min-version`（rom） | build / batman-slot、helper | 一行版本 | 缺或解析不了 → 規則 1、4 拒絕；規則 3 不動作 | 只有 build；節點上是唯讀 squashfs |
| 另一槽的戳記與下限 | 那個映像的 build / batman-slot（唯讀掛載） | 同上 | 讀不到 → 規則 1 拒絕；規則 2 不加限制；規則 3 不動作 | 寫得到另一槽分割區的人 = root |
| `--version-ge` 的 rc | helper / batman-slot | 0 / 1 / 2 | 執行不了或 2：規則 1、2、4 拒絕；規則 3 不動作（§4.2） | — |
| p6 `state/ota-armed.mesh` | 既有：sysupgrade 第一階段（`platform-ab.sh:85-116`）；新增：`batman-slot tryboot-other` / autocommit | 一行 `<設旗標那次開機的 boot_id 前 8 碼> <目標槽> radio`；只對緊接著的那一次開機、那一槽有效（`batman-autocommit:450-455`） | 缺、舊、格式不對 → autocommit 要求鄰居（fail-closed） | root（p6 `state/` 0700）。兩個寫入者不會同時：都在 slot lock 內、都是設旗標前的那一步 |
| `tryboot-other` 的 rc | batman-slot / 操作員、每日驗證（2026-12-18 起不再是 autocommit：autocommit 只讀 `boot-tidy` 的 rc，`405-tidy-lock-design-v5.md` §4.2） | 0 = 已設旗標並重開；非 0 = 沒做，原因在 log | 不重試 | — |

## 7. 指令 × 欄位

| 指令 | autoboot.txt | tryboot 旗標 | BAD | TRYOTHER | R |
|---|---|---|---|---|---|
| `tryboot-other`（新） | 不寫 | 設 | 讀 | 寫 | 不碰（另寫 p6 的 `ota-armed.mesh`） |
| `boot-tidy`（新） | 不寫 | 不碰 | 寫（另一槽） | 清 | 不碰 |
| `commit`（改） | 寫 | 不碰 | 讀 | 清 | 不碰 |
| `rollback`（改） | 寫 | 不碰 | 讀 | 不碰 | 不碰 |
| `apply` / `write`（不改） | 不寫 | 設 | 清（目標槽） | 不碰 | 不碰 |

SL-7 的任何指令都不寫 R。

## 8. 功能 × 功能

| 和誰 | 會不會衝突 | 處理 |
|---|---|---|
| OTA 試用（autocommit） | `tryboot-other` 開出來的就是一次試用，走同一套認定 / 退回 | 不新增路徑 |
| autocommit 的 hold-commit / hold-once / skip-once（操作員旗標） | 換槽的試用同樣吃這些旗標：hold 會讓它不認定也不退回，skip-once 會跳過整個檢查 | 不改；`tryboot-other` 設旗標前照 `precheck` 的做法清掉 skip-once |
| S-p6（p6 不可用） | 試用不會被認定 | 八項檢查加第 9 項：p6 不可用就不試 |
| 開錯槽自我修正（`batman-fw-override`） | 開錯槽時不試另一槽、不做 boot-tidy | §4.1 第 2 點、規則 3 的條件 |
| 維護模式 / OTA 進行中 | slot lock 互斥；OTA 寫入中不會同時 boot-tidy。開機時 helper 會先讀兩槽（`bootinfo A`、`bootinfo B`，各拿一次鎖），所以 boot-tidy 最多等 180 秒（`405-tidy-lock-design-v5.md` §4.1、`405-ladders.mmd` L4a） | 既有的 lock；等待上限 2026-12-18 改 |
| joinwatch 自動重開 | F5 時 joinwatch 不重開（S-joinwatch）；試另一槽只一次 | 不疊加 |
| 靜默 | 靜默不影響判定原因；換槽後新槽照 R 保持靜默 | 不變 |
| 恢復原廠（T8，#255 ⑦） | 基準 §11：T8 之後另一槽標不可開機 —— 用同一個 `invalidate_slot`，在 ⑦ 做 | 不在本單，介面相容 |
| #401 觀察期、#402 分級自救（v2.5） | 它們會加「當機觸發換槽」；用本單的 `tryboot-other` 與下限檢查，不另做一套 | 記在兩張單的註記 |
| SL-4 的 p6-broken | 不試另一槽（狀態圖 §3） | 表內 |

## 8a. 機制狀態機與閉環檢查（2026-12-04）

狀態圖：`docs/design/255-sl7-state-diagram.svg`（v3；圈 = 狀態，箭頭 = [條件] / 動作；黑色是既有的，藍色是本單要做的）。六個狀態，定義都是「在哪一種槽 + 判定結果」：未上電（初始狀態）、開機中、預設槽判定有效、預設槽判定失敗、試用槽尚未認定、非預設槽非試用（開錯槽）。本單不新增狀態；新增一條箭頭（預設槽判定失敗 → 開機中）、四個條件、一個開機時的動作。機制儲存的值：p1 的 `autoboot.txt`（預設槽，持久）、`BATMAN-BAD`（持久）、`BATMAN-TRYOTHER`（持久）；開機程式的 tryboot 旗標（一次性，用過即清）；RUNDIR 的判定（只限這次開機）；p6 的 `ota-armed.mesh`（持久，指名一次開機）。

從未上電開始：上電 → 開機中。每一次開機只有三種落點：預設槽、試用槽、開錯槽。每條路的終點：

| 起點 | 條件 | 下一步 | 終點 |
|---|---|---|---|
| 預設槽 | valid / f1 | 開機整理 | 正常運作（穩定） |
| 預設槽 | f5，其他原因 | — | 上鎖等人（穩定；暫時性的原因下次開機判定會恢復） |
| 非預設槽、非試用（#133 的真退回：預設槽開不起來，開機程式自己退到另一槽） | 這一槽版本低於另一槽的下限 | 規則 2 不准認定 | 留在這一槽、不認定（既有行為加規則 2）；等人處理 |
| 開錯槽 | 修正重開用完（連續 2 次） | — | 留在錯的槽、不認定（既有）；等人處理 |
| 預設槽 | f5，too-new 或 broken，八項檢查有一項不過 | — | 上鎖等人（穩定；供電不足那一項下次開機會再檢查） |
| 預設槽 | f5，too-new 或 broken，全過 | 設旗標、寫標記、重開 | → 試用槽 |
| 試用槽 | 健康且有效 | 認定（規則 2） | 成為預設槽、正常運作 |
| 試用槽 | 其他 | 到期退回（≤ 600 秒） | → 預設槽；標記在 → 上鎖等人 |
| 開錯槽 | — | 既有的修正重開（次數有上限） | → 預設槽 |

- **自己轉不停的迴圈：沒有。** 預設槽 → 試用槽 → 預設槽這一圈靠標記只走一次；試用槽上不會再觸發試另一槽（八項檢查第 2 項）。
- **規則 1 與規則 2 用同一個條件**（另一槽版本 ≥ 這一槽的下限），所以不會出現「准許換過去、卻不准認定」而白白退回的情況。更新的試用也一樣：規則 4 保證新版 ≥ 舊槽的下限。
- **上鎖等人的出路**：到場重燒；或之後某次開機紀錄又讀得到 → valid → 清標記。F5 不收更新（閘門表），所以沒有遠端的出路，這是基準已定的。
- **跨多次開機的來回（不是迴圈，但會發生）**：卡的讀取時好時壞時，A 判失敗 → 換到 B 認定；下次 B 判失敗 → 換回 A 認定。每次開機最多換一次，之後穩定到下一次重開。代價是每次都寫一次 autoboot.txt。接受，寫進 `halow-status` 的說明。
- **沒有確定上限的一圈（已量測，接受為殘餘）**：被停用的是 A 槽、預設是 B 槽時，重開被開機程式帶到第 1 分割區 → A 的核心 panic → 再重開。02 上量到 panic 16 次裡 1 次、約一分鐘後離開；一般重開 20 次 0 次（§4.2「停用的做法」）。這是既有行為（寫入失敗的槽也這樣標），本單讓被停用的槽變多。
- **第二次閉環檢查（2026-12-04，逐一列出經過「開機中」的圈，問每一圈靠什麼停）**：
  - 判定失敗 → 試用槽 → 判定失敗：靠標記，一趟。標記只在「預設槽判定有效」與認定時清。
  - 判定失敗 → 試用槽 → 認定 → 之後又判定失敗 → 試回原槽…：每一趟中間都要有一次「健康並認定」，認定後節點不會自己重開；會自己重開的只有 joinwatch（依開機次數的帳本：每個事件最多一次、間隔 5 次開機、連續未入網上限 3，`joinwatch:19-20`；帳本在 p6，兩槽共用）與當機。所以有上限。
  - 試用槽被斷電打斷：旗標是一次性的，回到預設槽時標記已在 → 直接上鎖，那唯一的一次沒試完。不是迴圈，是少救一次；電池節點硬斷電是常態（#41），但要剛好落在「罕見的判定失敗之後那 10 分鐘內」。v2.0 接受，寫明；要改就得在標記裡記次數與結果，留給 #402。
  - autocommit 是一次性服務、procd 不重啟它（`etc/init.d` 的註解），所以同一次開機內不會重複呼叫 `tryboot-other`。
  - 另一槽跑的是它自己那一版的程式：換過去的若是沒有 SL-7 的舊映像，它認定時不會清標記、也不做下限檢查。標記留著無害（之後第一個 SL-7 映像判定有效時清掉）；換過去之前規則 1 已經用這一槽的下限把過關。
  - 設了旗標但開機程式沒照它開（既有更新流程也有這個風險）：回到預設槽、標記在 → 上鎖。不是迴圈。
  - 結論：SL-7 加的箭頭裡沒有無上限的自動迴圈。唯一可能無上限的是上面那條 ❓（開錯槽落到已停用的槽），以及既有的「已認定的槽當機迴圈」（#401、#402）。
- **既有、不在本單的卡住點**：試用中 autocommit 的兩支程序同時死掉 → 永遠停在試用（#401 已列）。`tryboot-other` 開出來的試用也會遇到。

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機（新卡） | F1，另一槽是空的或同一版 | boot-tidy：另一槽讀不到或同版 → 不動作；F1 不是 F5 → 不試另一槽 | S7-L1 |
| 開機（已認定、有效） | 無 | boot-tidy 一次；另一槽低於下限 → 標 BAD | S7-F3 |
| 正常關機 | 無 | 不變 | — 不適用：SL-7 沒有關機時的動作 |
| 重開 | 無 | 同「開機」 | S7-F3 重開 5 次，BAD 只寫一次 |
| 升級 | 試用 → 認定 | 認定後 boot-tidy；舊槽低於新下限 → BAD | S7-F3（真機） |
| 回滾（手動 `rollback`） | 只擋 BAD 與 wbox | 加規則 1 | S7-F1 |
| 降版到沒有 SL-7 的映像 | — | 那個映像沒有下限檔：它自己不做任何下限檢查（舊行為）。從 SL-7 映像退回它：規則 1 用執行中映像的 F 判，F = 1.5.0 時放行 | S7-L2（bench：47ee 的 S8 槽） |
| 當機 / 當機迴圈 | 無 | `tryboot-other` 寫了標記後當機：不再試；boot-tidy 中途當機：BAD 的寫入順序沿用 `invalidate_slot`（先改 cmdline 再寫標記） | S7-T6 |
| 斷電 | 無 | 逐步的結果見 §15a；停用另一槽寫一半 → 下次開機重做 | S7-T6（離線，逐步切） |
| 依賴重啟（helper、autocommit 重啟） | 無 | `tryboot-other` 不依賴 helper 在跑（只用它的純函式子命令）；autocommit 重啟後再呼叫 → 標記已在 → 拒絕 | S7-T5 |
| 各平台 | pi4 | pi4；pi3（不支援的平台）：`tryboot-other` 拒絕，下限檢查照做 | `ab-card-invariants.sh` 兩個 SOC |

## 10. 節點狀態圖對照

對照 `lifecycle-states-v3.md` §2 – §5。

| 狀態 | SL-7 做什麼 | 擁有者看到什麼 |
|---|---|---|
| F1 未認領 | 不試另一槽（不是 F5）；boot-tidy 照做；不收 OTA | 不變 |
| F3 已認領、F4 成員 | boot-tidy；`rollback` / `commit` 受下限限制；OTA 照閘門表 | 更新被下限擋下時 App 顯示既有的「不允許降版」；另一槽停用時 `halow-status` 多一行 |
| F5 凍結 | 原因是 too-new 或 broken → 試另一槽一次（只往同版或較新的）；其餘不動 | 節點多重開一次（最多約 10 分鐘在另一槽上鎖），之後回到原槽上鎖；`halow-status` 顯示已試過 |
| F6 恢復原廠中 | 不碰（不是 F5；R 的 stage 由 helper 續做） | 不變 |
| 試用槽（S-slot） | 這次開機是試用 → 不試另一槽、不做 boot-tidy；認定前過規則 2 | 不變 |
| S-ota | 閘門表 §4.3 | 不變 |
| T9 有效 → F5 | 下一步就是 §4.1 | 同 F5 |
| T15 OTA | 多規則 4 | 既有的拒絕訊息 |
| T23 擋舊槽（追溯表） | 規則 1 – 3 | — |

狀態圖要改的兩處：S-slot「由 helper 經 batman-slot 執行」→「由 autocommit 呼叫 batman-slot」；§3 的「讀不到、不存在、身分讀不到」三列的出路從「先 tryboot 另一槽一次」改成「重開重試；不行就重燒」（使用者 2026-12-04）。

## 11. DFD 與信任邊界

沿用 `255-threat-model.md` 的編號（邊界 B-n、§5.6 的資料流 F-n）。

- B14（發行流程 ↔ 節點）、F14（更新機隊節點的軟體）：下限是發行者經映像帶進來的；規則 4 讓它也約束 F14 這條更新路徑。F5、F11、F12 這幾條管理資料流不變。
- 新資料流只有本機 root 之間的：F-S7a autocommit → batman-slot（指令，沒有可信的參數）；F-S7b batman-slot → p1（標記）；F-S7c batman-slot → 另一槽的 squashfs（唯讀掛載，讀戳記與下限）；F-S7d batman-slot → helper 的純函式子命令。
- 沒有新的網路入口、沒有新的 socket、沒有新的動詞。provd（非特權）碰不到其中任何一條。
- F-S7c 讀的是另一個映像的內容：只取兩個一行的值，檔案必須是一般檔、目錄與檔都不是 symlink（`wbox_stamp` 的既有規則），掛載用 `ro`。

## 12. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | tryboot 旗標一次性、用過即清，當機後回到 `[all]` | 樹莓派文件 config_txt（§3 來源）；真機：2026-12-03 W12 試用逾時退回 |
| A2 | 試用開機判 F5 → autocommit 不認定、到期退回 | `batman-autocommit:487-496`；真機 N17（追溯表 §11.2） |
| A3 | 已認定的槽上 autocommit 直接結束，是插入點 | `batman-autocommit:361-362` |
| A4 | `invalidate_slot` 讓那一槽開不成系統且會回到預設槽 | `batman-slot:402-411`；真機 02（2026-12-04）：強制 panic 16 次裡 1 次落到停用的 A，pstore 存下 A 槽核心「找不到 root」的 panic，之後回到 B（私有 repo 的 `sl7/probes/bad-slot-result.md`）。已驗證；沒有確定上限 |
| A5 | 嚴格解碼：多一個鍵就是壞 / 太新 | `rstore/authcfg.go:5-24` |
| A6 | `apply` 成功會拿掉目標槽的 BAD | `batman-slot:697-702`（寫回真的 cmdline、刪 BADMARK；B 審查核對）；真機 S7-D3 |
| A7 | `power_ok` 不能在 procd 同步路徑呼叫；autocommit 不在同步路徑 | `batman-slot:568-571`；autocommit 是 procd 的一次性服務、不重啟（`etc/init.d/batman-autocommit`；B 審查核對） |
| A11 | 成員節點的試用要鄰居，除非 `ota-armed.mesh` 指名這次開機是 radio 模式 | `batman-autocommit:450-455, 600-603`；`platform-ab.sh:85-106` |
| A12 | 重開（含 panic、看門狗）有機會被開機程式帶到第 1 分割區；修正重開在使用者空間、上限 2 次 | `95-batman-storage:423-470`；02 上 5 / 10（2026-11，#209）；本次量測見 A4 |
| A8 | 新卡不會被判 identity-lost | `identity.go:28-37`、`rstore.go:205-218`；真機 2026-12-03 新卡判 f1 |
| A9 | bench 映像的版本都是 `1.5.14-wsl.42`（`+meta` 不參與比較），彼此相等 | 兩台節點 `BATMAN_VERSION`；`release.go:316-323`。⚠️ 所以真機測試要另 build 版號不同的測試映像 |
| A10 | `/boot`（p1）在已認定的 A、B 槽上都可寫 | `batman-slot:44`、`write_autoboot` 既有行為；⚠️ 在 B 槽上確認 p1 的掛載點（探查） |

⚠️ 還剩 A9（要另 build 測試映像）、A10（B 槽上 p1 的掛載：02 與 47ee 都在 B 槽，`/boot` = `mmcblk0p1`、rw，2026-12-04 探查，已驗證）。

## 13. STRIDE

| 元件 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| `tryboot-other` | 呼叫者身分不重要：只有 root 執行得了，判定自己讀 | 非 root 寫不到 RUNDIR（0700）與 p1 | 每次動作記 otalog | 無秘密 | 有人反覆造成 F5 想讓節點一直重開：標記限制一次（F14、R115） | 不提供比 root 更多的東西；換到的槽受規則 1 限制（L9、R71、R77） |
| 版本下限 | 值在簽過的映像裡 | 唯讀 squashfs；改它 = 有 root 或重燒（S-A，L9 實體降版，#115） | — | 無秘密 | 下限寫錯（比自己的版本高）：build 檢查擋；不影響節點 | 規則 4：更新權不能用來降到下限以下（R77、R115） |
| `boot-tidy` | — | 另一槽內容不可信：只讀兩行、不跟 symlink | 標 BAD 記原因 | — | 把唯一的備援槽標壞是設計內的結果；讀不到時不標（不擴大） | — |
| p1 標記 | — | root 才寫得到 | 內容含 boot_id | — | 有 root 的人放一個標記可以關掉「試另一槽」：S-A | — |

## 14. 安全

- **資產**：節點跑哪一版（能不能被帶回有漏洞的版本）、可用性（不被弄成重開迴圈）。
- **行為者**：
  - 遠端 / 無線對端：沒有新入口。造成 F5 的原因都要寫得到 p5 或動到硬體，無線做不到。
  - 本機非特權程式（含 provd）：寫不到 RUNDIR、p1、p5；`batman-slot` 與 helper 的新子命令只有 root 執行得了（負向測試 S7-S1：以 nobody 執行 → 拒絕，狀態不變）。
  - 被移除的管理員 / 有更新權的人（F14）：最多能推一個發行者簽過、不低於下限的映像（規則 4，R77）。
  - 拿到卡或有 root 的人：擋不住（S-A）；可以重燒舊版（L9）、改 p1。本單不宣稱擋得住，文件寫明。
  - 供應鏈 / 我們自己的失誤：下限被改小 → CI 紅；映像沒帶下限或下限高於自己 → build 失敗；發行者誤把舊版列進允許降版 → 規則 4 仍擋。
- **權限**：全部以 root 執行（要寫 p1、掛載另一槽、設開機旗標），沒有替低權限的一方代做事的介面；`tryboot-other` 不收會影響決定的參數。
- **秘密**：不涉及。標記與 log 只有槽名、原因、版本、boot_id。
- **失敗時**：一律往「不換槽、不認定、不收更新」。唯一往「不動作」的是規則 3 讀不到另一槽時不標 BAD（理由：讀不到的槽本來就開不成系統；誤標會白白失去備援）。
- **對應威脅模型的要求**（都在下限調高之後才生效，§4.2；初始值不擋任何現有映像）：R71、R77（降版後舊權限不復活、更新路徑不能降到下限以下）、R115（更新權不等於 root）、R82（不新增等同 root 的權利）。T-SE7、L9 的實體部分不在本單（#115）。
- **負向測試**（每項都有「拿掉檢查就會過」的對照）：S7-F1 另一槽低於下限 → `rollback` 拒絕；S7-F2 舊槽上 `commit` 而另一槽下限較高 → 拒絕；S7-F4 簽章有效、清單允許降版、但低於下限的更新 → 拒絕；S7-T3 另一槽低於下限時 F5 → 不試；S7-C1 F5 的槽手動 `commit` → 拒絕；S7-S1 非 root。

## 15. 測項（先寫測試、記下在 main 上的負向對照，再寫程式）

離線（進 CI）：
- S7-T1 – T6 `tests/sl7/slot-floor-255.sh`（實作時和 F1 – F3 併成一支黑箱測試：真的 A/B 卡、真的 squashfs 槽映像，整支 batman-slot 跑）：抽出真的函式，樁用真工具的輸出格式（vcmailbox、/proc/device-tree）。T1 各原因試 / 不試（只有 too-new、broken 試）；另一槽版本低於這一槽 → 不試；順序是先旗標後標記，標記寫不進去 → 解除旗標；寫了 radio 模式的 `ota-armed.mesh`；`DRY=1` 不呼叫；T2 試用開機、開錯槽、pi3 → 拒絕；T3 另一槽 BAD / 低於下限 / wbox / 讀不到 → 拒絕；T4 標記已在 → 拒絕；T5 autocommit 重啟後再呼叫；T6 每一步之後切斷，重跑的結果。
- S7-F1 – F3 同上 `tests/sl7/slot-floor-255.sh`：規則 1、2、3 的各種組合（另一槽 BAD、讀不到、沒有下限檔、排不出先後）。
- S7-F4 Go：`release.Decide` 帶下限；`--version-ge` 的三種 rc；`TestOMListenLoopback439` 那一類的突變對照。
- S7-C1 `cmd_commit` 在 f5 判定下拒絕。
- S7-B1 build 檢查：缺檔、高於自身版本、排不出先後 → `build-ab-payload.sh` 失敗；S7-B2 CI lint：比 main 小 → 紅。
- S7-G1、G2 Go：`OTAGate` 在 f1、factory-pending、f5 回拒絕。
- 既有的 `tests/prov-p1/batman-slot-rollback-gate.sh` 刪除（它測的閘門拿掉）；`ab-card-invariants.sh` 兩個 SOC 重跑。

真機（兩台 bench；harness PR 先進，單元 `scripts/dv/slot-floor-255.sh`）：
- S7-D1 兩顆測試映像（REL 不同：例如 1.5.14 與 1.5.15，後者的下限 = 1.5.15）：更新到 N+1 → 認定 → 另一槽標 BAD、`halow-status` 有那一行；`rollback` 拒絕；對照：下限不調高的 N+1 → 另一槽不標、`rollback` 放行。
- S7-D2 開進 BAD 的槽（手動指定分割區重開）→ 回到預設槽（A4）。
- S7-D3 下一次更新重建 BAD 的槽並可試用、認定（A6）。
- S7-D4 換槽救得回來：執行中的槽是一顆只讀得懂較舊格式的測試映像（build 時把可讀的最高 schema 降一，只給 bench），另一槽是正常映像 → 自動試另一槽 → 有效 → 認定；標記清掉。
- S7-D5 兩槽都救不回來：把卡上的 R 換成兩槽都判 too-new 的世代（備份原本的、測完還原）→ 試一次、退回、不再試；重開 3 次都不再試；`halow-status` 顯示已試過。
- S7-D6 規則 4：擁有者 OTA 推一顆低於下限的簽章映像 → 拒絕，理由碼 6。
- S7-D8 `rollback` 到讀不懂現有 R 的槽（S7-D4 那顆測試映像）→ 開機判失敗 → 自動開回原槽並認定（取代基準的 `r-format-max`）。
- S7-D9 成員節點、沒有鄰居時的換槽試用：仍被認定（radio 模式）；對照：不寫 `ota-armed.mesh` → 600 秒退回。
- S7-D7 回歸：每日驗證既有的 OTA、autocommit、SL 單元在最終映像上重跑。
- 做不到的：晶片身分下的 identity-lost（bench 映像用檔案身分）；量產 rom。寫進追溯表「這一版不測」並附理由。

### 實作清單（第 2 輪歸為實作細節的 9 項，各附抓得到它的測試）
- `cmd_commit` 讀不到這次開機已定案的判定（#255 映像上）→ 拒絕（S7-C1 加一例）。
- autocommit 等判定定案的上限與逾時行為（S7-T5；真機 S7-D4、D5）。
- `ota-armed.mesh` 的格式與 boot_id 取法和 `_ab_arm_mesh` 完全相同（S7-T1 用真的函式比對；真機 S7-D9）。
- `tryboot-other` 設旗標前清掉 skip-once（S7-T2）。
- `boot-tidy`、`tryboot-other` 在 `DRY=1` 與每日驗證的 dry run 下不動作（S7-T1；每日驗證回歸 S7-D7）。
- 拿掉 `rollback_lock_gate` 後 5 處測試與 CI 行的修改（CI 全綠為準）。
- 換槽成功後 `halow-status` 那一行的來源與消失時機（S7-D4）。
- 量測腳本讀錯記錄檔名的修正，併入 S7-D2 的單元（見 私有 repo 的 `sl7/probes/bad-slot-result.md` 的更正）。
- 靜默中的成員走到換槽試用時的行為（S7-D9 加一例：靜默中 → 不被認定、退回、上鎖）。

## 15a. 流程與中斷表（§4.1 的動作；這是流程，不是狀態）

| 做完這一步之後斷電 | 留下的儲存值 | 下次上電 |
|---|---|---|
| 八項檢查 | 無 | 重走一遍 |
| 寫 `ota-armed.mesh` | 那個檔（指名這次開機的 boot_id）；無旗標、無標記 | 重走一遍；舊的檔因為 boot_id 不符而無效 |
| 設旗標 | 旗標（若斷電後還在）；無標記 | 旗標不在：重走一遍。旗標還在：多一次沒有標記的試用，回來後重走一遍 |
| 寫標記 | 標記；旗標同上 | 旗標不在：預設槽、有標記 → 上鎖，那一次沒試到（v2.0 接受）。旗標還在：正常試用 |
| 記 otalog | 同上 | 同上 |
| 重開之後、試用中 | 標記 | 回預設槽、有標記 → 上鎖（v2.0 接受，#402） |

`boot-tidy` 的動作：清標記（一次刪檔）；停用另一槽（做法見 §4.2）。每一步之後斷電，下次開機整個重做，結果相同。

## 16. 不在本單

- 下限放進防竄改硬體、實體降版（#115，v2.3）。
- 試用到一半斷電，那一次就用掉（要在標記裡記次數與結果才能重試；和 #402 的分級自救一起設計）。
- 把下限調高到有作用的值：第一個對外版本時做（#256 檢查項）。
- 認定後的觀察期、當機觸發退回（#401）；分級自救（#402）。
- 恢復原廠時把另一槽標不可開機（#255 ⑦ T8，用本單的函式）。
- App 顯示「另一槽已停用」「已試過另一槽」（#255 ⑦）。
- 簽章開機下 p1 能不能寫（#133 的附註，等 #115）。
