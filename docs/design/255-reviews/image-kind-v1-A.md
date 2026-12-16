# 審查 A — `255-image-kind-design-v1.md`（節點拒絕另一種映像）

審查者 A，獨立、唯讀。依據：brief `brief-kind-v1.md`、全域規則「Design review」、`docs/design/REVIEW.md`、威脅模型、`lifecycle-states.md`、`batman-slot`、`platform-ab.sh`、helper `update.go` / `updwork.go` / `cmd/batman-provhelper/update.go`、`provstore/exec.go`、`255-chip-backend.md`、`255-608b-impl.md`。沒有連任何節點。

**結論：REJECT**（1 個 BLOCKER、4 個 MAJOR，都屬 design）。方向（RAUC `compatible` 的模型）是對的；問題出在把檢查放在 arm 這一點、讀者所在的環境、以及「沒有這行」的語意。

---

## BLOCKER

### B1 — sysupgrade 第二階段沒有 `/rom/etc/batman-build`：每一次 root 的 sysupgrade 都會被拒（design）
- **情境**：harness 或 root 執行 `sysupgrade`（同種類，例如檔案版 → 檔案版）。第二階段在 ramfs 裡跑 `batman-slot stage-root`、串流 rootfs，再跑 `batman-slot apply`（`platform-ab.sh:370-385`）。設計把 `kind_gate_target` 放進 `cmd_apply`（§5、§7「OTA 升級」、§8 F1 列「root 的 sysupgrade 會走到」），它要讀正在跑的映像的 `/rom/etc/batman-build`。
- **證據**：`platform-ab.sh:42-44`寫明「stage 2 has no /rom」。`RAMFS_COPY_DATA` 只把 `/rom/usr/share/batman/ab-layout` 和 `eeprom-verified` 複製到 `/rom` 路徑，**沒有 `/rom/etc/batman-build`**。`batman-slot:530-533` 也寫了「the ramfs has no /rom to check the rom again」。設計 §4 的規則是讀不到就拒絕（fail-closed，rc 13）。所以每一次第二階段的 apply 都 rc 13，接著 `do_stage2` 照樣重開，節點安靜地回到原本的槽。檔案節點和晶片節點都一樣。daily-validation 和 harness 走 OTA 的那幾項會全部失敗，而且第一階段沒有任何訊息。
- **連帶錯誤**：§7「節點不重開」與 §8 F1「root 的終端機看到 rc 13」在 sysupgrade 路徑上都不對。第二階段一定重開（`platform-ab.sh:253, 287`），它的輸出也不在 root 的終端機上。
- **修法**：照既有做法把 `/rom/etc/batman-build` 加進 `RAMFS_COPY_DATA`（同 `ab-layout`、`eeprom-verified`，從 rom 複製，不從 overlay）。這時要一起審一個副作用：第二階段的 `bench_rom()`（`batman-slot:536`）會從 false 變成 true，`ota_gate_refused` 的 `NO_MAINT` override 在第二階段的行為會變（`batman-slot:542-547, 562`）。這要寫進功能 × 功能表。另一條路：第一階段把正在跑的種類記進 run dir（同 `OTAGATE` / `EEOK`），第二階段讀那份紀錄。生命週期表要把「OTA 第一階段／第二階段」拆成兩列（REVIEW.md 第 3 項就這樣列）。
- **負對照**：T6 加「root sysupgrade 同種類 → 照常試用」。在沒有修 ramfs 的版本上，這一項必須 FAIL。

## MAJOR

### M1 — 在 arm 才擋，會留下一個「已驗證、可選」的另一種類槽；`tryboot-other` 和韌體的退回都能開到它（design）
- **情境**：晶片節點跑 2.0.3 的晶片版。擁有者經 App 推了一個檔案版 2.0.4（已簽章）。helper 先 `write`：`write_slot_405` 把 `BOOTOFF.IMG` 改名成 `BOOT.IMG`、刪掉 `BATMAN-BAD`、寫入 `BATMAN-VERIFIED`（`batman-slot:1116-1131`）。這時這一槽已經「可選」（`ss_selectable`，`batman-slot:903`）。接著 `arm` 被種類閘門拒絕（rc 13）。之後已提交的槽在某次開機被判成 `f5 broken` 或 `f5 too-new`（`lifecycle-states.md:169`），autocommit 就呼叫 `batman-slot tryboot-other`（`batman-autocommit:382`）。它檢查 selectable、wbox、floor，以及 `vcmp` 確認另一槽同版或較新（`batman-slot:1469-1475`），**沒有種類檢查**。結果是把檔案版 2.0.4 開進晶片節點做試用，這正是本設計要擋的情況。
- **證據**：設計 §6 說 tryboot-other 不必加，理由是「兩槽在正常流程下同種類」。可是本設計自己就造出兩槽不同種類的狀態（§10 第一列「目標槽已寫入但被種類閘門拒絕」）。§9 的 dead end 也只寫了 rollback。
- **修法（沿用既有機制，不新增）**：把種類判斷移到**槽變成可開機之前**，也就是 `write_slot_405` 第 5 步讀回驗證之後、第 7／8 步改名之前（Pi 3：`write_slot` 寫入真的 cmdline 之前）。不合時走和「驗證失敗」同一條既有路徑：清掉 root head、寫 `BATMAN-BAD "kind: …"`、disarm，回 rc 13（`batman-slot:1107-1113`；Pi 3 用 `invalidate_slot`）。所有寫入者都經過 `write_slot`，包括 `write`、`apply` 和第二階段，所以一個點就涵蓋全部。之後 `arm`、`rollback`、`tryboot-other` 都會因為 `ss_selectable` / `BATMAN-BAD` 自動拒絕。rollback 的閘門仍要保留，用來處理改動之前寫入的槽。`tryboot-other` 也要加同一個比對（同樣是改動之前留下的槽，例如今天「晶片版裝到檔案節點 → 試用 → f5 → 退回」之後留下的槽），或在 §6 用證據說明為什麼不需要。
- **負對照**：在 main 上，寫入另一種類（write 成功）之後，`bootinfo` 顯示 `bad=0`；`tryboot-other` 用假的 verdict 時會 arm。修改之後應該是 `bad=1`，而且 `tryboot-other` 拒絕。

### M2 — 「沒有這行 = 檔案版」對正在跑的一方不成立：2.0.2 起到 firmware#51 之間的晶片映像也沒有這行（design，介面契約）
- **情境**：晶片後端從 2.0.2（晶片 PR 2）開始就有（`255-chip-backend.md:152`），stamp 鍵卻是 firmware#51（2026-12-15）才加的（設計 §14）。`reconcile-impl-v5.md:189` 記錄當時「`/etc/batman-build` gets `BATMAN_PROV_BACKEND`」是 *not built*。所以 12-15 之前建置的晶片映像沒有這行。晶片節點（6c89，12-12 起就是晶片版）如果跑的是這種映像，`kind_gate_target` 會判它 running = file，結果反過來：(a) 新的、帶 `se` 的晶片映像被拒；(b) 檔案版映像被放行；(c) 退回到它前一個沒有這行的晶片映像也被拒（§9 的 dead end 會落在正常的 bench 節點上）。
- **另一面**：檔案版 helper 被提交到晶片節點是 §3.6 第二列寫明的可能結果（provd 停用時 autocommit 只警告）。到那時正在跑的是 file，閘門會擋掉把它修回來的晶片映像。正在跑的映像是「身分種類」的代理值，不是身分種類本身。
- **證據**：設計 §14 只證明了 `2.0.2-wsl.21` 這一對；沒有說 6c89 和 47ee 現在跑哪個 build、那個 build 的 rom 有沒有這行。
- **修法**：先在 6c89 做唯讀探測：`grep -c '^BATMAN_PROV_BACKEND=' /rom/etc/batman-build`，加上 `BATMAN_VERSION`。然後在契約裡寫明：「沒有這行」只有在版本 ≥ 第一個帶 stamp 的建置時才代表 file；更早的版本代表「未知」，明白規定未知時怎麼做（照今天的試用路徑放行，並在 log 記 `image=?`，這是有理由的 fail-open），或者要求晶片節點先重燒一次（bench 只有兩台，交擁有者決定）。也要說明正在跑的一方為什麼用 rom stamp，而不是節點的身分種類（R / 晶片）。
- **負對照**：用一個沒有這行的晶片 rom 加上帶 `se` 的目標，跑 offline fixture，預期行為要寫進 T3。

### M3 — 現成平台對照漏了已經在用的「簽章 manifest 的 Board 比對」（design，prior art）
- **證據**：helper 的 `update.check` 已經把**已簽章** release manifest 的 `Board` 和正在跑的 stamp 的 `BATMAN_BOARD` 做逐字比對，不同就回 `ReasonBoard`（`node/update.go:315-317`、`release/release.go:27, 132-134, 268`）。這正是 RAUC `compatible` / OpenWrt `supported_devices` 的位置：在簽章的 manifest 裡（B14），而且在**上傳和寫入之前**。設計 §2 只排除了「外層 `metadata` 不在 SHA256SUMS 裡」，沒有提到這個簽章欄位，也沒有說明為什麼不用它。
- **影響**：照現在的設計，App 路徑要等上傳完整個 rootfs、寫完、讀回驗證之後才拒絕，App 只顯示 rc 13 的通用句子（`ReasonBad`），擁有者可能會再試同一個檔案。如果種類放在簽章的 board 字串裡（例如 `BATMAN_BOARD`／manifest board 給晶片版一個不同的值），`update.check` 立刻就拒，App 已經有「另一種板子」的句子，節點端不用新增程式碼。
- **修法**：在 §2 的現成平台對照加這一列，說明採用或不採用的理由。例如：manifest 產生器和每個讀 board 的地方都要跟著改（`batman-slot` 的 `soc_token` 用子字串比對 `*bcm2711*`，`batman-slot:160`，相容），以及 rollback／sysupgrade 不經過 manifest，所以節點端的 rootfs 檢查仍然需要。比較合理的結果是兩層：manifest 層讓 App 早點拒，rootfs 層擋 rollback、`tryboot-other` 和 sysupgrade。

### M4 — 中斷表的殘留掛載那一列不對，提出的「下次 write 先卸掉」是一個新的、和既有規則衝突的機制（design，資源擁有權）
- **證據**：
  - 既有的 `wbox_gate_target` **沒有**任何殘留處理，umount 失敗只警告（`batman-slot:1328`）；`slot_info` 也一樣（`:1379`）。設計說「同 `wbox_gate_target` 既有的殘留處理一起做」，可是這個處理不存在。
  - 殘留的唯讀掛載不會讓之後的 write 寫壞東西：`node_checks` 已經會拒（`batman-slot:591`，`target root is mounted` → rc 18 → helper reason 21）。所以實際後果是「重開之前都不能 OTA」，不是資料損壞。
  - App 路徑的 `arm` / `write` 在私有的 mount namespace 裡跑（`cmd/batman-provhelper/update.go:27-29`、`provstore/exec.go:97-98`），被 KILL 也不會留下掛載。真正會留下殘留的只有 root 直接跑的 `rollback`（第二階段之後一定重開）。
  - 「write 時卸掉別人的掛載」和 `batman-slot:455-457` 的規則衝突（nothing is unmounted, a write never lands in somebody else's mount point），等於讓 write 成為那個掛載的第二個寫者。
- **修法**：不要另開一次掛載。把 BACKEND 加進既有的 `slot_info`（它已經在掛載、讀 stamp，rollback 的 floor gate 也用它），讀出一個 `SI_K`；rollback 從三次掛載減成兩次（wbox + slot_info），或順便把 wbox 也併進來。這個掛載點登記到既有的 EXIT/TERM/INT/HUP/PIPE trap（同 `MOUNTED_HERE`，`batman-slot:188-192`）。中斷表照實寫：SIGKILL 時留下掛載 → rc 18 直到重開，只有 root CLI 會遇到。T5 改成驗證「被 TERM 不留掛載」，不測「write 卸掉殘留」。

## MINOR

1. **指令 × 欄位表與生命週期表少列**（design）：缺 `stage-root`、`tryboot-other`、`commit`、`boot-tidy`、`disarm`、`test-invalidate`；生命週期缺「autocommit 提交／退回」、「韌體自己退回（PARTITION_WALK、#133）」、CM4（標明不適用和理由）、「降版到沒有這項改動的 `batman-slot`」（之後就沒有閘門了，要寫明）。F1 列不準：root sysupgrade 在 F1 會先被 `ota_gate` 擋（rc 19），除非是 bench override。
2. **適用範圍沒有從實際場域說起**（design）：`255-608b-impl.md:136` 寫「晶片映像不發行」，608B 只在 bench 用。v2.0 的實際場域沒有晶片映像，所以這個閘門在場域裡擋的是「bench 的晶片映像流出去」，主要受益的是 bench。§1 要照實寫它在場域能處理和不能處理什麼。
3. **解析契約**（implementation detail）：重複的行、空值（`BATMAN_PROV_BACKEND=`）、CRLF 怎麼處理。preflight（P45，`scripts/test-dv-preflight.sh`）、firmware 的 `check-chip-backend.sh` 和 `batman-slot` 是三個讀者，要用同一套規則（例如第一行符合、值逐字比對、其他值一律「未知」）。T5 要對每一個讀者各給一個案例。
4. **App 看到的訊息**（design，介面）：rc 13 對應 `ReasonBad`（「payload 壞了」），擁有者分不出是種類不合。如果 M3 採用 manifest 層，這一點就解決了；如果不採用，§10 要寫明擁有者看到的確切句子，並在 App 的 trace 表加一列（REVIEW.md 第 2 項：另一側的讀者）。
5. **T6 的副作用**（implementation detail）：47ee 上裝著 608B 晶片 1（兩區都已鎖），而且目前分配給 RTC 那個 session。負對照「晶片版在 47ee 試用」會在真的、已鎖的晶片上跑晶片版 helper。要先列出副作用（判定、會不會寫晶片或 R），並排好 bench。T6 也要加 sysupgrade 路徑（B1）和 `tryboot-other` 路徑（M1）。
6. **功能 × 功能**：「種類閘門 × bench override（`NO_MAINT`、`TRIAL_APPLY`）」沒有列。種類閘門不給 override，這是設計的立場，寫一句就好。

---

## STRIDE（每個邊界／流程）

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B14 / F14：目標 rootfs 的 stamp | 不適用 | App 路徑的 stamp 由簽章的 SHA256SUMS 綁住（`write_slot_405` 讀回驗證）✅；root sysupgrade 的信任來源是 root 本身 | 節點的 OTA log 有記錄；App 只看到 `ReasonBad`（MINOR 4） | 無 | 持有有效簽章的人送另一種類的 payload：上傳＋寫入＋**原本的退回目標被蓋掉**（`begin_write` 先清，和今天相同）；照 M1 修之後目標槽 BAD，不會留下可選的錯誤槽 | 照 M1：`tryboot-other` 能開到錯誤種類的槽 → 錯誤的 helper 在晶片節點上跑（身分資產） |
| 正在跑的 stamp（`/rom`） | 不適用 | squashfs 唯讀 ✅ | — | 無 | 第二階段沒有這個檔 → 全部拒絕（B1）；沒有這行的晶片 rom → 誤判（M2） | 無 |
| `kind_gate_target` 的掛載 | 不適用 | `mktemp -d` 0700 ✅ | — | 無 | SIGKILL 時殘留 → rc 18 直到重開（M4） | 讀 symlink：照 `wbox_stamp` 的檢查 ✅ |
| B5 / B6 回傳 | 不變 | 不變 | 不變 | 不變 | 不變 | 不變 |
| 實體取得卡片（B8） | — | 能把兩槽改成任何內容：本設計不防，也不更糟 | — | — | — | — |

## R-n 對照

| R | 本設計對它 |
|---|---|
| R115（更新權限不超出簽章者授權的範圍） | 維持 |
| R82（root 等價權限） | 維持：root 的 sysupgrade／rollback 仍是 root 的權限 |
| R100（資料讀不到 → 拒絕，例外要列出） | 名義上維持；但 B1 讓「讀不到」變成第二階段的常態；M2 的「未知」需要列成明白的例外 |
| R101（晶片缺席或不符時的行為要明確） | 加強（錯誤種類的 helper 不進試用），前提是 M1 修好；M1 沒修時 `tryboot-other` 這條路沒有擋住 |
| §10 殘留風險（實體取得、簽章者被信任） | 不變 |

## 狀態圖走一遍（`lifecycle-states.md`）

- F1：先被 `ota_gate` 擋（MINOR 1）。F3／F4：App 的 write → arm；照 M1，錯誤種類應該在 write 時就判 BAD。F5：沒有推送，但 **`tryboot-other` 正是 F5（too-new／broken）的出路**：M1 這條路在設計裡沒有列。F6：沒有 OTA。S-slot：進入條件多一個「種類相同」，`tryboot-other` 進入試用也要一樣（M1）。

## 判定

**REJECT**。B1 會讓所有 root OTA 失效；M1 在本設計要擋的 `tryboot-other` 這條路上沒有擋住；M2 的「沒有這行」在現有的晶片 bench 節點上會判反；M3 漏了一個已經存在的簽章相容欄位；M4 的中斷表和提出的修法都和程式碼不符。修法都沿用既有程式（`RAMFS_COPY_DATA`、`write_slot` 的驗證失敗路徑、`slot_info`、既有的 trap、manifest 的 Board），不需要新機制。建議先做兩個 bench 唯讀探測再改：6c89 和 47ee 的 `/rom/etc/batman-build`。
