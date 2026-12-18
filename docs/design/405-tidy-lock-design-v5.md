# #405 開機整理一次拿鎖做完 — 設計 v5

狀態：**凍結（2026-12-18）**。第 5 輪 APPROVE-WITH-CHANGES，沒有設計 BLOCKER／MAJOR；第 5 輪的設計 MINOR 已改進本文，實作細節列在 §14 實作清單，各附測試。審查時的原文存在`405-tidy-lock-evidence/v5-as-reviewed.md`。上層：#405 清單「boot-tidy 幾乎每次開機都沒做到」；設計 `405-signed-boot-design-v3.md`（2026-12-12 凍結）的 L4 與 §3.2；`255-sl7-slots.md` §4.1、§4.2。前四版：`405-tidy-lock-design-v1-history.md` – `-v4-history.md`。審查紀錄見 §18。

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

**之前的測試為什麼沒看到，以及問題從何時開始**：CI 的 boot-tidy 測試都在沒有 helper 的環境跑。每日驗證（`scripts/dv/slot-floor-255.sh:35-40`）在開機很久之後才手動跑，那時鎖是空的。我 12-17 在實驗紀錄看到這一行，標了 ❓ 沒有查（`405-bootloader-experiments.md:143`）。SL-7 設計檢查鎖衝突時只看了「OTA 寫入中不會同時 boot-tidy」（`255-sl7-slots.md:223`）。**問題不是一開始就有**：SL-7 的真機紀錄（PR #467，2026-12-04，image `1.5.14-wsl.42`）D1「after one reboot, at 25 s: `BELOW-FLOOR-DISABLED`」、D4「at 25 s `TRYOTHER from=B to=A`」，開機時的整理和試另一槽都成功了；那時 helper 開機時也已經會讀兩槽（11-13 #324 起）。之後的變化是 #547（2026-12-16，我在 #405 寫的）把 Pi 4 的 `bootinfo` 換成新格式（`cmd_bootinfo_405`：掛另一槽外層、掃描），開機時每次 2–4.8 秒（§1 表），超過 boot-tidy 的 3 秒。⚠️ 這是時間線推論：沒有直接量過 #547 之前 `bootinfo` 的耗時；實作時在 45d7 上用 #547 之前的映像量一次（T-R5）。我先前說「之前的版本應該也一樣」是錯的。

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

**沒有用阻塞等待，用輪詢**：busybox `flock` 沒有 `-w`（45d7：`Usage: flock [-sxun] FD`），節點上沒有 `timeout` 指令（`bt14/procd-stop.txt`），也沒有小數 `sleep` 或 `read -t`。阻塞版要自己寫看門程序去殺卡住的 `flock`，會多一個子程序和一組中斷情況。輪詢不排隊（§1 看到一次插隊），但開機時其他持有者每次都只拿幾秒，180 次內一定碰得到空檔。這些持有者是：helper 啟動時的兩次 bootinfo；App 的 `update.check`（`precheck-node` 加一次重讀，helper 全域每 10 秒最多一次，`node/update.go:35`、`:326-333`）；tick 的 disarm（`updwork.go:906-913`）；helper 若一直當機重啟，每次各兩次。輪詢不公平（§1 就看到後來的人先拿到），所以 180 次內**不保證**碰得到空檔；讓它可以接受的是上限和 fail-safe 的 rc 14：碰不到就這次不整理，下次開機再來。真正長時間擋住它的是寫入和 arm，那種情況本來就應該等。

**沒有用 3**：rc 14 有兩個來源。一是拿不到鎖；二是另一槽外層掛在別處（`batman-slot:458`）。後者可能是暫時的（§10 的 mount namespace 情況），也可能要重開才會好。呼叫方分不出來，所以等待的規則放在鎖的擁有者。

**沒有用 4**：autocommit 刻意不依賴啟動順序（`/etc/init.d/batman-autocommit:3-4`）。讓 helper 延後第一次讀取會把兩個元件綁在一起，ble-ok 的 `ConfigOK` 和 App 開機頭 30 秒的狀態都要跟著改（擁有者沒有選）。

沒有遇到專利。這兩種做法都是一般技術。

## 4. 修法

### 4.1 `batman-slot boot-tidy`：一次拿鎖，整理，必要時試另一槽

`cmd_boot_tidy` 改成：

1. `slot_lock 180`：最多試 180 次，間隔 1 秒。其他指令不給參數，維持 4 次。
2. 照今天的順序檢查：`assert_fw_sane`、`need_rundir`、`on_committed`（不在已提交的預設槽就結束），讀本次開機已定案的裁決（`settled_verdict`，`batman-slot:1384`）。
3. 照今天的規則整理（`tryother_clear`、`tidy_405`，或非 pi4 的規則），寫 `SLOT TIDY result=… verdict=<讀到的裁決或 none>` 一行（§4.4）。今天 `cmd_boot_tidy` 在 pi4 是 `tidy_405; return 0`、非 pi4 有五個提早返回，要改成每條路都會走到 `SLOT TIDY` 和第 4 步。整理途中若 `die`（`tboot_open` 18、`img_bytes` 18），這次就不試另一槽；今天 autocommit 不論 boot-tidy 結果都會叫 tryboot-other（`batman-autocommit:378-383`），這個耦合是新的，接受（§6），因為這種 `die` 代表外層或卡片讀不到，`try_other` 也會因同樣原因拒絕。
4. **同一次拿鎖裡**：若裁決是 `f5 too-new` 或 `f5 broken`，呼叫 `try_other`。這是從 `cmd_tryboot_other` 抽出來的函式，檢查和步驟照今天（`batman-slot:1458-1491`：標記、`[tryboot]` 指向、`slot_selectable_405`、版本、下限、供電、p6、`ota-armed.mesh`、`arm_tryboot`、寫標記、讀回、`reboot`），只是不再自己拿鎖。在 boot-tidy 這條路上有三點不同：
   - **boot-tidy 路上用 rw 掛另一槽外層，失敗才退回 ro**：`tidy_405` 不改，它照今天自己掛、自己卸（`batman-slot:1165`、`:1217`、`:1227` 等）。`try_other` 判斷「可不可選」時（`slot_selectable_405`，`:911-918`，今天固定 `tboot_try ro`）多一個模式參數：boot-tidy 路上先用 rw（和整理同一種模式），rw 掛不上再試 ro，兩種都不行就 `TRYOTHER-REFUSED why=outer-unmountable`；`tryboot-other` 指令維持 ro。理由（第 4 輪 MAJOR-1，WSL 6.6 已重現，`405-tidy-lock-evidence/ns-ro.txt`）：整理卸載後，若 helper 剛好在私有 mount namespace 啟動了指令（`cmd/batman-provhelper/update.go:29`；`provstore/exec.go:96-99`），rw 掛載的複本還活著，這時 ro 掛同一個裝置會被 kernel 拒絕，但 rw 會成功（`ns-ro.txt`：rw rc 0）。反方向（外面活著的是 ro 複本，例如操作員或 DV 的 `bootinfo` 留下的）則 rw 會失敗、ro 會成功，所以退回 ro。不採用「整理和試共用一個掛載」：`tidy_405` 途中會自己卸載再掛（`:1217`、`:1227`），而第二次掛載前的 `tboot_elsewhere`（`:458`）會把自己的 `/mnt/slotboot.$$` 當成「掛在別處」而 rc 14；改它要重寫 `tidy_405`，而且 rw 掛載會跨過 `slot_info`、`ee_check`（最多 2×10 秒，`:970`）、`power_ok` 一直留著，helper 複製到它的機會變大（第 5 輪 MAJOR-1）。
   - **2026-12-18 更正（寫測試時實測，`405-tidy-lock-evidence/ns-rmdir.txt`）**：上面的理由不完整。在 init namespace 刪掉掛載點目錄時，kernel 會把**每個** namespace 裡掛在那裡的複本一起卸掉。`tboot_close` 卸載後會 `rmdir` `/mnt/slotboot.$$`，所以整理途中被 helper 複製的 rw 掛載，在整理關掉外層時就跟著消失，之後 ro 掛載會成功。只有掛載點目錄留著的複本才會活下來：別人掛的（不是 batman-slot 的 `/mnt/slotboot.$$`），或 batman-slot 在 `umount` 和 `rmdir` 之間被殺。rw→ro 的退回仍然保留（無害，涵蓋這些少見情況），結構不變；第 4 輪 MAJOR-1 描述的「整理後 helper 的複本還活著」在正常路徑上不會發生。T-L9 依實測改寫（§15）。
   - **重開後明確結束**：busybox `reboot` 只通知 procd 就回來（CI 替身也這樣，`tests/sl7/slot-floor-255.sh:89`、`:132`），所以 `try_other` 呼叫 `reboot` 之後 boot-tidy 立即 `exit 0`，不再做任何事。另外，boot-tidy 開頭若看到 try-other 標記帶著**本次開機**的 boot_id（這次開機已經試過、正在關機），就不整理、不掛載，`SLOT TIDY result=nothing why=try-armed`、rc 0（關機途中第二個 boot-tidy 不會掛到即將試開的槽）。 **順序**（第 5 輪 MINOR-5）：拿鎖 → 讀 try-other 標記看是不是本次開機的 → `assert_fw_sane`、`on_committed`、讀裁決 → 整理 → `try_other`。標記的檢查放在拿鎖之後，因為第二個 boot-tidy（例如操作員 `restart` autocommit：`sl7_committed_boot` 在 autocommit 的單一實例檢查之前，`batman-autocommit:395` 對 `:402-410`）可能已經在等鎖，等第一個試完重開、放鎖後才拿到。標記讀不到 = 視為「不是本次開機」，安全，因為之後 `try_other` 看到標記存在就會以「already tried」拒絕。
   - **arm 到重開之間不被訊號打斷**：從 `arm_tryboot` 之前到 `reboot`，boot-tidy 和 `tryboot-other` 兩條路都忽略 TERM、HUP、INT、PIPE（`trap '' TERM HUP INT PIPE`），並把這段的 stdout／stderr 導到 `/dev/null`（`arm_tryboot` 會寫 warn，`:716`、`:744-745`；DV 和操作員經 ssh 用 `o=$(… 2>&1)` 讀，`slot-floor-255.sh:46`，ssh 斷了下一次寫就會 SIGPIPE，第 5 輪 MINOR-4），結束後恢復。否則轉送的 TERM（§4.3）可能讓節點留在「旗標已設、沒有標記」而繼續運作，之後任何一次重開都變成意外的試用（第 4 輪 MINOR-2）。這一段只有幾個檔案寫入，有上限。 忽略訊號不會讓關機卡住：procd 停止逾時後會 KILL autocommit，最後的 `kill -1 KILL` 也照樣有效；卡片卡住時 `sync` 停在 D 狀態，和訊號無關（既有）。
   - 拒絕時（`try_other` 自己的檢查不過）：不 `die`，寫 `SLOT TRYOTHER-REFUSED why=<單字>` 一行，boot-tidy 照樣 rc 0（整理已經做完）。`try_other` 呼叫的函式裡仍會 `die` 的（`arm_tryboot` 沒設成、標記寫不進去後解除旗標、`img_bytes`）保持 `die`，boot-tidy 以那個 rc 結束（1／18），見 §6。
   - 試的時候：`reboot` 之後立即 `exit 0`（見上）。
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
| `SLOT TIDY result=<acted\|nothing\|deferred> rule=<…> why=<…> verdict=<code\|none> waited=<秒>` | batman-slot | 拿到鎖之後每條路都寫一行（整理做完、試另一槽之前）。不在已提交的預設槽時寫 `result=nothing why=not-committed`；本次開機已試過時寫 `why=try-armed`。等滿 180 秒拿不到鎖時**不寫** `TIDY`，只有既有的 `SLOT DIE cmd=boot-tidy rc=14` |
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
| `batman-slot boot-tidy` 的行為與結束碼 | batman-slot → ① autocommit `sl7_committed_boot` ② DV `slot-floor-255.sh:35-40` ③ 操作員 | **改**：最多等 180 秒拿鎖；f5 時同一次拿鎖裡試另一槽並重開。0 = 整理做完（試另一槽被拒也是 0，看 trace；試了則重開後 0）；1 = `try_other` 的 `arm_tryboot` 沒設成，或標記寫不進去、已解除旗標；14 = 等 180 秒仍拿不到鎖，或另一槽外層掛在別處；17／18 = `assert_fw_sane` 拒絕；18 = 整理或 `try_other` 讀不到外層／映像大小（這次不試） | ① 只記一行，下次開機再問 ② DV 在 f5 節點不跑；時限 300 秒 ③ 操作員在 f5 節點手動跑會觸發求救，`batman-slot` 開頭的用法說明寫明 | root | ① `tests/sl7/autocommit-sl7-255.sh`：A3 兩列由「boot-tidy，然後 tryboot-other」改成「只有 boot-tidy」；T-L1、T-L8 ② T-D2 |
| `batman-slot tryboot-other` | batman-slot → DV `slot-floor-255.sh:41-50`、操作員；**autocommit 不再呼叫** | 不變（4 次，拒絕時 rc 非 0） | DV 第 4 項：拒絕原因必須是裁決 | root | T-L3、T-D2 |
| `try_other` 函式（抽出） | batman-slot 內部 → boot-tidy、tryboot-other | 呼叫前必須已持有鎖、已掛 `/boot`；外層掛載模式由呼叫者給：boot-tidy 給「rw，不行再 ro」，`tryboot-other` 給 ro | — | — | `tests/sl7/slot-floor-255.sh` 的 S7-T1–T6 兩條路各跑一遍（T-L8） |
| `slot_lock`（被測試抽出） | batman-slot → `tests/prov-p1/s5-slot-lock.sh`（CI `ci.yml:271`） | 預設仍是 4 次；參數可省略 | 抽出的函式若呼叫 `st`／`otalog`，harness 要有替身 | root | 原有各列加一列：「給 180 時，持有 2 秒的人放開後拿得到」 |
| 其他指令的 rc 14 | batman-slot → helper（`slotReason`，`node/update.go:58-59`）、platform-ab、操作員、`scripts/test-s5-node-254.sh`（FB6：持鎖指令結束後 1 秒內放鎖）、`scripts/node/prov-p9-254.sh:79`（`bootinfo` rc 14 重試 3 次，被合法寫入者持有 → INVALID）。這兩支在 rule 6 真的觸發的節點上，開機時會碰到 boot-tidy 持鎖最多約 25 秒（`slot_info`＋`ee_check`）；預期不需要改，實作時各跑一次確認 | 不變 | 不變 | root | 既有；T-L4 |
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
| 同上 | helper 在私有 mount namespace 跑的指令（`cmd/batman-provhelper/update.go:29`；`provstore/exec.go:97-99`） | 若在 boot-tidy 掛著另一槽外層時啟動，會複製到那個 rw 掛載，直到它結束。① 它自己之後拿到鎖時，`tboot_elsewhere` 看到「掛在別處」→ rc 14 → E_BUSY，60 秒後再試。② 這段期間，**任何**對同一個外層的 ro 掛載都會失敗（`405-tidy-lock-evidence/ns-ro.txt`）：boot-tidy 自己的 `try_other` 不受影響（沿用同一個 rw 掛載，§4.1）；但之後同一次開機裡的其他 ro 讀取（例如操作員手動 `tryboot-other`、`bootinfo`）會得到「外層掛不起來」，直到那個 helper 程序結束（最多該指令的時限＋30 秒） | App 看到一次「忙」；操作員可能看到一次「掛不起來」 | 該程序結束 | T-L9 |
| 同上 | autocommit | 等子程序；收到 TERM 就轉送 | 無 | 子程序結束 | T-L6 |
| 同上 | DV | 非 f5 節點：等，最多 180 秒；f5 節點：第 3、4 項不跑 | 那一段變慢 | 同上 | T-D2 |
| 同上 | 關機 | autocommit 先被停（K01）→ 轉 TERM → batman-slot 結束 | 無 | 立即；子程序若在 arm 到重開的臨界段裡，TERM 被忽略，autocommit 等到 procd 停止逾時被 KILL，子程序做完、呼叫 reboot 後結束 | T-L6 |
| `try_other` 已設旗標、寫好標記、呼叫 `reboot` 但節點沒有重開（procd 活著但不服務） | 整個系統 | 節點繼續跑，tryboot 旗標已設、標記已寫；本次開機之後的 boot-tidy 都 `why=try-armed` 跳過；helper 和 App 看到的仍是 f5 | trace 有 `SLOT TRYOTHER`；halow-status 顯示已試過 | 下一次任何方式的重開就是那次試用（既有行為） | T-L11（`reboot` 替身什麼都不做） |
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
| `try_other` 途中被中斷 | 檢查階段（設旗標之前）：什麼都沒寫。臨界段（`arm_tryboot` 之前到 `reboot`）：TERM、HUP、INT、PIPE 都被忽略，只剩 KILL 或斷電能打斷；落在設旗標之後、寫標記之前（`:1481-1483`），就留下「旗標已設、沒有標記」，和既有的斷電列相同（`255-sl7-slots.md` T6：下次開機就是試用，結果決定去留；沒有標記代表還能再試一次，上限由標記控制） | 既有 |
| 臨界段裡收到 TERM（關機：autocommit 轉送） | 被忽略；autocommit 一直等，直到 procd 的停止逾時把它 KILL；batman-slot 變成孤兒，做完臨界段、呼叫 `reboot`、結束 | 已在關機，等於試用開機 |
| 關機最後的 `kill(-1, SIGKILL)` 打到臨界段 | 同斷電 | 同斷電列 |
| 等滿 180 秒 | rc 14、一行 trace | 下次開機 |

## 10. 跨元件對話（階梯圖）

基準 `405-ladders.mmd` 改三處，已和設計 PR 一起改（§16）：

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
| boot-tidy 掛著外層時，helper 的私有 namespace 指令剛好啟動 | 該指令保有 rw 掛載的複本直到結束；它之後 rc 14 →「忙」，60 秒後再試；boot-tidy 的 `try_other` 用同一個 rw 掛載判斷可不可選，不受影響 | 一致（T-L9）；v4 的版本會在這裡誤判「掛不起來」而不試 |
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
| 正常停止（關機） | autocommit 被停；batman-slot 3 秒內自己結束 | autocommit 轉 TERM，batman-slot 立即結束；只有在臨界段裡時才會等到 procd 的停止逾時（最多延後這麼久，不會卡住） | T-L6 |
| 重開 | 同一般開機 | 同上 | T-R3（20 次） |
| 升級（OTA 試用、提交後第一次開機） | 試用開機不跑 sl7（`batman-autocommit:389-392`）；提交後第一次開機多半 rc 14 | **從提交後第一次開機起，每台節點每次開機都會真的套用整理規則**；先用唯讀預覽看每台會做什麼 | T-P1、T-R2 |
| 退回 | 不跑 sl7 | 同左 | 既有 |
| 降版到沒有這個修改的版本 | — | 回到兩次各 4 次；沒有新的持久格式；舊版不讀新的 trace 行 | 不需要 |
| 當機或重複當機 | 被殺的 batman-slot 沒拿著鎖時無影響 | 同左；helper 重複當機時每次重啟多兩次持鎖，上限仍是 180 次 | T-L2 |
| 斷電、斷網 | 等鎖時斷電無影響 | 同左；`try_other` 途中斷電：既有 T6 | §9 |
| 依賴元件重啟（helper） | 舊子程序跑完才放鎖 | 同左 | L4a |
| 依賴元件活著但不服務 | boot-tidy 3 秒後放棄 | helper bootinfo 卡住：最多約 120 秒後拿到；arm／寫入很久或卡片 I/O 卡住：180 秒後放棄，下次開機；converge 不給裁決：120 秒後跳過，`AC SL7-SKIP`；procd 不處理 `reboot`：節點帶著已設的旗標繼續跑，下一次重開才試（§8） | T-L2、T-L10 |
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
| boot-tidy（開機約第 25–30 秒） | root 在開機後立即 sysupgrade（stage 2 對剩下的程序 TERM，約 1 秒後 KILL） | batman-slot 要等前景指令（`sleep`、`dd`、`power_ok`、`ee_check`）結束才跑 TERM trap；KILL 先到就留下 `/mnt/slotboot.<pid>`（`batman-slot:180-186` 記載的同一種殘留），stage 2 的寫入因此 rc 14 | 接受：只有 root 在開機頭半分鐘內手動 sysupgrade 才會遇到，結果是 fail-safe（拒絕寫、重開回舊槽），重跑即可。今天 boot-tidy 幾乎不跑所以少見，修好後機率變成「每次開機頭半分鐘」 |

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
| SL-7 真機 S7-D1、D4、D5 當時開機整理和試另一槽都成功 | PR #467 本文（2026-12-04）：D1「at 25 s: `BELOW-FLOOR-DISABLED`」、D4「at 25 s `TRYOTHER`」、D5 一次試、退回、不再試。所以 #255 不需更正；退化在那之後（§1） |
| 私有 namespace 裡的 rw 掛載複本會讓同一裝置的 ro 掛載失敗 | WSL `6.6.114`（節點 `6.6.138`）重現：`405-tidy-lock-evidence/ns-ro.sh`／`ns-ro.txt`：對照 ro 成功；複本存在時 ro rc 32「already mounted or mount point busy」、rw 成功；複本結束後 ro 成功。**2026-12-18 補**：只在複本的掛載點目錄還在時成立；在 init namespace 刪掉掛載點目錄會把所有 namespace 裡的複本卸掉（`ns-rmdir.txt`：留目錄 → 複本在、ro rc 32；刪目錄 → 複本不見、ro rc 0）。batman-slot 自己的 `/mnt/slotboot.$$` 會被 `tboot_close` 刪掉 |
| 刪掉掛載點會卸掉其他 namespace 的複本 | WSL `6.6.114`：`405-tidy-lock-evidence/ns-rmdir.sh`／`ns-rmdir.txt`（2026-12-18）；`tboot_close` 的 `umount` + `rmdir`（`batman-slot:470`）|
| busybox `reboot` 會回來 | `tests/sl7/slot-floor-255.sh:89`、`:132` 的替身與期望 rc 0；實作時在 45d7 上確認（T-L8 真機列） |

**升級前的唯讀預覽（T-P1）**：修好後，每台節點下一次已提交的開機都會真的套用規則。實作 PR 合併前，對每台 bench 節點（45d7；47ee、6c89 屬 v2.1，要先問）唯讀列出：另一槽的 `bootinfo`、`slot_info` 版本、和下限的比較、有沒有 try-other 標記、本次裁決，預測第一次會做什麼。另外清點會刻意做出另一槽狀態的 bench 程序：`405-bootloader-experiments.md:139-141`、私有 repo 的 runbook D1–D9、ab-selftest，每項寫一句「會不會被整理掉、怎麼避開」。

**實作清單**（實作細節，結構不變；每項附一個會抓到它的測試）：

- `slot_selectable_405` 加模式參數（rw→ro 退回）；`tidy_405` 不改。測試：T-L8 的「f5、健康、無複本」列，T-L9 ①③。（第 5 輪 MAJOR-1，實作細節）
- 臨界段的忽略清單含 PIPE，輸出導到 `/dev/null`。測試：T-L12 的管線列。（第 5 輪 MINOR-4）
- 標記檢查放在拿鎖之後、掛載之前。測試：T-L11 的第二實例列。（第 5 輪 MINOR-5）
- `SLOT TIDY` 的 `rule`／`why` 字詞、`TRYOTHER-REFUSED` 的 `why` 字詞，在實作時訂定，由 status-405 的那一列固定。測試：T-L5。
- 測試開關的名稱和讀法（§4.6）。測試：T-L2 的四列（5 秒、垃圾值、空檔、正式映像）。
- `try_other` 從 `cmd_tryboot_other` 抽出時，`die` 改成「記一行並回傳」只用在 boot-tidy 那條路，`tryboot-other` 那條路保持 `die`。測試：T-L8。
- TERM 轉送：trap 在 `&` 之前掛；pid 空就略過；log 的 rc 取第二次 `wait`；子程序收完才 `trap - TERM`。測試：T-L6（替身回 14 → log 寫「rc 14」）。
- autocommit-sl7-255 原本在 `bash -c` 下跑，`log` 是空替身（`:33`、`:54`）。轉送那一列改在 busybox ash 下跑，並斷言 log 內容。測試：T-L6 的 CI 部分。
- autocommit 的背景子程序在 dry run 不啟動（`batman-autocommit:367`，dry run 已直接返回）。測試：既有 autocommit-sl7-255。
- `batman-slot` 開頭的用法說明：boot-tidy 在 f5 節點會試另一槽並重開。

## 15. 追溯表（實作前先有測試）

**測試檔（2026-12-18 寫好，實作前；負對照記在測試 PR 與 #405）**：

| 列 | 檔案 |
|---|---|
| T-L1、T-L2、T-L3、T-L4、T-L5、T-L7、T-L8（Pi 4 卡上的列）、T-L9、T-L11、T-L12、T-S1 | `tests/405/tidy-lock-405.sh`（loop 裝置上的新格式卡，真的 `batman-slot`；介面字詞在檔頭定下） |
| T-L8（S7-T1–T6 經 boot-tidy 再跑一遍） | `tests/sl7/slot-floor-255.sh` 最後一段 |
| T-L6（CI 部分）、T-L10、A3／A4 改成只呼叫 boot-tidy | `tests/sl7/autocommit-sl7-255.sh`（新列在 busybox ash 下，`log`／`otalog` 是會記錄的替身） |
| T-D1 | `tests/prov-p1/s5-slot-lock.sh`（`slot_lock 180` 一列） |
| T-D2 | `tests/405/dv-tidy-405.sh`（真的 `chk_slot_floor_255`，假節點） |
| T-H1 | `feed/batman-prov/src/node/tidylock405_test.go`（①②③；③ 的翻轉測試：apply 改用快取 → FAIL） |
| T-L8 的非 pi4 列（五個提早返回、pi3 + f5 → `not-pi4`） | **不在本版**（擁有者 2026-12-18）：Pi 3 已不量產（擁有者 2026-12-12）；要 Pi 3 版面的卡才能測。實作照設計寫（非 pi4 路徑也寫 `SLOT TIDY`），但沒有測試佐證 |
| T-R1–T-R5、T-L6 真機、T-P1 | 45d7 真機，實作 PR 時做（T-R2、T-R4 的負對照要先在建置 27 上記） |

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
| T-L8 | §4.1、§6、§11：只有 f5 才試；同一次拿鎖；拒絕不影響 rc；每條提早返回都走到 `SLOT TIDY` | `tests/sl7/slot-floor-255.sh` 的 S7-T1–T6 改成經 boot-tidy 跑一遍、經 `tryboot-other` 跑一遍；另加：f5 + 背景程序在 boot-tidy 整理完的瞬間搶鎖 → 試另一槽照樣完成（中間不放鎖）；valid／f1／factory-pending → 絕不呼叫 `arm_tryboot`；pi3 layout + f5 → `TRYOTHER-REFUSED why=not-pi4`；rc 1（`arm_tryboot` 失敗、標記寫不進）、18（`img_bytes`）各一列；非 pi4 五個提早返回各一列都有 `SLOT TIDY`；真機列：45d7 上 `reboot` 回來（確認替身的行為）；**f5、另一槽健康、沒有 namespace 複本 → rc 0 而且試了**（抓「沿用自己的掛載時 `tboot_elsewhere` rc 14」這類錯） | 舊程式：boot-tidy 不試 → 「經 boot-tidy」那幾列 FAIL；搶鎖那列在舊的兩段呼叫上 rc 14 → FAIL |
| T-L9 | §4.1、§8、§10：私有 namespace 保有掛載的複本（2026-12-18 依 `ns-rmdir.txt` 改寫） | `tests/405/tidy-lock-405.sh`（loop 裝置上的 FAT，`unshare -m`）：① 掛載點留著的 rw 複本（對照：此時 ro 掛載失敗）→ `try_other` 用 rw 判定、試了 ② 整理途中被複製的掛載：boot-tidy `umount` + `rmdir` 之後，複本裡的 `bootinfo B` rc 0（複本已被卸掉）③ 掛載點留著的 ro 複本 → rw 失敗、退回 ro、試了；rw 和 ro 都掛不上（保留 FAT 簽名、前 510 位元組清 0）→ `TRYOTHER-REFUSED why=outer-unmountable` | ① 在今天的兩段呼叫和 v4 的做法（`try_other` 用 ro）上 → 拒絕 → FAIL；② 在今天的程式上也通過（記錄 kernel 行為） |
| T-L10 | §4.2、§8：converge 不給裁決 | autocommit harness（busybox ash，`otalog` 改成會記錄的替身；今天 `autocommit-sl7-255.sh:33`、`:54` 是 `bash -c` 加空替身，看不到）：verdict 檔不出現、`SL7_WAIT=3` → 寫 `AC SL7-SKIP`、不呼叫 boot-tidy | 舊程式沒有那一行 → FAIL |
| T-L11 | §4.1：重開後明確結束；本次開機已試過就不整理；順序 | `try_other` 成功後（`reboot` 替身回 0、什麼都不做）boot-tidy 立即 rc 0、沒有後續 trace；**第二個 boot-tidy 在第一個設旗標時已經在等鎖** → 拿到鎖後不掛載、`result=nothing why=try-armed`、rc 0；標記檔讀不到 → 當成不是本次開機，之後 `try_other` 以「already tried」拒絕 | 舊程式：`reboot` 回來後繼續跑 → FAIL；檢查放在拿鎖之前的寫法 → 第二個實例掛載 → FAIL |
| T-L12 | §4.1：arm 到重開之間不被訊號打斷 | harness：在 `arm_tryboot` 替身裡送 TERM 給 boot-tidy → 試照樣完成（標記寫了、`reboot` 呼叫了）；`tryboot-other` 那條路同樣；讀輸出的管線在 `arm_tryboot` 替身執行時關閉（模擬 ssh 斷線）→ 標記照樣寫了 | 舊程式：TERM 在 arm 之後 → 旗標已設、沒有標記 → FAIL |
| T-R5 | §1：退回點是 #547 | 45d7 上用 #547 之前的 Pi 4 映像（若還能開：舊格式卡）量開機時 `bootinfo` 的持鎖時間；或在建置 27 上比較 `bootinfo` 與 #547 前版本的單次耗時 | 推論的佐證；量不到就保留 ⚠️ |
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

下表各列已在設計 PR 裡改好（2026-12-18）。

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | 不改：沒有新狀態；「f5 → 試另一槽」那條箭頭的動作者從 autocommit＋tryboot-other 改成 boot-tidy（註記） |
| 階梯圖 `405-ladders.mmd` | L1 參與者說明；L4 改成一次拿鎖的整理＋試另一槽；新增 L4a |
| `255-sl7-slots.md` | §4.1「誰觸發」改成 boot-tidy；§4.2 規則 3 加註等鎖；`:223` 那列補上開機時 helper 的讀取 |
| 威脅模型 `255-threat-model.md` | 邊界和流程不變；F14 那列的 #405 註記加一句，指向本設計 |
| 安全架構 `security-architecture.md` | 不改：沒有新的控制、秘密或邊界 |
| `405-signed-boot-design-v3.md` | L4 中斷列與 §3.2 加註，指向本設計；`405-bootloader-experiments.md:143` 的「原因沒有查（❓）」改成指向本設計 |
| 描述舊的「兩次呼叫」流程的文件 | `255-sl7-trace.md:28-29`（A2、A3：「只有 too-new / broken 再呼叫 tryboot-other」→ boot-tidy 自己試）；`255-sl7-slots.md:201`（tryboot-other 的 rc 讀者不再是 autocommit）；`255-radio-owner-design-v2.md:113`、`255-radio-owner-design-v3.md:121`、`255-state-layout.md:115`（各一句改成 boot-tidy） |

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
| — | v4 的內容 | — | 第 3 輪 MINOR 的處理：#2 → §4.8 改寫不變式並補測試；#3 → §4.8「已知且接受」；#4 → §8、§10、T-L9；#5 → §4.1 列出 precheck-node／arm；#6 → §10 更正；#7 → §4.5 改寫並補 T-H1 的條件；#8 → §4.3、§14 實作清單；#9 → §4.2 `AC SL7-SKIP`、T-L10；#10 → §4.6 只在 bench 映像生效 |
| 4 | v4 | APPROVE-WITH-CHANGES，但 1 個設計 MAJOR | MAJOR-1：helper 的私有 mount namespace 保有整理用的 rw 掛載複本，`try_other` 之後的 ro 掛載失敗 → f5 時不試。我在 WSL 6.6 重現（`405-tidy-lock-evidence/ns-ro.txt`）。MINOR 10 項。另外查清 S7-D1／D4 當時在開機時成功，問題由 #547 引入（§1）。審查者判定這是新機制（跨 namespace 的掛載），不是前三輪的問題，停止規則不再觸發 |
| 5 | v5 | （第 4 輪改動） | MAJOR-1 → §4.1 外層只掛一次、§8、§10、T-L9；MINOR-1 → §4.1 重開後結束、T-L11；MINOR-2 → §4.1 臨界段、T-L12；MINOR-3 → §4.1、§6 rc 表、T-L8；MINOR-4 → `verdict=`；MINOR-5 → §16；MINOR-6 → §3；MINOR-7 → §1、§14；MINOR-8 → T-L10；MINOR-9 → §13 接受；MINOR-10 → §4.1 第 3 步、T-L8 |
| 5 | v5 | **APPROVE-WITH-CHANGES，沒有設計 BLOCKER／MAJOR → 凍結** | MAJOR-1（實作細節）：v5「整理本來就只掛一次」和程式不符（`tidy_405` 途中卸載再掛；沿用自己的掛載會被 `tboot_elsewhere` rc 14）。已核對屬實。改成審查建議的較簡單做法：`tidy_405` 不改，`try_other` 在 boot-tidy 路上用 rw、不行再 ro（§4.1）。設計 MINOR：#2 rw／ro 都失敗的行為與 ro 複本（§4.1、T-L9 ③）；#3 §8、§9、§12 的關機行為；#6 procd 不處理 reboot 的依賴列；#7 §6 補兩個讀者；#8 §4.4 trace 一致性。實作細節 MINOR：#4 PIPE、#5 順序，進實作清單。依規則，只剩實作細節時凍結 |
