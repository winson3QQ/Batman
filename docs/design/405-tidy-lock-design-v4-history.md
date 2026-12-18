# #405 開機整理一次拿鎖做完 — 設計 v4

狀態：草稿，第 4 輪審查（2026-12-18）。上層：#405 清單「boot-tidy 幾乎每次開機都沒做到」；設計 `405-signed-boot-design-v3.md`（2026-12-12 凍結）的 L4 與 §3.2；`255-sl7-slots.md` §4.1、§4.2。前三版：`405-tidy-lock-design-v1-history.md`、`-v2-history.md`、`-v3-history.md`。審查紀錄見 §18。

**擁有者 2026-12-18 的決定（第 3 輪觸發停止規則之後）**：用「一次拿鎖做完」的結構。開機整理和求救（試另一槽）在同一次拿鎖裡完成，中間不放鎖。另外兩個選項沒有採用：「兩個指令各自等久」，以及「helper 延後第一次讀取」。

## 1. 問題（真機重現，當場看到拿鎖的人）

45d7，firmware main `dbfc0dc3`（建置 27），A 槽已提交。原始紀錄在 `405-tidy-lock-evidence/`。

**開機中當場紀錄（`tr0.txt`、`tr0b.txt`）**：bench 用的暫時 init 腳本（`S10`，`nice 19`，`w14.sh`）在開機頭 60 秒持續讀 `/proc/locks`，持有者一換就記一行，並列出開著鎖檔的程序。做完已移除，`/etc/rc.d` 無殘留。連續 5 次開機，boot-tidy 5 次都 rc 14：

| 開機 | 第一個持有者 | 空檔（秒） | 第二個持有者 | boot-tidy 放棄（秒） |
|---|---|---|---|---|
| 5d273dd7 | 23.80–25.66 | 0.10 | 25.76–29.01 | 28 |
| 26554657 | 23.94–25.84 | 0.05 | 25.89–28.39 | 27 |
| 63f44266 | 23.82–25.64 | 0.07 | 25.71–30.51 | 28 |
| c154d48b | 23.82–25.90 `bootinfo A` | 0.84 | 26.74–29.04 `bootinfo B` | 28 |
| 26dd8101 | 23.75–25.67 `bootinfo A` | 0.86 | 26.53–28.76 `bootinfo B` | 28 |

前三次只記到 `/proc/locks` 的 pid。那是 busybox `flock` 的子程序，記錄時已經結束，讀不到命令列。`c154d48b` 第 25.90 秒：鎖是空的，`batman-slot boot-tidy`（正在 `sleep 1`）和 `batman-slot bootinfo B` 都開著鎖檔，結果 `bootinfo B` 先拿到。也就是說，每秒試一次的輪詢不排隊，先來的會被後來的插隊。

**較早的紀錄**：手動重開 4 次，3 次記到 rc 14。第 4 次的 logread 被我的 ssh 輪詢洗掉，結果不明。`ota-trace.log` 裡 `cmd=boot-tidy rc=14` 有 100 行，但分母不能用 `BOOT` 行數：試用開機、跳過、舊映像都不跑 boot-tidy；成功時多數規則不寫 trace。所以比例以上面的 5/5 為準。

**擋住它的只有鎖（`tr1-neg-1.txt`）**：A 槽 p1 放 `BATMAN-TRYOTHER` 後重開，boot-tidy rc 14、標記留著。開機後手動跑 `batman-slot boot-tidy`，rc 0，trace 記 `SLOT TRYOTHER-CLEARED why=verdict valid`。

**空閒時的時間**（手動執行，前後讀 uptime）：`bootinfo A` 0.79 秒、`bootinfo B` 1.3 秒、`boot-tidy` 1.71 秒。開機時兩次 bootinfo 各約 2–4.8 秒（見上表）。

**原因**：
- `slot_lock` 拿不到鎖只試 4 次，間隔 1 秒（`feed/batman-provision/files/usr/sbin/batman-slot:113-121`）。
- helper 只要是 A/B 卡就接上更新功能，不看裁決（`feed/batman-prov/src/cmd/batman-provhelper/main.go:310`）。它一啟動就跑第一次 tick（`main.go:345-347`），讀還沒快取的兩槽 bootinfo（`node/updwork.go:916-920`、`node/update.go:238-243`），每次都要拿鎖。
- autocommit 約在 helper 啟動後 1–2 秒叫 boot-tidy。收到 rc 14 只記一行（`feed/batman-provision/files/usr/bin/batman-autocommit:378`），之後再另外拿一次鎖去叫 `tryboot-other`（`:379-383`）。
- 設計 v3 L4（`405-ladders.mmd:119-120`）假設 rc 14 很少。

**之前的測試為什麼沒看到**：CI 的 boot-tidy 測試都在沒有 helper 的環境跑。每日驗證（`scripts/dv/slot-floor-255.sh:35-40`）在開機很久之後才手動跑，那時鎖是空的。我 12-17 在實驗紀錄看到這一行，標了 ❓ 沒有查（`405-bootloader-experiments.md:143`）。SL-7 設計檢查鎖衝突時只看了「OTA 寫入中不會同時 boot-tidy」（`255-sl7-slots.md:223`），沒有列出開機時 helper 的讀取。SL-7 真機項目 S7-D1、S7-D4、S7-D5（`255-sl7-slots.md:359-365`）也要靠開機時的整理或求救；它們當時怎麼過的，實作時要回頭查（§14）。

## 2. 影響

| 工作 | 沒做的後果 | 嚴重度 |
|---|---|---|
| 另一槽版本低於下限時停用它（§3.2 規則 6） | 每次更新後，另一槽就是上一版。新版若提高下限，另一槽應在下一次開機被停用。沒停用的話，開機程式自己退回時（E4b；E10：11-17 版在 boot.img 失敗後會找下一個分割區）可能開進低於下限的舊版。`rollback` 和試另一槽有自己的版本檢查（`batman-slot:1474`），但開機程式退回不經過它們 | 安全（R77、L9） |
| 補完中斷的停用（規則 2、5）、標記 root 壞掉的槽（規則 4） | 另一槽停在半停用；halow-status 槽狀態行不對；開機程式退回時可能開進 root 壞掉的槽 | 可用性 |
| 健康時清掉 try-other 標記（`batman-slot:1401-1405`） | 之後真的遇到 f5 時，看到舊標記就拒絕（`batman-slot:1466`）。f5 節點不收更新（`255-sl7-slots.md` §8a；`OTAGate`，`node/maint.go:276`），所以這是它唯一的自動出路 | 可用性 |
| f5 時試另一槽（求救） | 今天在 boot-tidy 之後另外拿一次鎖，只等 3 秒。修好 boot-tidy 之後，`bootinfo B` 可能排在兩者中間（第 3 輪 MAJOR-1），求救就 rc 14 | 可用性（f5 復原） |

## 3. 先前技術（Prior art）

1. **拿鎖的一方設「最多等多久」**：apt 的 `DPkg::Lock::Timeout`，是為了開機時 cloud-init 和 `apt-daily` 搶 dpkg 鎖而加的（Ubuntu bug 1693361：<https://lists.ubuntu.com/archives/foundations-bugs/2021-November/464192.html>；Debian deity：<https://lists.debian.org/deity/2023/10/msg00012.html>）。另見 `flock(1) -w`（<https://man7.org/linux/man-pages/man1/flock.1.html>）。
2. **一個多步驟操作只拿一次鎖，中間不放**：apt 的 frontend 鎖。apt 原本拿 `/var/lib/dpkg/lock`，但呼叫 dpkg 前必須先放開，留下別的程式能搶的空檔；解法是加一把 `lock-frontend`，從頭拿到尾（Ubuntu bug 1781169：<https://bugs.launchpad.net/bugs/1781169>；設計說明：<https://lists.ubuntu.com/archives/ubuntu-devel/2018-June/040386.html>；dpkg 端：<https://bugs.launchpad.net/ubuntu/xenial/+source/dpkg/+bug/1796081>）。
3. **呼叫方遇到「忙」就重試**（unattended-upgrades 早期，Launchpad 1260041：<https://launchpad.net/bugs/1260041>）：呼叫方要能分辨「暫時忙」和「一直忙」。
4. **服務排序**（systemd `After=`、procd START）。

**採用 1＋2**：開機整理是一個多步驟操作（整理另一槽 → 必要時試另一槽 → 重開），在 `batman-slot` 裡一次拿鎖、從頭做到尾（做法 2），拿鎖時最多等一段時間（做法 1）。三輪審查的大問題都出在中間放鎖的空檔，做法 2 直接把空檔拿掉。

**沒有用阻塞等待，用輪詢**：busybox `flock` 沒有 `-w`（45d7：`Usage: flock [-sxun] FD`），節點上沒有 `timeout` 指令（`bt14/procd-stop.txt`），也沒有小數 `sleep` 或 `read -t`。阻塞版要自己寫看門程序去殺卡住的 `flock`，會多一個子程序和一組中斷情況。輪詢不排隊（§1 看到一次插隊），但開機時其他持有者每次都只拿幾秒，180 次內一定碰得到空檔。這些持有者是：helper 啟動時的兩次 bootinfo；App 的 `update.check`（`precheck-node` 加一次重讀，helper 全域每 10 秒最多一次，`node/update.go:35`、`:326-333`）；tick 的 disarm（`updwork.go:906-913`）；helper 若一直當機重啟，每次各兩次。擋得住它的只有寫入和 arm，那種情況本來就應該等。

**沒有用 3**：rc 14 有兩個來源。一是拿不到鎖；二是另一槽外層掛在別處（`batman-slot:458`）。後者可能是暫時的（§10 的 mount namespace 情況），也可能要重開才會好。呼叫方分不出來，所以等待的規則放在鎖的擁有者。

**沒有用 4**：autocommit 刻意不依賴啟動順序（`/etc/init.d/batman-autocommit:3-4`）。讓 helper 延後第一次讀取會把兩個元件綁在一起，ble-ok 的 `ConfigOK` 和 App 開機頭 30 秒的狀態都要跟著改（擁有者沒有選）。

沒有遇到專利。這兩種做法都是一般技術。

## 4. 修法

### 4.1 `batman-slot boot-tidy`：一次拿鎖，整理，必要時試另一槽

`cmd_boot_tidy` 改成：

1. `slot_lock 180`：最多試 180 次，間隔 1 秒。其他指令不給參數，維持 4 次。
2. 照今天的順序檢查：`assert_fw_sane`、`need_rundir`、`on_committed`（不在已提交的預設槽就結束），讀本次開機已定案的裁決（`settled_verdict`，`batman-slot:1384`）。
3. 照今天的規則整理（`tryother_clear`、`tidy_405`，或非 pi4 的規則），寫 `SLOT TIDY result=… ` 一行（§4.4）。
4. **同一次拿鎖裡**：若裁決是 `f5 too-new` 或 `f5 broken`，呼叫 `try_other`。這是從 `cmd_tryboot_other` 抽出來的函式，檢查和步驟完全照今天（`batman-slot:1458-1491`：標記、`[tryboot]` 指向、`slot_selectable_405`、版本、下限、供電、p6、`ota-armed.mesh`、`arm_tryboot`、寫標記、讀回、`reboot`），只是不再自己拿鎖。
   - 拒絕時：不 `die`，寫 `SLOT TRYOTHER-REFUSED why=<單字>` 一行，boot-tidy 照樣 rc 0（整理已經做完）。
   - 試的時候：照今天直接 `reboot`，不回來。
5. 其他裁決不試。

`tryboot-other` 指令保留，給操作員和每日驗證用：拿自己的鎖（4 次），呼叫同一個 `try_other`，拒絕時照今天 `die`（rc 非 0）。

順序是先整理、後試，理由：整理可能把另一槽停用（低於下限、root 壞掉），之後的 `try_other` 就會因為「不可選」或「低於下限」而拒絕，這是對的。反過來先試的話，可能試開一個馬上就該被停用的槽。

### 4.2 autocommit 只呼叫一次

`sl7_committed_boot` 等到本次開機的裁決定案後（不變，最多 120 秒），只呼叫 `batman-slot boot-tidy`，不再呼叫 `tryboot-other`。原本兩行 log 合成一行：`sl7: batman-slot boot-tidy rc N`。求救是否做了、為什麼沒做，改看 batman-slot 的 trace（`TRYOTHER` 或 `TRYOTHER-REFUSED`）。

autocommit 等不到裁決時（`SL7_WAIT` 到期，`batman-autocommit:375`）今天只記 log。改成也寫一行 trace：`AC SL7-SKIP why=no-verdict waited=<秒>`（`otalog`，寫 p6）。現場才看得出「這次開機沒整理，原因是裁決沒定案」（第 3 輪 MINOR-9）。

### 4.3 autocommit 把 TERM 轉給 batman-slot

procd 停服務時只送訊號給主程序，子程序收不到（45d7 實測，`bt14/procd-stop.txt`）。boot-tidy 最多等 180 秒，關機時 autocommit 被停，batman-slot 會變成孤兒，可能在關機途中拿到鎖並開始整理，甚至試另一槽，在關機時設下 tryboot 旗標。

改法：`sl7_committed_boot` 先掛 TERM 處理，再在背景啟動 `batman-slot boot-tidy`，記下 pid，然後 `wait`。TERM 處理的動作：把 TERM 送給該 pid（pid 空的就略過），`wait` 它結束，再以 143 結束。log 的 rc 取第二次 `wait` 的值。子程序收完之後才 `trap - TERM`。

正式執行的 autocommit 今天沒有 TERM／INT 處理，只有 dry run 有（`batman-autocommit:285-287`），所以這是新加的，只在這一段有效。不轉 INT：非互動 ash 啟動的背景程序在進入時就忽略 SIGINT，所以子程序的 `trap 'exit 130' INT`（`batman-slot:191`）在這條路徑上不會生效（§9）。

### 4.4 trace

寫進 p6 的 `ota-trace.log`（`st`／`otalog`）：

| 行 | 誰寫 | 何時 |
|---|---|---|
| `SLOT LOCK-WAITED cmd=boot-tidy s=<秒>` | batman-slot | 試超過 4 次才拿到鎖 |
| `SLOT TIDY result=<acted\|nothing\|deferred> rule=<…> why=<…> waited=<秒>` | batman-slot | 已提交的開機上，整理做完時（拿到鎖之後、試另一槽之前） |
| `SLOT TRYOTHER-REFUSED why=<單字>` | batman-slot | boot-tidy 裡的試另一槽被拒（f5 時才會走到） |
| `AC SL7-SKIP why=no-verdict waited=<秒>` | autocommit | 裁決 120 秒沒定案 |

既有的 `SLOT TRYOTHER`（試了）、`SLOT TRYOTHER-CLEARED`（清了標記）、`SLOT DIE` 不變。照 `otatrace.sh` 的規則，trace 呼叫不放在「回傳值會被用到」的函式最後一行。

### 4.5 helper 的槽資訊快取：寫明影響並接受

helper 讀過兩槽就快取，之後只在讀取失敗時重讀（`slotStale`，`node/update.go:238-243`；tick 用 `slotInfoOf(s, false)`，`updwork.go:918`，`update.go:194`）。boot-tidy 修好後，會在 helper 讀完之後才改另一槽。今天每日驗證或操作員手動跑 boot-tidy／`test-invalidate` 時就已經是這樣。

讀這個快取的地方（第 3 輪已核對清單完整：`cachedSlot` 在 `updwork.go:849`、`:950`；`slotInfoOf` 在 `:282`、`:677`、`:918`、`:955` 與 `update.go:332`）：

| 讀者 | 讀什麼 | 會不會受影響 |
|---|---|---|
| ble-ok 的 `ConfigOK`（`main.go:319` → `BootConfigSectionsOK`，`updwork.go:939-962`） | 兩槽外層的 `CONFIG.TXT` | 不會：停用只改名 `BOOT.IMG`、清 root 開頭、寫 `BATMAN-BAD`（`invalidate_405`，`batman-slot:932-945`），不碰 `CONFIG.TXT` |
| 更新進度（`update.status`，`updwork.go:849`、`:880-888`） | 目標槽 `Bad`、`Verified` | 會，只有第 9 列（`254-p3-impl.md:419`）：快取是舊的時，App 看到 phase 0、reason 0；快取更新後看到 reason 22 |
| 寫槽前的檢查：`update.check`（`update.go:332`）、arm（`updwork.go:677`）、寫完（`:282`） | 目標槽 | 不會：都用 `refresh=true` 重讀 |

**接受，並寫明這是一個已知的不一致**：boot-tidy 停用另一槽後，更新進度在快取更新前顯示 reason 0，更新後顯示 22（「上次寫入沒完成，另一槽已失效，需要再更新一次」）。

- 快取什麼時候更新：`update.check` 而且 `precheck-node` rc 0（要在維護模式、裁決為 valid，`update.go:329-333`），或 helper 重啟。不符合這兩個條件時，可能整次開機都是舊的。
- 為什麼可以接受：受影響的只有這一個顯示欄位，任何寫槽的決定都會先重讀。
- 真正被中斷的寫入不受影響：寫入第 1 步就先寫 `BATMAN-BAD writing`（`begin_write_405`，`batman-slot:1068-1069`），boot-tidy 也不動它（`:1168-1192`），所以 helper 開機讀到的已經是 `bad=1`。

不加新的失效機制（事件式的世代戳記）。若之後有讀者要靠這個快取做決定，再另開設計。

### 4.6 測試用的縮短開關

用來縮短等待上限，只在 bench 映像生效（`bench_rom`，`batman-slot:536`）。來源和 `fault()` 一樣（`batman-slot:101-104`）：環境變數，或 root 擁有的 `/tmp/batman-fault.lockwait` 旗標，後者會被 halow-status 的操作員旗標掃描看到（`halow-status:131`）。這是第一個帶數值的測試開關，在檔頭寫明。

規則：
- 只接受十進位整數；壞值、空值或大於 180，一律用 180。
- 生效時寫一行 trace。
- 正式映像一律忽略。

### 4.7 每日驗證

`scripts/dv/slot-floor-255.sh`：

- 第 3 項（boot-tidy）：節點是 f5 時不跑，因為 boot-tidy 現在會在 f5 時試另一槽並重開。寫法照第 4 項跳過 f5 的方式（`:43-44`）。
- 這一段的 ssh 時限從 120 秒改成 300 秒。
- 鎖被佔超過 180 秒時，記 FAIL 並附「slot lock held」。
- 第 4 項的拒絕原因必須是裁決，不能是鎖（rc 14 不算 PASS）。

## 5. 擁有權

| 資源 | 唯一的擁有者 | 其他人 |
|---|---|---|
| slot 鎖 `$RUNDIR/batman-slot.flock` | `batman-slot`（每個實例輪流持有；等多久也由它決定） | helper、autocommit、DV 只呼叫 `batman-slot`。`slot_busy`（`rundir.sh:53-61`）在子 shell 裡短暫拿共享鎖，呼叫它的是 autocommit 的試用流程（`batman-autocommit:92`、`:222`、`:235`、`:684`） |
| 另一槽外層、root 開頭、`BATMAN-VERIFIED` | `batman-slot`（拿鎖時）：`write`、`apply`（經 `write_slot`，`:780` → `:1130`）、boot-tidy、`test-invalidate` | 不變 |
| try-other 標記、tryboot 旗標、`ota-armed.mesh` | `batman-slot`（`try_other`，由 boot-tidy 或 `tryboot-other` 呼叫；`arm`／sysupgrade 寫旗標和 mesh 紀錄） | 不變；兩個寫入者都在 slot 鎖內（`255-sl7-slots.md:200`） |
| 「開機時要不要試另一槽」的決定 | **改**：`batman-slot boot-tidy`（自己讀定案的裁決） | 今天是 autocommit 讀裁決後決定叫不叫 `tryboot-other`；batman-slot 會再檢查一次。改了之後只有一個決定者 |
| trace 新行 | 表格裡寫的那一方 | 操作員、驗證腳本讀；halow-status 的過濾式（`halow-status:239`，` SLOT (…\|TRYOTHER\|…) ` 後面要空格）不吃 `TRYOTHER-REFUSED`、`TIDY`、`LOCK-WAITED` |
| 正在跑的 batman-slot 子程序 | autocommit（啟動、轉 TERM、等） | procd 只管 autocommit |
| helper 的槽資訊快取 | helper | 不變 |

## 6. 契約

| 介面 | 寫的人 → 讀的人 | 格式與意義 | 缺、舊、壞時 | 誰寫得了 | 讀方與測試 |
|---|---|---|---|---|---|
| `batman-slot boot-tidy` 的行為與結束碼 | batman-slot → ① autocommit `sl7_committed_boot` ② DV `slot-floor-255.sh:35-40` ③ 操作員 | **改**：最多等 180 秒拿鎖；f5 時同一次拿鎖裡試另一槽並重開。0 = 整理做完（試另一槽若被拒，也是 0，看 trace）；14 = 等 180 秒仍拿不到鎖，或另一槽外層掛在別處；17／18 = `assert_fw_sane` 拒絕；試的時候不回來（重開） | ① 只記一行，下次開機再問 ② DV 在 f5 節點不跑；時限 300 秒 ③ 操作員在 f5 節點手動跑會觸發求救，`batman-slot` 開頭的用法說明寫明 | root | ① `tests/sl7/autocommit-sl7-255.sh`：A3 兩列由「boot-tidy，然後 tryboot-other」改成「只有 boot-tidy」；T-L1、T-L8 ② T-D2 |
| `batman-slot tryboot-other` | batman-slot → DV `slot-floor-255.sh:41-50`、操作員；**autocommit 不再呼叫** | 不變（4 次，拒絕時 rc 非 0） | DV 第 4 項：拒絕原因必須是裁決 | root | T-L3、T-D2 |
| `try_other` 函式（抽出） | batman-slot 內部 → boot-tidy、tryboot-other | 呼叫前必須已持有鎖、已掛 `/boot` | — | — | `tests/sl7/slot-floor-255.sh` 的 S7-T1–T6 兩條路各跑一遍（T-L8） |
| `slot_lock`（被測試抽出） | batman-slot → `tests/prov-p1/s5-slot-lock.sh`（CI `ci.yml:271`） | 預設仍是 4 次；參數可省略 | 抽出的函式若呼叫 `st`／`otalog`，harness 要有替身 | root | 原有各列加一列：「給 180 時，持有 2 秒的人放開後拿得到」 |
| 其他指令的 rc 14 | batman-slot → helper（`slotReason`，`node/update.go:58-59`）、platform-ab、操作員 | 不變 | 不變 | root | 既有；T-L4 |
| trace（§4.4） | 見 §4.4 → 操作員、驗證腳本 | 一行一事件，`otatrace.sh` 格式 | p6 沒掛就不寫（既有），不影響結果 | root；有卡的人也改得了（B8，既有） | T-L5；`tests/405/status-405.sh` 加一列：新的行不改槽狀態行 |
| autocommit → batman-slot 的 TERM 轉送 | autocommit → batman-slot | 收到 TERM 就送給記下的 pid，等它結束 | pid 空或已不在：略過 | root | T-L6 |
| 測試用縮短開關 | 測試 → batman-slot | §4.6 | 壞值用 180；正式映像忽略 | root | T-L2 |

## 7. 機制狀態機與閉環檢查

**儲存的值**：

| 值 | 位置 | 存活 | 寫的人 |
|---|---|---|---|
| slot 鎖是否被持有 | 核心 flock | 持有者和它的子程序都結束才消失（D 狀態的 `dd` 除外） | batman-slot |
| 另一槽狀態（`BOOT.IMG`、`BOOTOFF.IMG`、`BATMAN-BAD`、`BATMAN-VERIFIED`、root 開頭） | p1／p3、p2／p4 | 持久 | batman-slot |
| try-other 標記 | p1 | 持久 | batman-slot |
| tryboot 旗標 | 開機程式（mailbox） | 下一次開機用掉 | batman-slot |
| `ota-armed.mesh` | p6 | 下一次開機 | batman-slot |
| 本次開機的裁決 | RUNDIR `verdict`／`converged` | 本次開機；f5 在一次開機內不會離開（§4.8） | converge（helper） |
| trace 行 | p6 | 持久 | batman-slot、autocommit |
| helper 的槽資訊快取 | helper 記憶體 | helper 重啟就沒 | helper |

**狀態**：沒有新的狀態。「boot-tidy 在等鎖」是最多 180 秒、會自己結束的步驟，畫成流程圖（§9）。另一槽的狀態圖 `405-slot-states.svg` 不變；改變的是兩件事：「已提交的開機 → 整理」會真的發生（今天幾乎不發生）；「f5 的已提交開機 → 試另一槽」從兩次拿鎖變成一次。

**循環**：

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| 等鎖迴圈 | 計數每次加 1 | 180 次，之後 rc 14 |
| 每次開機都 rc 14 | 修好後，只有開機頭 3 分鐘內一直有人拿著鎖才會發生 | 一次開機最多一次 |
| 停用 → 重開 → 再停用 | 看到 `BATMAN-BAD` 就不再動（既有規則 2、5） | 不變 |
| f5 → 試另一槽 → 退回 → 再試 | try-other 標記：試之前寫，只有健康（valid／f1）時才清（既有） | 一次；兩槽都救不回來時停在已提交槽（S7-D5） |
| 試另一槽 → 另一槽有效 → 認定 → 標記清掉 | 認定後標記由 `cmd_commit` 清（既有） | 不變 |

**死路**：沒有新的。

## 8. 依賴元件在每個狀態做什麼

「狀態」主要指另一槽需要整理、還沒整理的狀態。今天它幾乎一直存在；修好後撐到下一次已提交的開機（約第 30 秒）就結束。

| 狀態 | 依賴元件 | 持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽低於下限、還能開 | 開機程式（退回） | 已提交槽開不起來時可能開進它 | 槽狀態行顯示版本 | 下一次已提交的開機停用它 | T-R2 |
| 同上 | `rollback`、`try_other` | 自己比版本，拒絕 | 拒絕訊息／trace | 同上 | 既有 slot-floor-255 |
| 半停用 | 開機程式 | 沒有 `BOOT.IMG` 就跳過（E4a） | 槽狀態行 | 下一次開機補完 | 既有 S5、S6；T-R2 |
| try-other 標記留著、節點健康 | `try_other` | 拒絕 | trace `TRYOTHER-REFUSED` | boot-tidy 清掉 | T-R1 |
| f5、已提交、還沒試 | 開機程式、App | 節點停在上鎖狀態，不收更新 | halow-status 顯示 f5 | boot-tidy 拿到鎖 → 試另一槽 → 重開 | T-R4 |
| boot-tidy 剛改了另一槽 | helper 快取 → 更新進度 | 第 9 列先 0 後 22（§4.5） | 顯示可能先後不一致 | `update.check`（precheck rc 0）或 helper 重啟 | T-H1 |
| 同上 | helper 快取 → ble-ok、寫槽檢查 | 不受影響 | 無 | — | T-H1 |
| boot-tidy 在等鎖（≤ 180 秒，步驟） | helper | 它的 bootinfo、寫入、arm 可能先拿到鎖；boot-tidy 拿到後，helper 的下一個呼叫 rc 14 → E_BUSY，60 秒後再讀（既有）；App 的 arm 撞上時看到「忙」（`updwork.go:677-679`） | App 偶爾看到「忙」 | boot-tidy 結束（約 2 秒；f5 時接著重開） | T-L1、T-L7 |
| 同上 | helper 在私有 mount namespace 跑的指令（`cmd/batman-provhelper/update.go:29`；`provstore/exec.go:97-99`） | 若在 boot-tidy 掛著另一槽外層時啟動，會複製到那個掛載；之後拿到鎖時，`tboot_elsewhere` 看到「掛在別處」→ rc 14 → E_BUSY，60 秒後再試；那時複本已隨程序消失 | App 看到一次「忙」 | 該程序結束 | T-L9 |
| 同上 | autocommit | 等子程序；收到 TERM 就轉送 | 無 | 子程序結束 | T-L6 |
| 同上 | DV | 非 f5 節點：等，最多 180 秒；f5 節點：第 3、4 項不跑 | 那一段變慢 | 同上 | T-D2 |
| 同上 | 關機 | autocommit 先被停（K01）→ 轉 TERM → batman-slot 結束 | 無 | 立即 | T-L6 |
| converge 活著但裁決沒定案（不服務） | autocommit | 等 120 秒後跳過整理（既有，`batman-autocommit:375`）；新增 `AC SL7-SKIP` | trace 一行 | 下次開機 | T-L10 |

## 9. 中斷表

boot-tidy 的流程：

```
等鎖（≤ 180 次）→ assert_fw_sane → on_committed → 讀裁決 → 整理（tidy_405 各規則）→ SLOT TIDY
→（f5）try_other：檢查 → ota-armed.mesh → arm_tryboot → 寫標記、讀回 → reboot
```

訊號若在 `sleep 1` 期間到達，最多晚 1 秒處理（ash 要等前景子程序結束才跑 trap）。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 等鎖時斷電 | 什麼都沒寫 | 下次開機重來 |
| 等鎖時 TERM（關機轉送） | `trap 'exit 143' TERM`（`batman-slot:189`）→ EXIT trap（`:188`）刪掉 RUNDIR 裡的 MBR 暫存檔（`batman_tmp`，`:84`、`:176`）；沒有掛載；fd 9 隨程序關閉 | 下次開機重來 |
| 等鎖時 HUP、PIPE（操作員手動跑） | `batman-slot:190`、`:192` 的 trap → 141／129，同樣經過 EXIT trap | 同上 |
| 等鎖時 INT | 操作員前景執行時：`:191` → 130。由 autocommit 背景啟動時：進入時就被忽略，不會中斷 | 同上 |
| 等鎖時 KILL | 沒持有鎖；RUNDIR（tmpfs）的 MBR 暫存檔留下，重開就清 | 同上 |
| autocommit 在轉送前就被 KILL | batman-slot 變孤兒，繼續等到上限或拿到鎖 | 拿到就照常；關機最後的 kill-all 會送 TERM |
| 整理途中被中斷 | 不變：v3 L4 的中斷列 | 不變 |
| `try_other` 途中被中斷 | 不變：`255-sl7-slots.md` 的 T6 各列（`batman-slot:1476-1490` 的順序：先旗標後標記；標記寫不進去就解除旗標）。新路徑會把 TERM 送到這裡（以前孤兒收不到）：落在 `arm_tryboot` 之後、寫標記之前（`:1481-1483`），就留下「旗標已設、沒有標記」，和既有的斷電列相同：下次開機是試用，結果決定去留；沒有標記代表還能再試一次，上限由標記控制 | 既有 |
| 等滿 180 秒 | rc 14、一行 trace | 下次開機 |

## 10. 跨元件對話（階梯圖）

基準 `405-ladders.mmd` 改三處，和實作 PR 一起改：

1. L1 的 `batman-slot` 參與者說明改成：「boot-tidy waits up to 180 s, other verbs 3 s, then rc 14」。
2. L4 改成「boot-tidy：等鎖 → 整理 → （f5）試另一槽 → 重開」，同一次拿鎖；rc 14 那格寫「lock held for 180 s」；加上 `SLOT TIDY`、`TRYOTHER-REFUSED` 兩行。
3. 新增 **L4a**（開機時 helper ↔ autocommit ↔ 鎖）。`255-sl7-slots.md` §4.1 的「autocommit 呼叫 tryboot-other」改成指向 L4。

L4a（每條線的限制與出處寫在線名上）：

```
helper (root; tick at start then every 4 s, main.go:345-347; wired on every A/B card, main.go:310;
        bootinfo 30 s, precheck-node 120 s, arm 180 s (update.go:40-42), each + stopGroup ≤ 30 s (exec.go:143-166);
        update.check ≤ 1 per 10 s helper-wide (update.go:35); tick disarm (updwork.go:906-913);
        bootinfo / precheck-node / write / arm / disarm run in a private mount namespace (helper update.go:29))
kernel flock on $RUNDIR/batman-slot.flock (root 0700; -n polling has no queue)
autocommit (one-shot, START=99; SL7_WAIT 120 s; forwards TERM to its child)
batman-slot boot-tidy (root; up to 180 tries, 1 s apart; then tidy and, on f5, try the other slot — one lock hold)

 ~23.8 s helper → bootinfo A → holds ~2 s
 ~25   s autocommit → boot-tidy → busy → sleep 1 …
 ~25.7 s lock free; bootinfo B (polling too) may win → holds 2–4.8 s       (seen: tr0.txt, tr0b.txt)
 ~28–31 s boot-tidy → takes the lock → tidy → SLOT TIDY → [f5: try_other → arm → marker → reboot] → release
```

| 情況 | 結果 | 結束時各方的認知 vs 實際 |
|---|---|---|
| helper 兩次 bootinfo 正常 | boot-tidy 等約 3–7 秒後做完 | autocommit「做完」= 實際；helper 快取是舊的（§4.5） |
| boot-tidy 搶在 `bootinfo B` 之前 | 整理（約 2 秒）後放鎖，`bootinfo B` 接著讀到的是整理後的狀態 | 一致，而且快取是新的 |
| f5 開機（任何順序） | 整理和試另一槽在同一次拿鎖內完成，`bootinfo B` 插不進中間 | 一致；第 3 輪 MAJOR-1 的空檔不存在 |
| helper 的 bootinfo 卡住 | 每次最多 60 秒被收掉；boot-tidy 最多約 120 秒後拿到 | 一致 |
| App 在開機頭 3 分鐘 arm 卡住 | arm 最多 180＋30 秒；boot-tidy 等 180 秒後 rc 14 | 一致；下次開機再整理（fail-safe） |
| 卡片 I/O 卡住（D 狀態） | 180 秒後 rc 14 | 一致 |
| helper 中途重啟或一直重啟 | 舊的子程序**不會**被收掉（`ExecSplit` 只設 `Setpgid`，沒有 Pdeathsig，`exec.go:96`；procd 也不送訊號給子程序），各自跑完才放鎖；新 helper 再讀兩次 | 一致；180 次內總會碰到空檔，碰不到就 rc 14（fail-safe） |
| App 在開機頭 3 分鐘 `update.check` | precheck-node 加一次重讀 | 一致 |
| App 寫入較短，boot-tidy 落在 write 和 arm 之間 | 整理看的是剛寫好的槽：有 `BOOT.IMG`、root 是 squashfs、版本已由 `DecideWithFloor` 檢查過（`update.go:322`）→ `result=nothing`。這次開機裁決是 valid（寫入的前提），所以不會試另一槽。arm 若撞上，App 看到「忙」，重試即可 | 一致（T-L7） |
| boot-tidy 掛著外層時，helper 的私有 namespace 指令剛好啟動 | 該指令之後 rc 14 →「忙」，60 秒後再試 | 一致（T-L9） |
| 關機途中 | autocommit 轉 TERM，batman-slot 結束；不會在關機時設旗標 | 一致 |
| 對方被入侵（另一個 root 程序一直拿著鎖） | 每次開機 180 秒後 rc 14 | 屬於信任區內部（root 對 root）；root 本來就能直接改槽 |

信任邊界：整段都在 root 信任區內。B15（非 root 本地程式 ↔ helper／RUNDIR）：非 root 打不開 RUNDIR（root 0700），拿不到也佔不住鎖（T-S1）。

## 4.8 不變式：同一次開機不會既寫槽又試另一槽

（放在這裡，因為 §4.1 的順序和 §10 的 write／arm 列都靠它。）

- 寫槽（`write`、`apply`、`stage-root` 經 `precheck` → `node_checks`；`arm` 自己跑 `node_checks`，`batman-slot:662`、`:788`、`:807`、`:1031`、`:566-577`）要過 `ota_gate`；helper 的 `OTAGate` 只在本次開機裁決是 `valid` 時放行（`node/maint.go:276`）。
- 試另一槽要本次開機裁決是 `f5 too-new` 或 `f5 broken`（`batman-slot:1464-1465`）。
- **f5 在一次開機內不會離開，valid 也不會變成 f5**：`SetVerdict` 進 f5 只能從 factory-pending／f1／f5 來（`converge/converge.go:658-661`）；runtime `Apply` 不從 f5 開始（`converge/runtime.go:74-77`）；同一次開機不能第二次 `Boot`（`converge.go:84-92`）。runtime `Apply` 確實會把 f1 放寬成 valid（`runtime.go:4-6`），所以 v3 的「裁決只會變嚴」寫錯了，正確說法是上面這句。
- 例外：bench 映像加操作員旁路（`allowed NO_MAINT && bench_rom`，`batman-slot:543`），那是操作員刻意的行為。
- 既有測試：`TestS6OTAGate`（f5 → 拒絕，`node/sl3_s6_test.go`）、`TestRuntimeRefusedStarts`（`converge/runtime_test.go:212`）、`TestBootRefusedWhenThisBootHasAVerdict`（`:506`）、`runtime_test.go:494`、`converge_test.go:634`。

**已知且接受**（第 3 輪 MINOR-3）：一個在**之前某次開機**寫好、通過驗證、但沒被 arm 的槽（更新進度 reason 23），在之後的 f5 開機會被 `try_other` 試開。`ss_selectable` 不看 `BATMAN-VERIFIED`（`batman-slot:903`），`try_other` 只檢查下限和版本（`:1469-1475`），不檢查擁有者核准的 sha。接受的理由：這個映像寫入時已通過更新簽章驗證（helper 寫入前，`254-p3-impl` §3.7.5），開機程式的退回路徑（E10）本來就可能開到同一槽，而且試開是試用開機，不健康就退回。這是今天就有的行為，本設計不改。

## 11. 安全

- **資產與角色**：資產是「低於下限的舊版不會被開進去」（R77、L9），以及 f5 復原的可用性。
  - 遠端攻擊者：沒有新的輸入。
  - 本地非 root 程式：拿不到鎖（T-S1）。
  - 被入侵的元件（root）：本來就能改槽。
  - 實體取得卡片：不變（B8）。
  - 供應鏈：不變。
  - 我們自己的失誤：
    - 其他指令也被延長 → T-L4；
    - DV 在 f5 節點跑 boot-tidy 造成重開 → §4.7、T-D2；
    - 測試開關在正式映像生效 → §4.6、T-L2。
- **攻擊面變化**：沒有新的檔案、連接埠或設定。測試開關只在 bench 映像生效，壞值用 180。
- **權限**：不變，root。
- **秘密**：無。
- **失敗方向**：等不到鎖就不整理、不試（fail-safe：別人在寫槽時絕不動另一槽，也不在那時設旗標）。
- **負向測試**：
  - T-S1：nobody 打不開鎖檔；
  - T-L2：鎖一直被拿著 → 上限後 rc 14，另一槽沒動、沒設旗標；壞值與正式映像 → 180；
  - T-L8：非 f5 裁決時，boot-tidy 絕不呼叫 `arm_tryboot`。

### DFD 與信任邊界

涉及的邊界：B15（非 root ↔ helper／RUNDIR）；B8（卡片實體，不變）。涉及的流程：F14（更新組織節點的軟體：boot-tidy 是這個流程在節點上的收尾；試另一槽是 SL-7 的自救）。沒有新的元素、流程或邊界。需求：R77（下限）；R71（間接）。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| slot 鎖（B15 內側） | — 只有 root 打得開 | — 核心狀態 | — 不記誰拿過；`LOCK-WAITED` 記等了多久 | — 無資料 | 非 root 佔不了；root 可以，root 是 TCB | — |
| boot-tidy（等鎖＋整理＋試另一槽） | — 不接受輸入，自己讀裁決 | — 等待時不寫 | `SLOT TIDY`、`TRYOTHER`／`TRYOTHER-REFUSED` 讓現場看得出做了什麼 | — | 最多拖慢 autocommit 180 秒；關機時轉 TERM | 只有 f5 才試；決定者只有一個 |
| 測試開關 | — 只有 root 能設 | 只能縮短；正式映像忽略 | 生效時記 trace | — | 縮到最短仍會等 1 次 | — |
| trace 新行（p6，B8） | 有卡的人可偽造（既有） | 同左 | 同左 | — 不含秘密 | — | — |

## 12. 生命週期

| 路徑 | 今天 | 修改後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、認領前） | 多半 rc 14 | 等到後做完；另一槽通常是空的或同版，`result=nothing`；認領前裁決是 factory-pending，不試 | T-R1 在新燒的卡上再跑一次 |
| 一般開機 | 多半 rc 14 | rc 0，`SLOT TIDY` 一行 | T-R1、T-R3 |
| f5 開機（已提交） | boot-tidy 多半 rc 14；`tryboot-other` 另外拿鎖，只等 3 秒 | 一次拿鎖：整理 → 試另一槽 → 重開 | T-R4（照 S7-D4） |
| 正常停止（關機） | autocommit 被停；batman-slot 3 秒內自己結束 | autocommit 轉 TERM，batman-slot 立即結束 | T-L6 |
| 重開 | 同一般開機 | 同上 | T-R3（20 次） |
| 升級（OTA 試用、提交後第一次開機） | 試用開機不跑 sl7（`batman-autocommit:389-392`）；提交後第一次開機多半 rc 14 | **從提交後第一次開機起，每台節點每次開機都會真的套用整理規則**；先用唯讀預覽看每台會做什麼 | T-P1、T-R2 |
| 退回 | 不跑 sl7 | 同左 | 既有 |
| 降版到沒有這個修改的版本 | — | 回到兩次各 4 次；沒有新的持久格式；舊版不讀新的 trace 行 | 不需要 |
| 當機或重複當機 | 被殺的 batman-slot 沒拿著鎖時無影響 | 同左；helper 重複當機時每次重啟多兩次持鎖，上限仍是 180 次 | T-L2 |
| 斷電、斷網 | 等鎖時斷電無影響 | 同左；`try_other` 途中斷電：既有 T6 | §9 |
| 依賴元件重啟（helper） | 舊子程序跑完才放鎖 | 同左 | L4a |
| 依賴元件活著但不服務 | boot-tidy 3 秒後放棄 | helper bootinfo 卡住：最多約 120 秒後拿到；arm／寫入很久或卡片 I/O 卡住：180 秒後放棄，下次開機；converge 不給裁決：120 秒後跳過，`AC SL7-SKIP` | T-L2、T-L10 |
| 每個平台 | Pi 4（bcm2711）；Pi 3 不再量產支援（擁有者 2026-12-12） | 非 pi4 的 boot-tidy 走同一個 `slot_lock`；`try_other` 只在 pi4 才走（既有 `batman-slot:1460`），pi3 上 f5 時寫 `TRYOTHER-REFUSED why=not-pi4` | Pi 3 不實測（擁有者決定）；T-L8 用 pi3 layout 跑一列 |

## 13. 交互作用表

### 指令 × 欄位

| 指令 | 寫的欄位 | 秘密？ | 來自網路？ | 可還原？ |
|---|---|---|---|---|
| boot-tidy | 另一槽外層檔名、`BATMAN-BAD`、root 開頭（既有）；刪 try-other 標記；**f5 時**：tryboot 旗標、try-other 標記、`ota-armed.mesh`（原本是 `tryboot-other` 寫的，同一個函式）；trace `LOCK-WAITED`、`TIDY`、`TRYOTHER-REFUSED`（新） | 否 | 否 | 停用要靠下次寫入；試用由 autocommit 認定或退回；trace 只增 |
| tryboot-other | 不變 | 否 | 否 | 既有 |
| autocommit | trace `AC SL7-SKIP`（新）；只轉送訊號 | 否 | 否 | trace 只增 |

### 功能 × 功能

| 功能 A | 功能 B | 互動 | 處理 |
|---|---|---|---|
| boot-tidy | helper 啟動讀 bootinfo | 搶鎖（本單） | 等，最多 180 秒 |
| 整理 | 試另一槽 | 今天是兩次拿鎖，中間有空檔 | 同一次拿鎖，先整理後試（§4.1） |
| boot-tidy | App OTA 寫入／arm | 搶鎖 | 寫入長：180 秒後放棄；寫入短：write 與 arm 之間 `result=nothing`；不會試（裁決 valid） |
| boot-tidy 掛著外層 | helper 私有 namespace 的指令 | 掛載被複製 → rc 14「忙」 | 60 秒後再試（既有） |
| boot-tidy 等待 | 關機 | procd 不送訊號給子程序 | autocommit 轉 TERM |
| boot-tidy 改另一槽 | helper 快取 | 快取變舊 | 接受（§4.5） |
| boot-tidy | 每日驗證 | ssh 時限；f5 時會重開 | 時限 300 秒；f5 節點不跑（§4.7） |
| 整理規則真的會跑 | bench 實驗、runbook 刻意做出的另一槽狀態 | 會被整理掉 | §14 清點；實驗前照 `405-bootloader-experiments.md:141` 放實驗用 `BATMAN-BAD` |
| trace 新行 | #41 T41-4（overlay 寫入量） | trace 在 p6 | 不影響 |
| trace 新行 | halow-status 槽狀態行 | 過濾式不吃新字 | status-405 加一列 |

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 開機時拿鎖的是 helper 的 `bootinfo A`、`bootinfo B` | **真機當場紀錄** `405-tidy-lock-evidence/tr0b.txt`、`tr0.txt`，5/5 |
| helper 只要是 A/B 卡就接上更新功能，一啟動就讀兩槽，成功後不再讀 | `main.go:310`、`:345-347`；`updwork.go:916-920`；`update.go:194`、`:238-243` |
| helper 指令的最壞持鎖時間 | `update.go:40-42`；`provstore/exec.go:143-151`、`:160-166`；`batman-slot:189` |
| helper 重啟不會收掉舊子程序 | `provstore/exec.go:96`（只有 `Setpgid`）；`bt14/procd-stop.txt` |
| 私有 mount namespace 會複製當下的掛載 | `cmd/batman-provhelper/update.go:29`；`provstore/exec.go:97-99`；`batman-slot:458` |
| 鎖隨程序（含子程序）消失 | `batman-slot:105-108`；flock(2) |
| procd 停服務不送訊號給子程序 | **真機** `bt14/procd-stop.txt` |
| busybox 沒有 `flock -w`、`timeout`、小數 sleep／`read -t` | **真機** 45d7 |
| 非互動 ash 啟動的背景程序會忽略 INT | busybox ash 行為；T-L6 在 busybox ash 下驗證 |
| autocommit 呼叫 boot-tidy 沒有時限；正式執行沒有 TERM 處理 | `batman-autocommit:378`；`:285-287` 只有 dry run |
| 試用開機不跑 sl7 | `batman-autocommit:389-392` |
| 同一次開機不能既寫槽又試另一槽 | §4.8 |
| boot-tidy 不碰 `CONFIG.TXT` | `batman-slot:932-945` |
| 寫槽前一定重讀目標槽 | `update.go:332`；`updwork.go:282`、`:677` |
| `cmd_tryboot_other` 的檢查和順序 | `batman-slot:1458-1491` |
| halow-status 不讀新的 trace 行 | `halow-status:239` |
| DV 在 120 秒的 ssh 內跑 boot-tidy 和 tryboot-other；第 4 項跳過 f5 | `scripts/dv/slot-floor-255.sh:24`、`:35-50` |
| CI 抽出 `slot_lock` 測試 | `tests/prov-p1/s5-slot-lock.sh:3-4`、`:33`、`:56-60`；`ci.yml:271` |
| **待查**：SL-7 的真機項目 S7-D1、D4、D5 當時怎麼過的（它們要靠開機時的整理或求救） | 實作時查 SL-7 的驗證紀錄；若當時是手動跑的，在 #255 更正並在本單重跑 |

**升級前的唯讀預覽（T-P1）**：修好後，每台節點下一次已提交的開機都會真的套用規則。實作 PR 合併前，對每台 bench 節點（45d7；47ee、6c89 屬 v2.1，要先問）唯讀列出：另一槽的 `bootinfo`、`slot_info` 版本、和下限的比較、有沒有 try-other 標記、本次裁決，預測第一次會做什麼。另外清點會刻意做出另一槽狀態的 bench 程序：`405-bootloader-experiments.md:139-141`、私有 repo 的 runbook D1–D9、ab-selftest，每項寫一句「會不會被整理掉、怎麼避開」。

**實作清單**（實作細節，結構不變；每項附一個會抓到它的測試）：

- `SLOT TIDY` 的 `rule`／`why` 字詞、`TRYOTHER-REFUSED` 的 `why` 字詞，在實作時訂定，由 status-405 的那一列固定。測試：T-L5。
- 測試開關的名稱和讀法（§4.6）。測試：T-L2 的四列（5 秒、垃圾值、空檔、正式映像）。
- `try_other` 從 `cmd_tryboot_other` 抽出時，`die` 改成「記一行並回傳」只用在 boot-tidy 那條路，`tryboot-other` 那條路保持 `die`。測試：T-L8。
- TERM 轉送：trap 在 `&` 之前掛；pid 空就略過；log 的 rc 取第二次 `wait`；子程序收完才 `trap - TERM`。測試：T-L6（替身回 14 → log 寫「rc 14」）。
- autocommit-sl7-255 原本在 `bash -c` 下跑，`log` 是空替身（`:33`、`:54`）。轉送那一列改在 busybox ash 下跑，並斷言 log 內容。測試：T-L6 的 CI 部分。
- autocommit 的背景子程序在 dry run 不啟動（`batman-autocommit:367`，dry run 已直接返回）。測試：既有 autocommit-sl7-255。
- `batman-slot` 開頭的用法說明：boot-tidy 在 f5 節點會試另一槽並重開。

## 15. 追溯表（實作前先有測試）

| 列 | 設計出處 | 測試 | 在建置 27／舊程式上的負對照 |
|---|---|---|---|
| T-R0 | §1：開機時拿鎖的是 helper 的 bootinfo | 真機開機紀錄器 | **已做**：5/5 |
| T-L1 | §4.1：鎖被拿 5 秒，boot-tidy 等到後照做 | `tests/405/slot-write-405.sh`：背景 `flock` 拿 5 秒、另一槽半停用 → rc 0、`BATMAN-BAD` 寫了 | 舊程式 rc 14、沒寫 → FAIL |
| T-L2 | §4.1、§4.6、§11：一直被拿著 → 上限到了 rc 14，什麼都沒動 | 測試上限 5 秒；另外四列：999 → 180；垃圾值 → 180；空檔 → 180；正式映像（無 bench 標記）→ 忽略開關 | 舊程式也 rc 14；這幾列檢查「沒動」和開關的規則 |
| T-L3 | §6：`tryboot-other` 指令仍是 4 次 | 鎖被拿 10 秒 → 5 秒內 rc 14 | 舊程式通過（確認沒變） |
| T-L4 | §4.1：其他指令仍是 4 次 | 鎖被拿 10 秒 → `bootinfo B` 5 秒內 rc 14 | 舊程式通過 |
| T-L5 | §4.4：trace | 有等 → `LOCK-WAITED`；`TIDY result=acted／nothing／deferred` 各一列；f5 且標記已在 → `TRYOTHER-REFUSED` | 舊程式沒有這些行 → FAIL |
| T-L6 | §4.3、§9：關機轉送 TERM | 真機：手動拿著鎖，重啟 autocommit 讓它進入等待，再跑 `/etc/init.d/batman-autocommit stop` → 2 秒內沒有 `batman-slot boot-tidy` 程序。CI：busybox ash 下，替身 batman-slot 記到 TERM；替身回 14 → log 寫「rc 14」 | 舊 autocommit：替身收不到 TERM → FAIL |
| T-L7 | §10：write 和 arm 之間跑 boot-tidy | slot-write-405：write → boot-tidy → arm：arm 成功，`TIDY result=nothing`，沒有試另一槽 | 檢查「不誤傷」 |
| T-L8 | §4.1、§11：只有 f5 才試；同一次拿鎖；拒絕不影響 rc | `tests/sl7/slot-floor-255.sh` 的 S7-T1–T6 改成經 boot-tidy 跑一遍、經 `tryboot-other` 跑一遍；另加：f5 + 背景程序在 boot-tidy 整理完的瞬間搶鎖 → 試另一槽照樣完成（中間不放鎖）；valid／f1／factory-pending → 絕不呼叫 `arm_tryboot`；pi3 layout + f5 → `TRYOTHER-REFUSED why=not-pi4` | 舊程式：boot-tidy 不試 → 「經 boot-tidy」那幾列 FAIL；搶鎖那列在舊的兩段呼叫上 rc 14 → FAIL |
| T-L9 | §8、§10：私有 namespace 複製掛載 | harness：boot-tidy 掛著外層時，在 `unshare -m` 裡啟動一個 `bootinfo B` → 它 rc 14，訊息是「mounted at」；boot-tidy 結束後再跑 → rc 0 | 記錄現況（今天也會發生，只是 boot-tidy 很少真的跑） |
| T-L10 | §4.2、§8：converge 不給裁決 | autocommit harness：verdict 檔不出現、`SL7_WAIT=3` → 寫 `AC SL7-SKIP`、不呼叫 boot-tidy | 舊程式沒有那一行 → FAIL |
| T-I1 | §4.8：不變式 | 既有：`TestS6OTAGate`、`TestRuntimeRefusedStarts`、`TestBootRefusedWhenThisBootHasAVerdict`、`runtime_test.go:494`、`converge_test.go:634`；列進追溯表，任何一個被改都要回頭看本設計 | 既有測試的負對照 |
| T-S1 | §11：非 root 佔不住鎖 | nobody 打開鎖檔 → 被拒 | 舊程式也通過 |
| T-H1 | §4.5：快取的影響只有 reason 22 | Go 單元測試（假 `UpdateSys`）：① 快取後另一槽變 `bad=1` → 第 9 列 reason 0；在維護模式、valid、precheck rc 0 下 `update.check` → 22 ② `BootConfigSectionsOK` 不變 ③ arm 前重讀看到 `bad=1` → 拒絕 | ①③ 是現況的規格測試，舊程式就要過；之後若有人拿掉重讀，③ 會 FAIL |
| T-D1 | CI 抽出的 `slot_lock` | `tests/prov-p1/s5-slot-lock.sh` 原有各列＋新列 | 原有各列在新程式上仍要過 |
| T-D2 | §4.7：DV | 鎖被佔 10 秒 → slot-floor 段仍 PASS；超過上限 → FAIL 並寫「slot lock held」；f5 節點 → 第 3、4 項都略過；第 4 項 rc 14 → FAIL | 舊 DV：時限 120 秒；f5 節點會跑第 3 項；rc 14 算 PASS |
| T-R1 | §2：真機，健康時清標記 | 45d7：p1 放 `BATMAN-TRYOTHER` 後重開 → 標記不見、`TRYOTHER-CLEARED`、`TIDY result=acted` | **已做**（建置 27）：標記留著、rc 14 |
| T-R2 | §2：真機，補完半停用 | 45d7：B 槽做成 `– – –` 後重開 → `DISABLE-FINISHED` | 實作前先在建置 27 上記 3 次 |
| T-R3 | §7：每次開機都整理 | 45d7：重開 20 次，rc 14 為 0、`SLOT TIDY` 20 行 | 建置 27：5/5 rc 14 |
| T-R4 | §4.1：真機，f5 開機時一次做完 | 45d7，照 S7-D4（執行中的槽換成只讀得懂舊格式的 bench 測試映像，另一槽是正常映像）：開機 → 整理 → 試另一槽 → 有效 → 認定 → 標記清掉。重開 3 次 | 實作前先在建置 27 上照做 3 次，記下 `tryboot-other` 是否 rc 14 |
| T-P1 | §12、§14：升級前預覽 | 每台 bench 節點的唯讀預覽表 | 不適用 |
| T-B1 | §10：基準 | `405-ladders.mmd` 的 L1、L4、L4a，以及 `255-sl7-slots.md` §4.1 和本設計一致 | — |

## 16. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | 不改：沒有新狀態；「f5 → 試另一槽」那條箭頭的動作者從 autocommit＋tryboot-other 改成 boot-tidy（註記） |
| 階梯圖 `405-ladders.mmd` | L1 參與者說明；L4 改成一次拿鎖的整理＋試另一槽；新增 L4a |
| `255-sl7-slots.md` | §4.1「誰觸發」改成 boot-tidy；§4.2 規則 3 加註等鎖；`:223` 那列補上開機時 helper 的讀取 |
| 威脅模型 `255-threat-model.md` | 邊界和流程不變；F14 那列的 #405 註記加一句，指向本設計 |
| 安全架構 `security-architecture.md` | 不改：沒有新的控制、秘密或邊界 |
| `405-signed-boot-design-v3.md` | L4 中斷列與 §3.2 加註，指向本設計；`405-bootloader-experiments.md:143` 的「原因沒有查（❓）」改成指向本設計 |

## 17. 和之後工作的關係

- #401（LKG）會改 autocommit 的試用流程。本修改只動已提交開機的那一段（`sl7_committed_boot`），會保留。#401 設計時要沿用「轉 TERM 給 batman-slot 子程序」，並知道「試另一槽」現在由 boot-tidy 觸發。
- #405 剩下的程式項目（簽章中斷的重新設計、p6 預載等）不碰 `slot_lock` 和 `try_other`。

## 18. 審查紀錄

| 輪 | 版本 | 結果 | 摘要 |
|---|---|---|---|
| 1 | v1 | REJECT | 7 個設計 MAJOR、6 個 MINOR，全部屬實。其中 #4（tryboot-other 會落在 write 與 arm 之間）我當時判為「屬實、今天就有」，**這個判斷是錯的**（§4.8）。詳見 `-v3-history.md` §18 |
| 2 | v2 | REJECT | 2 個設計 MAJOR，都出在 v2 新加的機制：`BATMAN-VERIFIED` 拒絕會讓節點卡在死路、300 秒重讀保證不了時間；另有 5 個 MINOR。屬實；v3 拿掉這兩個機制 |
| 3 | v3 | REJECT，**停止規則生效** | 1 個設計 MAJOR：f5 開機時 `bootinfo B` 排在 boot-tidy 與 tryboot-other 之間，求救只等 3 秒；另有 9 個 MINOR。三輪的 MAJOR 都出在 tryboot-other 和鎖的關係；根源是「開機整理拆成兩次拿鎖」。重做前例調查（apt frontend 鎖）後交給擁有者 |
| — | — | **擁有者決定（2026-12-18）** | 選「一次拿鎖做完」 |
| 4 | v4 | 待審 | 第 3 輪 MINOR 的處理：#2 → §4.8 改寫不變式並補測試；#3 → §4.8「已知且接受」；#4 → §8、§10、T-L9；#5 → §4.1 列出 precheck-node／arm；#6 → §10 更正；#7 → §4.5 改寫並補 T-H1 的條件；#8 → §4.3、§14 實作清單；#9 → §4.2 `AC SL7-SKIP`、T-L10；#10 → §4.6 只在 bench 映像生效 |
