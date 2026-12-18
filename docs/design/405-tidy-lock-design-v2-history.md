# #405 boot-tidy 搶不到 slot 鎖 — 設計 v2

狀態：草稿，第 2 輪審查（2026-12-18）。上層：#405 清單「boot-tidy 幾乎每次開機都沒做到」；設計 `405-signed-boot-design-v3.md`（2026-12-12 凍結）的 L4 與 §3.2。前一版：`405-tidy-lock-design-v1-history.md`（第 1 輪 REJECT，處理見 §18）。

## 1. 問題（真機重現，當場看到拿鎖的人）

45d7，firmware main `dbfc0dc3`（建置 27），A 槽已提交。原始紀錄都在 `405-tidy-lock-evidence/`。

**開機中當場紀錄（T-R0，`tr0.txt`、`tr0b.txt`）**：bench 用的暫時 init 腳本（`S10`，`nice 19`）在開機頭 60 秒內持續讀 `/proc/locks`，持有者一換就記一行，並列出開著鎖檔的程序。做完已移除（`/etc/rc.d` 無殘留）。連續 5 次開機，5 次 boot-tidy 都 rc 14，時間一致：

| 開機 | 第一個持有者 | 空檔 | 第二個持有者 | boot-tidy 放棄 |
|---|---|---|---|---|
| 5d273dd7 | 23.80–25.66 | 0.10 | 25.76–29.01 | 28 |
| 26554657 | 23.94–25.84 | 0.05 | 25.89–28.39 | 27 |
| 63f44266 | 23.82–25.64 | 0.07 | 25.71–30.51 | 28 |
| c154d48b | 23.82–25.90 `bootinfo A` | 0.84 | 26.74–29.04 `bootinfo B` | 28 |
| 26dd8101 | 23.75–25.67 `bootinfo A` | 0.86 | 26.53–28.76 `bootinfo B` | 28 |

最後兩次記了名字（前三次只記 `/proc/locks` 的 pid，那是 busybox `flock` 已結束的子程序，讀不到命令列）。`c154d48b` 第 25.90 秒的紀錄：鎖空著，`batman-slot boot-tidy`（正在 `sleep 1`）和 `batman-slot bootinfo B` 都開著鎖檔；接著 `bootinfo B` 先拿到。也就是 boot-tidy 先來，卻被晚來的 `bootinfo B` 插隊（每秒試一次的輪詢不排隊）。

**較早的紀錄**：手動重開 4 次，3 次記到 rc 14，第 4 次的 logread 被我的 ssh 輪詢洗掉、`boot4.txt` 是空的，那次結果不明（不是「沒發生」）。45d7 的 `ota-trace.log` 裡 `cmd=boot-tidy rc=14` 有 100 行；分母不能用 `BOOT` 行數（147，含試用開機、跳過、舊映像，這些不跑 boot-tidy），而 boot-tidy 成功時大多數規則不寫 trace，所以 trace 只能證明「發生很多次」，比例以上面 5/5 為準。

**只有鎖擋住它（`tr1-neg-1.txt`）**：在 A 槽 p1 放 `BATMAN-TRYOTHER` 後重開，boot-tidy rc 14、標記留著；開機後手動跑 `batman-slot boot-tidy`，rc 0，trace 記 `SLOT TRYOTHER-CLEARED why=verdict valid`，標記清掉。

**空閒時的時間**（手動 `batman-slot <verb>`，前後讀 uptime，不是從取樣檔推的）：`bootinfo A` 0.79 秒、`bootinfo B` 1.3 秒、`boot-tidy` 1.71 秒。開機時兩次 bootinfo 各約 2 秒（上表）。

原因：`slot_lock` 拿不到鎖只試 4 次、間隔 1 秒（`feed/batman-provision/files/usr/sbin/batman-slot:113-121`）；helper 一啟動就跑第一次 tick（`feed/batman-prov/src/cmd/batman-provhelper/main.go:345-347`），讀還沒快取的兩槽 bootinfo（`node/updwork.go:916-920`、`node/update.go:238-243`），每次拿鎖；autocommit 在 helper 之後約 1–2 秒叫 boot-tidy，收到 rc 14 只記一行（`feed/batman-provision/files/usr/bin/batman-autocommit:378`）。設計 v3 的 L4（`405-ladders.mmd:119-120`）假設 rc 14 很少，下次開機再問；真機上是每次開機都發生。

**為什麼之前的測試都沒看到**：CI 的 boot-tidy 測試都在沒有 helper 的環境跑；每日驗證（`scripts/dv/slot-floor-255.sh:35-40`）在開機很久之後手動跑 boot-tidy，那時鎖是空的，所以 PASS。我 12-17 已經在實驗紀錄看到這一行，標了 ❓ 沒有查（`405-bootloader-experiments.md:143`）。測試缺的是「開機時兩個元件同時跑」的組合，§15 用真機重開補上。

## 2. 影響

boot-tidy 是下面三件事唯一的執行者，三件都在拿到鎖之後：

| 工作 | 沒做的後果 | 嚴重度 |
|---|---|---|
| 另一槽版本低於下限時停用它（§3.2 規則 6） | 開機程式自己退回時（E4b；E10：11-17 版會在 boot.img 失敗後找下一個分割區）可能開進低於下限的舊版。更新路徑有 `rollback`／`tryboot-other` 自己的版本檢查（`batman-slot:1474`），開機程式退回不經過它們；停用就是為這條路設的 | 安全（R77、L9） |
| 補完被中斷的停用（規則 2、5）、標記 root 壞掉的槽（規則 4） | 另一槽停在半停用、或 root 壞了沒標記；halow-status 槽狀態行不對；開機程式退回時可能開進 root 壞掉的槽 | 可用性 |
| 健康時清掉 try-other 標記（`batman-slot:1401-1405`） | 之後真的 `f5 too-new`／`f5 broken` 時，`tryboot-other` 看到舊標記就拒絕（`batman-slot:1466`） | 可用性（f5 復原） |

補充：每日驗證會在 bench 節點手動跑 boot-tidy（上面那支 DV），所以這些規則在 bench 上並非從來沒跑過，只是不在開機時跑。

## 3. 先前技術（Prior art）

開機時兩個服務搶同一把鎖，已知做法：

1. **拿鎖的一方設「最多等多久」，等的時候阻塞在鎖上**：apt 的 `DPkg::Lock::Timeout`，為開機時 cloud-init 和 `apt-daily` 搶 dpkg 鎖而加（Ubuntu bug 1693361：<https://lists.ubuntu.com/archives/foundations-bugs/2021-November/464192.html>；Debian deity：<https://lists.debian.org/deity/2023/10/msg00012.html>）；`flock(1) -w`（<https://man7.org/linux/man-pages/man1/flock.1.html>）。阻塞等待由核心在鎖放開時喚醒。
2. **呼叫方遇到「忙」就重試**（unattended-upgrades 早期，Launchpad 1260041：<https://launchpad.net/bugs/1260041>）。呼叫方要分得出「暫時忙」和「一直忙」。
3. **服務排序**（systemd `After=`、procd START）。

**採用 1 的結構（等待規則放在鎖的擁有者 `batman-slot`），但用輪詢而不是阻塞**，理由：

- 等待規則放在擁有者，呼叫方不必分辨 rc 14 的兩個來源（拿不到鎖；另一槽外層掛在別處 `batman-slot:458`，後者要重開才好，等也沒用）；
- busybox 的 `flock` 沒有 `-w`（45d7：`Usage: flock [-sxun] FD`），節點上沒有 `timeout` 指令（`bt14/procd-stop.txt`：`command -v timeout` 無輸出），也沒有小數 `sleep`／`read -t`。阻塞版要自己寫看門程序去殺卡住的 `flock`，多一個子程序和一組中斷情況；
- 輪詢的缺點是不排隊，§1 已看到一次被插隊。它在這裡有上限，因為開機時跟它搶的只有 helper 啟動時的兩次 bootinfo（helper 之後只在讀取失敗時重讀，`node/update.go:38-39`），插隊最多一次；其他持有者是有人在操作（寫入、arm），等也是應該的；
- 排序（3）不用：autocommit 刻意不依賴啟動順序（`/etc/init.d/batman-autocommit:3-4`），而 helper 的 bootinfo 時間點由它自己的 tick 決定。

沒有遇到專利；做法是一般的有限等待。

## 4. 修法

### 4.1 boot-tidy 等鎖最多 180 秒

`slot_lock` 加一個參數：最多試幾次（間隔 1 秒），沒給就是現在的 4 次。只有 `boot-tidy` 給 180。

上限的理由（不是從 helper 的正常時間推，是從「等太久的代價」和「最壞的持有者」推）：

- 等的代價：autocommit 這個一次性程序多活幾分鐘；它在已提交的開機上沒有別的工作（`batman-autocommit:392` 之後 `exit 0`）。每日驗證的那一段要把 ssh 時限放大（§6）。關機時要能停（§4.3）。
- 最壞的正常持有者：helper 一次 bootinfo 逾時 30 秒（`node/update.go:40`），之後 `stopGroup` 先 TERM，`batman-slot` 有 TERM 處理（`batman-slot:189`）所以算「清理中」，最多再 30 秒才 KILL（`provstore/exec.go:143-151`、`:160-166`），一次 60 秒，兩槽依序 120 秒。180 秒涵蓋它再加餘裕。
- 不涵蓋的：卡在不可中斷 I/O（D 狀態）的 `dd`，KILL 也收不掉，鎖會一直在。那時卡片本身有問題，boot-tidy 讀同一張卡也會卡；等 180 秒後放棄，下次開機再問，和今天一樣。
- App 的 OTA 寫入（數分鐘）在開機頭幾分鐘開始時，boot-tidy 會等到上限後放棄（rc 14），下次開機再問。寫入期間絕不整理另一槽，這是既有原則（`255-sl7-slots.md:223`）。

### 4.2 tryboot-other 維持 4 次，並補一個既有的漏洞

`tryboot-other` 不跟著延長，理由（審查 1-4）：`write` 和 `arm` 是兩次各自拿鎖（`batman-slot:785-826`）。寫完、還沒 arm 的另一槽對 `tryboot-other` 來說是「可選、比較新」（`ss_selectable`，`:903`；`vcmp`，`:1475`），它若在這個空檔拿到鎖，就會不經過 `arm_checks_405`（擁有者核准的 sha、key 8 開機設定白名單，`:1136-1145`）直接試開，還在 helper 的 OTA 中途重開。等得越久，碰上這個空檔的機會越大。

這個空檔今天就存在（4 次也可能碰上），所以 v2 同時補上：`tryboot-other` 在另一槽外層有本次開機的 `BATMAN-VERIFIED`（`<sha> <這次的 boot_id>`，Pi 4 由 `write_slot_405` 在 `:1130` 寫入）時拒絕，訊息「slot T was written in this boot and is waiting for arm — not trying」。這一筆紀錄只有 `write` 會寫，每個 Pi 4 寫入開始時都先刪（`begin_write_405`，`:1071-1072`），重開後 boot_id 就不同，所以不會擋到下一次開機。

`tryboot-other` 在 autocommit 裡緊接在 boot-tidy 之後呼叫（`batman-autocommit:379-383`），boot-tidy 已經等過 helper 的啟動，所以 4 次夠用。

### 4.3 autocommit 把 TERM 轉給正在跑的 batman-slot

procd 停服務時只送訊號給服務的主程序，子程序不會收到（45d7 實測，`bt14/procd-stop.txt`：一次性測試服務的子程序在 `stop` 後 6 秒仍在、沒收到 TERM）。今天 boot-tidy 只等 3 秒，影響很小；等到 180 秒後，關機時 autocommit 被停，batman-slot 會變成孤兒繼續等，可能在關機途中（別人的寫入被殺、鎖放開後）才開始整理。

改法：`sl7_committed_boot` 在背景跑 `batman-slot boot-tidy` 和 `tryboot-other`，記下 pid，`wait`；這段期間 TERM／INT 的處理是先把同一個訊號轉給那個 pid、等它結束，再照原本的方式結束（143／130）。batman-slot 收到 TERM 時，若還在等鎖，就直接結束（`batman-slot:189`）；若已拿到鎖在整理，就照既有的中斷列（v3 L4 中斷表：EXIT trap 卸載外層）。

### 4.4 trace

寫進 p6 的 `ota-trace.log`（`st`／`otalog`，不寫 kmsg）：

- `SLOT LOCK-WAITED cmd=boot-tidy s=<秒>`：試了 4 次以上才拿到時記一行；
- `SLOT TIDY result=<acted|nothing|deferred> rule=<編號或 marker> why=<單字> waited=<秒>`：boot-tidy 每次在已提交的開機跑完都記一行。`acted` = 動了另一槽或清了標記；`nothing` = 看過、沒事要做；`deferred` = 有事但這次不做（供電低、讀不到、開機程式讀不到、外層掛不起來）。v1 的 `TIDY-DONE` 不分結果，T-R3 會被「每次都沒做事」騙過（審查 1-8），所以改成帶結果。照 `otatrace.sh` 的規則，trace 呼叫不放在「回傳值會被用到」的函式最後一行。

### 4.5 helper 的槽資訊快取：開機頭 5 分鐘讀的，5 分鐘後再讀一次

helper 的快取只在讀取失敗時重讀（`slotStale`，`node/update.go:238-243`）。它在第 23–28 秒讀兩槽，boot-tidy 修好後會在那之後改另一槽，快取就一直是整理前的樣子，直到 helper 重啟或 OTA 路徑用 `refresh=true` 重讀（審查 1-7）。

改法（helper 內部，不新增介面）：每一槽記下讀取時的 uptime（`slotsAt` 已有），`slotStale` 再加一個條件：成功讀取的時間早於 uptime 300 秒，而現在已過 300 秒，就重讀一次。之後照舊。300 秒的理由：boot-tidy 最晚在 autocommit 開始後 120 秒（等裁決）＋ 180 秒（等鎖）內結束；autocommit 約在第 25 秒開始。重讀時若剛好撞到鎖，照既有規則 rc 14 → 60 秒後再讀。

## 5. 擁有權

| 資源 | 唯一的擁有者 | 其他人 |
|---|---|---|
| slot 鎖 `$RUNDIR/batman-slot.flock` | `batman-slot`（每個實例輪流持有；等多久也由它決定） | helper、autocommit、DV 只呼叫 `batman-slot`。`slot_busy`（`rundir.sh:53-61`）在子 shell 裡短暫拿共享鎖測試；呼叫它的是 autocommit 的試用流程（`batman-autocommit:92`、`:222`、`:235`、`:684`），不是 halow-status |
| 另一槽外層與 root 開頭、`BATMAN-VERIFIED` | `batman-slot`（拿鎖時） | 不變；`tryboot-other` 新增「讀」`BATMAN-VERIFIED` |
| try-other 標記 | `batman-slot` | 不變 |
| trace 新行 | `batman-slot` 寫 | 讀的人：操作員、驗證腳本。halow-status 的過濾式不含這兩個字（`halow-status:239`） |
| 正在跑的 batman-slot 子程序 | autocommit（啟動它、轉 TERM、等它） | procd 只管 autocommit |
| helper 的槽資訊快取 | helper | 不變；多一個重讀時機 |

## 6. 契約

| 介面 | 寫的人 → 讀的人 | 格式與意義 | 缺、舊、壞時 | 誰寫得了 | 讀方與測試 |
|---|---|---|---|---|---|
| `batman-slot boot-tidy` 結束碼 | batman-slot → ① autocommit `sl7_committed_boot`（`batman-autocommit:378`）② 每日驗證 `scripts/dv/slot-floor-255.sh:35-40`（`sl_ssh … 120`，`daily-validation.sh:396`）③ 操作員 | 0 做完；14 等 180 秒仍拿不到鎖，或另一槽外層掛在別處；17／18 `assert_fw_sane` 拒絕。**改變**：14 之前最多等 3 秒，現在最多 180 秒 | ① 只記一行，下次開機再問（不變）② DV 這一段的 ssh 時限從 120 改成 300；鎖被佔超過 180 秒時 DV 記 FAIL 並附原因（「slot lock held」），不是 ssh 逾時 | root | ① T-L1、`tests/sl7/autocommit-sl7-255.sh` ② T-D2（DV 跑一次，鎖被佔 10 秒） |
| `batman-slot tryboot-other` 結束碼 | 同上（`batman-autocommit:382`；DV `slot-floor-255.sh:41-50`） | 等待不變（4 次）；**新增**一種拒絕：另一槽有本次開機的 `BATMAN-VERIFIED` | autocommit 記「refused」；DV 期望「拒絕」本來就成立 | root | T-L3、T-S2 |
| `slot_lock` 本身（被測試抽出） | batman-slot → `tests/prov-p1/s5-slot-lock.sh`（CI `ci.yml:271`，抽出 `slot_lock` 測 4 次、rc 14、rc 18） | 預設仍是 4 次；新參數可省略 | 抽出的函式若呼叫 `st`／`otalog`，harness 要有替身 | root | s5-slot-lock 原有各列 + 一列「給 180 時，2 秒的持有者後拿到」 |
| 其他指令的 rc 14 | batman-slot → helper（`slotReason`，`node/update.go:58-59`）、platform-ab、操作員 | 不變 | 不變 | root | 既有；T-L4 |
| trace `SLOT LOCK-WAITED`、`SLOT TIDY` | batman-slot → 操作員、驗證腳本（T-R1–T-R3） | 一行一事件，`otatrace.sh` 格式 | p6 沒掛就不寫（既有），不影響 boot-tidy 結果 | root（B8：有卡的人也能改，trace 不是證據鏈，既有） | T-L5；`tests/405/status-405.sh` 加一列：這兩行不改變槽狀態行 |
| autocommit → batman-slot 的 TERM 轉送 | autocommit → batman-slot | autocommit 收到 TERM／INT 時，把同一訊號送給記下的 pid，等它結束 | pid 已不在：`kill` 失敗不影響結束 | root | T-L6（真的用 `/etc/init.d/batman-autocommit stop`） |
| helper 的重讀時機 | helper 內部 | 早於 300 秒的成功讀取，過 300 秒重讀一次 | 重讀遇 rc 14 → 60 秒後再讀（既有） | — | T-H1（Go 單元測試，假時鐘） |

## 7. 機制狀態機與閉環檢查

**儲存的值**：

| 值 | 位置 | 存活 | 寫的人 |
|---|---|---|---|
| slot 鎖是否被持有 | 核心 flock | 持有者與其子程序都結束就消失（D 狀態的 `dd` 除外） | batman-slot |
| 另一槽狀態（`BOOT.IMG`、`BOOTOFF.IMG`、`BATMAN-BAD`、`BATMAN-VERIFIED`、root 開頭） | p1／p3、p2／p4 | 持久 | batman-slot |
| try-other 標記 | p1 | 持久 | batman-slot |
| trace 行 | p6 | 持久 | batman-slot |
| helper 快取的讀取時間 `slotsAt` | helper 記憶體 | helper 重啟就沒 | helper |

**狀態**：沒有新的狀態。「boot-tidy 在等鎖」是最多 180 秒、會自己結束的步驟，畫成流程圖（§9）。另一槽的狀態圖 `405-slot-states.svg` 不變；改變的是「已提交的開機 → boot-tidy 套用規則」這些箭頭**真的會發生**（今天開機時幾乎不發生），以及 tryboot-other 多一個拒絕條件（「寫了、還沒 arm」的另一槽不能被它選）。

**循環**：

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| 等鎖迴圈 | 計數每次加 1 | 180 次，之後 rc 14 |
| 每次開機 boot-tidy 都 rc 14 | 修好後只有「開機頭 3 分鐘內一直有人拿著鎖」才會再發生 | 一次開機最多一次 |
| 停用 → 重開 → 再停用 | 看到 `BATMAN-BAD` 就不再動（既有規則 2、5） | 不變 |
| helper 快取重讀 | 「已重讀過」由讀取時間 ≥ 300 秒表示 | 一次 |
| tryboot-other → 試開 → 退回 → 再試 | 標記（既有）；健康時才清，f5 時不清 | 不變 |

**死路**：沒有新的。

## 8. 依賴元件在每個狀態做什麼

「狀態」主要指另一槽需要 boot-tidy 處理、還沒處理的狀態：今天幾乎一直留著，修好後到下一次已提交的開機（約第 30 秒）就結束。

| 狀態 | 依賴元件 | 持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽低於下限、還能開 | 開機程式（退回） | 已提交槽開不起來時可能開進它 | 槽狀態行顯示版本 | 下一次已提交的開機停用它 | T-R2 |
| 同上 | `rollback`、`tryboot-other` | 自己比版本，拒絕 | 拒絕訊息 | 同上 | 既有 slot-floor-255 |
| 同上 | helper 寫入 | 照常覆寫 | 進度 | 寫入完成 | 既有 |
| 半停用（`– H –`、`– – –`） | 開機程式 | 沒有 `BOOT.IMG` 就跳過（E4a） | 槽狀態行 | 下一次開機補完 | 既有 S5、S6；T-R2 |
| try-other 標記留著、節點健康 | `tryboot-other` | 拒絕 | autocommit log | boot-tidy 清掉 | T-R1 |
| boot-tidy 剛改了另一槽 | helper 快取 | 開機頭 5 分鐘仍是整理前的資訊；App 的槽狀態、更新流程 reason 22（`updwork.go:849`、`:883`）、`BootConfigSectionsOK`（`:950-956`）讀到的是舊的；OTA 路徑用 `refresh=true` 重讀（`updwork.go:677`），所以更新本身不受影響 | 最多 5 分鐘的舊狀態 | 300 秒後重讀（§4.5） | T-H1、T-R2 加讀 App 狀態 |
| boot-tidy 在等鎖（≤ 180 秒，步驟） | helper | 它的 bootinfo／寫入可能先拿到；boot-tidy 拿到後，helper 下一個呼叫 rc 14 → E_BUSY，60 秒後再讀（既有） | App 偶爾「忙」 | boot-tidy 結束（約 2 秒） | 既有；T-L1 |
| 同上 | autocommit | 等子程序；收到 TERM 就轉送 | 無 | 子程序結束 | T-L6 |
| 同上 | DV | 等，最多 180 秒 | DV 該段變慢 | 同上 | T-D2 |
| 同上 | 關機 | autocommit 先被停（K01）→ 轉 TERM → batman-slot 結束 | 無 | 立即 | T-L6 |
| 另一槽「寫了、還沒 arm」 | `tryboot-other` | **新**：拒絕 | autocommit log「written in this boot」 | arm 或重開 | T-S2 |

## 9. 中斷表

等鎖的流程：`exec 9>>鎖檔` → `flock -n 9` → 失敗就 `sleep 1`、計數加 1 → 到 180 就 `die_c 14`。訊號在 `sleep 1` 期間到達時，最多晚 1 秒處理（ash 等前景子程序結束才跑 trap）。

| 中斷 | 留下什麼 | 下一次 |
|---|---|---|
| 等鎖時斷電 | 什麼都沒寫；鎖是核心狀態 | 下次開機重來 |
| 等鎖時 TERM（關機：procd 停 autocommit → autocommit 轉送） | `trap 'exit 143' TERM`（`batman-slot:189`）→ EXIT trap（`:188`）刪自己的 MBR 暫存檔；沒有掛載；fd 9 隨程序關閉 | 下次開機重來 |
| 等鎖時 INT／HUP／PIPE | `batman-slot:190-192` 的 trap → 130／129／141，同樣經過 EXIT trap，結果同上（v1 寫成「ash 預設」是錯的） | 同上 |
| 等鎖時 KILL | 沒持有鎖；`/tmp` 的 MBR 暫存檔留下（重開就清） | 同上 |
| autocommit 被 KILL（procd 停止逾時） | TERM 已先轉送過；若轉送前就 KILL，batman-slot 成孤兒，繼續等到上限或拿到鎖 | 拿到就照常整理；關機最後的 kill-all 會 TERM 它 |
| 拿到鎖之後被中斷 | 不變：v3 L4 的中斷列 | 不變 |
| 等滿 180 秒 | rc 14、一行 trace | 下次開機 |

## 10. 跨元件對話（階梯圖）

基準 `405-ladders.mmd` 這次改三處（實作 PR 一起改）：

1. L1 的 `batman-slot` 參與者：「others wait 3 s then rc 14」改成「boot-tidy waits up to 180 s, other verbs 3 s, then rc 14」。
2. L4（拿到鎖之後的規則）裡「lock held → rc 14, asked again next boot」改成「lock held for 180 s → rc 14」；加 `SLOT TIDY` 結果行。
3. 新增 **L4a**（開機時 helper ↔ autocommit ↔ 鎖）與 **L4b**（`tryboot-other` ↔ helper 的 write／arm 空檔）。

L4a（各線的限制與出處寫在線名）：

```
helper (root; tick at start then every 4 s, main.go:345-347; bootinfo 30 s + stopGroup ≤ 30 s, update.go:40, exec.go:143-166)
batman-slot bootinfo (root, private mount ns; 4 tries)
kernel flock on $RUNDIR/batman-slot.flock (root 0700; no queue for -n polling)
autocommit (one-shot, START=99; SL7_WAIT 120 s; forwards TERM to its child)
batman-slot boot-tidy (root; up to 180 tries, 1 s apart)

 ~23.8 s helper → bootinfo A → holds ~2 s
 ~25   s autocommit → boot-tidy → busy → sleep 1 …
 ~25.7 s lock free; bootinfo B (polling too) may win → holds ~2 s        (seen: c154d48b, 26dd8101)
 ~28   s boot-tidy → takes the lock → rules → SLOT TIDY result=… → rc 0
         autocommit → (f5 only) tryboot-other → 4 tries → arm → reboot
 ~300 s  helper → bootinfo A, B once more (§4.5)
```

| 情況 | 結果 | 結束時各方相信 vs 實際 |
|---|---|---|
| helper 兩次 bootinfo 正常（各約 2 秒） | boot-tidy 等約 3–5 秒後做完 | autocommit「做完」= 實際；helper 快取到 300 秒前是舊的，之後一致 |
| helper bootinfo 卡住 | 每次最多 60 秒被收掉；boot-tidy 最多約 120 秒後拿到 | 一致 |
| 卡片 I/O 卡住（D 狀態） | 180 秒後 rc 14 | autocommit「沒做」= 實際 |
| helper 中途重啟 | 舊子程序被收掉；新 helper 再讀；最多多插隊一次 | 一致 |
| App 在開機頭 3 分鐘開始寫入 | boot-tidy 180 秒後 rc 14 | 一致；下次已提交的開機再整理 |
| boot-tidy 先拿到，helper bootinfo 撞上 | helper 那次 rc 14 → 60 秒後再讀（既有） | 一致 |
| 關機途中 | autocommit 轉 TERM，batman-slot 結束 | 一致，沒有孤兒 |
| 對方被入侵（另一個 root 程序一直拿著鎖） | 每次開機 180 秒後 rc 14 | 信任區內部（root 對 root），不跨邊界；root 本來就能直接改槽 |

L4b（`tryboot-other` 和 OTA）：

```
helper worker: write (lock) → BATMAN-VERIFIED "<sha> <boot_id>" → release → … owner approves … → arm (lock) → arm_checks_405 → arm_tryboot
autocommit (f5 too-new / broken): tryboot-other (lock, 4 tries)
```

| 情況 | 今天 | v2 |
|---|---|---|
| tryboot-other 落在 write 與 arm 之間 | 另一槽「可選、較新」→ 不經 `arm_checks_405` 就試開，並在 OTA 中途重開 | 看到本次開機的 `BATMAN-VERIFIED` → 拒絕 |
| tryboot-other 撞上 write／arm 正在跑 | 4 次後 rc 14 | 同左 |
| 沒有 OTA | 照常 | 照常 |

信任邊界：整段都在 root 信任區內。B15（非 root 本地程式 ↔ helper／RUNDIR）：非 root 打不開 RUNDIR（root 0700），拿不到也佔不住鎖（T-S1）。

## 11. 安全

- **資產與角色**：資產是「低於下限的舊版不會被開進去」（R77、L9）、「只有擁有者核准的映像會被試開」（F14），以及 f5 復原的可用性。
  - 遠端攻擊者：沒有新的輸入。
  - 本地非 root 程式：拿不到鎖，無法讓 boot-tidy 等到放棄（T-S1）。
  - 被入侵的元件（root）：本來就能改槽；等鎖不是保護。
  - 實體取得卡片：不變（B8）。
  - 供應鏈：不變。
  - 我們自己的失誤：誤把其他指令也延長 → App 操作卡住（T-L4）；`tryboot-other` 在 OTA 空檔試開未核准的映像（今天就有，v2 補，T-S2）。
- **攻擊面變化**：沒有新的輸入檔或連接埠。測試用的等待上限縮短：沿用 `fault()` 的作法（`batman-slot:101`，環境變數 `BATMAN_FAULT_INJECT` 或 root 擁有的 `/tmp` 旗標），新增一個只能**縮短**上限的測試值（取最小值，不能加長）。環境變數照專案慣例視為可信（只有 root 能設定 batman-slot 的環境）。
- **權限**：不變，root。
- **秘密**：無。
- **失敗方向**：等不到 → 不整理（fail-safe：別人寫槽時絕不動另一槽）。`tryboot-other` 看不懂 `BATMAN-VERIFIED`（讀不到、格式不對）→ 視為「有」，拒絕（fail-closed：寧可不試開，f5 節點還可以用 App 更新）。
- **負向測試**：T-S1（nobody 打不開鎖檔）；T-S2（寫了未 arm 的另一槽，`tryboot-other` 拒絕且 tryboot 旗標仍是 0）；T-L2（一直被拿著 → 180 秒後 rc 14，另一槽沒動）。

### DFD 與信任邊界

涉及的邊界：B15（非 root ↔ helper／RUNDIR）、B8（卡片實體，不變）。涉及的流程：F14（更新組織節點的軟體：boot-tidy 是它在節點上的收尾；`tryboot-other` 的新拒絕守住「只試開核准過的」）。沒有新的元素、流程或邊界。需求：R77（下限）、R71（間接）。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| slot 鎖（B15 內側） | — 只有 root 打得開 | — 核心狀態 | — 不記誰拿過；LOCK-WAITED 記等多久 | — 無資料 | 非 root 無法佔鎖；root 可以，root 是 TCB | — |
| boot-tidy 等鎖步驟 | — 不接受輸入 | — 等待時不寫 | `SLOT TIDY result=` 現場看得出有沒有做 | — | 最多拖慢 autocommit 180 秒；關機時轉 TERM | — |
| tryboot-other 的新拒絕（F14） | — 讀自己寫的紀錄 | 有卡的人可改 `BATMAN-VERIFIED`（B8，既有）：只能讓它多拒絕，不能讓它少拒絕 | 拒絕訊息進 autocommit log | — | 拒絕過頭只讓 f5 節點不自動試開，App 更新仍可用 | 堵住「未經 arm 檢查的試開」 |
| trace 新行（p6，B8） | 有卡的人可偽造（既有） | 同左 | 同左 | — 不含秘密 | — | — |

## 12. 生命週期

| 路徑 | 今天 | 修改後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、認領前） | helper 先讀 bootinfo → boot-tidy 多半 rc 14 | 等到後做完；新卡另一槽通常是空的或同版，`result=nothing` | T-R1 在新燒的卡上再跑一次 |
| 一般開機 | 多半 rc 14 | rc 0，`SLOT TIDY` 一行 | T-R1、T-R3 |
| 正常停止（關機） | autocommit 被停；batman-slot 3 秒內自己結束 | autocommit 轉 TERM，batman-slot 立即結束 | T-L6（真的跑 init.d stop） |
| 重開 | 同一般開機 | 同上 | T-R3（20 次） |
| 升級（OTA 試用、提交後第一次開機） | 試用開機不跑 sl7（`batman-autocommit:389-392`）；提交後第一次開機多半 rc 14 | **提交後的第一次開機開始，boot-tidy 的規則在每個節點、每次開機都會真的套用**。先用 §14 的唯讀預覽看每台會做什麼 | T-P1（預覽）；T-R2 |
| 退回 | 不跑 sl7 | 同左 | 既有 |
| 降版到沒有這個修改的版本 | — | 回到 4 次；沒有新的持久格式（trace 新行舊版不讀；`BATMAN-VERIFIED` 格式不變） | 不需要 |
| 當機或重複當機 | 被殺的 batman-slot 沒持有鎖時無影響 | 同左；helper 重複當機每次重啟都多讀兩次 bootinfo，boot-tidy 最多多被插隊幾次，仍有 180 秒上限 | T-L2 |
| 斷電、斷網 | 等鎖時斷電無影響；斷網無關 | 同左 | §9 |
| 依賴元件重啟（helper） | 鎖隨程序消失 | 同左 | L4a |
| 依賴元件活著但不服務（helper bootinfo 卡住、App 寫入很久、卡片 I/O 卡住） | boot-tidy 3 秒放棄 | bootinfo 卡住：最多約 120 秒後拿到；寫入很久或 I/O 卡住：180 秒後放棄，下次開機 | T-L2 |
| 每個平台 | Pi 4（bcm2711）；Pi 3 不再量產支援（擁有者 2026-12-12），非 pi4 的 boot-tidy 走同一個 `slot_lock`，行為相同；`BATMAN-VERIFIED` 拒絕只加在 Pi 4 的 `tryboot-other`（它本來就只支援 Pi 4，`batman-slot:1460`） | 同左 | Pi 3 不實測（擁有者決定） |

## 13. 交互作用表

### 指令 × 欄位

| 指令 | 寫的欄位 | 秘密？ | 來自網路？ | 可還原？ |
|---|---|---|---|---|
| boot-tidy | 另一槽外層檔名、`BATMAN-BAD`、root 開頭（既有）；try-other 標記（刪）；trace `LOCK-WAITED`、`TIDY`（新） | 否 | 否 | 停用要靠下次寫入；trace 只增 |
| tryboot-other | try-other 標記、tryboot 旗標（既有）；新增的拒絕不寫任何東西 | 否 | 否 | 既有 |
| autocommit | 不寫新欄位；只轉送訊號 | 否 | 否 | — |
| helper | 不寫新欄位；多一次讀取 | 否 | 否 | — |

### 功能 × 功能

| 功能 A | 功能 B | 互動 | 處理 |
|---|---|---|---|
| boot-tidy | helper 啟動讀 bootinfo | 搶鎖（本單） | boot-tidy 等，最多 180 秒 |
| boot-tidy | App OTA 寫入 | 搶鎖 | 180 秒後放棄；寫入時絕不整理 |
| tryboot-other | write 與 arm 之間的空檔 | 會試開未核准的映像（今天就有） | 新拒絕（§4.2） |
| tryboot-other | helper 啟動讀 bootinfo | 搶鎖 | 接在 boot-tidy 之後，已等過 |
| boot-tidy 等待 | 關機 | procd 不送訊號給子程序 | autocommit 轉 TERM |
| boot-tidy 改另一槽 | helper 快取 | 快取變舊 | 300 秒後重讀一次 |
| boot-tidy 等待 | 每日驗證 | DV 的 ssh 時限 120 秒 | 改 300 秒，鎖被佔時明確 FAIL |
| boot-tidy 規則真的跑 | bench 實驗、runbook 刻意做出的另一槽狀態 | 會被整理掉 | §14 清點；實驗前照 `405-bootloader-experiments.md:141` 放實驗用 `BATMAN-BAD` |
| trace 新行 | #41 T41-4（overlay 寫入量） | trace 在 p6 | 不影響 |
| trace 新行 | halow-status 槽狀態行 | 過濾式不含新字 | status-405 加一列 |

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| 開機時拿鎖的是 helper 的 `bootinfo A`、`bootinfo B` | **真機當場紀錄** `405-tidy-lock-evidence/tr0b.txt`（兩次開機記到名字），`tr0.txt`（三次記到時間），5/5 |
| helper 一啟動就讀兩槽 bootinfo，成功後不再讀 | `main.go:345-347`；`updwork.go:916-920`；`update.go:238-243` |
| helper bootinfo 最壞約 60 秒才放開鎖 | `update.go:40`；`provstore/exec.go:143-151`、`:160-166`；`batman-slot:189`（有 TERM 處理，算清理中） |
| 鎖隨程序（含子程序）消失 | `batman-slot:105-108`；flock(2)：鎖屬於 open file description |
| procd 停服務不送訊號給子程序 | **真機** `405-tidy-lock-evidence/procd-stop.txt`（一次性測試服務，`stop` 後子程序仍在、沒收到 TERM） |
| busybox 沒有 `flock -w`、`timeout`、小數 sleep／`read -t` | **真機** 45d7（`flock --help`、`command -v timeout`、`read -t 0.1` → invalid timeout） |
| autocommit 對 boot-tidy 沒有時限 | `batman-autocommit:378` |
| 試用開機不跑 sl7 | `batman-autocommit:389-392` |
| write 與 arm 分開拿鎖；write 留下本次開機的 `BATMAN-VERIFIED` | `batman-slot:785-826`、`:1130`、`:1071-1072` |
| halow-status 不讀新 trace 行 | `halow-status:239` |
| DV 在 120 秒 ssh 內跑 boot-tidy 和 tryboot-other | `scripts/dv/slot-floor-255.sh:24`、`:35-50` |
| CI 抽出 `slot_lock` 測試 | `tests/prov-p1/s5-slot-lock.sh:3-4`、`:33`、`:56-60`；`ci.yml:271` |

**升級前的唯讀預覽（T-P1）**：修好後每台節點下一次已提交的開機都會真的套用規則。實作 PR 合併前，對每台 bench 節點（45d7；47ee、6c89 屬 v2.1，要先問）唯讀列出：另一槽 `bootinfo`、`slot_info` 版本、下限比較、是否有 try-other 標記，寫成表，預測第一次會做什麼。另外清點會刻意做出另一槽狀態的 bench 程序：`405-bootloader-experiments.md:139-141`（已知要先放實驗用 `BATMAN-BAD`）、私有 repo 的 runbook D1–D9、ab-selftest；各寫一句「會不會被整理掉、要怎麼避開」。

實作細節（結構不變；各附會抓到它的測試）：

- `SLOT TIDY` 的 `rule`／`why` 字詞表在實作時定，status-405 那一列固定它。測試：T-L5。
- 測試用縮短上限的名稱與讀法（取最小值）。測試：T-L2 跑 5 秒上限；另一列確認設成比 180 大的值仍是 180。
- autocommit 背景子程序在 dry run 不啟動（`batman-autocommit:367` 已在 dry run 直接返回）。測試：既有 autocommit-sl7-255。

## 15. 追溯表（實作前先有測試）

| 列 | 設計出處 | 測試 | 在建置 27／舊程式上的負對照 |
|---|---|---|---|
| T-R0 | §1：開機時拿鎖的是 helper bootinfo | 真機開機紀錄器 | **已做**：5/5（`tr0.txt`、`tr0b.txt`） |
| T-L1 | §4.1：鎖被拿 5 秒，boot-tidy 等到後做事 | `tests/405/slot-write-405.sh`：背景 `flock` 拿 5 秒，另一槽半停用 → rc 0、`BATMAN-BAD` 寫了 | 舊程式 rc 14、沒寫 → FAIL |
| T-L2 | §4.1、§11：一直被拿著 → 上限後 rc 14、另一槽沒動 | 同上，測試上限 5 秒；另一列上限設 999 仍以 180 計 | 舊程式也 rc 14（3 秒）；這列檢查「沒動」與上限只能縮短 |
| T-L3 | §4.2：tryboot-other 仍 4 次 | 鎖被拿 10 秒 → ≤ 5 秒 rc 14 | 舊程式通過（確認沒變） |
| T-L4 | §4.1：其他指令仍 4 次 | 鎖被拿 10 秒 → `bootinfo B` ≤ 5 秒 rc 14 | 舊程式通過（確認沒變） |
| T-L5 | §4.4：trace | T-L1 有 `LOCK-WAITED` 和 `TIDY result=acted`；沒等時沒有 `LOCK-WAITED`；沒事做時 `result=nothing`；供電低時 `result=deferred` | 舊程式沒有 → FAIL |
| T-L6 | §4.3、§9：關機轉 TERM | 真機：鎖被佔時開機（或手動拿鎖後重啟 autocommit），等待中跑 `/etc/init.d/batman-autocommit stop` → 2 秒內沒有 `batman-slot boot-tidy` 程序；CI：autocommit harness 用替身 batman-slot 記錄收到 TERM | 舊 autocommit：替身沒收到 TERM → FAIL |
| T-S1 | §11：非 root 佔不住鎖 | nobody 打開鎖檔 → 被拒 | 舊程式也通過（既有保護） |
| T-S2 | §4.2、§11：寫了未 arm 的另一槽，tryboot-other 拒絕 | slot-write-405 harness：`write` 後（VERIFIED = 本次 boot_id）、裁決 `f5 too-new`，跑 `tryboot-other` → 拒絕、tryboot 旗標替身沒被呼叫；換成別的 boot_id → 照原本的檢查走 | 舊程式：試開（呼叫 arm_tryboot）→ FAIL |
| T-H1 | §4.5：helper 300 秒後重讀一次 | Go 單元測試（假 `UpdateSys`）：第 25 秒讀過，第 301 秒的 tick 重讀，之後不再讀 | 舊程式不重讀 → FAIL |
| T-D1 | CI harness 抽出的 `slot_lock` | `tests/prov-p1/s5-slot-lock.sh` 原有各列 + 新列 | 原有各列在新程式上仍過 |
| T-D2 | §6：DV 時限 | DV 的 slot-floor 段在鎖被佔 10 秒時仍 PASS；佔超過上限時 FAIL 並寫「slot lock held」 | 舊 DV：時限 120 秒（看設定差異） |
| T-R1 | §2：真機，健康時清標記 | 45d7：p1 放 `BATMAN-TRYOTHER`，重開 → 標記不見、`TRYOTHER-CLEARED`、`TIDY result=acted` | **已做**（建置 27）：標記留著、rc 14（`tr1-neg-1.txt`） |
| T-R2 | §2：真機，補完半停用的另一槽 | 45d7：B 槽做成 `– – –`，重開 → `DISABLE-FINISHED`；App 狀態在 300 秒後顯示停用 | 建置 27 上先記 3 次（實作前） |
| T-R3 | §7：每次開機都整理 | 45d7：20 次重開，rc 14 為 0、`SLOT TIDY` 20 行 | 建置 27：5/5 rc 14（T-R0） |
| T-P1 | §12、§14：升級前預覽 | 每台 bench 節點的唯讀預覽表 | 不適用 |
| T-B1 | §10：基準階梯圖 | `405-ladders.mmd` L1、L4、L4a、L4b 與本設計一致 | — |

## 16. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | tryboot-other 那條箭頭加一個條件「另一槽沒有本次開機的 `BATMAN-VERIFIED`」；沒有新狀態 |
| 階梯圖 `405-ladders.mmd` | L1 參與者說明、L4 的 rc 14 格與結果行、新增 L4a、L4b（§10） |
| 威脅模型 `255-threat-model.md` | 邊界與流程不變；F14 那列的 #405 註記加一句：tryboot-other 不再試開寫了未 arm 的槽；boot-tidy 改成等鎖 |
| 安全架構 `security-architecture.md` | 不改：沒有新的控制、秘密或邊界 |
| `405-signed-boot-design-v3.md` | L4 中斷列與 §3.2 加註，指向本設計；`405-bootloader-experiments.md:143` 的「原因沒有查（❓）」改成指向本設計 |

## 17. 和之後工作的關係

- #401（LKG）會改 autocommit 的試用流程；本修改只動 autocommit 的已提交開機段（`sl7_committed_boot`），不動試用流程，會保留。#401 設計時要把「batman-slot 子程序的 TERM 轉送」一起沿用。
- #405 剩下的程式項目（簽章中斷重設計、p6 預載等）不碰 `slot_lock`。

## 18. 審查紀錄

**第 1 輪（v1，2026-12-18）：REJECT。** 7 個設計 MAJOR、6 個 MINOR。每一條我都先對照原始碼或真機核對過，再決定怎麼改：

| # | 發現 | 核對 | v2 怎麼處理 |
|---|---|---|---|
| 1 | 開機時拿鎖的人是推論，取樣檔被誤讀 | 屬實（取樣器 `sleep 0.2` 無效、`boot4.txt` 空的） | §1 改成開機中當場紀錄 5/5；修正數字的來源 |
| 2 | 上限的依據錯：`stopGroup` 對有 TERM 處理的程序最多 30 秒才 KILL；D 狀態收不掉 | 屬實（`exec.go:143-166`） | §4.1 上限改由代價和最壞持有者推，180 秒；寫明 D 狀態不涵蓋 |
| 3 | 沒列出 DV（120 秒 ssh）和 CI s5-slot-lock 這兩個讀者 | 屬實 | §6 列出；DV 時限改 300；T-D1、T-D2 |
| 4 | tryboot-other 等久了會在 write／arm 之間試開未核准的映像 | 屬實，而且今天就有 | §4.2：tryboot-other 維持 4 次，並新增 `BATMAN-VERIFIED` 拒絕；T-S2 |
| 5 | procd 停服務時 batman-slot 會變孤兒 | 屬實（45d7 實測） | §4.3 autocommit 轉送 TERM；T-L6 用真的 init.d stop |
| 6 | 規則會在每台節點開始真的跑，沒有預覽和清點 | 屬實（部分：DV 在 bench 上手動跑過） | §12 升級列、§14 T-P1 預覽與清點 |
| 7 | helper 快取會穩定地變舊，沒有依賴列 | 屬實 | §4.5 300 秒後重讀一次；§8 加列；T-H1 |
| 8 | `TIDY-DONE` 不分結果 | 屬實 | §4.4 改 `SLOT TIDY result=` |
| 9 | 擁有權表讀者錯（halow-status 不呼叫 `slot_busy`） | 屬實 | §5 改正 |
| 10 | 「147 次中 100 次」分母錯 | 屬實 | §1 改用當場紀錄的 5/5，trace 只當「很多次」 |
| 11 | 輪詢會被插隊，沒說明為何不用阻塞 | 屬實（T-R0 看到一次） | §3 寫明理由與上限 |
| 12 | 中斷表的 INT／HUP／PIPE 寫錯 | 屬實（`batman-slot:190-192`） | §9 改正 |
| 13 | 測試縮短上限的作法和既有 `fault()` 矛盾 | 屬實 | §11、§14：沿用 `fault()` 慣例，只能縮短 |
