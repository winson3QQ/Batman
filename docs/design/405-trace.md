# #405 追溯表（新開機格式：從 `boot.img` 開機、改名開關、發行流程）

設計：[`405-signed-boot-design-v3.md`](405-signed-boot-design-v3.md)（2026-12-12 凍結，#542；A3 與 E8 #543；E9–E11 #545）。
真機實驗：[`405-bootloader-experiments.md`](405-bootloader-experiments.md)。A3：[`405-a3-rename-replay.md`](405-a3-rename-replay.md)。審查：[`405-reviews/`](405-reviews/)。
上一層：#405（成果三）→ #75。槽的狀態圖：`405-slot-states.svg`；階梯圖：`405-ladders.mmd`。

**每一列**：設計的一條規則、狀態、轉換、中斷點、失敗原因、介面契約、擁有權規則或安全主張 → 證明它的測試 → 負對照（拿掉這個改動、或在今天的 main 上，這個測試要 FAIL）。
**順序**（全域規則）：先有這張表；沒有測試的列是缺口，先寫測試、在今天的 main 上記下負對照，再寫產品程式。
**狀態欄**：`待寫` = 測試還沒寫（第一批已寫，見第 19 節）；`已做` = 已有結果（附出處）；`不在本版` = 附原因。（2026-12-26：第 19 節起各批已寫，§17 對應的列已逐列核對並更新；其餘仍寫「待寫」的列，「負對照」欄寫的是預期。）

**測試放哪裡**（照 `tests/sl7/` 的做法：真的 `batman-slot` 跑在 loop 裝置上用 `build-gpt-ab-card.sh` 做的真卡，固定路徑指進沙盒，外部工具照真實輸出格式做替身）：
- `tests/405/slot-write-405.sh`：寫入、停用、boot-tidy、選槽（下稱 **SW**）。
- `tests/405/slot-interrupt-405.sh`：§9 每個中斷點的故障注入與手工 FAT 映像（下稱 **SI**）。
- `tests/405/eeprom-405.sh`：EEPROM 清單、`vcgencmd` 替身（下稱 **EE**）。
- `tests/405/card-405.sh`：燒卡工具、卡片不變式、「只修 p1」（下稱 **CD**；擴充 `tests/ab-card-invariants.sh`）。
- `tests/405/bootimg-gate-405.sh`：firmware 的 `make-boot-img.sh` 與 CI gate（下稱 **GT**；在 firmware repo 也有一份呼叫它的 CI 步驟）。
- `tests/405/bypass-405.sh`：旁路與 `/boot` 掛載判斷（下稱 **BY**）。
- `tests/405/jw-lasting-405.sh`：p1 讀不到、節點停在 `f5 internal` 時 joinwatch 做什麼（下稱 **JW**，D12）。
- `tests/405/status-405.sh`：`halow-status` 的事件行文字（下稱 **ST**）。
- Go：`node/update405_test.go`（下稱 **GO**，由 `tests/405/go-units-405.sh` 跑）、`node/update_test.go`、`node/updwork_test.go`、`release/*_test.go`、`cmd/batman-provhelper/*_test.go`（後兩個目錄是 #255 session 的檔，改之前先給它看）。
- `release-sign.sh` 的測試：`tests/405/release-sign-405.sh`（下稱 **RS**），在 #405 的第二個實作 PR。
- App：`app/rust/batman-proto` 的單元測試（#255 session 的檔）。
- 真機：第三塊 Pi 4（T2、T3、T5、T7、T12、T-B4），結果寫進 `405-bootloader-experiments.md` 或實作 PR。

## 1. 槽的狀態（§7 的八種 I/H/B 組合與補充表）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| S1 | 可開 ⇔ I 且 H 且外層 `CONFIG.TXT` = `boot_ramdisk=1\n`（§2.2） | 真機：E1a、E3（已做）；SW「可開」：`bootinfo` `bad=0`、`arm` 放行 | 今天的 `arm` 看 cmdline，對新格式的槽 rc 18（§17 #5） | 真機已做；SW 已寫＋通過：「S1 bootinfo B on a bootable new-format slot … bad=0」「S1 arm … rc 0」、rollback；負對照 `slot-write-405.main-13f5b61.txt`（main 上 `arm` 是 rc 13，不是本列原寫的 rc 18） |
| S2 | 已停用（– – B）：開機程式略過，三個選槽指令拒絕 | 真機：E4a、E4b（已做）；SW：`arm`、`rollback`、`tryboot-other` 都拒絕；T12 真機 | 今天的選槽只看 B：拿掉 B 而沒有 I 時今天放行 | 真機已做；SW 待寫 |
| S3 | – H B（寫入中，root 已寫）：略過、不能選 | SI 的第 3、4 步中斷 | 同 S2 | 待寫 |
| S4 | I H B（內容已驗、還沒摘標記）：開得起來，但 `arm`、`commit` 拒絕（有 B）；`halow-status` 印「上次更新在最後一步中斷，內容完整，重新更新即可」 | SI 第 8 步「只有新名」；ST | 只看 I 的選槽版本會選它 | 待寫 |
| S5 | – H –（停用只做了 ①）：boot-tidy 下次開機補 ②③ | SW「停用做到一半」 | boot-tidy 今天看「有 B」才算停用（`batman-slot:1097`）→ 不補 | 待寫 |
| S6 | – – –（做了 ①②）：boot-tidy 補 ③（原因 `disable-finished`） | 同上 | 同上 | 待寫 |
| S7 | I – –（root 不可用、沒有標記）：boot-tidy 規則 4 寫 B（原因 `root-unusable`）；讀取失敗不動作 | SW 規則 4 的三例（魔數錯、讀取失敗、供電不足） | 今天的規則不碰它 | 待寫 |
| S8 | I – B：核心重開 → 回預設槽；`below-floor` 且 EEPROM 之後在清單上 → 規則 5 補 ① | SW 規則 5；T12 真機（下一次開機的 DT `partition` 與 cmdline） | 沒有規則 5 → 一直留 I | 待寫 |
| S9 | 補充表：兩個映像檔名（同一串叢集）→ 照 `BOOT.IMG` 開；寫入 rc 21；停用跳過 ①；`arm` 不選 | SI 的手工映像（A3 的「both」）；§17 #1 | 不加條件的 ① → FAT 區改變或 `fsck.fat` 報叢集是空的 | 部分（2026-12-26 核對）：SW「S9 bootinfo B with two image names」「S9/P5 write … rc 21」「S9/X10 boot-tidy」、rollback(twonames)；負對照 `slot-write-405.main-13f5b61.txt`。未測：`arm` 拒兩個名字的槽、停用跳過 ①、`fsck.fat`／FAT 項 |
| S10 | 補充表：兩個名字都不在 → 略過；空間夠就新建，不夠 rc 21 | SI 的手工映像（A3 的「neither」）兩例 | 沒有新建分支 → 寫入失敗而不說明 | 待寫 |
| S11 | 補充表：映像檔大小不對（含大小 0，A3 的第五種）→ 寫入 rc 21、不在節點上刪；選槽另看大小恰好 48 MiB（§17 #15）；被開機程式選到會卡住（E9） | SI 的手工映像：大小 0 的 `BOOT.IMG` 有 B、沒有 B 各一 → 寫入 rc 21、三個選槽指令拒絕；真機 E9（已做） | 拿掉大小檢查 → 選它；沒有 rc 21 分支 → 覆寫大小不對的檔（§17 #4） | 部分：SW「S11 bootinfo … zero-size」「S11/P5 … rc 21, not deleted」、rollback(zerosize)；負對照 `slot-write-405.main-13f5b61.txt`。未測：有 B 的那一例、非 0 的錯誤大小（48 MiB±1）、`arm` 與 `tryboot-other` 拒絕；「拿掉大小檢查」的變異沒跑 |
| S12 | 補充表：外層 `CONFIG.TXT` 不是那一行 → 不能被選；`bootcfg` 對不上 key 8 → reason 5 | SW；T15 | 今天的 `bootinfo` 讀 `distroconfig.txt` | 已寫＋通過：SW「S12 bootinfo B with an edited CONFIG.TXT … bad=1」、rollback(config)；原因 5 由 `node/update405_test.go` `TestUpdateCheckKey8_405`；負對照 `slot-write-405.main-13f5b61.txt`、`bootinfo-405.main-946e784.txt`（原因 5 那半在 main 也過，是不變量） |
| S13 | 補充表：外層掛不起來 → 略過（E5a）；寫入拒絕；boot-tidy 不動作 | SW（外層開機磁區清成 0）；真機 E5a（已做） | v3 原文會清 root（§17 #10） | 真機已做；部分：SW「S13 bootinfo B, outer not mountable: … bad=1」、boot-tidy「nothing done」、`tidy-lock-405.sh` T-L9 ③；「寫入拒絕」沒有測試（`outer_gate` rc 18） |
| S14 | 兩槽都不可開 → 死路，綠燈恆亮（E6）；產品不對執行中的槽與已提交的預設槽動手 | 真機 E6（已做）；SW：`invalidate_slot`、`test-invalidate` 對執行中的槽與預設槽拒絕 | 拿掉 precheck → 停用執行中的槽 | 真機已做；SW 待寫 |
| S15 | 名字在、內容用不了的 `BOOT.IMG` 被 tryboot 選到會卡住；產品寫入只寫非預設槽、改名時 B 還在，所以走不到（§7 死路的例外） | 真機 E9、E10（已做）；SW：執行中的槽不是已提交的預設槽時寫入 rc 10（`batman-slot:575`，既有）、開錯槽 rc 17（`:569`，既有） | 拿掉 `:575` → 寫入預設槽 | 真機已做；SW 待寫 |

## 2. 轉換（§7 轉換表）

| 列 | 從 → 到 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| X1 | 新卡 → 可開：燒卡，更新章驗過，EEPROM 在清單上 | CD；T2 真機（兩槽各開一次，記 cmdline、DT 四個值、開機時間） | 沒簽的 `rel` 包也燒得出來 | 待寫；E11 做了 48 MiB 映像的一半 |
| X2 | 可開 → 已停用：開始寫入，事前檢查都過 → `invalidate_slot` | SW | — | 待寫 |
| X3 | 可開 → 已停用：規則 3，低於下限，EEPROM 在清單上 | SW 規則 6；既有 `tests/sl7/slot-floor-255.sh` F3 改寫 | F3 今天斷言 cmdline 指向不存在的 root，新格式下不成立 | 待寫 |
| X4 | 可開 → I – B：規則 3，EEPROM 讀到而不在清單上 | SW + EE | 今天照做全套停用 | 待寫 |
| X5 | 已停用 → 可開（S1）：寫入完成、三樣讀回相符、第 7–10 步 | SW；T4（寫入後的內容，離線） | 舊的逐檔流程對新包 FAIL | 待寫 |
| X6 | 已停用 → 已停用：寫入失敗、不符、中斷 | SI | — | 待寫 |
| X7 | – H –、– – – → 已停用：boot-tidy 只補缺的 | SW（S5、S6） | 見 S5 | 待寫 |
| X8 | I – – → I – B：規則 4 | SW（S7） | 見 S7 | 待寫 |
| X9 | I – B（`below-floor`）→ – – B：規則 5 | SW（S8） | 見 S8 | 待寫 |
| X10 | 兩個名字 → I – B（加兩個名字）：規則 3 只做 ②③ | SI（S9） | 見 S9 | 已寫＋通過：SW「S9/X10 boot-tidy, two names and below the floor」；負對照 `slot-write-405.main-13f5b61.txt`（記錄時用舊的 FAT 雜湊措辭） |
| X11 | 任何 → 同一個：外層掛不起來，不動作 | SW（S13） | 見 S13 | 已寫（守恆）：SW「S13/X11 …」、`tidy-lock-405.sh`；在 main 上也過，沒有負對照 |
| X12 | 任何 → 同一個組合：斷電 | SI 全部；T7 真機 50 次 | — | 待寫 |

## 3. 寫入的步驟與中斷（§3.1、§9）

每一列 = 「做完這一步之後中斷」；SI 用故障注入（在那一步之後送 TERM / KILL，或把外層換成那個組合的手工映像），斷言槽的值、下次開機 boot-tidy 的動作、下次寫入的結果。

| 列 | 中斷點 | 斷言 | 負對照 | 狀態 |
|---|---|---|---|---|
| W1 | 1 清旗標 | 原樣；下次寫入從頭 | — | 待寫 |
| W2 | 2-① 只有舊名 / 只有新名 / 兩個名字 / 兩個都不在 | 各自照 §9；兩個名字 → rc 21；兩個都不在 → 有空間就新建 | v1 的停用順序要 FAIL（§11） | 待寫 |
| W3 | 新建 48 MiB 的檔時中斷 | – ? B、大小不對 → rc 21，不在節點上刪（§17 #4） | 見 S11 | 部分：只有大小 0、沒有 B 的寫入例（SW）；沒有切在建立 48 MiB 檔那一步的接縫（`batman-slot` 建立處），也沒有「`BOOTOFF.IMG` 大小不對＋B → rc 21、保留」 |
| W4 | 2-②、2-③ | – – –、– – B；boot-tidy 補 | — | 待寫 |
| W5 | 3 寫 root、4 覆寫 `BOOTOFF.IMG`（任何一點） | 略過（不叫 `BOOT.IMG`）；從頭整個重新覆寫 | — | 待寫 |
| W6 | 4 就地覆寫不配置、不釋放叢集（A2） | 覆寫前後外層的 FAT 區與目錄區逐位元組比對，只有檔案內容的叢集不同 | `rm` 加新建的寫法 → FAT 區改變 | 待寫 |
| W7 | 5、6 驗證不符 | 再清 root 開頭、B 的原因 `verify-failed`、清旗標、rc 13 | — | 待寫 |
| W8 | 7 改名 sig | – H B；從頭 | — | 待寫 |
| W9 | 8 改名回 `BOOT.IMG`：四種結果 | 只有舊名 → 略過；只有新名 → I H B 不被選；兩個名字 → rc 21；兩個都不在 → 同 W2 | — | 待寫 |
| W10 | 9 刪 B（刪到一半、刪完） | 刪完沒有 V → `arm` 要這次開機的 V → 拒絕 | `arm` 不看 V → 放行 | 待寫 |
| W11 | 10 寫 V | 可開（S1）、可設旗標 | — | 待寫 |
| W12 | 停用 ①②③ 各自之後；EEPROM 未驗證時只有 ②③，② 之後是 I – – → 規則 4 | SI | — | 待寫 |
| W13 | `begin_write` 冪等：只看「沒有 `BOOT.IMG` 而且有 B」（§17 #3） | T5 的 sysupgrade（真機）；SI：`stage-root` → 寫 root → `apply` 不再清 root | 不冪等的版本把串流好的 root 清掉 | 已寫＋通過（離線）：SI「W13 stage-root → stream → apply: apply does not clear the streamed root」＋T5 真機；負對照 `slot-interrupt-405.main-13f5b61.txt` 只是 rc 13（不是不冪等的變異） |
| W14 | 中斷留下的不是儲存值：外層掛載點、槽鎖、`BOOTNEW.SIG`、覆寫到一半的檔（§9 掛載、鎖、行程） | SI：helper 路徑被 KILL → 掛載與 flock 隨行程消失；autocommit 路徑被 TERM → EXIT trap 卸載；被 KILL → 下一個指令 rc 14 直到重開（既有） | — | 待寫 |
| W15 | 改名在斷電下的結果（A3） | `tests/405-a3/`（已做，60 個情境） | — | 已做（#543） |
| W16 | 清 root 開頭 64 KiB（§17 #11） | SI：清過之後 squashfs 與 ext4 都掛不起來 | 只清 4 KiB → ext4 的超級區塊還在 | 已寫＋通過：SI「W16 test-invalidate on an ext4 root: … neither squashfs nor ext4 mounts it」；負對照只是 rc 2（未知指令），「只清 4 KiB」的變異沒跑 |

## 4. 事前檢查與失敗原因（§3.1、§6a）

| 列 | 條件 | 結果 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|---|
| P1 | 更新包不是恰好三個名字 | rc 13；worker `parseSums` 拒絕；`platform-ab.sh` 第一階段拒絕 | SW；Go `node/update405_test.go`（G1 `TestParseSums405`：三個名字以外、舊的 `boot/` 名字、少一個、大小寫變體、重複都拒絕）；`tests/prov-p1/batman-slot-stage-root.sh` 改寫 | 今天第一階段只查三個成員名，要到第二階段才拒絕；Go：main 上合格的三個名字被拒 → FAIL（§19f） | Go 已寫（§19f）；`platform-ab.sh` 那一條待寫 |
| P2 | `boot.img` 不是 48 MiB；`boot.sig` 超過 4 KiB | rc 13；worker 在 `begin_write` 之前拒絕（reason 11） | SW；Go G2 `TestUpdateWorker405Refusals`（48 MiB ±1、`boot.sig` 0 與 4097 bytes、舊成員、symlink、key 9 少一個 byte、少 `boot.img`；只在合格的包同一輪寫入成功時才算數） | 突變「不查大小」「簽章上限 8192」「不查 key 9」各被抓到（§19f） | SW、Go 已寫 |
| P3 | 外層掛不起來 | rc 18 | SW | — | 待寫 |
| P4 | 外層 `config.txt` 不是那一行 | rc 13 / reason 5 | SW；Go `release` | — | 待寫 |
| P5 | 外層兩個名字 / 大小不對 / 沒有空間 | rc 21 → 原因碼 29 | SI | — | 待寫 |
| P6 | EEPROM 讀不到（指令不在、逾時、格式不符） | rc 18，「請稍後再試」 | EE（卡住的假 `vcgencmd`，§17 #6） | 沒有逾時 → 測試卡住 | 部分：SW「P6 write while bootloader_version fails: rc 18」「P6 write while vcgencmd hangs: rc 18 within 30 s」；負對照 `slot-write-405.main-13f5b61.txt`（rc 13、卡 120 s）。未測：指令不存在、輸出格式不符、sysupgrade 第一階段（T13） |
| P7 | EEPROM 讀到而不在清單上、或設定不符 | rc 21 → 原因碼 29 | EE：多一行 `BOOT_ORDER`、`SIGNED_BOOT=1`、別的 timestamp 各一例 | 今天只警告、照寫（`batman-slot:168-176`） | 待寫 |
| P8 | 上面 P5、P7 也在 `node_checks`，`precheck-node` 在上傳前就拒絕 | rc 21 | SI 的映像 → `precheck-node` | 只在 `precheck` 查 → 拒絕發生在上傳之後 | 待寫 |
| P9 | rc 21 只用於會持續、要維護者處理的拒絕 | 其他拒絕不回 21 | SW 逐一列出各拒絕的 rc | — | 待寫 |
| P10 | Pi 3 佈局：新格式包拒絕（rc 18），舊路照舊 | SW 的 `pi3` 例；`tests/ab-card-invariants.sh` 的 `pi3` 案例保留 | — | 待寫 |

## 5. 契約（§6a，每個讀者一列）

| 列 | 介面 → 讀者 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| C1 | 外層有沒有 `BOOT.IMG` → 開機程式 | 真機 E1a–E6（已做） | — | 已做 |
| C2 | 同上 → `batman-slot` 各指令 | SW、SI、T8（`rollback`）、T11（不認識的格式） | — | 待寫 |
| C3 | root 開頭 → 核心、`batman-slot` 讀版本 | SW 規則 4、6 | — | 待寫 |
| C4 | `BATMAN-BAD` 的原因集合 → `halow-status`、boot-tidy 規則 5；第一個字不在集合 → 當成有、原因未知；外層掛不起來 → 當成有 | SW；ST | — | 待寫 |
| C5 | 外層 `CONFIG.TXT` → `bootinfo` 的 `bootcfg` | T15（`tests/405/bootinfo-405.sh`）：可開的槽 = key 8 常數；`CONFIG.TXT` 多一行 → 那個檔的雜湊；外層掛不起來 → 64 個 0 | main：rc 18（要 `distroconfig.txt`）→ FAIL（§19g） | 已寫（§19g） |
| C6 | `bootinfo` stdout → helper `parseBootinfo`（`node/update.go:83` 起；原寫 `:100-120`）：欄位不變，`bad=1` 變寬，外層掛不起來印 64 個 0，`--` 之後空 | **T15**：真的 `batman-slot` 在 12 種離線做得出的槽況下的輸出（執行中的 A；B 的 S1、S1 有 `BATMAN-VERIFIED`、S2、S4、S5、S7、S9、S10、S11、S12、S13）餵給 Go 的 `parseBootinfo`。測試定下的讀法：`bad=1` 也涵蓋 S11（映像大小不對）與 S12（`CONFIG.TXT` 不是那一行），因為這兩列都是「不能被選」；S7（root 不可用、沒有標記）是 `bad=0`，契約的列舉不含 root | main：12 種全 rc 18、Go 全拒 → 24/24 FAIL；Go 端另用手做的輸出驗過：`bootcfg=-`、`--` 之後有內容、`bad` 錯、該是 64 個 0 卻不是，各自 FAIL；目錄空 → FAIL（§19g） | 已寫（§19g） |
| C7 | `bootinfo` stdout → DV 的 `prov-p9-254.sh`、`fw-boot-254.sh`（`prov-update-254.sh` 2026-12-14 隨 v1.6 單元退役，`255-v16-retire.md`） | 各自的離線測試更新預期輸出 | — | 待寫 |
| C8 | otalog 的槽事件行 → `halow-status`：不掛載、不拿槽鎖 | ST：每一種事件行 → 印出的文字（T14）；`halow-status` 執行時沒有 mount、沒有 flock | 掛 p3 的寫法讓同時的 `batman-slot` rc 14 | 待寫 |
| C9 | `RUNDIR/eeprom-ok` → 第二階段：root 擁有、不是連結、600 秒內 | EE：缺、過期、是連結 → 第二階段拒絕（`sysupgrade -F` 也一樣） | — | 待寫 |
| C10 | rc 21 → helper 原因碼 29 → App | Go（`tests/405/reason29-405.sh` 的 H：`node/reason405_test.go`）：rc 21 對到 29，其他 rc 不變、預設仍是 21；`update.check` 遇 `precheck-node` rc 21 回 29。App 單元：29 → 那一句、不重試、不進維護模式（A，`app/rust/batman-proto/tests/swupd405.rs`，全部 `#[ignore]`） | Go：main 上 rc 21 → 21 → FAIL；突變「沒列到的 rc 都對到 29」→ 7 個 rc FAIL。App：main 走預設句 → 3 例 FAIL；突變「29 照 26 處理」「只在非狀態情境給那一句」各被抓到（§19h） | 已寫（§19h）：Go 與 App |
| C11 | 燒卡工具的輸入：`rel` 一定驗 S、bench 驗 T、沒有根的不驗並印「未驗證」；EEPROM 清單用更新包裡的；`--eeprom` 沒給或不在清單 → 拒絕 | CD | 沒簽的 `rel` 包燒得出來 | 待寫 |
| LP1 | 燒卡工具與卡片測試接上映像（`losetup -P`）後，等 udev 處理完（`udevadm settle`）再等 p1..pN 出現，才用分割區；udev 在 losetup 關閉裝置後會重讀分割表、把節點刪掉再建（`60-block.rules` 的 watch）。共用 `scripts/lib/loop-parts.sh`，`card405.sh`、`build-ab-image.sh` 舊模式、`tests/405/card-405.sh`、`card-ots-405.sh`、`lib-card.sh` 都用它 | `tests/405/loop-parts-405.sh`（LP1 150 次 attach＋mkfs.fat：attach 回傳時 udev 佇列要空、mkfs.fat 不能失敗；LP2 分割區不足 → rc 1 且不留 loop；LP3 介面） | 拿掉 settle：WSL 3/3 次 LP1 失敗（udev 在回傳時仍忙 12、12、7 次／150，`tests/405/loop-parts-405.pre-settle.txt`）；只看 mkfs.fat 的舊版 LP1 在 WSL 150 次中 7 次失敗，但在 #50 NUC VM 450 次 0 失敗（不具鑑別力，所以加了 udev 佇列這一項）；card-405.sh 在 main 上 15 次中 1 次 X1、1 次 R3 | 已寫＋通過（2026-12-26；infra 在 #50 NUC runner 發現，WSL 重現：小型重複 200 次 34 敗 → 加 settle 0 敗） |
| C12 | `BootConfigSectionsOK` 新格式只看 `coreFreqMinOK()`。測試定下的判法（給 #255 session 看過）：一個槽的 `bootcfg` 等於 key 8 常數 → 新格式，不要 `[pi4]` 段；其他槽照今天的規則（舊卡、Pi 3 不變）；`bootcfg` 64 個 0（外層掛不起來）→ 不過。只從 `bootinfo` 來，沒有新欄位、不讀新檔 | Go G3 `TestBootConfigSectionsOK405` | main 上新格式那一對 → FAIL；突變「沒有內文就算新格式」→ 64 個 0 那例 FAIL（§19f） | 已寫（§19f） |
| C13 | `SHA256SUMS` 恰好三行 → worker、`batman-slot`、`platform-ab.sh` | 見 P1 | — | 待寫 |
| C14 | `metadata` 的 `format=` 只用於訊息，不用來判定 | SW：`format=2` 而名字不對 → 照名字拒絕；`format=1` 而名字對 → 照名字通過 | — | 待寫 |
| C15 | 更新清單 key 8 常數、key 9 = `boot.img` + `boot.sig` 的大小 → `release.Decide`、`update.check` | Go G4 `TestUpdateCheckKey8_405`（目標槽回常數 → 通過；舊格式、64 個 0 → reason 5）；key 9 見 P2 | key 8 的比對今天就有：main 上通過（守住）；新格式清單沒有 key 8 常數 → 拒簽（RS） | Go 已寫（§19f）；RS 待寫 |
| C16 | `/boot/BATMAN-BYPASS` → helper、`halow-status` | 見第 9 節 | — | 待寫 |
| C17 | `vcgencmd bootloader_version` / `bootloader_config` → `batman-slot`、燒卡工具：解析第三台的實際輸出 | EE（樣本取自實驗紀錄檔首，A10） | — | 待寫 |
| C18 | `ab-layout`、`eeprom-verified` 只從 `/rom` 讀；第二階段讀 `RAMFS_COPY_DATA` 那一份；缺或格式錯 → 每個讀者拒絕 | SW（可寫層放同名檔 → 不採用）；T5 的 ssh sysupgrade（§17 #2） | 沒有 `RAMFS_COPY_DATA` 那一行 → 第二階段 rc 18 | 缺（2026-12-26 核對）：`platform-405.sh` 的 Y4 只是 lint（印 info、不計）；可寫層放同名檔、檔缺或格式錯都沒有測試；第二階段只有 T5 真機（§19j）。只讀 `/rom` 是程式結構（`batman-slot` `ab_get`），沒有斷言 |
| C19 | `fw_part` 從 `ab-layout` 取編號；`assert_fw_sane` 對不是 1、2 的值拒絕 | SW：p1 開機磁區清成 0 的卡上 `fw_part B` = 2 | 今天的版本回 1（E5b） | 待寫 |
| C20 | CI 產物與來源證明 → `release-sign.sh` | 第 8 節 | — | 待寫 |

## 6. 擁有權（§6）

| 列 | 規則 | 測試 | 狀態 |
|---|---|---|---|
| O1 | 槽外層的映像檔、`BOOT.SIG`、`BOOTNEW.SIG`、`BATMAN-BAD`、`BATMAN-VERIFIED` 只有 `batman-slot`（持槽鎖）寫 | lint：repo 裡除 `batman-slot` 與燒卡工具外沒有程式寫這些名字（`grep` 斷言，含 `scripts/`、`tests/` 以外的產品路徑） | 待寫 |
| O2 | 外層 `CONFIG.TXT` 只有燒卡工具寫 | 同上 lint；CD | 待寫 |
| O3 | `boot.img` 的唯一產生者是 `make-boot-img.sh`；其他五處只複製它的產物 | GT：五處的腳本不含組開機內容的指令（lint）；同一個 commit 跑兩次雜湊相同（可重現） | 待寫 |
| O4 | `92-batman-ramoops-fix` 從映像拿掉；`fix-ramoops-dtbo.sh` 只對舊格式的卡有效 | `tests/405/ramoops-405.sh`（不歸 SW：腳本不碰槽鎖）：R1 feed 裡沒有這個檔、沒有東西提到它；R2 外層有 `boot.img` → rc 3 拒絕、什麼都沒改（旁邊多一個 `distroconfig.txt` 也一樣）；R3 舊格式照修、可重跑 | 已寫（main 上 2/6：`ramoops-405.main-25d93625.txt`；拿掉拒絕那段的變異 5/3：`ramoops-405.mutant-no-guard.txt`） |
| O5 | `ab-selftest --destructive` 與 DV 改經 `test-invalidate`（bench rom 才有；拒絕執行中的槽、已提交的預設槽、第二階段 ramfs；遵守 EEPROM 規則） | SW 四例 | 待寫 |
| O6 | `/boot/BATMAN-BYPASS`：產品裡沒有寫入者 | BY 的 L：helper 讀它，產品程式沒有建立、搬、刪它的行 | 已寫（§19e） |
| O7 | 簽章日誌只有 `release-sign.sh` 寫、只附加 | RS | 待寫 |
| O8 | `ab-layout`、`eeprom-verified` 進 `scripts/lib/protected-set.txt`（決定預設槽的 rom 檔；-wbox 變體不得碰）——§17 #14 查出 | `tests/wbox/test-lint-wbox.sh`：兩個檔各一例「變體改它」、各一例「uci 變體新增的行提到它」 | 已寫（main 上 37/4：`tests/wbox/test-lint-wbox.o8-main-25d93625.txt`） |

## 7. 生命週期（§4）

| 列 | 路徑 | 測試 | 狀態 |
|---|---|---|---|
| L1 | 燒新卡、第一次開機 | CD；T2 真機 | 待寫（T2 等燒卡工具；48 MiB 映像已由 E11 先做） |
| L2 | 一般開機 | 真機 E1a、E2、E3（已做）；T2 在新卡上重做 | 部分已做 |
| L3 | 正常關機、重開 | E7（100 次暖開機，已做）；T3（新卡上重開，含指定開錯槽一次，看修正帶回，A5） | 部分已做 |
| L4 | 更新（新 → 新） | T4 離線；T5 真機，App 與 ssh sysupgrade 各一次 | 待寫 |
| L5 | 更新中斷電 | SI；T7 真機隨機斷電 50 次（#114 的治具；結束時逐槽「恰好一個映像檔名」、映像檔的叢集鏈與 FAT 項目不變） | 部分：SI 的 9 個 die-after 接縫（狀態、不被選、下次開機、下次寫入）；負對照 `slot-interrupt-405.main-13f5b61.txt`（46/46 FAIL）。T7（真機隨機斷電 50 次）未做 |
| L6 | 試用失敗退回、`rollback` | T5、T8 | 待寫 |
| L7 | 升級：舊格式 → 新格式（互拒，三條路） | T9：App、`batman-slot write`、ssh sysupgrade 各一 | 待寫 |
| L8 | 降版到沒有這個改動的版本 | T10 | 待寫 |
| L9 | 同一張卡新舊槽混用 → 視為不認識 | T11 | 待寫 |
| L10 | 當機、當機迴圈 | 不在本單（`CONFIG_PANIC_TIMEOUT=1` 不變；GT 檢查這個設定） | 不在本版 |
| L11 | 斷電 | T7；E4b 冷（已做） | 部分已做 |
| L12 | 開錯槽 | E7（已做）；T3 | 部分已做 |
| L13 | 試用目標或預設槽沒有 `BOOT.IMG` → 略過 | E4a、E4-A1b、E4b 暖／冷（已做） | 已做 |
| L14 | p3 不是有效的 FAT | E5a（開機程式那一側，已做）；SW（產品那一側） | 部分已做 |
| L15 | p1 讀不到 → 上鎖；暫時的由 joinwatch 解；壞了 → 「只修 p1」 | T-B4 真機；CD 的修卡案例 | 待寫 |
| L16 | 槽不能再寫 | 見 P5、P8 | 待寫 |
| L17 | 兩個槽都不可開 | E6（已做） | 已做 |
| L18 | EEPROM 不在清單上 / 讀不到 | 見 P6、P7 | 待寫 |
| L19 | helper 在寫入中途重啟；provd 重啟；`batman-slot` 卡住 | SI（孤兒 `batman-slot` 持鎖寫完或被殺 → 新 helper 遇 rc 14、60 秒後重讀）；其餘既有 | 待寫 |
| L20 | 支援的平台只有 Pi 4（bcm2711） | P10 | 待寫 |
| L21 | 發行流程：第一次建 `rel`、`wsl` 與 `rel` 的 build 號、產物過期、Actions 被停、演練根作廢、開機鑰匙換成量產鑰匙 | RS；stamp 的既有測試加一例；#534 既有；換根演練；#115 | 待寫（最後一項不在本單） |

## 8. 依賴元件在每個狀態做什麼（§8）

| 列 | 狀態 × 依賴元件 | 測試 | 狀態 |
|---|---|---|---|
| D1 | 另一槽沒有 I × 開機程式 | 已做（E4a、E4b）；T12 | 部分已做 |
| D2 | 同上 × `arm`、`rollback`、`tryboot-other` → 拒絕，App reason 22 | T8、T11 | 待寫 |
| D3 | 同上 × helper worker：`bootinfo` 四欄齊全，`update.apply` 照常開始寫入 | T15（四欄齊全：S2、S5 已寫）；`update.apply` 照常寫入：Go G2 `TestUpdateWorker405Accepts`（worker 不看目標槽的 `bad`）——兩者合起來，沒有一個測試在 `bad=1` 的目標槽上跑完整的 apply | 四欄已寫（§19g）；合起來的那一例待寫 |
| D4 | 同上 × `BootConfigSectionsOK` → `ConfigOK` 不受影響 | Go G3：另一槽停用（`bad=1`、`bootcfg` 不變）→ 仍通過 | 已寫（§19f） |
| D5 | 另一槽 I H B × `halow-status`、App：顯示不可用並說明內容完整 | ST | 待寫 |
| D6 | 另一槽 I – B / I – – × 開機程式、核心：落到它 → 核心重開 → 回預設槽 | SW + T12 | 待寫 |
| D7 | 原因碼 29 的狀態 × App 更新頁：那一句、不重試、不進維護模式 | App 單元（C10）：`r29_check_shows_it_and_does_not_retry_or_enter_maintenance`、`r29_a_new_try_checks_again_and_shows_it_again` | 已寫（§19h） |
| D8 | 同上 × App 首頁、節點頁：不變（看不到，§16 記為不在本單） | 無改動 | 不在本版（要新的讀取路徑） |
| D9 | EEPROM 不在清單上 × `batman-slot`、helper、App、燒卡工具 | EE；CD | 待寫 |
| D10 | 旁路 × helper、服務、autocommit、joinwatch | BY 的 U（converge：`Env.Bypass` 回錯 → `f5 internal`、不讀 R、不掛載）；`f5 bypass` / `f5 internal` 之後服務、autocommit、joinwatch 的做法不因原因而變（今天的測試：`tests/sl2/joinwatch-sl2-255.sh`、converge 的 `TestBootBypass`） | 已寫（§19e） |
| D11 | 另一槽不能再寫 × worker（`precheck-node` 拒絕）、`halow-status`（「B 槽的外層要修，請重燒」）、boot-tidy / 選槽（不選） | P8；ST；SI | 待寫 |
| D12 | p1 讀不到 × converge、joinwatch：`f5 internal` 是**會一直停著的狀態**（直到有人修卡）。joinwatch 在第一次檢查（`t_short` 60 秒）就判定，**只自動重開一次**（第 1 次開機）；之後每次開機寫 `NOREBOOT`、不再重開（`reboot_gap_boots` 5、`unjoined_boots_max` 3，`joinwatch:37,236-244`）。修好卡、讀到 R 而加入 mesh → 寫 `JOINED`，未加入的開機數歸 0。App 看到的是 `f5 internal`（App 的文字在 App 那一批，reason 29 一併看）。（更正：先前這列與設計 §2.8 寫「最多重開 3 次」，與 joinwatch 的程式不符，2026-12-13 照程式改） | 離線：`tests/405/jw-lasting-405.sh`（J1–J3，真的 `joinwatch run` 跑 10 次模擬開機）；真機：T-B4 | 已寫（§19e）；T-B4 待寫 |

## 9. 旁路（§2.8）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| B1 | `/boot/BATMAN-BYPASS` 存在 → `f5 bypass` | BY 的 U：`bootBypassAt`（檔案、目錄、空檔都算；別的名字不算）；converge 收到 → `f5 bypass` | 實測：main 上不能編譯（`bootBypassAt` 不存在）→ FAIL | 已寫（§19e） |
| B2 | `/boot` 不是掛載點（空目錄）→ `f5 internal`，不是「沒有旁路」 | BY 的 U（假的 mountinfo：沒掛、ext4、被 tmpfs 蓋過、只掛了子路徑或同前綴的兄弟、mountinfo 讀不到）與 R（`unshare -m` 裡真的 vfat / ext4 / 空目錄，讀真的 `/proc/self/mountinfo`） | 實測：main 上 FAIL；突變「只查目錄」→ 6 個子案例 + R FAIL | 已寫（§19e） |
| B3 | `stat` 回「不存在」以外的錯 → `f5 internal` | BY 的 U（ELOOP）與 N（EACCES，以 nobody 跑） | 實測：突變「任何錯都當沒有」→ 2 例 FAIL | 已寫（§19e） |
| B4 | 真機：p1 開機磁區清成 0 → `f5 internal`、joinwatch 最多 3 次、`halow-status` 一行；修卡後恢復、不用重新認領 | T-B4 真機（第三塊 Pi 4） | E5b（今天）：節點照常可用 | 待寫 |
| B5 | 標記內容最多讀 120 bytes、不解析；`halow-status` 與診斷包只印可列印 ASCII | BY 的 U（內容 `0`、`batman_bypass=0` 仍是旁路；10 KiB 二進位 → 留下的說明 1–120 bytes）；ST（印出） | 實測：突變「解析內容」→ FAIL | 已寫（§19e） |
| B6 | cmdline 的 `batman_bypass=1` 仍有效（保留的條件）；而 GT 讓 `rel` 的 cmdline 不可能帶它。cmdline 先看：有這個字就是旁路，`/boot` 讀不讀得到都一樣（測試定下的順序：人要的是旁路） | BY 的 U（`=0`、`x…=1`、`=1x` 都不算）；GT | main 上不能編譯 → FAIL | 已寫（§19e） |
| B7 | 非 root 建立 `/boot/BATMAN-BYPASS` → 失敗 | BY 的 P：照 preinit 的掛法（`-t vfat -o rw,noatime`）掛 vfat，nobody 建檔、建目錄、刪或清空都失敗；root 可以（正對照） | 今天就成立：main 上通過（是守住，不是新性質） | 已寫（§19e） |
| B8 | 寫入（§3.1）不碰這個檔 | SW：寫入前後 p1 的這個檔不變 | — | 待寫 |

## 10. EEPROM（§2.6）

| 列 | 設計 | 測試 | 負對照 | 狀態 |
|---|---|---|---|---|
| E1 | 只在已驗證清單上的版本、且設定集合相符時寫槽與停用槽 | EE | 今天只警告 | 待寫 |
| E2 | 讀不到 vs. 讀到不在清單 分開（rc 18 / rc 21） | EE | — | 待寫 |
| E3 | 規則 3 在讀到而不在清單上時只做 ②③ | SW + EE（X4） | — | 待寫 |
| E4 | 第一階段記 `eeprom-ok`，第二階段沿用 | EE；T5 | — | 待寫 |
| E5 | 清單只增不減（`release-sign.sh` 第 11 列）；bench rom 沒有覆寫的開關 | RS | — | 待寫 |
| E6 | 燒卡前讀那一台的 EEPROM（`--eeprom`）；工具只信操作員給的值，節點第一次寫槽時自己再讀（L7 階梯的惡意情況） | CD；SW：卡燒得出來、EEPROM 實際不在清單 → 第一次寫槽 rc 21 | — | 待寫 |
| E7 | 實驗台另外兩台的行為和第三台相同（A6） | 交接時重讀版本與 OTP；重燒成新格式時重做 E1a、E3、E4a、E4b | — | 待寫（47ee、6c89 在 #255 ⑧ 與 tag 之後） |

## 11. `boot.img` 的產生與 CI gate（§2.5）

| 列 | gate | 測試（GT，每一項一個不合格的輸入） | 狀態 |
|---|---|---|---|
| G1 | `boot.sig` 用開發公鑰驗得過；改一個位元組驗不過 | GT | 待寫 |
| G2 | `boot.img` 恰好 48 MiB；ramdisk ≤ 180 MB | GT | 待寫 |
| G3 | 允許清單；多一個檔（`cmdline.txt`、`partuuid.txt`、`pieeprom.*`、`recovery.bin`、`autoboot.txt`、`tryboot.txt`、任何其他）→ 拒絕 | GT 逐名一例（A16 因此不靠假設） | 待寫 |
| G4 | 四個必須的檔在（`kernel8.img`、`start4.elf`、`fixup4.dat`、`bcm2711-rpi-4-b.dtb`）；缺一 → 拒絕（E10 是不檢查的後果） | GT 四例 | 待寫 |
| G5 | 兩個 cmdline 逐位元組等於 `<CMDLINE_COMMON> root=PARTUUID=<GUID> batman_slot=<X>`；多 `batman_bypass=1` 或 `init=` → 拒絕 | GT | 待寫 |
| G6 | `config.txt` 有兩段條件、號碼等於 `ab-layout`（A4 的前提） | GT | 待寫 |
| G7 | `distroconfig.txt` 的 `[pi4]` 段是最終值；`CONFIG_PANIC_TIMEOUT=1` | GT | 待寫 |
| G8 | 可重現：同一個 commit 跑兩次雜湊相同；兩次至少相隔一秒（A15） | GT | 待寫 |
| G9 | `dev-boot-key.fpr` 等於 repo 裡開發鑰匙算出來的值 | CI 一步 | 待寫 |
| G10 | 開發鑰匙推上 GitHub 不被秘密掃描擋（A14） | 第一次推之前在探測分支上試 | 待寫 |
| G11 | 同一組檢查 `release-sign.sh` 在擁有者電腦上重跑 | RS 第 11 列 | 待寫 |

## 12. 發行流程（§2.7）：`release-sign.sh` 的 12 列與工作流

每一列在 RS 有一個不符的案例；**沒有該檢查的版本要能簽過**（負對照）。來源證明用實際抓下來的檔（探測分支、PR、main 各一份；A12 在 `release-build.yml` 第一次試跑時補）。

| 列 | 條件 | 不符的案例 | 狀態 |
|---|---|---|---|
| R1 | commit == 本機 main 的 HEAD；清單起點取自本機日誌，等於私有紀錄與上一份 S 的版本字串；起點是祖先 | 起點被往後挪、不是祖先、日誌不見、三者不一致 | 已寫（RS，§19k） |
| R2 | `sourceRepositoryDigest` | 別的 commit | 已寫（RS，§19k） |
| R3 | `buildConfigURI`、`sourceRepositoryRef`、`buildTrigger` 逐欄比；只給 `--repo` 不夠 | 分支上 push 觸發的那一份（實測：只給 `--repo` 會驗過） | 已寫（RS，§19k） |
| R4 | `--deny-self-hosted-runners` | 自架 runner 的樣本 | 已寫（RS，§19k） |
| R5 | `runInvocationURI` 是指定的 run 與嘗試 | 別的 run | 已寫（RS，§19k） |
| R6 | 四個檔的 sha256 對 subject | 差一個位元組 | 已寫（RS，§19k） |
| R7 | `SHA256SUMS` 恰好三個名字；燒卡工具的輸入是簽過的包 | 第四個名字 | 已寫（RS，§19k） |
| R8 | feed commit 是本機 Batman `origin/main` 的祖先 | 分支上的 commit | 已寫（RS，§19k） |
| R9 | rootfs 戳記與 R1、R8 一致；通道 `rel`；不是 bench / wbox / dirty | 各一例 | 已寫（RS，§19k） |
| R10 | 版本往前走、沒簽過 | 同版、舊版 | 已寫（RS，§19k） |
| R11 | 內容檢查重跑（G1–G8、key 8 常數、`eeprom-verified` 超集合、開機鑰匙照參數檔）；工作流的寫法（`uses:` 全 40 hex、沒有快取、沒有 `continue-on-error`、工具不從網址抓、pin 40 hex） | 各一例；同一組 lint 也在 CI 跑 | 已寫（RS，§19k） |
| R12 | YubiKey 9c 每次簽章要碰（A13） | 擁有者在場實測 | 待寫（要擁有者） |
| R13 | `release-build.yml` 只收 `refs/heads/main`、只有 `workflow_dispatch`、不還原快取、每個 action 釘 SHA；舊的 `build-release.yml` 拿掉或改名（§17 #12） | 推一個 tag → 沒有 workflow 有寫入權；在分支上觸發 → 第一步拒絕 | 部分：`release-sign-405.sh` 的 R11g（pin）、R11h（快取）、R11k（push 觸發）、R13a（main 檢查）、R14、L1–L3；firmware CI 跑 `--lint-workflows`。未測：舊 workflow 在 tag 上有寫入權（lint 不查）；firmware 沒有 `build-release.yml`、沒有 `tags:` 觸發（2026-12-26 以 grep 確認，不是測試） |
| R14 | 版本與 build 號進 git（`batman-release.env`） | stamp 的既有測試加一例 | 待寫 |
| R15 | firmware `.gitignore` 只解除兩個鑰匙檔（§17 #13） | `git check-ignore keys/lab-authorized-keys` 仍成立 | 缺（實查成立）：沒有測試；2026-12-26 `git check-ignore -v keys/lab-authorized-keys` → `.gitignore:48:/keys/*`，解除只有 `!/keys/release-root.pub`、`!/keys/release-min-serial`（`:49-50`） |
| R16 | 演練期的 K 和演練根一起作廢 | 演練期的 S 加真根的背書 → 拒絕 | 待寫 |
| R17 | 開機鑰匙：參數檔預設拒絕開發鑰匙；v2.0 只在根是演練根時允許並記 `boot-key=dev`；有量產鑰匙後 `rel` 加開發鑰匙 → 拒簽 | RS 三例 | 已寫（RS，§19k） |

## 13. 安全主張（§11）

| 列 | 主張 | 測試 | 狀態 |
|---|---|---|---|
| K1 | 第二級沒有新增強制；任何地方不得寫成「節點拒絕沒簽的開機映像」 | ST：`halow-status` 文字不出現「signed / verified boot」（T14）；文件的 lint：基準檔與 App 字串不含那幾個詞的宣稱 | 待寫 |
| K2 | 節點上的非特權行程動不了外層、root、p1、`batman-slot`、`vcgencmd` 的結果 | BY 的非 root 案例（B7）；SW：以 nobody 執行 `batman-slot` 的寫入動詞 → 拒絕 | 待寫 |
| K3 | 被攻陷的 provd、容器碰不到 `/boot` | 既有的 #255 沙盒測試涵蓋 provd 的權限；本單只確認沒有新增可寫路徑（O1 的 lint） | 待寫 |
| K4 | 更新權不等於 root（R115）：更新包寫不到 p1 的選槽檔、標記、外層 `config.txt` | SW：更新包裡多放這些名字 → 三個檢查點拒絕（P1） | 待寫 |
| K5 | 開發用的信任不得被客戶機器信任（R79） | G9；#115 的佈建工具餵開發公鑰 → 拒絕 | G9 待寫；佈建不在本單（#115） |
| K6 | 讀不懂的狀態 fail-closed（R75）：`/boot`、`ab-layout`、`eeprom-verified`、`vcgencmd` 讀不到都拒絕 | B2、C18、P6 | 待寫 |
| K7 | 擋舊版不變（R77、R71） | `tests/sl7/*` 改寫後照舊通過；X3 | 待寫 |
| K8 | `test-invalidate` 加進 R116 的表；只在 bench rom | O5 | 待寫 |
| K9 | 失敗方向：每個中斷點落在「不可開」或「可開但不會被選」 | 第 3 節全部 | 待寫 |
| K10 | 殘餘 R-a 到 R-f：擁有者已接受或知悉；R-e 要擁有者設分支保護 | 不是測試：`255-threat-model.md` §10-7 有記載（#542） | 已記載；R-e 待擁有者 |

## 14. 假設（§5）

| 列 | 假設 | 怎麼定案 | 狀態 |
|---|---|---|---|
| A1 | 48 MiB 映像、128 MiB 外層和實驗用的大小行為相同 | E11（48 MiB，已做）；128 MiB 在 T2 | 一半已做 |
| A2 | 就地覆寫不配置、不釋放 | W6 | 待寫 |
| A3 | vfat 改名在斷電下的結果 | `tests/405-a3/`（已做） | 已做 |
| A4 | 1、2 以外的號碼 → 重開 | E8（已做；前提「p2 不能被當成 ext4」由 W16 與 G6 守） | 已做 |
| A5 | 開錯槽的比例沒有變差、被修正帶回 | E7（比例，已做）；T3（帶回） | 一半已做 |
| A6 | 另外兩台和第三台相同 | E7 列 | 待寫 |
| A7 | 開機時間差不多 | E11：48 MiB 比 24 MiB 在核心之前多約 2 秒（暖開機）；T2 補新卡與冷開機 | 一半已做 |
| A8 | `/boot` 在 converge 之前已是掛載點 | T-B4 | 待寫 |
| A9 | 舊節點拒絕新更新包 | T9 | 待寫 |
| A10 | `vcgencmd` 輸出格式 | C17 | 待寫 |
| A11 | 壞的 `BOOT.IMG` 開機程式會走到另一槽 | **不成立**：E9、E10（已做）；由 S11、S15、G4 處理 | 已做 |
| A12 | 來源證明在 `workflow_dispatch`、main、共用 workflow 時的欄位 | `release-build.yml` 第一次試跑 | 待寫 |
| A13 | YubiKey 9c 每次要碰 | R12 | 待寫（要擁有者） |
| A14 | 開發鑰匙推上去不被擋 | G10 | 待寫 |
| A15 | `ts:` 用 `SOURCE_DATE_EPOCH` | G8 | 待寫 |
| A16 | 開機程式不從 `boot.img` 自行更新 EEPROM | G3 排除，不靠假設 | 由 gate 排除 |

## 15. 實作檢查清單（§17）對照

| §17 | 列 |
|---|---|
| 1 | S9、X10 |
| 2 | C18 |
| 3 | W13 |
| 4 | S11、W3 |
| 5 | S1、S12、T8、T15（C6）。2026-12-26 核對：T8 的「外層掛不起來」對 `rollback`／`arm` 未測 |
| 6 | P6 |
| 7 | L5（T7 的判準） |
| 8 | 引用改正：`slotWriteT` 在 `cmd/batman-provhelper/update.go:24`；root 大小的事前檢查在 `batman-slot:645-647`——實作 PR 照改，不另設測試 |
| 9 | S7-D2 的通過條件照 §12：沒有 `BOOT.IMG` 的槽改用 T12 的證據（`tests/sl7/` 的真機項目） |
| 10 | S13、X11 |
| 11 | W16 |
| 12 | R13 |
| 13 | R15 |
| 14 | 本表第 16 節 |
| 15 | S11 |
| 實作（§19f 找到） | worker 的「前一個 helper 的寫入還在跑」判斷看工作目錄裡的 `boot/`（`node/updwork.go:221`）；新格式的工作目錄沒有 `boot/`，這個判斷要改看別的（參考實作改看工作目錄本身）。測試：既有的 prepare 孤兒列在新格式下重跑，負對照是照舊看 `boot/` 的版本放行一個還在跑的寫入。2026-12-26 核對：`node/updwork.go:221` 已改看工作目錄本身（已實作）；負對照的變異未記錄 |

## 16. §8 列出、要逐一查的九個檔（§17 #14，2026-12-12 查）

| 檔 | 讀外層嗎 | 新格式下要改嗎 |
|---|---|---|
| ~~`scripts/node/prov-rbarm-254.sh`~~ | 只讀 p1 的 `autoboot.txt`（`:27`） | 不用；2026-12-14 退役（`255-v16-retire.md`） |
| ~~`scripts/node/prov-rbfix-254.sh`~~ | 不讀 | 不用；2026-12-14 退役 |
| `scripts/dv/slot-guard-254.sh` | 只有註解提到 `autoboot.txt` | 不用 |
| ~~`scripts/dv/fresh-254.sh`~~（2026-12-14 退役，不用改） | **列出 p1 上每個檔的雜湊**（`:51`）並逐檔比對 | **要改**：p1 的檔名集合變了（`CONFIG.TXT`、`BOOT.IMG` 或 `BOOTOFF.IMG`、`BOOT.SIG`）；預期改照新佈局，`BOOT.IMG` 的比對改成和更新包的 `boot.img` 比 |
| ~~`scripts/dv/eh13-pre-254.sh`~~（2026-12-14 退役，不用改） | 讀 p3 的 `BATMAN-BAD`（`:59,68`，新格式下照舊）；**用舊更新包格式**（`bad/boot` 目錄、`p3-payloads.sh badpayload`） | **要改**：壞包改成新格式的三個名字之外加一個（P1 的案例），`p3-payloads.sh` 的 `boot/overlays` 變形不再適用 |
| `scripts/test-dv-preflight.sh` | 不讀 | 不用 |
| `tests/prov-p1/tryboot-ack.sh` | 不讀 | 不用 |
| `tests/prov-p1/lib-host.sh` | 只看 `autoboot.txt`（`:64`） | 不用 |
| `scripts/lib/protected-set.txt` | 不是讀者；它列「決定預設槽的程式」 | 已加 `usr/share/batman/ab-layout`、`usr/share/batman/eeprom-verified`（O8） |

§8「受影響的產生者、工具、測試」其餘的檔，各在實作 PR 的檢查清單裡逐一列出改了什麼，並對到本表的列。

## 17. 這一版不測（原因）

- L10 當機迴圈：機制不變，`CONFIG_PANIC_TIMEOUT=1` 由 G7 守。
- D8 App 首頁主動顯示原因碼 29：要一條新的讀取路徑，設計 §16 記為不在本單。
- K5 的佈建工具、第三級、`BOOT_WATCHDOG_*`、量產鑰匙：#115、#514。
- 壞的 `BOOT.IMG` 在**預設槽**（沒有 tryboot）：S15 說明產品路徑走不到；在真機上做要把卡拿到電腦上才能復原，不做。
- dm-verity、程式用分割區名稱：設計 §16。

## 18. 下一步

1. 依本表寫測試（SW、SI、EE、CD、GT、BY、ST、Go），每個在今天的 main 上跑一次，把「負對照」欄改成實際結果。
2. 改 #255 session 的檔（`node/update.go`、`node/updwork.go`、`cmd/batman-provhelper/*`、App）的測試先給它看介面。
3. 測試都紅了之後才寫產品程式（firmware 的 `make-boot-img.sh` 與 gate；Batman 的 `batman-slot`、`platform-ab.sh`、燒卡工具、`halow-status`；發行工具在第二個實作 PR）。
4. 成果三的改動在 #255 ⑧ 與 `batman-v2.0-2` tag 之前只有純 CI、純文件進 main：測試與程式的 PR 先開著、不合併，或等 tag。

## 19. 負對照實測：`tests/405/slot-write-405.sh` 在今天的 main 上（2026-12-12）

測試：`tests/405/slot-write-405.sh`（45 例）與手工 FAT 狀態的工具 `tests/405/fatedit.py`。產品程式是 main `13f5b61` 的 `batman-slot`（本分支沒有改 `feed/`）。在 WSL（Ubuntu，root、loop 裝置）跑，helper 用 Go 1.26.4 從同一棵樹建。原始輸出：`tests/405/slot-write-405.main-13f5b61.txt`。

**結果：`cases=45 fails=38`。**

| 類 | 列 | main 上 | 說明 |
|---|---|---|---|
| 新格式的行為 | C19、S1（bootinfo、arm）、S2、S9、S11、S12、S13（bootinfo）、X5、W6、S9/S11/S10/P5（寫入）、P7、P8、P6（兩例）、S5、S6、S7、S8、X3、X4（兩例）、S9/X10、選槽四例、O5 四例、P1 的 `oldfmt` | **FAIL**（38 例） | 負對照成立：今天的程式不認得新格式、沒有 rc 21、沒有 EEPROM 清單、停用改的是 cmdline、沒有 `test-invalidate`、`fw-part` 照數 FAT（E5b 那個錯的 1） |
| 拒絕類 | P1 `fourth`、P2 `small`、`bigsig`、P4 | PASS（4 例） | **在 main 上不能當負對照**：今天的程式也拒絕，但原因是沒有 `boot/` 目錄（rc 13）。實作後改用突變：拿掉那一條檢查 → 要 FAIL，結果記在實作 PR |
| 既有行為的保護 | S13/X11（boot-tidy 遇到掛不起來的外層不動作）、S1 `rollback` 到可開的 B、S15（試用中拒絕寫入，rc 10） | PASS（3 例） | 本來就該通過；新程式也要照樣通過 |

第一次在 main 上跑時另有兩例通過（W6、「寫入不設旗標」），檢查後是**假通過**：寫入失敗了，所以「叢集沒變」「旗標是 0」本來就成立。已改成先要求寫入 rc 0，第二次跑兩例都 FAIL（上表已是第二次的數字）。

還沒寫的：SI（每個中斷點的故障注入）、EE 的其餘、CD、GT、BY、ST、Go 與 App 的單元、RS、真機的各項。

### 19a. 第二批：`tests/405/slot-interrupt-405.sh`（2026-12-12）

§9 中斷表的每一列（W1–W16、X6、X12、K9）。共用的建卡與沙盒抽成 `tests/405/lib-card.sh`（`slot-write-405.sh` 改成引用它，重跑仍是 `cases=45 fails=38`）。中斷用兩種方式做：
- **故障注入點**：`BATMAN_FAULT_INJECT=die-after-<步驟>`，步驟名 `disarm`、`rename-off`、`clear-head`、`write-bad`、`write-root`、`overwrite`、`rename-sig`、`rename-on`、`del-bad`（這個測試定下的介面，實作照這些名字加注入點；既有的 `corrupt-after-write`、`write-hang` 照用）。每一列都先確認注入點真的觸發（stderr 有 `FAULT INJECTED`），沒觸發就算 FAIL。
- **手工外層**（`fatedit.py`）：A3 的改名結果。

每一列斷言：中斷後的 I/H/B、這個槽不會被選（`bootinfo` 的 `bad=1` 加 `rollback` 拒絕）、下一次開機 boot-tidy 做什麼、下一次寫入從頭做完。另有 W7（讀回不符）、W9（第 8 步之後 B 還在的 I H B）、W10（沒有 VERIFIED → `arm` 拒絕）、W12（EEPROM 不在清單時停用只做 ②③，② 之後中斷 → 規則 4）、W13（`stage-root` → 串流 → `apply` 不清掉 root）、W14（KILL 之後槽鎖釋放、下一次寫入做完）、W16（清 64 KiB 之後 ext4 也掛不起來）。

**main `13f5b61` 上：`cases=46 fails=46`**（原始輸出 `tests/405/slot-interrupt-405.main-13f5b61.txt`）。第一次跑有 9 例假通過：寫入在 main 上一開始就失敗，所以「下次開機沒動它」「`arm` 拒絕」「鎖沒被佔」都成立。改成先要求前提成立（注入點觸發、狀態對、寫入 rc 0、真的卡在注入點），第三次跑 46 例全 FAIL。

### 19b. 第三批：`tests/405/status-405.sh`（2026-12-12）

`halow-status` 看得到什麼（C8、D5、D11、B5、K1、T14）。和 `tests/sl2/halow-status-posture-255.sh` 一樣在 busybox ash 下跑、不用 root。這個測試定下 `batman-slot` 寫進飛行紀錄的五種槽事件行（`SLOT DISABLED`、`DISABLE-FINISHED`、`WRITE-CUT`、`OUTER-UNWRITABLE`、`EEPROM-UNVERIFIED`）與 SLOTS 那一行要說的話（檔頭有格式）。

**main `13f5b61` 上：`cases=18 fails=12`。** 6 個通過都是「不該做的事沒做」：不掛載、不拿鎖、不呼叫 `batman-slot`（C8，2 例），以及文字和 JSON 都不宣稱 signed / verified / secure boot（K1，4 例）。這類在 main 上本來就會過，所以另做**突變對照**：在 SLOTS 那一段插入一次 `mount`、一次 `flock`，並讓文字帶「verified boot」→ **`cases=18 fails=18`**，6 例都抓到。
- 第一版 C8 只在 busybox ash 下跑，突變版的 `mount` 沒被記到：busybox ash 會先用自己內建的 `mount`，不經 PATH 上的替身。已改成 C8 另用 dash 跑一次，突變版的 `mount` 就記到了。
- K1 第一版用了錯的參數（`--json`；正確是 `json`），JSON 是空的也算過。已改成 JSON 沒有內容就 FAIL。

原始輸出（main 與突變版）：`tests/405/status-405.main-13f5b61-and-mutant.txt`。

### 19d. 第五批：`boot.img` 的 gate（firmware，2026-12-12）

`scripts/test-check-boot-img-405.sh`（firmware 草稿 PR winson3QQ/firmware#48），31 例，涵蓋 G1–G8：簽章、48 MiB、允許清單、四個必須的檔、cmdline 逐位元組、兩段 `[boot_partition=N]`、`CONFIG_PANIC_TIMEOUT=1`、rc 2，以及 `make-boot-img.sh` 可重現。

它定下兩支腳本的指令列、`boot.sig` 的版面，還有 `ab-layout` 多一個鍵 `cmdline_common`：gate 和產生者從同一個地方讀共用的核心參數，`tests/405/lib-card.sh` 的 `ab-layout` 也同步加上。

**firmware main `30c5aec` 上：`0 passed, 31 failed`。** ⚠️ 這個負對照比較弱：每一例失敗的原因都是兩支腳本還不存在。每一例會不會「因為它自己那一項」失敗，要等 gate 寫好、合格的映像先通過之後才看得出來。rc 2 那一例只在合格映像通過時才算數，所以腳本不存在時它也過不了。

### 19e. 第六批：旁路（`tests/405/bypass-405.sh`）與 joinwatch 在 `f5 internal` 停著時（`tests/405/jw-lasting-405.sh`），2026-12-13

介面先給 #255 session 看過（它的回覆：不反對寫測試；兩件事帶到實作 PR：一是 D12 這種會停著的狀態要有一列、一個驅動 joinwatch 過了重開上限的測試——已寫，即 `jw-lasting-405.sh`；二是它在 App 那邊，不碰 Go 檔）。定下的介面：
- helper：`bootBypassAt(cmdline, mountinfo, boot string) (on bool, note string, err error)`；`bootBypass()` 用真的路徑包它，取代 `cmdlineBypass()`。
- converge：`Env.Bypass` 由 `func() bool` 改成 `func() (bool, error)`；有錯 → `f5 internal`，不掛 p5、不跑第一階段、刪掉 RUNDIR 的工作副本。沒有新的判定原因、沒有新檔。兩個呼叫處（S11 的 `converge.go:249`、`s89.go:112`）一起改；未加 tag 的 `TestBootBypass` 隨程式改成新簽名。
- 兩個 Go 測試檔用 `//go:build test405`，平常的 CI 不受影響；只由 `bypass-405.sh` 跑。
- 查過：Batman 與 firmware 的 main 上讀 `batman_bypass` 的只有 `cmdlineBypass`；它的註解提到的 96 與 `batman-config-save` 已在 SL-3 S7 拿掉（註解過時，實作 PR 一起改）。

**main `946e784` 的產品碼上：`405-BYPASS cases=10 fails=7`。** 失敗的是 U（3 例）、N、R、L（2 例）：Go 檔不能編譯（`bootBypassAt` 不存在、`Env.Bypass` 型別不對），L 找不到讀者。通過的 3 例是 B7（今天就成立）。⚠️ 和 firmware 那批一樣，「不能編譯」是弱的負對照，所以另外在 scratch 寫了一份參考實作（不進 PR）與 7 個突變，驗證每個案例會因為它自己那一項失敗：

| 版本 | 結果 | 抓到它的案例 |
|---|---|---|
| 參考實作 | `cases=10 fails=0` | — |
| 只查目錄、不看 mountinfo | fails=2 | U 的 6 個 B2 子案例、R |
| `stat` 任何錯都當「沒有」 | fails=2 | U 的 B3 ELOOP、N（EACCES） |
| 掛載點用前綴比 | fails=1 | U 的子路徑與同前綴兄弟 |
| mountinfo 取第一筆（不是最後一筆） | fails=1 | U 的「被 tmpfs 蓋過」 |
| 解析標記內容 | fails=1 | U 的 B5 兩例 |
| 讀完就刪標記 | fails=1 | R（⚠️ L 沒抓到：刪的那行用變數，沒有字面的檔名；L 只是補充，不是這一項的證明） |
| converge 把錯當成「沒有旁路」 | fails=1 | converge 的 2 個錯誤子案例 |

joinwatch：**main `946e784` 的 joinwatch 上 `405-JW cases=6 fails=0`**（今天就成立，是守住）；突變「拿掉兩個上限」→ `fails=2`（10 次開機重開 10 次）。

原始輸出：`tests/405/bypass-405.main-946e784.txt`、`tests/405/jw-lasting-405.main-946e784.txt`。

### 19f. 第七批：Go 單元（`node/update405_test.go`，由 `tests/405/go-units-405.sh` 跑），2026-12-13

介面先給 #255 session 看過（回覆：不反對；它這段時間不改 `node/`，開著的 PR #552 只動 App）。G1 `parseSums` 的新格式、G2 worker 走過新格式的包、G3 `BootConfigSectionsOK` 的判法、G4 `update.check` 的 key 8。用 `//go:build test405`，平常的 CI 不受影響。拒絕類的案例都綁在「合格的輸入同一輪通過」上，否則整個測試 FAIL，避免 main 拒絕所有新東西而假通過。

**main `946e784` 的 `node/` 上：`405-GO cases=5 fails=4`。** G1–G3 的失敗原因都是合格的新格式輸入被拒（前提不成立），G4 通過（key 8 的比對今天就有，是守住）。scratch 的參考實作（不進 PR）5/5 通過；5 個突變各自被抓到：

| 突變 | 抓到它的案例 |
|---|---|
| `parseSums` 容許多的名字 | G1「舊名字加在新的旁邊」「第四個名字」 |
| 不查 `boot.img` 的大小 | G2 48 MiB −1、+1 |
| `boot.sig` 上限 8192 | G2 4097 bytes |
| 不查 key 9 | G2 key 9 少一個 byte |
| 「`--` 後面沒有內容」就當新格式 | G3 64 個 0、舊 `bootcfg` 沒有內文 |

寫參考實作時，G2 先抓到參考實作還建了工作目錄裡的 `boot/`（介面說不建）——由此找到一個實作細節：`node/updwork.go:221` 的孤兒判斷看 `boot/`，新格式要改。已加進第 15 節。

原始輸出：`tests/405/go-units-405.main-946e784.txt`。

### 19g. 第八批：T15，真的 `bootinfo` 輸出給 Go 的解析（`tests/405/bootinfo-405.sh` + `node/bootinfo405_test.go`），2026-12-13

`lib-card.sh` 做出新格式的卡，真的 `batman-slot bootinfo` 在 12 種槽況下各跑一次，把 stdout 和預期存進一個目錄，再由加了 `test405` 標籤的 Go 測試逐一餵給 `parseBootinfo`。Shell 端查 rc 0、`--` 之後沒有東西；Go 端查解析得過、`bad`、`bootcfg`、`verified` 對、`Distroconfig` 是空的。Go 檔在 `node/`（#255 的目錄），上一批的訊息裡先講過會有這一個檔。

**main `946e784` 上：`405-BOOTINFO cases=24 fails=24`。** 12 種槽況都是 rc 18（`slot B has no distroconfig.txt`；S13 是外層掛不起來），Go 端 12 例都解析不過。

這個負對照只證明「今天的 `bootinfo` 不符新契約」。Go 端的檢查另外用手做的輸出驗過（scratch，不進 PR）：正確的三個輸出都通過；`bootcfg=-`、`--` 之後有 `[pi4]`、`bad` 印錯、外層掛不起來卻沒印 64 個 0，各自只讓對應的那一例 FAIL；目錄是空的 → FAIL。⚠️ `batman-slot` 那一端還沒有參考實作，所以「每一個槽況會不會因為它自己那一項 FAIL」要等 `batman-slot` 寫好才看得到。

❓ 第一次跑在建卡那一步失敗（`/dev/loop0p1 missing`，`partprobe` 之後分割區節點沒出現），重跑一次就正常，之後沒有再出現。原因沒有查到，沒有歸因。

原始輸出：`tests/405/bootinfo-405.main-946e784.txt`。

### 19h. 第九批：原因碼 29（`tests/405/reason29-405.sh`），2026-12-13

介面先給 #255 session 看過（回覆：不反對；`node/` 用標籤，App 的新測試檔全部 `#[ignore]`；實作 PR 要把新句子像其他原因碼的句子一樣釘在測試裡）。

**helper 端，main `946e784` 上：** `TestSlotReason405`、`TestUpdateCheckReason29_405` 都 FAIL，原因都只是 rc 21 → 21（不是 29）；表中其他 15 個 rc 的對應都照舊，是守住。scratch 的參考實作（`case 21: return 29`）兩個都過；突變「沒列到的 rc 都對到 29」在 rc 17、18、1、22、124、127、−1 與 `precheck-node` rc 18 都被抓到。

**App 端（擁有者 2026-12-13 同意下載：WSL 以 rustup 裝 stable Rust 1.100.1，只裝在 WSL 的 root 下；CI 用 1.99.1）：** `tests/swupd405.rs` 全部 `#[ignore]`，由 runner 以 `--include-ignored` 跑。main 上 3 例 FAIL（畫面是通用句「更新沒有成功…」），退回通用句那一例通過（守住）。scratch 參考實作（`29 => 那一句`，一行）4/4；突變「29 照 26 處理（進維護模式）」→ 2 例 FAIL，「只在非狀態情境給那一句」→ 1 例 FAIL。照 CI 的跑法（不加 `--ignored`），一般與 `dev-trust` 兩種都是 1 過、3 個 ignored，不會讓 app-tests 變紅。

**main `946e784` 上合計：`405-REASON29 cases=6 fails=5`。**

原始輸出：`tests/405/reason29-405.main-946e784.txt`（含兩端的參考實作與突變）。

### 19i. 實作（2026-12-13）：全部轉綠，與過程中改正的測試

實作照依賴順序做完：firmware 的 `make-boot-img.sh`、`sign-boot-img.sh`、`check-boot-img-405.sh`（firmware#48）；helper 與 App（旁路、新包格式、`BootConfigSectionsOK`、原因碼 29）；`batman-slot` 的新格式（Pi 4；Pi 3 照舊）；燒卡工具（`build-ab-image.sh` 的 `PAYLOAD` 與 `REPAIR_P1` 模式，S 由新的 `cmd/batman-relverify` 用節點同一份 `release.Verify` 驗）；`halow-status`；`build-ab-payload.sh` 與 `platform-ab.sh` 第一階段；`build-gpt-ab-card.sh` 的新格式分支。

WSL（root）上：SW 45/45、SI 46/46、T15 24/24、ST 18/18、CD 25/25、BY 10/10、JW 6/6、GO 5/5、原因碼 29 6/6、`platform-405.sh` 9/9（main 上 8 FAIL）、firmware gate 31/31；既有的 `stage-root` 24/24、`slot-floor` 69/69（搬到新格式卡）、`ab-card` Pi 4 40/40 與 Pi 3 67/67、s5 各項、`tryboot-ack`、`wbox-gate`、`ota-gate`、`halow-status` 各項全過。CI 新增 `signed-boot-405` job。

過程中改正的測試（每一項都有證據）：
- SW 的 S12：標題寫 `bad=0` 卻沒有檢查這一欄；改成檢查 `bad=1`，與 T15 一致（「不能被選」）。
- SW 的 S9/X10：比整個 FAT 區的雜湊，但 ③ 寫 `BATMAN-BAD` 必然配置一個叢集；改比兩個映像的目錄項（第一個叢集與大小）。原本要抓的「不加條件的改名」照樣被抓到。
- 故障注入 `corrupt-after-write`：改第 4096 個位元組，而測試的 rootfs 恰好 4096 bytes（實測），在比對範圍之外；新格式路徑改成 rootfs 的中間。
- `card-405.sh` 不卸 loop 裝置（`att` 在 `$(...)` 裡）；改正並卸掉留下的兩個。
- `card-405.sh` 多傳 `RELVERIFY`（工具在 `env -i` 下沒有 go 可建驗證器）。
- `slot-floor-255.sh`：「root 全零 → 不動」改成 #405 §3.2 規則 4 的「標 `root-unusable`」（設計 §12 明列的例外）。
- firmware 測試：G8 沿用了 G7 改壞的 kconfig。

`ab-card` 的歸因：接在 #405 的測試之後在同一台主機上跑，Pi 4 與 Pi 3 各 4 例 FAIL（p6 被判成「卡回報 I/O 錯誤」）。`p6.sh` 的 `_p6_ioerr` 讀 `dmesg` 裡該裝置的 I/O 錯誤；#405 的測試故意弄壞 loop0 的外層，核心記下 `I/O error, dev loop0`（實測 3 行）。翻轉：只讓一個空的 loop 佔住 loop0，其他不變 → 36/4 變成 40/0。CI 每個 job 是新機器，所以 #405 的測試放在自己的 job。

還沒做：`release-sign.sh` 與 RS（第二個實作 PR）；`make-boot-img.sh` 接進映像建置與開發鑰匙、`dev-boot-key.fpr`；`ab-card-invariants.sh` 對 `build-gpt-ab-card.sh` 新分支的檢查；真機 T2、T3、T5、T7、T12、T-B4。Pi 3 節點因為 helper 只認新格式，經 App 更新一律被拒（原因碼 11），ssh sysupgrade 照舊——擁有者 2026-12-13 接受，已補記在設計 §2.3。

**審查（2026-12-13）**：程式碼審查（high）7 項，修 6 項（`b8b58bd`：燒卡工具不再掛載未驗證的 squashfs、自帶 root 的非 rel／bench 映像拒絕、修卡時分割區掛著就拒絕、舊模式拒絕 #405 的 Pi 4 映像、`root_head` 的契約、Y4 改為不計分），回歸測試 `card-405.sh` R1–R4（修正前的 `84e3a85` 上四項都 FAIL）；第 7 項（Pi 3 的 App 更新）擁有者接受。安全審查沒有信心度 ≥ 8 的發現。CI 在 `84e3a85` 抓到三項（`fsize` 的 redirect、`eeprom-ok` 不在執行目錄路徑表、`ab-card` 缺 `mtools`），`6a0248f` 修正。

## §19j 真機結果：第三塊 Pi 4（2026-12-14）

建置：`2.0.2-wsl.19+355414a.fwe5c6622.bench.dirty`（bench 建置，feed 釘 `355414a`，`check-pvs-shim.sh` 用 firmware#48 `b3e5c79` 的允許清單）。卡：`build-ab-image.sh` 新格式，原始映像 sha256 `ccb84bc9…`；`boot.img` sha256 `64a55f5e…`（gate `check-boot-img-405.sh` 通過，366 個檔）；更新包 sums `6734f799…`。舊卡先整張備份（sha256 `6deabbd5…`，解壓重算過）。開發開機鑰匙是實驗用的那把（第二級，節點不驗章）。

燒卡時 gate 擋下真實開機分割區的 `COPYING.linux`、`LICENCE.broadcom`：兩個授權文字檔加進允許清單（firmware#48 `d217881`，gate 33/33；負對照是那一次真實建置）。

| 測項 | 做法 | 結果 | 證據（節點日誌） |
|---|---|---|---|
| T2 A 槽 | 燒卡後第一次開機 | 通過 | `BOOT slot=A … dt_tryboot=0 dt_partition=1 dt_bootmode=1`，`up=21`；`/boot` 只有 `BOOT.IMG` 等外層檔，沒有散檔；`bootinfo` 兩槽 `bootcfg=c4318a93…` = sha256(`boot_ramdisk=1\n`) |
| T2 B 槽 | vcmailbox 設一次性 tryboot 後重開 | 通過 | `BOOT slot=B … dt_tryboot=1 dt_partition=2`，`up=20`，root p4；autocommit `up=119` commit B（`[all]=2`）；再普通重開 → `partition=2 tryboot=0` |
| T3 | 一次 `fault.fw-override-once`（產品的測試接縫）+ 10 次普通重開 | 通過 | `FW-OVERRIDE … correcting restart to p2 (attempt 1)` → 下一次 `p_req=2 dt_partition=2`；10/10 落在預設槽 B（`T3 RESULT default_slot=10 other=0`） |
| T12 | `test-invalidate A`（`BOOTOFF.IMG`、`BATMAN-BAD`、root 開頭清 0）後設 tryboot 指向 A 重開 | 通過 | 下一次開機 `tryboot=00000001 partition=00000002`、cmdline `batman_slot=B`、root p4：開機程式略過沒有 `BOOT.IMG` 的槽 |
| T5 ssh sysupgrade（含 W13） | 在停用中的 A 上 `sysupgrade -n`（bench rom 的 `allow-no-maint`，I8） | 通過 | `APPLY-BEGIN target=A … streamed=yes` → `VERIFY slot=A result=ok` → `ARM target=A`；開進 A 的 trial（`partition=1 tryboot=1`）；`BATMAN-VERIFIED` = `6734f799… <boot_id>`；autocommit `up=118` commit A（`[all]=1`） |

範圍與限制：
- T3 的強制修正是從**正確的**槽（p2 → p2）走明確分割區重開，驗到的是「修正重開」那條路在新格式上可用；真的落錯槽（`p_req ≥ 32`）這 10 + 100（E7）次都沒有出現。
- T5 只做了 ssh sysupgrade。App 那一條需要已認領的節點與手機進維護模式，還沒做。W13 的負對照（不冪等的版本在這條路 FAIL）沒有在真機上跑，離線的 SI 有。
- T12 只做了「沒有 `BOOT.IMG`」的槽；`I – B`（S8／D6，核心重開回預設槽）沒有在真機上做。
- 沒做：T5 的 App 路徑、T-B4（p1 開機磁區清 0，需要拔卡用燒卡工具「只修 p1」）、T7（#114 的治具）。

## §19k `release-sign.sh` 與 RS（2026-12-14，#405 第二個實作 PR）

`scripts/release-sign.sh` → `scripts/lib/release_sign.py`；參數檔 `scripts/release-sign.params`（預設不列任何開機鑰匙 = 全部拒簽）；測試 `tests/405/release-sign-405.sh`（RS），夾具 `tests/405/rs_fixture.py`，假 `gh` `tests/405/rs-fake-gh.py`（模板是探測分支抓下來的真實來源證明 `tests/405/fixtures/att-probe-branch-push.json`，run 48946606207）。

RS：**66 passed, 0 failed**（WSL；2026-12-14 第二版：加 R11l、R13a、R13b、R14、L1–L3）。每個拒簽案例都跑負對照：同一次執行只把那一列的拒絕吞掉（該檢查照跑、狀態照存），結果要嘛簽出來，要嘛被後面的另一列擋下（RS 的輸出標「reaches Rn」：R1a→R2、R9a／R9c→R11、R17b→R12）。

和設計文字不同的地方（擁有者要知道）：
1. **來源證明是五個檔，不是四個**：多了 `kernel.config`。§2.5 的 gate 第 G7 條（`CONFIG_PANIC_TIMEOUT=1`）要核心設定，而核心沒有 `CONFIG_IKCONFIG`（`target/linux/generic/config-6.6:2594`），不從 CI 拿就無法在擁有者電腦重跑。`release-build.yml`（firmware 那一輪）要對五個檔各做一次。
2. **第 1 列的確認**是讀標準輸入的一行 `sign <版本>`，不是 TTY 提示。
3. **`--signer test`** 只在映像信任的根是公開測試根 T 時才肯簽（否則 R12 拒絕）；`--signer piv`（YubiKey 9c，`yubico-piv-tool`）**還沒在真的 YubiKey 上跑過**（R12／A13 要擁有者在場）。
4. 簽章紀錄：私有 repo（`winson3QQ/Batman-P`，擁有者 2026-12-14 確認）clone 裡的 `sign-records.jsonl` 與 `releases/<版本>/`（manifest、eeprom 清單、根、紀錄、五份來源證明）；先寫私有紀錄、最後才寫本機日誌，中途斷掉 → 兩者不一致 → 下一次 R1 拒簽，要擁有者手動對齊。工具不推送，推送是擁有者的事。

假 `gh` 不擋而真服務會擋的：Sigstore 簽章與憑證鏈、透明日誌時間戳；`--source-digest` 等旗標的過濾（假的一律不過濾，是最壞情況）；`--repo` 的查詢。RS 驗的是工具自己逐欄比對（G6 確認每次呼叫都帶齊旗標）。

順帶修正：`tests/tools/peer/signrel.py` 對新格式的包把 key 9 簽成 0、沒有 key 8（節點會在 `boot.img` 拒絕：boot members exceed the signed total）；給 45d7 App 測試的 manifest 已重簽（`bfb080d4…`）。

不在這個 PR：R12（擁有者在場測 YubiKey）、R13–R15（firmware 的 `release-build.yml`、`batman-release.env`、`.gitignore`，下一輪）、R16（演練期的 K 與演練根一起作廢）、真 `gh` 對發行 run 的來源證明（A12，`release-build.yml` 第一次試跑時）。CI 用的 firmware gate 釘在 firmware#48 的 `d217881`，firmware#48 合併後要改釘 main。

**第二版（同日）**：工作流檢查抽成 `lint_workflows`，release-sign 第 11 列與 firmware CI（`release_sign.py --lint-workflows <樹>`）共用一份。規則：`release-build.yml` 只有 `workflow_dispatch`、沒有輸入、檢查 `refs/heads/main`、以 `release: true` 呼叫建置；發行路徑上每個 `uses:` 釘 40 hex；快取步驟只在帶 `if: ${{ !inputs.checks_only && !inputs.release }}` 時允許；沒有 `continue-on-error`；註解不算、apt 的 `wget` 套件名不算，`curl`／`wget` 當指令才算。負對照：firmware main 1 項（沒有 `release-build.yml`）；main 加上新的 `release-build.yml` 8 項（6 個沒釘的 action、快取、curl）；firmware#49 分支加新 `release-build.yml` 7 項；新分支 0 項。`scripts/dev-boot-key.fpr`（開發鑰匙的禁用名單）加在這個 PR。


## §19l 真機補做：I – B 落槽與 W13 的負對照（第三塊 Pi 4，2026-12-14）

| 測項 | 做法 | 結果 | 證據 |
|---|---|---|---|
| T12（I – B，S8／D6） | B 槽：root 開頭 64 KiB 清 0、外層寫 `BATMAN-BAD`、**不改檔名**（照 `invalidate_405` 的 kernel-only），設 tryboot 指向 B 重開 | 通過 | pstore 存下的 B 核心 dmesg：cmdline `root=PARTUUID=…0004 batman_slot=B`，`Kernel panic - not syncing: VFS: Unable to mount root fs on unknown-block(179,4)`；`panic=10` 後重開，回到 A（`partition=1 tryboot=0`），開機紀錄 `prev=PANIC (1 pstore record(s))`；從下 reboot 到 ssh 回來 64 秒（平常約 45 秒） |
| W13 負對照 | overlay 上放一份 `begin_write_405` 改成每次都停用的 `batman-slot`（只改一行），跑 ssh sysupgrade 寫 B | 如預期失敗 | `S2 STAGE-ROOT rc=0` → `APPLY-BEGIN … streamed=yes` → `VERIFY slot=B result=rootfs` → `DIE cmd=apply rc=13 … slot stays off, tryboot NOT armed, default slot untouched`；節點回到 A |
| W13 正式版（再一次） | 放回 rom 的 `batman-slot`（`cmp` 相同）後再跑一次，從 I – B 狀態寫 B | 通過 | 寫入、開進 B 的 trial、autocommit `up=121` commit B（`[all]=2`） |

說明：
- I – B 的 `BATMAN-BAD` 原因是手寫的 bench 文字，不是 `below-floor`，所以規則 5 不補 ①，B 在下一次更新前一直是 I – B。這符合設計：只有 `below-floor` 會補 ①。
- 測完 A 的 overlay 上的 `batman-slot` 與 rom 相同（`cmp`）。板子現在的預設槽是 B，兩槽都是 wsl.19。

## §19m `build-gpt-ab-card.sh` 新格式分支的卡片不變式（T1 的一部分，2026-12-14）

`tests/405/gpt-card-405.sh`（root，loop 卡；CI `signed-boot-405`）：**4 passed, 0 failed**（WSL）。
- N1–N6：分割區起點 4 132 1668 1796 3504 4016 MiB、兩個外層各 `boot_mib`；p2／p4 的 PARTUUID 是 `ab-layout` 的 guid_a／guid_b；外層 FAT16、4 KiB 叢集；`CONFIG.TXT` 逐位元組是 `boot_ramdisk=1\n`；`BOOT.IMG`／`BOOT.SIG` 是給的那兩個；沒有散檔；p1 的 `autoboot.txt` 號碼等於 `fw_a`／`fw_b`、p3 沒有；兩個 root 是同一份 squashfs。
- N7：`boot.img` 不是 `img_bytes`、帶 `ab-layout` 的 rootfs 卻沒有 `boot.img` → 在動卡之前拒絕（哨兵分割區還在）。
- 負對照：同一棵來源樹做成散檔卡，同一組斷言 16 條失敗（包含 N3 叢集、N4 `CONFIG.TXT`）。
N7 的兩個拒絕在 #547 就已存在，這裡沒有對它們做「拿掉就通過」的負對照。

