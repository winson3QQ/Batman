# #405 boot-tidy 搶不到 slot 鎖 — 設計 v3

狀態：草稿，第 3 輪審查（2026-12-18）。上層：#405 清單「boot-tidy 幾乎每次開機都沒做到」；設計 `405-signed-boot-design-v3.md`（2026-12-12 凍結）的 L4 與 §3.2。前兩版：`405-tidy-lock-design-v1-history.md`、`405-tidy-lock-design-v2-history.md`；兩輪審查與處理見 §18。

v3 相對 v2：拿掉 v2 新加的兩個機制。一個是 `tryboot-other` 的 `BATMAN-VERIFIED` 拒絕，它守的路徑在正式環境走不到，反而會造成永久拒絕。另一個是 helper 的 300 秒重讀，它保不住自己承諾的時間。快取變舊這件事改成寫明影響並接受；守住它的是一條既有的規則（寫槽前一定重讀），用測試固定。

## 1. 問題（真機重現，當場看到拿鎖的人）

45d7，firmware main `dbfc0dc3`（建置 27），A 槽已提交。原始紀錄在 `405-tidy-lock-evidence/`。

**開機中當場紀錄（`tr0.txt`、`tr0b.txt`）**：放一支 bench 用的暫時 init 腳本（`S10`，`nice 19`，`w14.sh`），開機頭 60 秒內持續讀 `/proc/locks`，持有者一換就記一行，並列出開著鎖檔的程序。做完已移除，`/etc/rc.d` 無殘留。連續 5 次開機，boot-tidy 5 次都 rc 14：

| 開機 | 第一個持有者 | 空檔（秒） | 第二個持有者 | boot-tidy 放棄（秒） |
|---|---|---|---|---|
| 5d273dd7 | 23.80–25.66 | 0.10 | 25.76–29.01 | 28 |
| 26554657 | 23.94–25.84 | 0.05 | 25.89–28.39 | 27 |
| 63f44266 | 23.82–25.64 | 0.07 | 25.71–30.51 | 28 |
| c154d48b | 23.82–25.90 `bootinfo A` | 0.84 | 26.74–29.04 `bootinfo B` | 28 |
| 26dd8101 | 23.75–25.67 `bootinfo A` | 0.86 | 26.53–28.76 `bootinfo B` | 28 |

前三次只記到 `/proc/locks` 的 pid；那是 busybox `flock` 的子程序，已經結束，讀不到命令列。後兩次改成記名字。`c154d48b` 第 25.90 秒那一行：鎖空著，`batman-slot boot-tidy`（正在 `sleep 1`）和 `batman-slot bootinfo B` 都開著鎖檔，結果 `bootinfo B` 先拿到。也就是 boot-tidy 先來，卻被晚來的人插隊：每秒試一次的輪詢不排隊。

**較早的紀錄**：手動重開 4 次，3 次記到 rc 14。第 4 次的 logread 被我的 ssh 輪詢洗掉，`boot4.txt` 是空的，那次結果不明，不能算「沒發生」。45d7 的 `ota-trace.log` 裡 `cmd=boot-tidy rc=14` 有 100 行，但不能拿 `BOOT` 行數（147）當分母：試用開機、跳過、舊映像都不跑 boot-tidy；而且 boot-tidy 成功時多數規則不寫 trace。所以 trace 只證明「很多次」，比例以上面的 5/5 為準。

**只有鎖擋住它（`tr1-neg-1.txt`）**：在 A 槽 p1 放 `BATMAN-TRYOTHER` 後重開，boot-tidy rc 14、標記留著。開機後手動跑 `batman-slot boot-tidy`，rc 0，trace 記 `SLOT TRYOTHER-CLEARED why=verdict valid`，標記清掉。

**空閒時的時間**（手動 `batman-slot <verb>`，前後讀 uptime）：`bootinfo A` 0.79 秒、`bootinfo B` 1.3 秒、`boot-tidy` 1.71 秒。開機時兩次 bootinfo 各約 2 秒（見上表）。

**原因**：
- `slot_lock` 拿不到鎖時只試 4 次，間隔 1 秒（`feed/batman-provision/files/usr/sbin/batman-slot:113-121`）。
- helper 一啟動就跑第一次 tick（`feed/batman-prov/src/cmd/batman-provhelper/main.go:345-347`），讀還沒快取的兩槽 bootinfo（`node/updwork.go:916-920`、`node/update.go:238-243`），每讀一次拿一次鎖。
- autocommit 在 helper 之後約 1–2 秒叫 boot-tidy，收到 rc 14 只記一行（`feed/batman-provision/files/usr/bin/batman-autocommit:378`）。
- 設計 v3 的 L4（`405-ladders.mmd:119-120`）假設 rc 14 很少，下次開機再問就好。真機上它每次開機都發生。

**為什麼之前的測試都沒看到**：CI 的 boot-tidy 測試都在沒有 helper 的環境跑。每日驗證（`scripts/dv/slot-floor-255.sh:35-40`）在開機很久之後才手動跑 boot-tidy，那時鎖是空的。我 12-17 已經在實驗紀錄裡看到這一行，標了 ❓ 沒有查（`405-bootloader-experiments.md:143`）。測試缺的是「開機時兩個元件同時跑」這個組合，§15 用真機重開補上。

## 2. 影響

下面三件事只有 boot-tidy 會做，而且都要先拿到鎖：

| 工作 | 沒做的後果 | 嚴重度 |
|---|---|---|
| 另一槽版本低於下限時停用它（§3.2 規則 6） | 開機程式自己退回時可能開進低於下限的舊版（E4b；E10：11-17 版會在 boot.img 失敗後找下一個分割區）。更新路徑上有 `rollback`／`tryboot-other` 自己比版本（`batman-slot:1474`），但開機程式退回不經過它們，停用就是為這條路設的 | 安全（R77、L9） |
| 補完被中斷的停用（規則 2、5）、標記 root 壞掉的槽（規則 4） | 另一槽停在半停用，或 root 壞了沒標記；halow-status 槽狀態行不對；開機程式退回時可能開進 root 壞掉的槽 | 可用性 |
| 健康時清掉 try-other 標記（`batman-slot:1401-1405`） | 之後真的遇到 `f5 too-new`／`f5 broken` 時，`tryboot-other` 看到舊標記就拒絕（`batman-slot:1466`）。f5 節點不收更新（`255-sl7-slots.md` §8a；`OTAGate`，`node/maint.go:276`），`tryboot-other` 是它唯一的自動出路 | 可用性（f5 復原） |

補充：每日驗證會在 bench 節點手動跑 boot-tidy，所以這些規則在 bench 上並非從沒跑過，只是不在開機時跑。

## 3. 先前技術（Prior art）

開機時兩個服務搶同一把鎖，已知有三種做法：

1. **拿鎖的一方設「最多等多久」，等的時候阻塞在鎖上**。例如 apt 的 `DPkg::Lock::Timeout`，就是為了開機時 cloud-init 和 `apt-daily` 搶 dpkg 鎖而加的（Ubuntu bug 1693361：<https://lists.ubuntu.com/archives/foundations-bugs/2021-November/464192.html>；Debian deity：<https://lists.debian.org/deity/2023/10/msg00012.html>）；`flock(1) -w`（<https://man7.org/linux/man-pages/man1/flock.1.html>）也是。
2. **呼叫方遇到「忙」就重試**，例如 unattended-upgrades 早期（Launchpad 1260041：<https://launchpad.net/bugs/1260041>）。呼叫方要分得出「暫時忙」和「一直忙」。
3. **服務排序**：systemd `After=`、procd START。

**採用 1 的結構**（等待的規則放在鎖的擁有者 `batman-slot`），**但用輪詢，不用阻塞**：

- 規則放在擁有者，呼叫方就不必分辨 rc 14 的兩個來源：一個是拿不到鎖；另一個是另一槽外層掛在別處（`batman-slot:458`），那要重開才會好，等也沒用。
- busybox `flock` 沒有 `-w`（45d7：`Usage: flock [-sxun] FD`），節點上也沒有 `timeout` 指令（`bt14/procd-stop.txt`），沒有小數 `sleep` 或 `read -t`。要做阻塞版，就得自己寫看門程序去殺卡住的 `flock`，多一個子程序，也多一組中斷情況。
- 輪詢不排隊，§1 已看到一次被插隊。開機時跟 boot-tidy 搶鎖的有：helper 啟動時的兩次 bootinfo；App 的 `update.check`（`precheck-node` 加一次重讀，helper 全域每 10 秒最多一次，`node/update.go:35`、`:326-333`）；tick 的 disarm（`updwork.go:906-913`）；helper 若一直當機重啟，每次重啟各讀兩次。每次都只拿幾秒，輪詢在 180 次內總會碰到空檔。真正擋得住它的只有寫入（數分鐘），那種情況本來就應該等。
- 不用排序（3）：autocommit 刻意不依賴啟動順序（`/etc/init.d/batman-autocommit:3-4`），而 helper 何時讀 bootinfo 由它自己的 tick 決定。

調查中沒有遇到專利。這是一般的有限等待。

## 4. 修法

### 4.1 boot-tidy 等鎖最多 180 秒

`slot_lock` 加一個參數：最多試幾次（間隔 1 秒），不給就是現在的 4 次。只有 `boot-tidy` 給 180。

上限的推法（從「等太久的代價」和「最壞的正常持有者」推）：

- **等的代價**：autocommit 這個一次性程序多活幾分鐘；它在已提交的開機上沒有別的工作（`batman-autocommit:392` 之後就 `exit 0`）。每日驗證那一段的 ssh 時限要放大（§6）。關機時要能停（§4.3）。
- **最壞的正常持有者**：helper 一次 bootinfo 30 秒逾時（`node/update.go:40`）。之後 `stopGroup` 先送 TERM；`batman-slot` 有 TERM 處理（`batman-slot:189`），所以算「清理中」，最多再過 30 秒才 KILL（`provstore/exec.go:143-151`、`:160-166`）。一次最多 60 秒，兩槽依序就是 120 秒；180 秒涵蓋這個情況，另加餘裕。
- **不涵蓋的**：卡在不可中斷 I/O（D 狀態）的 `dd`，KILL 也收不掉，鎖會一直在。那時卡片本身有問題，boot-tidy 讀同一張卡也會卡住。等 180 秒後放棄，下次開機再問，和今天一樣。
- **App 在開機頭幾分鐘開始寫入**：寫入超過 180 秒時，boot-tidy 放棄（rc 14），下次開機再問；寫入期間絕不整理另一槽，這是既有原則（`255-sl7-slots.md:223`）。寫入較短時，boot-tidy 可能在 `write` 和 `arm` 之間拿到鎖，見 §10 L4a。

### 4.2 tryboot-other 不改

`tryboot-other` 維持 4 次，因為它在 autocommit 裡緊接在 boot-tidy 之後（`batman-autocommit:379-383`），boot-tidy 已經等過 helper 啟動時的那段搶鎖。

v2 在這裡加了一個拒絕：「另一槽有本次開機的 `BATMAN-VERIFIED` 就不試開」。理由是怕 `tryboot-other` 落在 `write` 和 `arm` 之間，試開一個沒經擁有者核准的映像。第 2 輪審查指出，這個空檔在正式環境不會發生；我照原始碼核對，屬實：

- 寫槽（`write`、`apply`、`arm` 都先跑 `node_checks`）要過 `ota_gate`（`batman-slot:566-577`）。helper 的 `OTAGate` 只在本次開機裁決為 `valid` 時放行（`node/maint.go:276`）。
- `tryboot-other` 要本次開機的裁決是 `f5 too-new` 或 `f5 broken`（`batman-slot:1464-1465`）。
- 一次開機中裁決只會變嚴，`valid → f5` 被拒（`converge/converge.go:645-662`）。

所以同一次開機裡不可能既寫槽又 `tryboot-other`。唯一的例外是 bench 映像加操作員旁路（`allowed NO_MAINT && bench_rom`，`batman-slot:538-543`），那是操作員刻意的行為。這三條不變式已有測試：f5 時 OTA 閘門拒絕（`node/sl3_s6_test.go` `TestS6OTAGate`），`valid → f5` 被拒（`converge/runtime_test.go:494`、`converge/converge_test.go:634`）。本設計把這些測試列進追溯表（T-I1），作為「tryboot-other 不會碰到 OTA 空檔」的依據。

v2 那個拒絕還有一個害處：寫入第 10 步（`batman-slot:1130`）若斷電，`BATMAN-VERIFIED` 會留下格式不全的內容。v2 把壞檔當成「有」，結果每次開機都會拒絕，而 f5 節點又不收更新，無法清掉它，就成了永久死路。拿掉它。

### 4.3 autocommit 把 TERM 轉給正在跑的 batman-slot

procd 停服務時只送訊號給主程序，子程序收不到（45d7 實測，`bt14/procd-stop.txt`：測試服務的子程序在 `stop` 後 6 秒仍在，也沒收到 TERM）。今天 boot-tidy 只等 3 秒，影響很小。改成等 180 秒後，關機時 autocommit 被停，batman-slot 會變成孤兒繼續等，可能在關機途中（別人的寫入被殺、鎖放開後）才開始整理。

改法：`sl7_committed_boot` 在背景跑 `batman-slot boot-tidy` 和 `tryboot-other`，記下 pid 後 `wait`。這段期間 autocommit 掛一個 TERM 處理：把 TERM 轉給那個 pid，等它結束，再以 143 結束。正式執行的 autocommit 今天沒有 TERM／INT 處理，只有 dry run 有（`batman-autocommit:285-287`），所以這是新加的，只在這一段有效，結束後移除。INT 不轉：非互動的 ash 啟動背景程序時會忽略 SIGINT，子程序接不到。

batman-slot 收到 TERM 時：還在等鎖就直接結束（`batman-slot:189`）；已拿到鎖、正在整理，就照既有的中斷列處理（v3 L4 中斷表：EXIT trap 卸載外層）。tryboot-other 被 TERM 打斷的位置見 §9。

### 4.4 trace

寫進 p6 的 `ota-trace.log`（用 `st`／`otalog`，不寫 kmsg）：

- `SLOT LOCK-WAITED cmd=boot-tidy s=<秒>`：試超過 4 次才拿到鎖時記一行。
- `SLOT TIDY result=<acted|nothing|deferred> rule=<編號或 marker> why=<單字> waited=<秒>`：在已提交的開機上，boot-tidy 每次跑完都記一行。三種結果：
  - `acted`：動了另一槽，或清了標記；
  - `nothing`：看過了，沒事要做；
  - `deferred`：有事但這次不做，例如供電低、讀不到、讀不到開機程式版本、外層掛不起來。

照 `otatrace.sh` 的規則，trace 呼叫不放在「回傳值會被用到」的函式最後一行。

### 4.5 helper 的槽資訊快取：不加新機制，寫明影響並接受

helper 啟動後讀過兩槽就快取下來，之後只在讀取失敗時才重讀（`slotStale`，`node/update.go:238-243`；tick 用 `slotInfoOf(s, false)`，`updwork.go:918`，`update.go:194`）。boot-tidy 修好後會在 helper 讀完之後才改另一槽，所以快取會變舊。每日驗證或操作員手動跑 boot-tidy／`test-invalidate` 時，今天就已經是這樣。

讀這個快取的有三處：

| 讀者 | 讀什麼 | boot-tidy 改的會不會影響它 |
|---|---|---|
| 健康檢查的 ble-ok `ConfigOK`（`main.go:319` → `BootConfigSectionsOK`，`updwork.go:939-962`；`slotCfgOK`，`:963`） | 兩槽外層的 `CONFIG.TXT` 雜湊或 `[pi4]` 段 | **不會**：boot-tidy 的停用只改名 `BOOT.IMG`、清 root 開頭、寫 `BATMAN-BAD`（`invalidate_405`，`batman-slot:932-945`），不碰 `CONFIG.TXT` |
| 更新進度（`update.status`，`updwork.go:849`、`:883-888`） | 目標槽 `Bad`、`Verified` | **會**：只影響第 9 列（`254-p3-impl.md:419`）「上次寫入沒完成，另一槽已失效（reason 22）」。快取是舊的時，App 看到的是 phase 0、reason 0，而不是 22 |
| 寫槽前的檢查：`update.check`（`update.go:332`）、arm 前（`updwork.go:677`）、寫完（`updwork.go:282`） | 目標槽 | **不會**：這三處都用 `refresh=true` 重讀，所以寫槽的決定一定根據現況 |

接受的理由：受影響的只有一個顯示欄位，而且是另一件事的提示。reason 22 的意思是「上次寫入被中斷」，被中斷的寫入在下次開機 helper 讀取時本來就是 `bad=1`（寫入第 1 步就寫了 `BATMAN-BAD writing`），不受 boot-tidy 時序影響。boot-tidy 自己停用另一槽（低於下限、補完半停用）並不是「上次寫入沒完成」，顯示 0 反而是對的。舊快取在下次 `update.check` 時就更新（App 一查更新就重讀），helper 重啟也會更新。v2 的計時重讀保不住它承諾的時間，事件式失效（世代戳記）要新增一個跨元件介面，為一個顯示欄位不值得；若之後有讀者要靠這個快取做決定，再另開設計。

## 5. 擁有權

| 資源 | 唯一的擁有者 | 其他人 |
|---|---|---|
| slot 鎖 `$RUNDIR/batman-slot.flock` | `batman-slot`：每個實例輪流持有，等多久也由它決定 | helper、autocommit、DV 只呼叫 `batman-slot`。`slot_busy`（`rundir.sh:53-61`）在子 shell 裡短暫拿共享鎖做測試，呼叫它的是 autocommit 的試用流程（`batman-autocommit:92`、`:222`、`:235`、`:684`） |
| 另一槽外層、root 開頭、`BATMAN-VERIFIED` | `batman-slot`（拿到鎖時）：`write`、`apply`（經 `write_slot`，`batman-slot:780` → `:1130`）、boot-tidy、`test-invalidate` | 不變 |
| try-other 標記 | `batman-slot` | 不變 |
| trace 新行 | `batman-slot` 寫 | 操作員、驗證腳本讀；halow-status 的過濾式（`halow-status:239`）不含這兩個字 |
| 正在跑的 batman-slot 子程序 | autocommit：啟動它、轉 TERM、等它結束 | procd 只管 autocommit |
| helper 的槽資訊快取 | helper | 不變 |

## 6. 契約

| 介面 | 寫的人 → 讀的人 | 格式與意義 | 缺、舊、壞時 | 誰寫得了 | 讀方與測試 |
|---|---|---|---|---|---|
| `batman-slot boot-tidy` 結束碼 | batman-slot → ① autocommit `sl7_committed_boot`（`batman-autocommit:378`）② 每日驗證 `scripts/dv/slot-floor-255.sh:35-40`（`sl_ssh … 120`，`daily-validation.sh:396`）③ 操作員 | 0 做完；14 等 180 秒仍拿不到鎖，或另一槽外層掛在別處；17／18 `assert_fw_sane` 拒絕。**改變**：rc 14 前最多等的時間從 3 秒變成 180 秒 | ① 只記一行，下次開機再問（不變）② DV 這一段的 ssh 時限從 120 秒改成 300 秒；鎖被佔超過 180 秒時 DV 記 FAIL，附原因「slot lock held」，而不是 ssh 逾時 | root | ① T-L1；`tests/sl7/autocommit-sl7-255.sh` ② T-D2 |
| `batman-slot tryboot-other` 結束碼 | 同上（`batman-autocommit:382`；DV `slot-floor-255.sh:41-50`） | 不變 | DV 第 4 項把任何 rc ≠ 0 都當「拒絕」。boot-tidy 放棄後緊接的 rc 14 也會被算進去，T-D2 要檢查拒絕原因是裁決，不是鎖 | root | T-L3；T-D2 |
| `slot_lock`（被測試抽出） | batman-slot → `tests/prov-p1/s5-slot-lock.sh`（CI `ci.yml:271`，抽出 `slot_lock`，測 4 次、rc 14、rc 18） | 預設仍是 4 次；新參數可以不給 | 抽出的函式若呼叫 `st`／`otalog`，harness 要有替身 | root | s5-slot-lock 原有各列，加一列「給 180 次時，持有 2 秒的人放開後拿得到」 |
| 其他指令的 rc 14 | batman-slot → helper（`slotReason`，`node/update.go:58-59`）、platform-ab、操作員 | 不變 | 不變 | root | 既有；T-L4 |
| trace `SLOT LOCK-WAITED`、`SLOT TIDY` | batman-slot → 操作員、驗證腳本（T-R1–T-R3） | 一行一事件，格式同 `otatrace.sh` | p6 沒掛上就不寫（既有），不影響 boot-tidy 的結果 | root；有卡的人也能改（B8），trace 不是證據鏈（既有） | T-L5；`tests/405/status-405.sh` 加一列：這兩行不改變槽狀態行 |
| autocommit → batman-slot 的 TERM 轉送 | autocommit → batman-slot | autocommit 收到 TERM 時，把 TERM 送給記下的 pid，等它結束 | pid 已不在：`kill` 失敗不影響結束 | root | T-L6（真機用 `/etc/init.d/batman-autocommit stop`；CI 在 busybox ash 下跑） |
| 測試用、只能縮短的等待上限 | 測試 → batman-slot | 沿用 `fault()` 的兩種來源（環境變數、root 擁有的 `/tmp` 旗標，`batman-slot:101-104`），但這是第一個帶數值的測試開關，要在檔頭寫明 | 不是十進位整數、空的、或大於 180 → 用 180；有效時寫一行 trace | root | T-L2 |

## 7. 機制狀態機與閉環檢查

**儲存的值**：

| 值 | 位置 | 存活 | 寫的人 |
|---|---|---|---|
| slot 鎖是否被持有 | 核心 flock | 持有者和它的子程序都結束就消失（D 狀態的 `dd` 除外） | batman-slot |
| 另一槽狀態（`BOOT.IMG`、`BOOTOFF.IMG`、`BATMAN-BAD`、`BATMAN-VERIFIED`、root 開頭） | p1／p3、p2／p4 | 持久 | batman-slot |
| try-other 標記 | p1 | 持久 | batman-slot |
| trace 行 | p6 | 持久 | batman-slot |
| helper 的槽資訊快取 | helper 記憶體 | helper 重啟就沒了 | helper |

**狀態**：沒有新的狀態。「boot-tidy 在等鎖」是最多 180 秒、會自己結束的一個步驟，畫成流程圖（§9）。另一槽的狀態圖 `405-slot-states.svg` 不變。改變的是「已提交的開機 → boot-tidy 套用規則」這些箭頭會真的發生（今天開機時幾乎不發生）。

**循環**：

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| 等鎖迴圈 | 計數每次加 1 | 180 次，之後 rc 14 |
| 每次開機 boot-tidy 都 rc 14 | 修好後，只有開機頭 3 分鐘內一直有人拿著鎖才會再發生 | 一次開機最多一次 |
| 停用 → 重開 → 再停用 | 看到 `BATMAN-BAD` 就不再動（既有規則 2、5） | 不變 |
| tryboot-other → 試開 → 退回 → 再試 | 標記（既有）；健康時才清，f5 時不清 | 不變 |

**死路**：沒有新的。

## 8. 依賴元件在每個狀態做什麼

這裡的「狀態」主要是指：另一槽需要 boot-tidy 處理、但還沒處理。今天它幾乎一直留著；修好後到下一次已提交的開機（約第 30 秒）就結束。

| 狀態 | 依賴元件 | 持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽低於下限、還能開 | 開機程式（退回） | 已提交的槽開不起來時，可能開進它 | 槽狀態行顯示版本 | 下一次已提交的開機停用它 | T-R2 |
| 同上 | `rollback`、`tryboot-other` | 自己比版本，拒絕 | 拒絕訊息 | 同上 | 既有 slot-floor-255 |
| 同上 | helper 寫入 | 照常覆寫 | 進度 | 寫入完成 | 既有 |
| 半停用（`– H –`、`– – –`） | 開機程式 | 沒有 `BOOT.IMG` 就跳過（E4a） | 槽狀態行 | 下一次開機補完 | 既有 S5、S6；T-R2 |
| try-other 標記留著、節點健康 | `tryboot-other` | 拒絕 | autocommit log | boot-tidy 清掉 | T-R1 |
| boot-tidy 剛改了另一槽 | helper 快取 → 更新進度 | 第 9 列 reason 22 不會出現（§4.5 說明為何可接受） | App 顯示 phase 0 | 下次 `update.check`，或 helper 重啟 | T-H1 |
| 同上 | helper 快取 → ble-ok `ConfigOK` | 不受影響（不碰 `CONFIG.TXT`） | 無 | — | T-H1 第 2 段 |
| 同上 | helper 快取 → 寫槽前的檢查 | 不受影響（`refresh=true`） | 無 | — | T-H1 第 3 段 |
| boot-tidy 在等鎖（≤ 180 秒，步驟） | helper | 它的 bootinfo、寫入、arm 可能先拿到鎖；boot-tidy 拿到後，helper 的下一個呼叫 rc 14 → E_BUSY，60 秒後再讀（既有）；arm 撞上時 App 看到「忙」（`updwork.go:677-679`） | App 偶爾看到「忙」 | boot-tidy 結束（約 2 秒） | 既有；T-L1；T-L7 |
| 同上 | autocommit | 等子程序；收到 TERM 就轉送 | 無 | 子程序結束 | T-L6 |
| 同上 | DV | 等，最多 180 秒 | DV 那一段變慢 | 同上 | T-D2 |
| 同上 | 關機 | autocommit 先被停（K01）→ 轉 TERM → batman-slot 結束 | 無 | 立即 | T-L6 |

## 9. 中斷表

等鎖的流程：`exec 9>>鎖檔` → `flock -n 9` → 失敗就 `sleep 1`、計數加 1 → 到 180 次就 `die_c 14`。訊號若在 `sleep 1` 期間到達，最多晚 1 秒處理（ash 要等前景的子程序結束才跑 trap）。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 等鎖時斷電 | 什麼都沒寫；鎖是核心狀態 | 下次開機重來 |
| 等鎖時 TERM（關機：procd 停 autocommit → autocommit 轉送） | `trap 'exit 143' TERM`（`batman-slot:189`）→ EXIT trap（`:188`）刪掉自己的 MBR 暫存檔（在 RUNDIR，`batman_tmp`，`:84`、`:176`）；沒有掛載；fd 9 跟著程序關閉 | 下次開機重來 |
| 等鎖時 INT／HUP／PIPE（操作員手動跑時） | `batman-slot:190-192` 的 trap → 130／129／141，同樣經過 EXIT trap，結果同上 | 同上 |
| 等鎖時 KILL | 沒持有鎖；RUNDIR 裡的 MBR 暫存檔留下（tmpfs，重開就清） | 同上 |
| autocommit 被 KILL（procd 停止逾時） | TERM 先轉送過了。若轉送前就被 KILL，batman-slot 變成孤兒，繼續等到上限或拿到鎖 | 拿到就照常整理；關機最後的 kill-all 會送 TERM 給它 |
| TERM 打到正在跑的 `tryboot-other`（新路徑：以前孤兒不會收到） | 若落在 `arm_tryboot` 之後、標記寫入之前（`batman-slot:1481-1483`）：tryboot 旗標已設、標記沒寫。這和既有的斷電列相同（v3 §4.1 的中斷列：下次開機是試用，結果決定去留；沒標記 = 還能再試一次，上限是標記） | 既有 |
| 拿到鎖之後被中斷（boot-tidy） | 不變：v3 L4 的中斷列 | 不變 |
| 等滿 180 秒 | rc 14、一行 trace | 下次開機 |

## 10. 跨元件對話（階梯圖）

基準檔 `405-ladders.mmd` 改三處，跟實作 PR 一起改：

1. L1 的 `batman-slot` 參與者：「others wait 3 s then rc 14」改成「boot-tidy waits up to 180 s, other verbs 3 s, then rc 14」。
2. L4（拿到鎖之後的規則）：「lock held → rc 14, asked again next boot」改成「lock held for 180 s → rc 14」，並加上 `SLOT TIDY` 結果行。
3. 新增 **L4a**：開機時 helper ↔ autocommit ↔ 鎖。

L4a（每條線的限制和出處寫在線名上）：

```
helper (root; tick at start then every 4 s, main.go:345-347; bootinfo 30 s + stopGroup ≤ 30 s, update.go:40, exec.go:143-166;
        update.check ≤ 1 per 10 s helper-wide, update.go:35; tick disarm, updwork.go:906-913)
batman-slot bootinfo / precheck-node / write / arm (root, private mount ns; 4 tries)
kernel flock on $RUNDIR/batman-slot.flock (root 0700; no queue for -n polling)
autocommit (one-shot, START=99; SL7_WAIT 120 s; forwards TERM to its child)
batman-slot boot-tidy (root; up to 180 tries, 1 s apart)

 ~23.8 s helper → bootinfo A → holds ~2 s
 ~25   s autocommit → boot-tidy → busy → sleep 1 …
 ~25.7 s lock free; bootinfo B (polling too) may win → holds ~2 s        (seen: c154d48b, 26dd8101)
 ~28   s boot-tidy → takes the lock → rules → SLOT TIDY result=… → rc 0
         autocommit → (f5 only) tryboot-other → 4 tries → arm → reboot
```

| 情況 | 結果 | 結束時各方的認知 vs 實際 |
|---|---|---|
| helper 兩次 bootinfo 正常（各約 2 秒） | boot-tidy 等約 3–5 秒後做完 | autocommit 認為「做完」，實際也做完。helper 快取是整理前的狀態，影響見 §4.5 |
| helper 的 bootinfo 卡住 | 每次最多 60 秒被收掉；boot-tidy 最多約 120 秒後拿到 | 一致 |
| 卡片 I/O 卡住（D 狀態） | 180 秒後 rc 14 | autocommit 認為「沒做」，實際也沒做 |
| helper 中途重啟，或一直當機重啟 | 舊子程序被收掉，新 helper 再讀；每次重啟多兩次持鎖，都很短 | 一致；180 次內有空檔 |
| App 在開機頭 3 分鐘內 `update.check` | precheck-node 加一次重讀，各幾秒 | 一致 |
| App 在開機頭 3 分鐘寫入，且超過 180 秒 | boot-tidy 180 秒後 rc 14 | 一致；下次已提交的開機再整理 |
| App 寫入較短，boot-tidy 在 `write` 和 `arm` 之間拿到鎖 | boot-tidy 看的是剛寫好的另一槽：有 `BOOT.IMG`、root 是 squashfs、版本已由 `DecideWithFloor` 檢查過（`update.go:322`），所以 `result=nothing`；擁有者的 `arm` 若同時撞上，重讀 rc 14 → App 看到「忙」，重試即可 | 一致（T-L7） |
| boot-tidy 先拿到，helper 的 bootinfo 撞上 | helper 那次 rc 14 → 60 秒後再讀（既有） | 一致 |
| 關機途中 | autocommit 轉 TERM，batman-slot 結束 | 一致，不留孤兒 |
| 對方被入侵（另一個 root 程序一直拿著鎖） | 每次開機 180 秒後 rc 14 | 這是信任區內部（root 對 root），不跨邊界；root 本來就能直接改槽 |

信任邊界：整段都在 root 信任區內。B15（非 root 的本地程式 ↔ helper／RUNDIR）：非 root 打不開 RUNDIR（root 0700），拿不到也佔不住這把鎖（T-S1）。

## 11. 安全

- **資產與角色**：資產是「低於下限的舊版不會被開進去」（R77、L9），以及 f5 復原的可用性。
  - 遠端攻擊者：沒有新的輸入。
  - 本地非 root 程式：拿不到鎖，無法讓 boot-tidy 一直等到放棄（T-S1）。
  - 被入侵的元件（root）：本來就能改槽，等鎖不是保護。
  - 實體取得卡片：不變（B8）。
  - 供應鏈：不變。
  - 我們自己的失誤：誤把其他指令也延長，App 操作會卡住（T-L4）；測試開關被設成怪值而永遠等下去（T-L2 的壞值列）。
- **攻擊面變化**：沒有新的檔案、連接埠或設定。新增一個只能縮短等待上限的測試開關（§6 最後一列），壞值一律回到 180。照專案慣例，環境變數視為可信，因為只有 root 能設定 batman-slot 的環境。
- **權限**：不變，root。
- **秘密**：無。
- **失敗方向**：等不到 → 不整理。這是 fail-safe：別人在寫槽時絕不動另一槽。
- **負向測試**：T-S1：nobody 打不開鎖檔。T-L2：鎖一直被拿著 → 上限後 rc 14，另一槽沒被動過；測試開關給壞值 → 仍是 180。

### DFD 與信任邊界

涉及的邊界：B15（非 root ↔ helper／RUNDIR），以及 B8（卡片實體，不變）。涉及的流程：F14（更新組織節點的軟體），boot-tidy 是這個流程在節點上的收尾。沒有新的元素、流程或邊界。需求：R77（版本下限），R71（間接）。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| slot 鎖（B15 內側） | — 只有 root 打得開 | — 核心狀態 | — 不記誰拿過；LOCK-WAITED 記等了多久 | — 無資料 | 非 root 佔不了鎖；root 可以，但 root 是 TCB | — |
| boot-tidy 等鎖步驟 | — 不接受輸入 | — 等待時不寫 | `SLOT TIDY result=` 讓現場看得出有沒有做 | — | 最多拖慢 autocommit 180 秒；關機時轉 TERM | — |
| 測試開關 | — 只有 root 能設 | 只能縮短，壞值回到 180 | 有效時記一行 trace | — | 縮到最短仍等 1 次 | — |
| trace 新行（p6，B8） | 有卡的人可偽造（既有） | 同左 | 同左 | — 不含秘密 | — | — |

## 12. 生命週期

| 路徑 | 今天 | 修改後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、認領前） | helper 先讀 bootinfo → boot-tidy 多半 rc 14 | 等到鎖後做完；新卡的另一槽通常是空的或同版，`result=nothing` | T-R1 在新燒的卡上再跑一次 |
| 一般開機 | 多半 rc 14 | rc 0，記一行 `SLOT TIDY` | T-R1、T-R3 |
| 正常停止（關機） | autocommit 被停；batman-slot 3 秒內自己結束 | autocommit 轉 TERM，batman-slot 立即結束 | T-L6（真的跑 init.d stop） |
| 重開 | 同一般開機 | 同上 | T-R3（20 次） |
| 升級（OTA 試用，以及提交後的第一次開機） | 試用開機不跑 sl7（`batman-autocommit:389-392`）；提交後第一次開機多半 rc 14 | **從提交後第一次開機起，每台節點每次開機都會真的套用 boot-tidy 的規則**。先用 §14 的唯讀預覽看每台會做什麼 | T-P1（預覽）；T-R2 |
| 退回 | 不跑 sl7 | 同左 | 既有 |
| 降版到沒有這個修改的版本 | — | 回到 4 次。沒有新的持久格式（trace 新行舊版不讀） | 不需要 |
| 當機或重複當機 | 被殺的 batman-slot 沒拿著鎖時沒有影響 | 同左；helper 一直當機重啟時，每次重啟多兩次持鎖，仍有 180 秒上限 | T-L2 |
| 斷電、斷網 | 等鎖時斷電沒有影響；斷網無關 | 同左 | §9 |
| 依賴元件重啟（helper） | 鎖跟著程序消失 | 同左 | L4a |
| 依賴元件活著但不服務（helper 的 bootinfo 卡住、App 寫入很久、卡片 I/O 卡住） | boot-tidy 3 秒後放棄 | bootinfo 卡住：最多約 120 秒後拿到；寫入很久或 I/O 卡住：180 秒後放棄，下次開機再來 | T-L2 |
| 每個平台 | Pi 4（bcm2711）。Pi 3 不再量產支援（擁有者 2026-12-12）；非 pi4 的 boot-tidy 走同一個 `slot_lock`，行為相同 | 同左 | Pi 3 不實測（擁有者決定） |

## 13. 交互作用表

### 指令 × 欄位

| 指令 | 寫的欄位 | 秘密？ | 來自網路？ | 可還原？ |
|---|---|---|---|---|
| boot-tidy | 另一槽外層檔名、`BATMAN-BAD`、root 開頭（既有）；刪 try-other 標記；trace `LOCK-WAITED`、`TIDY`（新） | 否 | 否 | 停用要靠下一次寫入才還原；trace 只增不減 |
| tryboot-other | 不變 | 否 | 否 | 既有 |
| autocommit | 不寫新欄位，只轉送訊號 | 否 | 否 | — |

### 功能 × 功能

| 功能 A | 功能 B | 互動 | 處理 |
|---|---|---|---|
| boot-tidy | helper 啟動時讀 bootinfo | 搶鎖（本單） | boot-tidy 等，最多 180 秒 |
| boot-tidy | App OTA 寫入 | 搶鎖 | 寫入長：180 秒後放棄；寫入短：在 write 與 arm 之間 `result=nothing`；寫入期間絕不整理 |
| tryboot-other | OTA 的 write／arm | 同一次開機不會同時發生（f5 不收更新、裁決只會變嚴） | 不變；T-I1 固定這條不變式 |
| tryboot-other | helper 啟動時讀 bootinfo | 搶鎖 | 排在 boot-tidy 之後，已經等過 |
| boot-tidy 等待 | 關機 | procd 不送訊號給子程序 | autocommit 轉 TERM |
| boot-tidy 改另一槽 | helper 快取 | 快取變舊 | 接受（§4.5）；寫槽前一定重讀 |
| boot-tidy 等待 | 每日驗證 | DV 的 ssh 時限 120 秒 | 改成 300 秒；鎖被佔時明確記 FAIL |
| boot-tidy 規則真的會跑 | bench 實驗、runbook 刻意做出的另一槽狀態 | 會被整理掉 | §14 清點；實驗前照 `405-bootloader-experiments.md:141` 先放實驗用 `BATMAN-BAD` |
| trace 新行 | #41 T41-4（overlay 寫入量） | trace 在 p6，不在 overlay | 不影響 |
| trace 新行 | halow-status 槽狀態行 | 過濾式不含新字 | status-405 加一列確認 |

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 開機時拿鎖的是 helper 的 `bootinfo A`、`bootinfo B` | **真機當場紀錄** `405-tidy-lock-evidence/tr0b.txt`（兩次開機記到名字）、`tr0.txt`（三次開機記到時間），共 5/5 |
| helper 一啟動就讀兩槽 bootinfo，成功後不再讀 | `main.go:345-347`；`updwork.go:916-920`；`update.go:194`、`:238-243` |
| helper 的一次 bootinfo 最壞約 60 秒才放開鎖 | `update.go:40`；`provstore/exec.go:143-151`、`:160-166`；`batman-slot:189`（有 TERM 處理，算清理中） |
| 鎖跟著程序（含子程序）消失 | `batman-slot:105-108`；flock(2)：鎖屬於 open file description |
| procd 停服務時不送訊號給子程序 | **真機** `405-tidy-lock-evidence/procd-stop.txt` |
| busybox 沒有 `flock -w`、`timeout`、小數 sleep 或 `read -t` | **真機** 45d7 |
| 非互動 ash 啟動的背景程序會忽略 INT | busybox ash 的行為（審查第 2 輪 #4）；T-L6 在 busybox ash 下驗證 |
| autocommit 呼叫 boot-tidy 時沒有時限；正式執行時沒有 TERM 處理 | `batman-autocommit:378`；`:285-287` 只在 dry run |
| 試用開機不跑 sl7 | `batman-autocommit:389-392` |
| 同一次開機不能既寫槽又 `tryboot-other` | `batman-slot:566-577`、`:1464-1465`；`node/maint.go:276`；`converge/converge.go:645-662`；測試 `TestS6OTAGate`、`converge/runtime_test.go:494` |
| boot-tidy 不碰 `CONFIG.TXT` | `invalidate_405`，`batman-slot:932-945` |
| 寫槽前一定重讀目標槽 | `update.go:332`；`updwork.go:282`、`:677` |
| halow-status 不讀 trace 新行 | `halow-status:239` |
| DV 在 120 秒的 ssh 內跑 boot-tidy 和 tryboot-other | `scripts/dv/slot-floor-255.sh:24`、`:35-50` |
| CI 抽出 `slot_lock` 來測 | `tests/prov-p1/s5-slot-lock.sh:3-4`、`:33`、`:56-60`；`ci.yml:271` |

**升級前的唯讀預覽（T-P1）**：修好後，每台節點在下一次已提交的開機都會真的套用規則。實作 PR 合併前，對每台 bench 節點（45d7；47ee、6c89 屬 v2.1，要先問）唯讀列出：另一槽的 `bootinfo`、`slot_info` 版本、和下限的比較、有沒有 try-other 標記，寫成表，預測第一次會做什麼。另外清點會刻意做出另一槽狀態的 bench 程序：`405-bootloader-experiments.md:139-141`（已知要先放實驗用 `BATMAN-BAD`）、私有 repo 的 runbook D1–D9、ab-selftest，每一項寫一句「會不會被整理掉、要怎麼避開」。

**實作清單**（結構不變的實作細節；每一項附一個會抓到它的測試）：

- `SLOT TIDY` 的 `rule`／`why` 字詞表在實作時定，status-405 的那一列把它固定。測試：T-L5。
- 測試開關的名稱和讀法：嚴格十進位、取最小值、壞值或空值用 180、有效時寫 trace。測試：T-L2 的三列（5 秒、垃圾值、空檔）。
- autocommit 的背景子程序在 dry run 不啟動（`batman-autocommit:367` 在 dry run 已直接返回）。測試：既有的 autocommit-sl7-255。
- autocommit-sl7-255 原本在 `bash -c` 下跑（`:33`、`:54`）；轉送 TERM 的那一列要改在 busybox ash 下跑。測試：T-L6 的 CI 部分。
- DV 第 4 項：拒絕原因要是裁決，不能是鎖。測試：T-D2。

## 15. 追溯表（實作前先有測試）

| 列 | 設計出處 | 測試 | 在建置 27／舊程式上的負對照 |
|---|---|---|---|
| T-R0 | §1：開機時拿鎖的是 helper 的 bootinfo | 真機開機紀錄器 | **已做**：5/5（`tr0.txt`、`tr0b.txt`） |
| T-L1 | §4.1：鎖被拿 5 秒，boot-tidy 等到後照做 | `tests/405/slot-write-405.sh`：背景 `flock` 拿 5 秒，另一槽是半停用狀態 → rc 0，`BATMAN-BAD` 寫了 | 舊程式 rc 14、沒寫 → FAIL |
| T-L2 | §4.1、§11：一直被拿著 → 上限到了 rc 14，另一槽沒動；測試開關只能縮短 | 同上，測試上限 5 秒；另外三列：設 999 → 仍以 180 計；設垃圾值 → 180；空檔 → 180 | 舊程式也是 rc 14（3 秒）；這幾列檢查「沒動」和開關的規則 |
| T-L3 | §4.2：tryboot-other 仍是 4 次 | 鎖被拿 10 秒 → 5 秒內 rc 14 | 舊程式通過（確認沒變） |
| T-L4 | §4.1：其他指令仍是 4 次 | 鎖被拿 10 秒 → `bootinfo B` 在 5 秒內 rc 14 | 舊程式通過（確認沒變） |
| T-L5 | §4.4：trace | T-L1 有 `LOCK-WAITED` 和 `TIDY result=acted`；沒等鎖時沒有 `LOCK-WAITED`；沒事做時 `result=nothing`；供電低時 `result=deferred` | 舊程式沒有這些行 → FAIL |
| T-L6 | §4.3、§9：關機時轉送 TERM | 真機：手動拿著鎖時重啟 autocommit 進入等待，再跑 `/etc/init.d/batman-autocommit stop` → 2 秒內沒有 `batman-slot boot-tidy` 程序。CI：autocommit harness 在 busybox ash 下跑，用替身 batman-slot 記錄有沒有收到 TERM | 舊 autocommit：替身沒收到 TERM → FAIL |
| T-L7 | §10：write 和 arm 之間跑 boot-tidy | slot-write-405 harness：write → boot-tidy → arm：arm 成功，trace `TIDY result=nothing` | 舊程式：boot-tidy 那一步做的事相同；這列檢查「不誤傷」 |
| T-I1 | §4.2：同一次開機不能既寫槽又 tryboot-other | 既有 `TestS6OTAGate`（f5 → 拒絕）、`converge/runtime_test.go:494`、`converge_test.go:634`（valid → f5 被拒）；列進追溯表，任何一個被改都要回來看本設計 | 既有測試的負對照 |
| T-S1 | §11：非 root 佔不住鎖 | 用 nobody 打開鎖檔 → 被拒 | 舊程式也通過（既有保護） |
| T-H1 | §4.5：快取變舊的影響只有 reason 22 | Go 單元測試（假 `UpdateSys`）：① 快取讀完後另一槽變 `bad=1` → `update.status` 第 9 列仍是 reason 0；呼叫 `update.check` 後變 22 ② `BootConfigSectionsOK` 不受影響 ③ arm 前重讀看到 `bad=1` → 拒絕 | ①③ 寫成現況的規格測試，在舊程式上就要通過；之後若有人改掉重讀，③ 會 FAIL |
| T-D1 | CI harness 抽出的 `slot_lock` | `tests/prov-p1/s5-slot-lock.sh` 原有各列，加新列 | 原有各列在新程式上仍要通過 |
| T-D2 | §6：DV | 鎖被佔 10 秒時，DV 的 slot-floor 段仍 PASS；佔超過上限時記 FAIL 並寫「slot lock held」；第 4 項的拒絕原因必須是裁決 | 舊 DV：時限 120 秒，第 4 項接受 rc 14 |
| T-R1 | §2：真機，健康時清掉標記 | 45d7：p1 放 `BATMAN-TRYOTHER` 後重開 → 標記不見，trace 有 `TRYOTHER-CLEARED`、`TIDY result=acted` | **已做**（建置 27）：標記留著、rc 14（`tr1-neg-1.txt`） |
| T-R2 | §2：真機，補完半停用的另一槽 | 45d7：B 槽做成 `– – –` 後重開 → `DISABLE-FINISHED` | 實作前先在建置 27 上記 3 次 |
| T-R3 | §7：每次開機都整理 | 45d7：重開 20 次，rc 14 為 0 次、`SLOT TIDY` 20 行 | 建置 27：5/5 rc 14（T-R0） |
| T-P1 | §12、§14：升級前預覽 | 每台 bench 節點的唯讀預覽表 | 不適用 |
| T-B1 | §10：基準階梯圖 | `405-ladders.mmd` 的 L1、L4、L4a 和本設計一致 | — |

## 16. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | 不改：沒有新的狀態或箭頭 |
| 階梯圖 `405-ladders.mmd` | L1 的參與者說明、L4 的 rc 14 那一格和結果行，新增 L4a（§10） |
| 威脅模型 `255-threat-model.md` | 邊界和流程不變；F14 那一列的 #405 註記加一句：boot-tidy 改成等鎖，見本設計 |
| 安全架構 `security-architecture.md` | 不改：沒有新的控制、秘密或邊界 |
| `405-signed-boot-design-v3.md` | L4 的中斷列和 §3.2 加註，指向本設計；`405-bootloader-experiments.md:143` 的「原因沒有查（❓）」改成指向本設計 |

## 17. 和之後工作的關係

- #401（LKG）會改 autocommit 的試用流程。本修改只動 autocommit 已提交開機的那一段（`sl7_committed_boot`），不動試用流程，會保留下來。#401 設計時要沿用「把 TERM 轉給 batman-slot 子程序」這個做法。
- #405 剩下的程式項目（簽章中斷的重新設計、p6 預載等）都不碰 `slot_lock`。

## 18. 審查紀錄

### 第 1 輪（v1，2026-12-18）：REJECT

7 個設計層級 MAJOR、6 個 MINOR。每一條我都先對照原始碼或真機核對，再決定怎麼改：

| # | 發現 | 核對 | 處理 |
|---|---|---|---|
| 1 | 開機時拿鎖的是誰，只是推論；取樣檔被誤讀 | 屬實 | 開機中當場紀錄 5/5（§1） |
| 2 | 上限的依據錯了：`stopGroup` 對有 TERM 處理的程序最多 30 秒才 KILL | 屬實 | 改由代價和最壞持有者推出 180 秒（§4.1） |
| 3 | 沒列出 DV 和 CI s5-slot-lock 這兩個讀者 | 屬實 | §6；T-D1、T-D2 |
| 4 | tryboot-other 等太久，可能在 write 和 arm 之間試開 | 我判為「屬實，而且今天就有」。**這個判斷是錯的**：第 2 輪指出同一次開機不可能既寫槽又 tryboot-other，我照原始碼核對後確認（§4.2） | v2 加了 `BATMAN-VERIFIED` 拒絕；v3 拿掉，改用不變式和既有測試（T-I1）。tryboot-other 維持 4 次的決定不變 |
| 5 | procd 停服務時，batman-slot 會變成孤兒 | 屬實（真機） | §4.3 |
| 6 | 規則會在每台節點真的開始跑 | 屬實（部分：DV 在 bench 上手動跑過） | §12、§14 T-P1 |
| 7 | helper 快取會變舊，沒有依賴列 | 屬實 | v2 用計時重讀，v3 改成寫明影響並接受（§4.5） |
| 8–13 | `TIDY-DONE` 不分結果、讀者寫錯、分母錯、輪詢會被插隊、訊號列寫錯、測試開關 | 屬實 | §4.4、§5、§1、§3、§9、§6 |

### 第 2 輪（v2，2026-12-18）：REJECT

2 個設計層級 MAJOR（都是 v2 新加的機制），5 個 MINOR。

| # | 發現 | 核對 | v3 怎麼處理 |
|---|---|---|---|
| 1 | `BATMAN-VERIFIED` 拒絕守的路徑在正式環境走不到；f5 節點不收更新，「拒絕過頭沒關係」的說法是錯的；寫入第 10 步若斷電，會讓每次開機都拒絕，成為永久死路 | 屬實（`batman-slot:566-577`、`:1464-1465`；`maint.go:276`；`converge.go:645-662`；`255-sl7-slots.md` §8a） | 拿掉；寫明不變式，引用既有測試（§4.2、T-I1）；擁有權表加上 `apply` |
| 2 | 300 秒重讀保不住它承諾的時間（25 + 120 + 180 > 300），也不涵蓋開機中的其他改動；只改 `slotStale` 根本不會觸發重讀 | 屬實 | 拿掉。逐一查快取的讀者（§4.5）：只有更新進度的 reason 22 受影響，寫槽前一定重讀，所以接受；T-H1 把現況固定 |
| 3 | 少了「App 寫入較短，boot-tidy 落在 write 和 arm 之間」這一列 | 屬實 | §10 加列；T-L7 |
| 4 | 轉送 TERM：正式執行的 autocommit 沒有 trap；轉送 INT 沒用；CI 在 bash 下跑；tryboot-other 被 TERM 打斷的位置沒寫 | 屬實 | §4.3、§9、§14 實作清單 |
| 5 | 測試開關給壞值會永遠等下去 | 屬實 | §6、§11；T-L2 |
| 6 | 「插隊最多一次」不精確 | 屬實 | §3 列出所有可能的持有者 |
| 7 | 用字：MBR 暫存檔在 RUNDIR；`apply` 也寫 VERIFIED；DV 第 4 項會把 rc 14 當成拒絕 | 屬實 | §9、§5、§6 |

### 第 3 輪（v3，2026-12-18）：REJECT → 停止規則生效

1 個設計 MAJOR、9 個 MINOR。MAJOR-1：f5 開機時，helper 照樣先讀兩槽（`batman-provhelper/main.go:310`：只要是 A/B 卡就接上更新功能，不看裁決）。boot-tidy 修好後可能搶在 `bootinfo B` 之前拿到鎖，接著 `bootinfo B` 拿鎖 2–4.8 秒（`tr0.txt`），`tryboot-other` 只等約 3 秒，rc 14，f5 唯一的自動出路這次開機就丟了，而且每次開機可能重演。§4.2「boot-tidy 已經等過」的前提不成立。已核對，屬實。

**三輪的共同點**：每一輪的 MAJOR 都落在「tryboot-other 和 slot 鎖的關係」上：第 1 輪 #4（write／arm 空檔）、第 2 輪 #1（為它加的拒絕）、第 3 輪 MAJOR-1（它自己的 4 次）。根源是結構：autocommit 把「開機整理」拆成兩次各自拿鎖的呼叫（boot-tidy、tryboot-other），兩次之間放開鎖，別的持有者就插進來。每一輪我都在其中一次呼叫上補一個規則，而不是去掉兩次之間的空檔。

**重做的先前技術**：apt 的 frontend 鎖。apt 原本拿 `/var/lib/dpkg/lock`，呼叫 dpkg 前要先放開，留下一段別的程式可以搶的空檔；解法是加一把 `lock-frontend`，整個操作從頭到尾只拿一次、不中途放開（Ubuntu bug 1781169：<https://bugs.launchpad.net/bugs/1781169>；設計說明：<https://lists.ubuntu.com/archives/ubuntu-devel/2018-June/040386.html>；dpkg 端 bug 1796081：<https://bugs.launchpad.net/ubuntu/xenial/+source/dpkg/+bug/1796081>）。對應到這裡：開機整理是一個多步驟的操作，應該在同一次拿鎖裡做完。

依停止規則，第 4 輪之前結構交給擁有者決定（見 #405）。
