# #405 簽章開機設計 v2 — 審查 A（第 2 輪）

2026-12-12。審查對象：`C:\src\v203\Batman\docs\design\405-signed-boot-design-v2.md`（分支 `design/405-signed-boot`，HEAD `4043b19`，基於 main `d6e973c`）、`405-slot-states.svg`、`405-ladders.mmd`（L0–L6）。
重點：機制正確性（對現有程式的每一個說法、九個分割區下的行為、寫入與停用的中斷、八種組合、依賴者與受影響檔案清單、假設）。安全面由審查 B 主審，本份仍整份看過並附兩張表。

唯讀：沒有改任何 repo、沒有連任何節點、沒有對外發文、沒有上網。只產生這一個檔。

**裁決：APPROVE-WITH-CHANGES。**
結構站得住（採用平台的 `boot.img`、選槽檔獨立、槽對稱、三個值的狀態、停用順序、EEPROM 契約、發行流程）。第一輪 12 個 design MAJOR 大多數解掉了。
**但仍有 4 個 design MAJOR**，其中 3 個是 v2 新佈局與「每次寫入重新格式化」帶進來的，1 個是第一輪兩個修法互相打架。依擁有者的規則：設計要改、整份重審。**這是同一個機制的第 2 輪；第 3 輪之後若仍有 design BLOCKER / MAJOR，就觸發停止規則。**

| 嚴重度 | 數量 | 其中 design | 其中 implementation detail |
|---|---|---|---|
| BLOCKER | 0 | 0 | 0 |
| MAJOR | 5 | 4（M1–M4） | 1（M5） |
| MINOR | 12 | 7 | 5 |

## 0. 這次查了什麼、沒查什麼

- ✅ 整份讀完：設計 v2、`405-prior-art.md`、`405-prestart-decisions.md`、兩份第一輪審查、`405-ladders.mmd`、`405-slot-states.svg` 的文字；`batman-slot`（全 1181 行）、`platform-ab.sh`（全 389 行）、`build-gpt-ab-card.sh`、`build-ab-payload.sh`、`bootfacts.sh`、`init.d/batman-reboot`；`95-batman-storage` 的 `:1-140`、`:136-375`、`:380-470`；`batman-autocommit:405-470` 與它對 `batman-slot` 的呼叫；`node/update.go:40-70,95-125,290-392`；`node/updwork.go:500-512,630-660,960-990`；`cmd/batman-provhelper/update.go:20-35,115-130,180-195`、`converge.go:270-290`、`converge/converge.go:195-205`；firmware 的 `79_move_config`、`lib/upgrade/common.sh` 的 `export_partdevice`、`bcm27xx/image/Makefile:15-40`、`generic/config-6.6:4422`、`bcm2711/config-6.6:322`、`batman-config.lock`、`stamp-batman-build.sh:82-87`、`batman-release.env`；`405-sources/` 的 `eeprom-bootloader.adoc:593-599`、`config_txt_autoboot.adoc`、`config_txt_boot.adoc:139-150`、`config_txt_conditional.adoc:233-252`、`rig_bootimg`、`rig_genimage.cfg.in.ext4`、`rig-signed-ota.md`。
- ✅ 固定輸入：`C:/src/Batman-app/docs/design/` 的 `REVIEW.md`、`255-threat-model.md`、`security-architecture.md` 存在，和 `C:\src\v203\Batman\docs\design\` 的同名檔 `diff -q` 無輸出（相同）。`lifecycle-states.md` 讀的是 `C:\Users\yello\Desktop\Batman\v20\state-layout\`。
- ✅ 自己做了一次全 repo 搜尋（`feed`、`scripts`、`tests`、`deploy`；關鍵字 `cmdline.txt`、`distroconfig`、`start4`、`kernel8.img`、`BATMAN-BAD`、`bootinfo`、`mmcblk0p[137]`、`boot_partition`、`bf_pi4`、`bf_ab_all`、`autoboot.txt`）：66 個檔，和設計 §8 的清單比對，結果在 M1 與 m7。
- ⚠️ 推論、沒有在這裡驗證：Linux vfat 的 unlink / 寫回順序與 `errors=remount-ro` 的觸發（M5、m2）；`mkfs.fat` 的寫入順序（先開機磁區、再 FAT、最後根目錄，依我對 dosfstools 的認識，firmware 樹裡沒有它的原始碼）；開機程式在 GPT 上怎麼替分割區編號（M3，見該處）。每一項都指名了能定案的測試。
- ❌ 沒做：任何真機行為；設計說的「133 行、約 40 個檔寫死分割區編號」沒有重數；`release-sign.sh`、CI workflow 的安全細節只看了結構（B 主審）；威脅模型只重讀 B8、B14、F14、L9、R39、R74–R79、R115、§10 的標題。

## 1. Prior art 與現成平台

有 §0a、§0b，來源齊，結論是「採用平台功能」，這一關過。v2 比 v1 更貼近官方範例（選槽檔獨立、槽對稱）。沒有遇到專利文件；設計與調查都寫明沒有做專利檢索，是否可自由實施是擁有者的決定。

一點不足，進 m6：v2 唯一離開官方範例的新做法是「在節點上每次寫入重新格式化槽的外層」。官方的更新包帶的是整個開機分割區的映像（`rig_genimage.cfg.in.ext4` 的 `boot.vfat` / `boot.sparse`），調查沒有看官方在裝置端怎麼把它寫進槽。差異表有寫理由（節點沒有修 FAT 的工具），所以不算缺 prior art；但 M3 的問題正出在這個差異上，下一版值得補看這一段。

## 2. MAJOR

### M1（design，介面／依賴者）新佈局讓 `bootfacts.sh` 判成「不是 Pi 4 的 A/B 卡」：開錯槽的自我修正、指定分割區重開、「開錯槽時不准寫槽」三樣一起安靜失效；這些檔不在受影響清單

**情境。** 新卡上 p7 是 bootA。節點因為開機程式誤讀 PM_RSTS（或任何 walk）落到非預設槽。今天：`fw_override_check` 寫 `batman-fw-override`、用 `batman-reboot <[all]>` 重開回去，最多 2 次；有這個標記時 `node_checks` 以 rc 17 拒絕寫槽。新佈局下這三件事都不會發生，節點留在開錯的槽上；這時收到更新，`batman-slot` 會把**已認定的那一槽**當成目標寫掉（`node_checks` 只擋 DT `tryboot=1` 的真試用，`batman-slot:574-576`；`assert_fw_sane` 在「cmdline 的槽 = DT 的分割區」時通過）。另外每一次 `batman-slot reboot committed` 都退成一般重開，也就是量到「10 次有 5 次走錯」的那一種。

**證據。**
- `bootfacts.sh:47`：`bf_pi4` = bcm2711 **而且沒有 `/dev/mmcblk0p7`** 才回 `yes`。新佈局有 p7 → `no`。
- 用 `bf_pi4` 當閘門的：`95-batman-storage:432`（`fw_override_check` 第一行就 return）、`batman-slot:1126`（`cmd_reboot` → `why="not a Pi 4 A/B card"` → 一般重開）、`platform-ab.sh:307`（第二階段失敗後的指定分割區重開）。
- 把開機程式的編號寫死成 `1|2` 的：`95-batman-storage:446`、`batman-slot:1128`、`platform-ab.sh:316`、`init.d/batman-reboot:35`。新編號是 A = 3、B = 2，`[all]=3` 在四處都被當成讀不到。
- `95-batman-storage:408-415`：`[ -b /dev/mmcblk0p7 ]` 就把 p7 當 Pi 3 的 batfw 掛起來讀 `autoboot.txt`、`bootcode.bin`（設計只點到這一處，寫成「要確認」）；這一支分支同時讓開機紀錄少了 `/boot/autoboot.txt` 與 EEPROM 版本。
- 設計的說法：§6c「開錯槽的自我修正：不改邏輯」；§4「落到真的槽時的修正不變」；§2.1「直接寫 `mmcblk0p1` 的產品程式有 3 處，其中 2 處……不用改（`platform-ab.sh:314,363`）」——`:314` 的下兩行就是寫死的 `1|2`。§8 的節點清單沒有 `bootfacts.sh`、`init.d/batman-reboot`；`deploy/provisioning/uci-defaults/95-batman-storage` 是同一支的第二份，也不在清單。
- 第一輪 A-M5 第 2 點列過「`95-batman-storage` 的開錯槽修正、`bootfacts.sh`」是 DT 值的讀者；v2 只處理了 `assert_fw_sane`。
- 另外已確認不受影響的：`detect_layout`（`batman-slot:225`）第三個條件要 MBR[1] 的起點等於 p7 的起點，純 GPT 的保護性 MBR 起點是 1，所以仍判 pi4；`95-batman-storage:188-191` 的 `IS_PI3` 同理；autocommit 的「stale fallback 不認定」（`batman-autocommit:424-427`）只用 `bf_preq`、`bf_ab_all`，照常有效。

**為什麼是 MAJOR。** 元件的介面（卡的佈局、開機程式的編號）改了，另一側的讀者沒有列、沒有測試；設計明寫「不變」的行為其實會消失，而且消失的是保護已認定槽的那一層。

**改法（不加新機制）。**
1. 「這是不是 Pi 4 的 A/B 卡」與兩個槽的開機程式編號只留一個答案：`ab-layout`（或 `batman-slot layout` / `fw-part`）。`bf_pi4` 與四處 `1|2` 改讀它。
2. §8 的依賴表加列：`bootfacts.sh`（`bf_pi4`、`bf_ab_all` 的讀者）、`init.d/batman-reboot`、`cmd_reboot`、`ota_s2_explicit_restart_if_not_armed`、`fw_override_check`、`boot_facts`；受影響清單補 m7 列的檔。
3. 測試與負向對照：新卡上用既有的測試接縫 `state/fault.fw-override-once`（`95-batman-storage:449`）→ 必須看到一次修正重開與 `batman-fw-override`；`batman-slot reboot committed` 的 otalog 必須是 `mode=explicit to=<[all]>`；有 `batman-fw-override` 時 `precheck-node` rc 17。三項在未修改的 `bootfacts.sh` 上都要 FAIL。

### M2（design，介面）key 8 比的是**目標槽**外層的 `config.txt`，而 v2 每次寫入都重寫它：外層在「格式化後、`config.txt` 寫好前」中斷，或外層掛不起來，節點從此對每一次更新回「需要重燒卡」

**情境。** 寫入第 3 步在 `mkfs.fat` 與寫 `config.txt` 之間斷電（或 `mkfs.fat` 做到一半）。下次開機 boot-tidy 補上 BAD。之後擁有者用 App 更新：`update.check` 讀目標槽的 `bootinfo`，`bootcfg` 不是 `sha256("boot_ramdisk=1\n")`（檔不在，或外層掛不起來印 64 個 0）→ reason 5，App 顯示「這版需要重燒卡」。ssh 這條路同樣走不通：§6a 寫 `precheck-node` 也查外層 `config.txt`。可是 §3.1 第 3 步、§9 的三列（「3 格式化途中」「3 格式化後、寫 B 之前」「2-② 之後」）都寫「下次執行寫入：從頭／直接格式化」。兩邊不能同時成立；照 §6a 做，一次斷電就讓這張卡不能再更新。

**證據。**
- `node/update.go:324-351`：`tgt := other(ActiveSlot())`，`si` 是**目標槽**的 `bootinfo`；`r.BootCfg` 沒有一個等於 `si.BootCfg` → `ReasonBootCfg`（5）。`!okSI` → reason 21。
- 設計 §2.3（key 8 列常數）、§6a「外層的 `config.txt`」列（「`precheck-node` 也查，寫入前就拒絕」）、§6a `bootinfo` 列（掛不起來印 64 個 0）。
- 設計 §3.1 第 3 步（每次寫入重寫 `config.txt`）、§9。
- 這是第一輪兩個修法的交互作用：「key 8 列常數、順便驗外層 `config.txt`」是我在 A-M2 / A-m4 建議的，當時外層的 `config.txt` 是「燒卡後沒有人寫」；v2 為了 A-M3 改成每次寫入重新格式化之後，這個檢查對目標槽就只剩壞處。這一點是我第一輪建議的後果，在此更正。

**改法。** key 8 的用途只剩「分辨舊格式的節點」。讓它和目標槽的暫時狀態無關，二選一寫進設計：(a) `bootcfg` 改報**執行中的槽**外層的 `config.txt`（它一定在，節點才開得起來；舊節點的值仍然對不上 → reason 5 照舊）；或 (b) 目標槽的 `bootcfg` 在「外層不在、空的、掛不起來」時仍報格式常數，`precheck-node` 不查目標槽的 `config.txt`（第 3 步會重寫）。T15 與 T6 加一項：§9 每一列中斷之後，`update.check` 加一次完整寫入必須成功。**負向對照**：照 v2 現在的寫法，「格式化後、寫 B 之前」那一列要 FAIL（reason 5）。

### M3（design，介面／假設）「外層不是有效的 FAT」被 v2 當成可以自己復原的例行狀態，但槽的編號是**數 FAT 的內容**算出來的：那個狀態下 `batman-slot` 每個動詞都拒絕、編號會位移；開機程式是不是同樣位移，沒有列成假設

**情境。** 設計在四處用到這個狀態：§3.1「格式化到一半斷電 → 外層不是有效的 FAT → 開機程式掛不起來、略過；下一次寫入……`invalidate_slot` 在外層掛不起來時跳過 ①、③」、§9 第 5 列、A1 的括號、L0。以 bootB（p3）的開機磁區壞掉為例：
1. **節點這一側**：`count_fats` 得 2，`assert_fw_sane` 要 3 → rc 18。它在 `node_checks`（寫入、`precheck-node`）、`commit`、`rollback`、`tryboot-other`、`boot-tidy` 的最前面。所以設計寫的「下一次寫入從第 2 步重來」走不到，boot-tidy 也不是「記一行、不動作」而是 rc 18。這張卡的 B 槽修不回來。
2. **編號位移**：`fw_part A` 數到的是第 2 個 FAT（p1、p7）→ 回 2，而 `autoboot.txt` 的 `[all]` 是 3。`is_trial` 因此回 0（「未認定」），autocommit 把已認定的 A 槽當成 stale fallback 去走認定流程，每次開機在 `commit` 被 rc 18 擋下。
3. **開機程式那一側**（不知道）：如果開機程式也是看內容數 FAT，`[all]=3` 指向不存在的分割區 → walk → 第一個可開的是「第 2 個」= bootA → `boot.img` 裡 `[boot_partition=2]` 選到 `cmdline-b.txt` → A 的核心掛 B 的 root（開頭已清掉 → panic → 重開 → 同一條路）。那是一顆開機磁區就讓整張卡開不起來。如果開機程式看的是 GPT 的類型而不是內容，就沒有這條路。#133 的量測（`build-gpt-ab-card.sh:158-166`）分不出這兩種。

**證據。** `batman-slot:136-143`（`part_fstype` 只看偏移 510 的 55aa）、`:250-258`（`fw_part`）、`:261-267`、`:276-277`、`:851-857`（`is_trial`）、`:1089-1091`；`computers_config_txt_autoboot.adoc`（「Bootable partitions must be formatted as FAT12, FAT16, or FAT32」，沒有說編號怎麼數）；設計 A3 只涵蓋三個 FAT 都完好時的編號。

今天也有同樣的碼，但今天「槽的 FAT 壞了」等於卡壞了，沒有人宣稱它會自己好；v2 每次更新都對槽的外層下 `mkfs.fat`，並把這個狀態寫成有出路。

補充（⚠️ 推論）：`mkfs.fat` 每次用同樣的參數格式化同一個分割區，開機磁區的位置與幾何不變，而且它先寫開機磁區。所以「格式化到一半」實際留下的多半**不是**「不是 FAT」，而是「掛得起來、FAT 表清了一部分、根目錄還是舊的」（見 m2）。真正沒有 55aa 的情況要那一個磁區寫壞才會出現，機率低；但設計自己把它列為預期狀態並在上面建了復原路徑，所以要嘛讓它真的能復原，要嘛寫成死路。

**改法。**
1. 編號不靠槽外層的內容：`batman-slot` 的 A / B 編號取 `ab-layout` 的常數，`assert_fw_sane` 改成檢查「p1 是 FAT、分割表符合 `ab-layout`」；**目標槽**的外層不是 FAT 時，寫入照常進行（第 3 步會重建它），其他動詞對那一槽回「不可選」。執行中的槽或 p1 不是 FAT 才拒絕。
2. 假設表加一條（真機）：把非執行中那一槽的第 0 磁區清零，記 `autoboot.txt` 的 `[all]` 還開不開得起預設槽、DT `partition` 是多少、`/proc/cmdline` 的 `batman_slot`。A、B 各做一次（位移只會發生在編號較小的那一槽壞掉時）。結果是「會位移」的話，這是設計變更（`[boot_partition=N]` 選 cmdline 不能用，或寫入流程不得讓開機磁區有不完整的瞬間），回到審查。
3. T6 加這個狀態的一列；負向對照：未修改的 `assert_fw_sane` 上，對開機磁區壞掉的目標槽寫入要 FAIL（rc 18）。

### M4（design，介面／生命週期：第一次開機）九個分割區只給了 GPT 編號，沒有給卡上的實體順序；p6 第一次開機的擴展要求 p6 是實體上的最後一個

**情境。** 可散布的映像把 p6 做成 200 MiB，第一次開機由 `95-batman-storage` 擴展到卡的結尾（#201）。設計 §2.1 寫 p6「其餘」、p8 / p9「放在最後，不影響其他編號」。照字面把 p7–p9 放在 p6 後面，第一次開機就會記一行「p7 sits at/after p6 start — refusing grow」，p6 永遠停在 200 MiB（fail-open，節點照開，資料區是小的）。

**證據。** `95-batman-storage:219-232`（「p6 must be PHYSICALLY last」，任何分割區的結尾超過 p6 的起點就不擴展）、`:248`（`sgdisk -d 6 -n 6:<start>:0`）；`build-ab-image.sh:19,137`（`P6_MB` 預設 200）；設計 §8 的 `95-batman-storage` 列只談 `/boot` 與 p7 的 batfw。

**改法。** `ab-layout` 與 §2.1 寫明實體順序（p7、p8、p9 在 p5 之前或之間，p6 實體最後），以及 p8 / p9 的 GPT 類型不得是 FAT 用的 0700、內容在燒卡時清零（否則舊卡殘留的 55aa 會讓 `count_fats` 多數一個）。T1 加一項：對新映像跑既有的接縫 `BATMAN_STORAGE_STOP_AFTER_GROW`，p6 必須變大。負向對照：p9 排在實體最後的映像要 FAIL。

### M5（implementation detail）寫入第 2 步在「掛得起來但已損壞」的外層上做檔案動作，失敗就停；重新格式化排在它後面，所以救不到正是它要救的那種卡

**情境。** 上一次停用的 ① 在寫回途中斷電：FAT 表的釋放先落地、目錄項還在（或反過來，⚠️ 推論）。下一次寫入的第 2 步再刪 `boot.img`，vfat 遇到已釋放的叢集鏈報錯並把檔案系統轉成唯讀（預設 `errors=remount-ro`），③ 寫 BAD 失敗。今天的 `invalidate_slot` 在寫不進去時 `die`（`batman-slot:417-419`，「NOT invalidated, refusing to go on」）。v2 只寫了「外層掛不起來時跳過 ①、③」，沒有寫「掛得起來但檔案動作失敗」；照今天的結構實作，這個槽之後每一次寫入都死在第 2 步，第 3 步的格式化永遠輪不到。

**改法（一條規則，結構不變）。** 在寫入路徑上，①、③ 的任何失敗都不是終點：照做 ②，然後第 3 步格式化、重寫 `config.txt` 與 BAD，以格式化後的讀回為準。停用路徑（規則 3）維持「失敗就停、記錄」。
**抓它的測試（T6，離線）。** 手工做一個 `boot.img` 的目錄項還在、叢集鏈已釋放的外層，跑一次完整寫入 → 必須成功。負向對照：照今天 `invalidate_slot` 的寫法要 FAIL。順便量：這種外層上開機程式做什麼（T12 的一列）。

## 3. MINOR

| # | 類別 | 問題 | 證據 | 改法 |
|---|---|---|---|---|
| m1 | design | boot-tidy 對「外層掛不起來」的處理前後矛盾：§3.2 第 1 點寫補做 ②、③（清 root 開頭），§9 第 5 列寫「記一行、不動作」。前者會因為一次暫時的掛載失敗清掉備援槽的 root，和既有的原則相反。另外「補做」沒有寫只補缺的：照字面每次開機都清一次 root 開頭、重寫一次 BAD（規則 3 之後這個狀態可以持續幾個月），而且會蓋掉原本的原因文字 | 設計 §3.2、§9、L4；`batman-slot:1087-1088`（讀不到就不動作） | 掛不起來 → 不動作。補做 = 「H 還在才清、B 不在才寫」；原因讀不回來時寫固定文字（例如 `disable completed at boot`），並寫進 T14 |
| m2 | implementation detail | §9「3 格式化途中」的描述不準：幾何相同、開機磁區先寫，中斷後多半是掛得起來的 FAT，根目錄是舊的（`config.txt`、`boot.sig`、BAD 的目錄項還在，叢集鏈可能已清）。結果仍安全（① 先做了，沒有 `boot.img`），但 T6 要做的是這個狀態；A1 也少一種：外層是**空的** FAT（剛格式化完） | ⚠️ 推論（dosfstools 的寫入順序） | T6 做「新開機磁區 + 舊 FAT / 舊根目錄」；T12 的不可開槽分三種：空的 FAT、有 `config.txt` 沒有 `boot.img`、不是 FAT |
| m3 | design | 生命週期「新卡遇到舊 EEPROM：節點照常開機、照常運作」沒有證據，而且和 §2.6 自己引的 2026-10-30 那一條衝突（某個較早的版本在 2711 上過不了 `boot.img` 的檢查，實驗台的 2026-09-23 落不落在範圍內不知道）；2022-01-25 之前根本不支援 ramdisk。那種板子插新卡是兩槽都開不起來，節點上也沒有東西能檢查 | 設計 §2.6、§4；prior art A.2；`batman-slot:165`（manet02 的 EEPROM 是 2023-01-11） | 假設表加一條「低於下限的 EEPROM 開得起新卡」或改寫成「可能開不起來」；重燒的程序寫明先刷 EEPROM、再燒卡，燒卡流程是這個檢查的擁有者 |
| m4 | design | 「八種組合全部列出」少兩件：(1) 外層掛不起來（I、B 讀不到）是第九個靜止狀態，只在 §9；(2) 開機程式還讀外層的 `config.txt`，它不在三個值裡（「I 在、`config.txt` 壞」開機程式看不到 `boot_ramdisk=1`）。另外「I – –：不是本機制寫出來的」不對：外層暫時掛不起來 → 跳過 ① 做 ② → 格式化只寫了開機磁區就中斷，機制自己到得了。SVG 沒有「– H B」 | 設計 §7、§3.1、SVG | 表加這兩列；改寫那一格；SVG 補 |
| m5 | design | EEPROM 不符時 App 看到的是 rc 18 → reason 21（「節點現在不能寫槽」的通用碼）。production rom 的擁有者沒有 `halow-status` 可看，等於看不到原因 | `node/update.go:45-69`（17 / 18 / 其他 → 21）；設計 §2.6「App 經既有的原因碼看到」 | 寫明是 21 與 App 上那一句；決定三不改 App，就把「App 看不出是 EEPROM」列為已知 |
| m6 | implementation detail | `boot.img` 定成 FAT16，官方文件建議的是不含 MBR 的 FAT32（64 MiB 用 512 位元組的叢集可以超過 65525 個）。FAT16 的 ramdisk 開不開得起來沒有列成假設。順帶：OpenWrt 的 `dosfstools` 拆成 `mkdosfs` / `dosfsck` 等套件，「沒有修 FAT 的工具」與「加 `mkfs.fat`」是同一個來源的兩個套件，選型時一起看 | `computers_config_txt_boot.adoc:147`；設計 §2.1、§2.5 | 加一條假設或改用 FAT32；T2 會在第一次開機定案 |
| m7 | implementation detail | 受影響清單漏的檔（我的搜尋有、§8 沒有）：`usr/lib/batman/bootfacts.sh`、`etc/init.d/batman-reboot`、`deploy/provisioning/uci-defaults/95-batman-storage`（第二份）、`scripts/node/prov-rbarm-254.sh`、`prov-rbfix-254.sh`、`scripts/dv/slot-guard-254.sh`、`fresh-254.sh`、`eh13-pre-254.sh`、`scripts/test-dv-preflight.sh`、`tests/prov-p1/tryboot-ack.sh`、`lib-host.sh`、`scripts/lib/protected-set.txt`。引用小誤：root 的事前大小檢查在 `batman-slot:645-647`（設計寫 `:649-651`）；`P7` 在 `:44`；CI 產物保留天數在 main 是 `:328`，沒錯 | 搜尋結果；各檔 | 清單補齊，追溯表各一列 |
| m8 | implementation detail | sysupgrade 這條路是兩次呼叫：`stage-root`（第 1–3 步）→ `platform-ab` 串流 root → `apply`。今天 `apply` 會再跑一次 `begin_write`（「idempotent after stage-root」）。新的 `invalidate_slot` 含「清 root 開頭」，照今天的結構 `apply` 會清掉剛串流好的 root，驗證必然不符。§3.1 只有一條直線流程，§9 沒有「`stage-root` 結束到 `apply` 開始之間」那一段（鎖已放開） | `batman-slot:657-664,761-778`；`platform-ab.sh:366-379`；L3 | §3.1 寫明各動詞各做哪幾步；T5 的 ssh 那一次會抓到。另把 `mkfs.fat` 加進 `RAMFS_COPY_BIN`、`ab-layout` 加進 `RAMFS_COPY_DATA`，否則第二階段在服務停掉之後才 rc 18 |
| m9 | implementation detail | `95-batman-storage:408-415` 每次開機把 p7 掛起來讀（新佈局是 bootA 的外層）；這段時間 `batman-slot` 對 A 槽的指令會 rc 14 | 同左；`batman-slot:460` | 隨 M1 一起改 |
| m10 | design | 寫入路徑其實不需要先靠檔案系統刪 `boot.img`：先清 root 開頭、再格式化（I 隨之消失）、再寫 BAD，中間狀態「I 沒有 H」是今天那種不靠 EEPROM 的安全狀態。不是要求，只是 M5 的另一種解法，請在下一版寫明取捨 | 設計 §2.2、§3.1 | 二選一並寫理由 |
| m11 | design | firmware 已有 `build-release.yml`（推 tag 就觸發，`contents: write`）。設計新增 `release-build.yml`，並接受「由 main 打的 tag」的 run。名字只差順序；打 tag 會不會同時觸發既有那一支、它的產物會不會被拿錯，沒有寫 | firmware `.github/workflows/build-release.yml:1-8` | 換一個不會混的檔名，或寫明既有那一支的處置；`release-sign.sh` 只認檔名的檢查已能擋拿錯，補一個負向測試 |
| m12 | design | 節點狀態圖對照（§6d）仍缺第一輪 B-m7 第 4 點：這次唯一的遷移路是重燒（T11），重燒後節點回到 F1，擁有者要重新認領、重新入網。擁有者看到什麼、要做什麼沒有寫 | `lifecycle-states.md` §5 T11；設計 §6d | 加一列 |

## 4. 設計對現有程式的說法，逐條核對

| 設計的說法 | 結果 | 依據 |
|---|---|---|
| `fw_part` 是數 FAT 算的，不寫死 | ✅ 對；但 `slot_gptidx` / `slot_bootdev` 寫死 1 / 3，要改；數的是內容（M3） | `batman-slot:129-132,242-259` |
| 九個分割區下 `"${DISK}"p[0-9]` 的迴圈 | ✅ p1–p9 都是一位數，順序正確；核心 `CONFIG_MMC_BLOCK_MINORS=32`，p8 / p9 有裝置節點 | `batman-slot:251,263`；firmware `bcm2711/config-6.6:322` |
| `assert_fw_sane` 的 FAT 數從 2 改 3 | ✅ 位置對；後果見 M3 | `batman-slot:276-277` |
| 佈局偵測分得出「pi4 的 p7 = bootA」與「pi3 的 p7 = batfw」 | ✅ `detect_layout` 與 `IS_PI3` 本來就分得出（第三個條件）；❌ `bf_pi4` 與 `boot_facts` 分不出（M1） | `batman-slot:225`；`95-batman-storage:188-191,408`；`bootfacts.sh:47` |
| `/boot` 由 preinit 掛第一個分割區 | ✅ `export_partdevice partdev 1`，失敗時退回 `mmcblk0p1`；`rw,noatime` | firmware `79_move_config:9-18` |
| `autoboot.txt`、`ab.good`、`BATMAN-TRYOTHER` 仍在 `/boot` | ✅ `write_autoboot_pi4`、`tryother_clear`、`cmd_tryboot_other`、`bf_ab_all`、`halow-status:196` 都用 `/boot`，不用改 | `batman-slot:380-390,995-999,1060,1077` |
| `commit`、`rollback`、`tryboot-other`、`slot_info`、`on_committed` 在 `/boot` 不是 A 槽外層之後仍可用 | ✅ 邏輯可用：`slot_is_bad` 找不到掛載就自己唯讀掛；`slot_info` 掛的是 root。要改的：`tboot_open` 重用 `/boot` 的特例（`:463-466`）、`slot_is_bad` 掛不起來時回「不是 BAD」（`:402`，設計要它當成有）、`cmd_arm` 讀 `distroconfig.txt`（`:811-812`）、`cmd_bootinfo`（`:833-843`） | 同左 |
| `arm` 看 cmdline，`rollback` / `tryboot-other` 只看 B | ✅ | `batman-slot:806-807,937,1063` |
| 今天停用的順序是先 cmdline 後 BAD | ✅ | `batman-slot:416-421`；`255-sl7-slots.md:273` |
| 舊節點拒絕新包的三條路 | ✅ `parseSums` / `sumName` 拒絕 `boot.img`；`precheck` 在 `:606`；第一階段只查三個名字 | `updwork.go:505-507,638-661`；`batman-slot:606`；`platform-ab.sh:155-158` |
| `parseBootinfo` 要四欄、`bootcfg` 64 個 hex | ✅；未知的欄名整份作廢，所以不能加欄 | `node/update.go:95-120` |
| `BootConfigSectionsOK` 要兩槽的 `[pi4]` 段 | ✅；新定義只看 `coreFreqMinOK()` 可行 | `updwork.go:977-983`；`cmd/batman-provhelper/update.go:186-192` |
| helper 的五個動詞在私有掛載命名空間 | ✅ | `cmd/batman-provhelper/update.go:27-29` |
| 旁路只有 `cmdlineBypass()` 一個讀者；converge 是 START=11 | ✅ | `converge.go:279-288`；`converge/converge.go:200-204`；`init.d/batconverge` |
| `CONFIG_PANIC_TIMEOUT=1` | ✅ | firmware `generic/config-6.6:4422` |
| OpenWrt 自己放 `cmdline.txt`、`partuuid.txt` | ✅ | firmware `bcm27xx/image/Makefile:23-34` |
| `dosfstools` 沒選 | ✅ | `boards/ekh-bcm2711/batman-config.lock:1549` |
| `rel` 的 stamp 要 `keys/release-root.pub`、`release-min-serial` | ✅；`keys/` 目前不存在 | `stamp-batman-build.sh:83-86` |
| 開錯槽的修正「不改邏輯」「不變」 | ❌ M1 | — |
| §9 各列「下次執行寫入：從頭」 | ❌ 對「格式化途中／之後」的列不成立（M2、M3） | — |
| 寫入前的檢查在三條路都做得到 | ✅ App（`write`）、`apply`、sysupgrade 第二階段在碰槽之前都已有 `boot.img`、`SHA256SUMS`、`metadata` 在目錄裡；EEPROM 的結果在第二階段沿用第一階段記下的（`-F` 略過第一階段時沒有紀錄 → 拒絕，方向正確）。串流的 root 事前驗不了，和今天相同 | `batman-slot:599-648`；`platform-ab.sh:327-331` |
| sysupgrade 第二階段跑得了 `mkfs.fat` 與改名 | ⚠️ 改名可以（vfat 已載入）；`mkfs.fat` 與 `ab-layout` 要進 ramfs 的複製清單（m8）；A16 已列真機確認 | `platform-ab.sh:40-42` |
| 「BAD 最後寫」讓 boot-tidy 冪等 | ✅ 成立：新的第一個判斷看 `boot.img` 在不在，不需要讀另一槽的版本，所以 ② 清掉 root 開頭之後 `slot_info` 掛不起來也不影響補做。代價：補寫的 BAD 沒有原本的原因（m1） | `batman-slot:966-975,1097-1101` |

## 5. 假設：有沒有漏、有沒有其實查得到的

- A1–A16 裡列為「真機」的，我同意從原始碼或文件都定不了案。A10、A13 已查證，同意。
- **漏列的**：(1) 開機程式在某個槽的外層不是 FAT 時怎麼編號（M3）；(2) 低於下限的 EEPROM 開不開得起新卡（m3）；(3) FAT16 的 `boot.img`（m6）；(4) 外層是空 FAT 時 walk 的行為（m2）；(5) A3 的編號是在 2026-01-09 的 EEPROM 上量的，下限候選 2026-11-17 改過 walk 的起點規則，A3 要在下限版本上重量（設計寫「真機」，請明寫是在下限版本上）。
- 其實查得到一半的：A16 的「`/boot` 掛的是 p1」從 `79_move_config` 已可確認；剩下的只是映像大小。

## 6. 第一輪的問題：解掉了沒有

| 第一輪 | 結果 | 依據 |
|---|---|---|
| A-M1 停用順序、沒畫的狀態 | **解掉**。順序改了、八種組合、boot-tidy 改看 `boot.img`、T6 有「v1 的順序要 FAIL」。剩 m1、m4 | §2.2、§3.2、§7 |
| A-M2 `bootinfo` 的讀者、loop 掛載 | **部分**。格式對上了、loop 掛載拿掉、`BootConfigSectionsOK` 有新定義、T15 有負向對照；但「key 8 驗目標槽的 `config.txt`」和每次重寫它衝突（M2） | §2.3、§6a |
| A-M3 佈局、FAT 斷電行為、S0 出不去 | **部分**。新佈局、重新格式化、事前大小檢查、改名的四種結果都有了；新佈局帶來 M1、M3、M4，重新格式化之前的檔案動作是 M5 | §2.1、§3.1、§9 |
| A-M4 EEPROM 是承重條件 | **解掉**。契約、下限候選、硬條件、擁有者、T13 負向對照、SL-7 重量。剩 m3、m5 | §2.6 |
| A-M5 開機程式的階梯圖、漏的假設 | **部分**。L0、L3、L4、L5 補了，A1b、A12、A14 補了，T12 有證據來源；但當時點名的讀者 `bootfacts.sh`、`95-batman-storage` 的修正沒有跟著查（M1） | §5、§10、ladders |
| A-M6 旁路失去進入方式 | **解掉**（標記檔；`prov-chain0-254.sh` 進清單） | §2.8、§6d |
| A-M7 唯一產生者、流水線、沒有測試的讀者 | **部分**。`make-boot-img.sh`、`ab-layout`、發行流程、「缺」的列都有；清單還漏（m7） | §2.5、§2.7、§6a、§8 |
| A-m1 引用 | 解掉（新的小誤在 m7） | — |
| A-m2 命名空間逐條路徑 | 解掉 | §9 |
| A-m3 `format=` 不在簽章範圍 | 解掉 | §2.3 |
| A-m4 外層 `config.txt` 沒有修復路徑 | 部分：現在每次寫入重寫（修復路徑有了），但事前檢查變成 M2 | §3.1、§6a |
| A-m5 `CONFIG_PANIC_TIMEOUT` | 解掉 | §1、A13 |
| A-m6 FAT 型別、可重現、8.3 檔名 | 解掉（FAT16 的選擇見 m6） | §2.1、§2.5、§3.1 |
| A-m7 R76 引錯、基準清單 | 解掉 | §0a、§12 |
| A-m8 負向對照 | 解掉 | §11、§13 |
| A-m9 `BOOT_WATCHDOG_*` | 解掉（列入、說明不採用的原因） | §0b |
| A-m10 第一階段就拒絕 | 解掉 | §2.3 |
| A-m11 鎖內雜湊 | 不再適用 | — |
| A-m12 第二個寫入者 | 解掉（`test-invalidate`） | §6 |
| B-M1 簽章前的檢查 | 解掉（由 B 判定細節） | §2.7 |
| B-M2 CI 怎麼建 `rel` | 解掉；m11 | §2.7、§4 |
| B-M3 開發鑰匙的檢查 | 解掉 | §2.5 |
| B-M4 讀者沒列全 | 部分（同 A-M7） | §6a、§8 |
| B-M5 EEPROM 沒有契約 | 解掉 | §2.6 |
| B-m1、m2、m3、m8、m9 | 解掉（m3 的常數帶來 M2） | §2.3、§2.5、§2.7 |
| B-m4 | 不再適用 | — |
| B-m5 「沒有新增強制」要出現的地方 | 部分：檔首、§2.4、gate 名稱、§11 都有；§12 對威脅模型沒有加「v2.0 卡上有 `boot.sig`、沒有東西驗、平台狀態仍是 OFF」，`sp800-193-crosswalk.md` 沒列 | §12 |
| B-m6 A2 的說法 | 部分：說法收窄了；`boot.sig` 不在／是垃圾／雜湊行錯的三個真機測試沒有進 T 清單 | §5、§13 |
| B-m7 遷移 | 部分：引用與 T9 改了；「舊打包腳本配新 rootfs」那一列與 §6d 的重燒列（m12）沒有 | §4、§6d |

## 7. STRIDE（每個邊界／資料流）

設計碰到的：B8（卡）、B14 與 F14（發行流程 ↔ 節點）、節點內 F-405a / b / d / f、節點外 F-405e。沒有新的網路入口。

| 邊界／資料流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B8：槽外層的 `boot.img` / `boot.sig` / `config.txt` / 標記 | 第二級不驗章，設計明寫不宣稱 | root 或拿卡的人可換；同意 | otalog | 無秘密 | **新增**：一個磁區的損壞可能讓編號位移（M3，待真機）；`mkfs.fat` 每次更新寫一次開機磁區 | 無 |
| B8：p1（`autoboot.txt`、`BATMAN-BYPASS`） | — | root 或拿卡的人；vfat 以 root 掛載，非 root 寫不進（設計有負向測試） | `halow-status` | 無 | 放標記 = 上鎖；這些人本來做得到 | 旁路只會更封閉 |
| B14 / F14 / F-405a：更新包 | 更新章不變 | 名字固定三個；`metadata` 不用來判定 | 既有 | 無 | 大小事前檢查；**M2**：一次斷電後每次更新被 reason 5 擋（對自己的阻斷） | R115：更新包寫不到 p1、標記、外層 `config.txt`（由 `batman-slot` 寫常數）。同意 |
| F-405b：`batman-slot` → 外層與 root | — | 持槽鎖的單一寫入者；`mkfs.fat` 的裝置路徑來自 `ab-layout`，不來自更新包 | otalog | — | M5：損壞的外層擋住寫入 | 以 root 對固定的分割區執行，沒有替低權限代做的介面 |
| F-405d：`bootinfo` → helper | — | 固定格式；讀者對未知欄位 fail-closed | — | 不再印 `distroconfig` | 逾時由 helper 管 | 無 |
| 開機程式 ↔ 使用者空間（DT、PM_RSTS、`autoboot.txt`） | — | — | `boot_facts` 的紀錄在新佈局少了欄位（M1） | — | **M1**：開錯槽後沒有修正，更新會寫掉已認定的槽 | 無 |
| EEPROM | — | 有 root 或拿復原卡的人可刷回舊版（殘餘，已寫） | — | — | 同左；m3 | 無 |
| F-405e：CI → 擁有者的電腦 | 開發鑰匙不是身分 | 被動過手腳的 run 擋不住（已寫成殘餘，待擁有者接受）；m11 | run 紀錄、簽章紀錄 | 無秘密 | Actions 被停 → 出不了版 | 能合併 firmware PR 的人決定映像內容（既有信任） |

逐個行為者（機制面）：遠端、非特權行程、被攻陷的 provd／容器、被移除的成員——沒有新的可達輸入，同意設計的表。拿卡的人——能做的不變。我們自己的錯——M1–M4 都屬於這一類。

## 8. R-n 對應

| 要求 | 設計的主張 | 我的判定 |
|---|---|---|
| R77（更新路徑的降版不低於下限） | 規則不變 | **保持**；但 M1 讓「開錯槽時寫掉已認定槽」成為可能，間接削弱 SL-7 規則 3 所靠的「已認定的槽不被動」。修 M1 後保持 |
| R115（更新權不等於 root） | 更新包能寫的更少 | **保持** |
| R79（開發信任不進客戶的映像／機器） | 指紋名單 + #115 的檢查 | **保持**（本單只留清單項；測試在 #115，已列為缺） |
| R39（發行者可信、客戶如何驗證） | 來源證明、可重現的 `boot.img` 是材料 | **保持，範圍擴大**（一次 CI run），§10-7 要更新，已列 |
| R75（讀不懂的狀態 fail-closed） | `/boot` 讀不到、`ab-layout` 讀不到都拒絕 | **保持**；M2、M3 是 fail-closed 過頭變成不能復原（可用性），不違反 R75 |
| R74（各類鑰匙的輪替） | V4：OTP 的鑰匙不能換 | **保持**（§12 有列要填） |
| R76 | 不再引用 | 同意（不適用） |
| §10 殘餘 | §10-7 變寬 | 同意要寫；L9 不變 |

本單沒有新違反的 R-n。

## 9. 給下一版的建議順序

1. 先決定編號的來源（M1、M3 是同一件事的兩面：新佈局下「哪個分割區是哪個槽、開機程式叫它幾號」只該有 `ab-layout` 一個答案，不看 p7 在不在、不數內容、不寫死 1 / 2）。
2. key 8 改成和目標槽的暫時狀態無關（M2）。
3. `ab-layout` 寫明實體順序與 p8 / p9 的類型（M4）。
4. 把「外層不是 FAT」與「掛得起來但壞了」各自寫成一條有測試的路（M3 第 1 點、M5、m1、m2）。
5. 真機那一輪多帶三個問題：清掉一槽第 0 磁區後的編號（M3）、低於下限的 EEPROM 開不開得起新卡（m3）、三種不可開槽的 walk（m2）。

## 10. 結論

**APPROVE-WITH-CHANGES。**
**design 層級的 MAJOR 還有 4 個（M1、M2、M3、M4），沒有 BLOCKER。** 依規則設計要改、整份重審（第 3 輪）；第 3 輪若仍有 design BLOCKER / MAJOR，就不再改版，照停止規則把三輪的共同點寫出來、重做 prior art、把結構帶回給擁有者。三輪到目前的共同點值得先留意：每一輪的 MAJOR 都出在「改了一個介面，另一側的讀者沒有跟著查」（v1：`bootinfo`；v2：卡的佈局與編號）。
M5 與標成 implementation detail 的 MINOR 不擋凍結，各自帶著上面指名的測試進實作 PR 的檢查清單。設計自己寫的前提不變：A1、A1b 等真機假設驗過之前不能凍結。
