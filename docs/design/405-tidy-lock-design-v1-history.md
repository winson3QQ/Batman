# #405 boot-tidy 搶不到 slot 鎖 — 設計 v1

狀態：草稿，送審中（2026-12-18）。上層：#405 清單「boot-tidy 幾乎每次開機都沒做到」；設計 `405-signed-boot-design-v3.md`（2026-12-12 凍結）的 L4 與 §3.2。

## 1. 問題（真機重現）

2026-12-18 在 45d7（firmware main `dbfc0dc3`，建置 27，A 槽已提交）：

- 重開 4 次，3 次在開機第 27–28 秒記 `SLOT DIE cmd=boot-tidy rc=14 msg=another batman-slot is using the slots — refusing to run concurrently`。45d7 p6 的 `ota-trace.log`：147 次開機中 boot-tidy rc 14 有 100 次，其他結果的 boot-tidy 只有 1 次（rc 18），真的做事的只看到 12-17 E6 那次 `DISABLE-FINISHED`。
- 在跑著的節點上重啟 `batman-provhelper`，2 秒後跑 `batman-slot boot-tidy`，每 0.2 秒列出開著 `batman-slot.flock` 的程序（原始紀錄 `405-tidy-lock-evidence/sim1.txt`）：
  ```
  324.34  batman-slot bootinfo A
  325.88  batman-slot bootinfo B
  325.93 .. 328.20  batman-slot boot-tidy   (先 sleep 1 等鎖)
  ```
  空閒時 `bootinfo A` 0.79 秒、`bootinfo B` 1.3 秒、`boot-tidy` 1.71 秒，那次 boot-tidy 等得到，rc 0。
- 開機中拿鎖的是 helper 這兩次 `bootinfo`，是從時間推的（`serving` 約第 23 秒；autocommit 約第 25 秒叫 boot-tidy；第 28 秒放棄），開機中 ssh 太晚才連得上，沒有當場看到。實作時要補上當場的證據（§10 T-R0）。

原因：`slot_lock` 拿不到鎖時只試 4 次、間隔 1 秒（`feed/batman-provision/files/usr/sbin/batman-slot:113-121`）；helper 啟動時的第一次 tick 立刻讀兩槽 bootinfo（`feed/batman-prov/src/cmd/batman-provhelper/main.go:345-347`、`node/updwork.go:916-920`），每次都拿鎖；autocommit 收到 rc 14 只記一行，不重試（`feed/batman-provision/files/usr/bin/batman-autocommit:378`）。設計 v3 L4（`405-ladders.mmd:119-120`）寫「rc 14，下次開機再問」，前提是 rc 14 很少；真機上它幾乎每次開機都發生。

## 2. 影響（為什麼要修）

boot-tidy 是下面三件事唯一的執行者，三件都在拿到鎖之後：

| 工作 | 沒做的後果 | 嚴重度 |
|---|---|---|
| 另一槽版本低於下限時停用它（§3.2 規則 6） | 開機程式自己退回（E4b、E10：11-17 版會在 boot.img 失敗後找下一個分割區）時可能開進低於下限的舊版。R77 的「不能降到下限以下」在更新路徑上有 `rollback`／`tryboot-other` 自己的版本檢查擋住，但開機程式退回不經過它們；停用就是為這條路設的 | 安全（R77、L9） |
| 補完被中斷的停用（規則 2、5）、標記 root 壞掉的槽（規則 4） | 另一槽停在「名字已改、root 開頭沒清」或「root 壞了但沒標記」，halow-status 的槽狀態行不對；開機程式退回時可能開進 root 壞掉的槽，核心掛不到 root 再重開 | 可用性 |
| 健康時清掉 try-other 標記（`tryother_clear`，`batman-slot:1401-1405`） | 之後真的遇到 `f5 too-new`／`f5 broken` 時，`tryboot-other` 看到舊標記就拒絕（`batman-slot:1466`「already tried once」），節點不會去試另一槽 | 可用性（f5 復原路徑） |

`tryboot-other` 本身也拿同一把鎖、也是 4 次 1 秒（`batman-slot:1458`），在 autocommit 裡緊接 boot-tidy 之後呼叫；開機時同樣可能撞到 helper。

## 3. 先前技術（Prior art）

開機時兩個服務搶同一把鎖，是常見的問題，已知做法有三種：

1. **拿鎖的一方設「最多等多久」**：apt 的 `DPkg::Lock::Timeout`，就是為了開機時 cloud-init 和 `apt-daily` 搶 dpkg 鎖而加的（Ubuntu bug 1693361：<https://lists.ubuntu.com/archives/foundations-bugs/2021-November/464192.html>；Debian deity 討論：<https://lists.debian.org/deity/2023/10/msg00012.html>）；`flock(1)` 的 `-w seconds`（util-linux，<https://man7.org/linux/man-pages/man1/flock.1.html>）。等的期間不持有任何東西，逾時就照原來的方式失敗。
2. **呼叫方遇到「忙」就重試**：unattended-upgrades 早期的做法（Launchpad bug 1260041：<https://launchpad.net/bugs/1260041>）。缺點：呼叫方要分得出「暫時忙」和「一直忙」。
3. **服務排序**（systemd `After=`、procd 的 START 順序）：讓一方等另一方做完。缺點：兩個不相干的元件綁在一起，而 autocommit 的檔頭已說明它不依賴啟動順序（`/etc/init.d/batman-autocommit:3-4`）。

**採用 1**，理由：

- 等的規則放在鎖的擁有者 `batman-slot` 裡，呼叫方（autocommit）不用改；
- rc 14 在 `batman-slot` 有兩個來源：拿不到鎖，或另一槽外層掛在別處（`tboot_elsewhere`，`batman-slot:458`，要重開才會好）。只有拿鎖這一步會等，所以第二種不會白等；換成做法 2，autocommit 分不出這兩種；
- busybox 的 `flock` 沒有 `-w`（45d7 上 `flock --help` 只列出 `-sxun`），也沒有小數 `sleep`，所以沿用現在每秒試一次的迴圈，只把次數改成依指令而定。

沒有遇到專利；做法是一般的有限等待，沒有照任何特定產品的方法。

## 4. 修法

`slot_lock` 加一個參數：最多試幾次（每次間隔 1 秒），沒給就是現在的 4 次。

| 指令 | 試幾次 | 理由 |
|---|---|---|
| `boot-tidy`、`tryboot-other` | 90 | 只在開機時由 autocommit 呼叫一次，沒有人在等它回答；helper 啟動時最壞是兩次 `bootinfo` 各跑到逾時 30 秒（`node/update.go:40` `tBootinfo`，逾時就先 TERM 再 KILL 整組，`provstore/exec.go:149-175`，鎖隨程序消失），合計 60 秒，再加餘裕 |
| 其他（`write`、`arm`、`disarm`、`bootinfo`、`commit`、`rollback`、`stage-root`、`apply`、`precheck-node`、`test-invalidate`） | 4（不變） | 有人在等回答（App 透過 helper，或操作員）；helper 已經把 rc 14 當 E_BUSY、60 秒後再讀（`node/update.go:38`、`:213`、`:225-229`） |

等到了就照原本的流程做；90 次都拿不到就 rc 14，訊息和 trace 跟現在一樣，autocommit 照現在記一行，下次開機再問。

另外兩個 trace 行（寫進 p6 的 `ota-trace.log`，`st`／`otalog`，不寫 kmsg）：

- `SLOT LOCK-WAITED cmd=<verb> s=<秒>`：等超過 3 秒才拿到鎖時記一行，現場才看得出這件事發生多少次；
- `SLOT TIDY-DONE slot=<另一槽> waited=<秒>`：boot-tidy 正常結束（`return 0`）時記一行。今天 boot-tidy 成功時大多數規則不留紀錄，所以「沒看到 rc 14」證明不了它跑過；這一行是驗證和現場判讀用的正面證據。

autocommit、helper、halow-status 都不改。

## 5. 擁有權

| 資源 | 唯一的擁有者 | 其他人 |
|---|---|---|
| slot 鎖 `$RUNDIR/batman-slot.flock`（核心 flock，跟著 fd 9 的 open file description） | `batman-slot`（每個實例輪流持有）；等多久也由它決定 | helper、autocommit 只是呼叫 `batman-slot`；`halow-status` 用 `slot_busy` 唯讀測試（`rundir.sh:57-61`），不拿鎖 |
| 另一槽的外層 FAT 與 root 開頭 | `batman-slot`（拿鎖時） | 不變 |
| try-other 標記 `/boot/BATMAN-TRYOTHER` | `batman-slot`（`tryboot-other` 寫、`boot-tidy` 清） | 不變 |
| `ota-trace.log` 的兩個新行 | `batman-slot` 寫 | 讀的人：操作員、驗證腳本；`halow-status` 的過濾式不含這兩個字（`halow-status:239`），不受影響 |

沒有第二個寫入者。

## 6. 契約

| 介面 | 寫的人 → 讀的人 | 何時有效、格式 | 缺、舊、壞時 | 誰寫得了 | 讀方的測試 |
|---|---|---|---|---|---|
| `batman-slot boot-tidy` 的結束碼 | batman-slot → autocommit `sl7_committed_boot`（`batman-autocommit:378`） | 0 = 做完（含「沒事可做」）；14 = 等 90 秒仍拿不到鎖，或另一槽外層掛在別處；17／18 = `assert_fw_sane` 拒絕 | autocommit 對所有非 0 都只記一行，下次開機再問（不變）。**改變**：14 從「等 3 秒」變成「等 90 秒」，autocommit 會晚最多 87 秒結束；它在已提交的開機上沒有其他工作 | root | `tests/sl7/autocommit-sl7-255.sh`（替身 batman-slot，順序不變）；新的 T-L1、T-L2 |
| `batman-slot tryboot-other` 的結束碼 | 同上（`batman-autocommit:382`） | 同上；成功時直接 `reboot`，不會回來 | 同上 | root | T-L3 |
| 其他指令的 rc 14 | batman-slot → helper（`slotReason`，`node/update.go:47-70`）、platform-ab、操作員 | 不變（4 次、約 3 秒） | 不變 | root | 既有 `tests/405/slot-write-405.sh`；新的 T-L4 確認沒有變慢 |
| trace `SLOT LOCK-WAITED`、`SLOT TIDY-DONE` | batman-slot → 操作員、驗證腳本 | 一行一事件，格式同 `otatrace.sh` | p6 沒掛上就不寫（`otatrace.sh` 既有行為），不影響 boot-tidy 的結果 | root | T-L5；`tests/405/status-405.sh` 加一條：這兩行不會改變槽狀態行 |
| slot 鎖本身 | batman-slot ↔ batman-slot | 只有 root 打得開（RUNDIR root 0700，`rundir.sh`，#280） | 鎖檔不見：`exec 9>>` 重新建立（既有） | root | 既有 #280 測試；T-S1 |

## 7. 機制狀態機與閉環檢查

**儲存的值**（這次修改只動等鎖那一步，不新增儲存的值）：

| 值 | 位置 | 存活 | 寫的人 |
|---|---|---|---|
| slot 鎖是否被持有 | 核心（flock） | 持有的程序與子程序都結束就消失，不跨開機 | batman-slot |
| 另一槽的狀態（`BOOT.IMG`、`BOOTOFF.IMG`、`BATMAN-BAD`、root 開頭） | p1／p3、p2／p4 | 持久 | batman-slot |
| try-other 標記 | p1（已提交槽的外層） | 持久 | batman-slot |
| trace 行 | p6 | 持久 | batman-slot |

**狀態**：這次沒有新的狀態。「boot-tidy 在等鎖」是一個最多 90 秒、會自己結束的步驟，不是狀態，所以畫流程圖（§9），不畫成狀態。另一槽的狀態圖仍是 `405-slot-states.svg`，不變；改變的是箭頭「已提交的開機 → boot-tidy 做規則 2／4／5／6」**實際會發生**（今天幾乎不發生）。

**循環**：

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| 等鎖迴圈 | 計數 `_n` 每次加 1 | 90 次（約 90 秒），之後 rc 14 |
| 每次開機 boot-tidy 都 rc 14（今天的情況） | 沒有任何值會讓它停；修好後，只有 helper 的寫入在開機頭 90 秒內一直拿著鎖才會再發生 | 修好後：一次開機最多一次；下次開機再問 |
| 停用 → 重開 → 再停用 | boot-tidy 看到 `BATMAN-BAD` 就不再動（既有規則 2／5） | 不變 |

**死路**：沒有新的。等 90 秒仍拿不到鎖 → rc 14 → 這次開機不整理，和今天一樣是有出口的（下次開機）。

## 8. 依賴元件在每個狀態做什麼

「狀態」指另一槽需要 boot-tidy 處理、但還沒處理的狀態。今天它幾乎一直留著；修好後到下一次開機就結束。

| 狀態 | 依賴的元件 | 狀態持續時它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 另一槽低於下限、還能開 | 開機程式（退回路徑） | 已提交槽開不起來時可能開進它 | halow-status 槽狀態行顯示版本；沒有「低於下限」的警告 | 下一次已提交的開機，boot-tidy 停用它 | T-R2 |
| 同上 | `rollback`、`tryboot-other` | 自己檢查版本，拒絕（`batman-slot:1474` 等） | 拒絕訊息 | 同上 | 既有 slot-floor-255 |
| 同上 | helper 的寫入 | 照常覆寫另一槽 | 更新進度 | 寫入完成 | 既有 |
| 停用做到一半（`– H –`、`– – –`） | 開機程式 | 沒有 `BOOT.IMG` 就跳過（E4a），不會開進去 | 槽狀態行 | 下一次開機補完 | 既有 S5、S6；T-R2 |
| try-other 標記留著、節點健康 | `tryboot-other` | 拒絕再試另一槽 | autocommit log「tryboot-other refused」 | boot-tidy 清掉（`TRYOTHER-CLEARED`） | T-R1 |
| boot-tidy 在等鎖（≤ 90 秒，步驟） | helper | 它的 `bootinfo`／寫入可能先拿到鎖；boot-tidy 拿到後，helper 的下一個呼叫 rc 14 → E_BUSY，60 秒後再讀（既有） | App 偶爾看到「忙」 | boot-tidy 結束（約 2 秒） | 既有 helper 測試；T-L1 |
| 同上 | halow-status | `slot_busy` 只看鎖是否被持有；等待中沒持有，回「不忙」 | 不變 | — | 既有 status-405 C8 |
| 同上 | autocommit | 同步等 batman-slot 回來 | 無 | rc 回來 | T-L1 |

## 9. 中斷表

等鎖迴圈的流程：`exec 9>>鎖檔` → 試 `flock -n 9` → 失敗就 `sleep 1`、計數加 1 → 到上限就 `die_c 14`。

| 在哪一步被中斷 | 留下什麼 | 下一次做什麼 |
|---|---|---|
| 等鎖時斷電 | 什麼都沒寫；鎖是核心狀態，斷電就沒了 | 下次開機重來 |
| 等鎖時 TERM（關機時 procd 停 autocommit，或 `killall`） | `batman-slot:189` `trap 'exit 143' TERM`；EXIT trap 只刪自己的 MBR 暫存檔，沒有掛載；fd 9 隨程序關閉 | 下次開機重來 |
| 等鎖時 INT、HUP | ash 預設結束；沒持有鎖、沒掛載，留下的只有 `tmpf` 的 MBR 暫存檔（`/tmp`，重開就清） | 同上 |
| 等鎖時 PIPE | autocommit 把輸出導到 `/dev/null`，不會有 PIPE；操作員 `\| head` 時同 TERM 處理（`batman-slot:190`） | 同上 |
| 等鎖時 KILL | 沒持有鎖；暫存檔留在 `/tmp` | 同上 |
| 拿到鎖之後被中斷 | 不變：§3.2 的中斷表（`405-signed-boot-design-v3.md` 的 L4 中斷列） | 不變 |
| 等了 90 秒，另一個 batman-slot 還拿著 | rc 14、一行 trace | 下次開機 |

## 10. 跨元件對話（階梯圖）

基準檔 `405-ladders.mmd` 這次改兩處（同一個 PR 一起改）：

1. L1 的 `batman-slot` 參與者說明：「others wait 3 s then rc 14」改成「boot-tidy / tryboot-other wait up to 90 s, other verbs 3 s, then rc 14」。
2. L4 拆成兩段：新的 **L4a（開機時：helper 啟動 ↔ autocommit ↔ 鎖）**，以及原本的 L4（拿到鎖之後的規則，不變）。L4 裡「lock held → rc 14, asked again next boot」改成「lock held for 90 s」。

L4a（文字版，與 mmd 相同）：

```
helper (root, tick at start then every 4 s; bootinfo timeout 30 s, node/update.go:40)
batman-slot bootinfo (root, private mount ns; 4 tries)
kernel flock on $RUNDIR/batman-slot.flock (root 0700)
autocommit (one-shot, START=99; waits for the settled verdict, SL7_WAIT 120 s)
batman-slot boot-tidy (root; up to 90 tries)

 ~23 s helper → bootinfo A → takes the lock ………… returns, releases
       helper → bootinfo B → takes the lock ………… returns, releases
 ~25 s autocommit → boot-tidy → lock busy → sleep 1 → … → takes the lock → rules → TIDY-DONE → rc 0
       autocommit: (f5 only) → tryboot-other → may also wait → arm → reboot
```

畫出的情況：

| 情況 | 結果 | 結束時各方相信什麼 vs 實際 |
|---|---|---|
| helper 的 bootinfo 正常（約 2–6 秒） | boot-tidy 等到後做完，rc 0 | autocommit：做完了；實際：做完了。一致 |
| helper 的 bootinfo 卡住（不回答） | helper 30 秒逾時 TERM／KILL 整組，鎖跟著消失；boot-tidy 拿到 | helper：那一槽讀取失敗，10 分鐘後再讀（既有）；實際：一致 |
| helper 在中途重啟 | 舊的子程序被殺或自己結束，鎖消失；新 helper 再讀，可能和 boot-tidy 互相等，不會兩個同時拿 | 一致 |
| App 在開機頭 90 秒內開始寫入（拿鎖數分鐘） | boot-tidy 90 秒後 rc 14 | autocommit：沒做（記 log）；實際：沒做。一致；寫入完成後下一次開機（試用開機不跑 sl7，提交後的開機才跑）再整理 |
| boot-tidy 先拿到，helper 的 bootinfo 撞上 | helper 的那次 rc 14 → 60 秒後再讀（既有） | 一致 |
| 對方被入侵（另一個 root 程序一直拿著鎖） | boot-tidy 每次開機 90 秒後 rc 14 | 這是信任區內部（都是 root），不跨邊界；root 被拿下時它本來就能直接改槽，等鎖不是保護 |

信任邊界：整段對話都在節點的 root 信任區內。B15（節點上其他本地程式 ↔ helper）：非 root 的程式打不開 RUNDIR（root 0700），所以拿不到、也佔不住這把鎖（§11 T-S1）。

## 11. 安全

- **資產與角色**：資產是「低於下限的舊版不會被開進去」（R77、L9）和 f5 復原路徑的可用性。遠端攻擊者：沒有新的輸入。本地非 root 程式：拿不到鎖（RUNDIR 0700），無法讓 boot-tidy 一直等到放棄。被入侵的元件：root 程式本來就能改槽。實體取得卡片：不變（B8）。供應鏈：不變。我們自己的失誤：如果誤把其他指令也改成 90 次，App 的操作會卡 90 秒 → T-L4。
- **攻擊面變化**：沒有新的輸入、檔案、環境變數或設定。等候次數寫死在程式裡，不讀環境變數（除了測試期間的既有 fault／test 機制，見 §14 實作待決）。
- **權限**：不變，root。
- **秘密**：無。
- **失敗時的方向**：等到上限仍拿不到鎖 → 不整理，和今天一樣（fail-safe：不會在別人寫槽時動另一槽）。
- **負向測試**：T-S1：以 nobody 身分打開鎖檔 → 被拒（既有 #280 測試涵蓋 RUNDIR，這裡加一條直接試 `flock`）。T-L2：另一個程序一直拿著鎖 → boot-tidy 在上限後 rc 14，另一槽沒被動過。

### DFD 與信任邊界

涉及的邊界：B15（非 root ↔ helper／RUNDIR），B8（卡片實體，不變）。涉及的流程：F14（更新組織節點的軟體：boot-tidy 是它在節點上的收尾）。沒有新的元素、流程或邊界。威脅模型的需求：R77（下限）、R71（降版後舊權限不復活，間接）。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| slot 鎖（B15 內側） | — 只有 root 打得開 | — 核心狀態，無檔案內容 | — 不記誰拿過；新的 LOCK-WAITED 行記等了多久 | — 無資料 | 非 root 無法佔鎖；root 可以，但 root 已是 TCB | — 不給任何權限 |
| boot-tidy 等鎖步驟 | — 不接受輸入 | — 等待期間不寫 | 新增 TIDY-DONE／LOCK-WAITED 行，現場看得出有沒有跑 | — | 最多拖慢 autocommit 87 秒；它已提交，沒有後續工作 | — |
| ota-trace 新行（p6，B8） | 有卡的人可以偽造行（既有：trace 不是證據鏈） | 同左 | 同左 | — 不含秘密 | — | — |

## 12. 生命週期

| 路徑 | 今天 | 修改後 | 測試 |
|---|---|---|---|
| 第一次開機（新卡、認領前） | autocommit 在已提交的開機上跑 sl7；helper 一樣先讀 bootinfo → 多半 rc 14 | 等到後做完 | T-R1 在新燒的卡上再跑一次 |
| 一般開機（start） | 多半 rc 14 | rc 0 + TIDY-DONE | T-R1、T-R3 |
| 正常停止（clean stop／關機） | autocommit 在 STOP 被停 | 等鎖時收到 TERM → 143，沒留東西 | T-L6 |
| 重開（restart） | 同一般開機 | 同上 | T-R3（20 次重開） |
| 升級與退回（OTA trial） | 試用開機不跑 sl7（`batman-autocommit:392` 只在 is-trial=1） | 不變；提交後的下一次開機才整理 | 既有 autocommit 測試 |
| 降版到沒有這個修改的版本 | — | 回到 4 次；沒有新的儲存值，沒有相容問題；trace 新行舊版不讀 | 不需要 |
| 當機或重複當機 | batman-slot 被殺：沒持有鎖時無影響 | 同左 | T-L6 |
| 斷電、斷網 | 等鎖時斷電：無影響；斷網無關 | 同左 | §9 |
| 依賴元件重啟（helper） | 鎖隨程序消失 | 同左；boot-tidy 可能晚一點拿到 | L4a 第 3 種 |
| 依賴元件活著但不服務（helper 的 bootinfo 卡住、App 的寫入很久） | boot-tidy 3 秒放棄 | bootinfo：30 秒後 helper 殺掉，boot-tidy 拿到；寫入：90 秒後放棄，下次開機 | T-L2 |
| 每個平台 | Pi 4（bcm2711）；Pi 3 已不量產支援（擁有者 2026-12-12），非 pi4 的 boot-tidy 走同一個 `slot_lock`，行為一樣 | 同左 | Pi 3 不實測（擁有者決定） |

## 13. 交互作用表

### 指令 × 欄位

| 指令 | 寫的欄位 | 秘密？ | 來自網路？ | 可還原？ |
|---|---|---|---|---|
| boot-tidy | 另一槽的外層檔名、`BATMAN-BAD`、root 開頭（既有）；try-other 標記（刪）；trace 兩行（新） | 否 | 否 | 停用要靠下次寫入；trace 只增不減 |
| tryboot-other | try-other 標記、tryboot 旗標（既有）；trace LOCK-WAITED（新） | 否 | 否 | 既有 |
| 其他指令 | 不變；等超過 3 秒的不會發生（上限 4 次），不寫 LOCK-WAITED | — | — | — |

### 功能 × 功能

| 功能 A | 功能 B | 互動 | 處理 |
|---|---|---|---|
| boot-tidy | helper 啟動讀 bootinfo | 搶鎖（本單） | boot-tidy 等 |
| boot-tidy | App 的 OTA 寫入 | 搶鎖；寫入要數分鐘 | 90 秒後放棄，下次開機；寫入期間絕不同時整理（既有原則，`255-sl7-slots.md:223`） |
| tryboot-other | helper 啟動讀 bootinfo | 搶鎖 | 一樣等 |
| boot-tidy 等待 | autocommit 停止（關機） | TERM | 143，無殘留 |
| trace 新行 | #41 T41-4（overlay 寫入量） | trace 在 p6，不在 overlay | 不影響；p6 每次開機多 1 行 |
| trace 新行 | halow-status 槽狀態行 | 過濾式不含新字 | 不影響；status-405 加一條確認 |

## 14. 假設與證據

| 假設 | 證據 |
|---|---|
| helper 啟動時立刻讀兩槽 bootinfo | `feed/batman-prov/src/cmd/batman-provhelper/main.go:345-347`（`tick()` 先跑一次）；`node/updwork.go:916-920`（`slotStale` 時讀）；真機 `405-tidy-lock-evidence/sim1.txt` |
| helper 的 bootinfo 有 30 秒上限，逾時殺整組 | `node/update.go:40`；`provstore/exec.go:149-175` |
| 鎖隨程序（含子程序）消失 | `batman-slot:105-108` 的說明；核心 flock 語意（flock(2)：鎖屬於 open file description） |
| busybox flock 沒有 `-w`、`sleep` 沒有小數 | 45d7 `flock --help`（`Usage: flock [-sxun] FD`）；`batman-slot:111` 的註解 |
| autocommit 對 boot-tidy 沒有逾時 | `batman-autocommit:378`（同步呼叫，無 `timeout`） |
| 試用開機不跑 sl7 | `batman-autocommit:390-392` |
| helper 把 rc 14 當 E_BUSY 並 60 秒後再讀 | `node/update.go:38`、`:58-59`、`:213`、`:225-229` |
| halow-status 不讀新行 | `feed/batman-provision/files/usr/bin/halow-status:239` 的過濾式 |
| **未驗證**：開機中拿鎖的就是 helper 的 bootinfo | 時間推論（§1）；實作時 T-R0 當場驗證 |

實作待決（實作細節，不影響結構；各附一個會抓到它的測試）：

- 90 次的上限在 CI 測一次要 90 秒。要嘛接受，要嘛用既有的 bench／測試機制（`fault`／`allowed`，`batman-slot:101-104`，只在 root 擁有的 `/tmp` 旗標存在時生效）縮短；不能用一般環境變數。測試：T-L2。
- LOCK-WAITED 的門檻（超過 3 秒）用計數判斷，不用時間。測試：T-L5。

## 15. 追溯表（實作前要先有測試）

| 列 | 設計出處 | 測試 | 在舊程式上的負對照 |
|---|---|---|---|
| T-R0 | §1：開機中拿鎖的是 helper 的 bootinfo | 真機：bench 用開機紀錄器（實作 PR 期間暫放，做完移除），記錄開機頭 60 秒內開著鎖檔的程序 | 不適用（觀察） |
| T-L1 | §4：鎖被拿 5 秒，boot-tidy 等到後 rc 0 並做事 | `tests/405/slot-write-405.sh`（或 sl7 harness）：背景 `flock` 拿 5 秒；另一槽放「停用做到一半」→ boot-tidy rc 0、`BATMAN-BAD` 寫了 | 舊程式 rc 14、沒寫 → FAIL |
| T-L2 | §4、§11：一直被拿著 → 上限後 rc 14，另一槽沒動 | 同上，拿著超過上限 | 舊程式也 rc 14（但 3 秒）；這列檢查「沒動」 |
| T-L3 | §4：tryboot-other 也等 | 同上（f5 too-new 情境，替身 reboot） | 舊程式 rc 14 → FAIL |
| T-L4 | §4：其他指令仍約 3 秒放棄 | 鎖被拿 10 秒時 `bootinfo B` 在 ≤ 5 秒內 rc 14 | 舊程式通過（確認沒變） |
| T-L5 | §4：trace 兩行 | T-L1 的 trace 有 `LOCK-WAITED`、`TIDY-DONE`；沒等的情況沒有 `LOCK-WAITED` | 舊程式沒有 → FAIL |
| T-L6 | §9：等鎖時 TERM | 等待中送 TERM → rc 143，沒有掛載、另一槽沒動 | 舊程式 3 秒就結束，測不到；這列只在新程式上有意義 |
| T-S1 | §11：非 root 佔不住鎖 | 以 nobody 執行 `flock` 開鎖檔 → 被拒 | 舊程式也通過（既有保護） |
| T-R1 | §2：真機，健康時清掉 try-other 標記 | 45d7：在 p1 放 `BATMAN-TRYOTHER`，重開 → 標記不見、trace 有 `TRYOTHER-CLEARED` 和 `TIDY-DONE` | 建置 27：標記留著、rc 14 → FAIL（實作前先記錄） |
| T-R2 | §2：真機，補完停用做到一半的另一槽 | 45d7：B 槽做成 `– – –`（拿掉 `BOOT.IMG`、不放 BAD），重開 → `DISABLE-FINISHED` | 建置 27：沒補 → FAIL（實作前先記錄；12-17 E6 那次剛好成功，要跑 3 次以上） |
| T-R3 | §7：每次開機都整理 | 45d7：20 次重開，rc 14 為 0、`TIDY-DONE` 20 行 | 建置 27：rc 14 約 2/3 |
| T-D1 | §10：基準階梯圖更新 | `405-ladders.mmd` L1、L4、L4a 與本設計一致（審查時對照） | — |

## 16. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 系統狀態圖 `405-slot-states.svg` | 不改：沒有新狀態 |
| 階梯圖 `405-ladders.mmd` | L1 參與者說明、L4 的 rc 14 那一格、新增 L4a（§10） |
| 威脅模型 `255-threat-model.md` | 不改邊界與流程；F14 那列的 #405 註記加一句：boot-tidy 改成等鎖，見本設計 |
| 安全架構 `security-architecture.md` | 不改：沒有新的控制或秘密 |
| `405-signed-boot-design-v3.md` | L4 中斷列與 §3.2 加註「rc 14 的等待見 405-tidy-lock-design」；`405-bootloader-experiments.md:143` 的「原因沒有查（❓）」改成指向本設計 |

## 17. 和之後工作的關係

- #401（LKG）會改 autocommit 的試用流程；本修改不動 autocommit，也不動試用流程，會保留。
- #405 剩下的程式項目（簽章中斷重設計、p6 預載等）不碰 `slot_lock`。
