# #41 設計 v4 審查 — 審查者 D（停止後新結構的第一輪）

- 審查對象：`docs/design/41-volatile-design-v4.md`（branch `design/41-volatile`，commit `0bb50b0`），連同 `41-states.mmd`、`41-ladders.mmd`、`41-stop-round3.md`。整份重審。
- 依據：擁有者全域規則「Design review」、`41-reviews/brief-v4.md`、`<Batman checkout>/docs/design/REVIEW.md`、`255-threat-model.md`（§2 B-n、§9 R-n）、`lifecycle-states.md`。
- 擁有者的決定（專屬 16 MB tmpfs、`batman-omd-db` S98、`db/` 建在 tmpfs 裡、ckeys 設 `dbFile`、不做 47ee 的 OOM 測試）不重議；我查過，這個結構**可行而且安全**，下面的發現都不需要改結構。
- 方法：
  - 上游 openmanetd 1.3.10 原始碼（WSL `~/omd-src/openmanetd-1.3.10`）；procd `procd-2026.03.14~c59f2d80`、go-sqlite3 v1.14.49（內含 SQLite 3.53.4）原始碼（WSL `firmware-174`）；Batman 原始碼（本 worktree）。
  - 45d7（`<45d7 address>`，uptime 3:13）只做唯讀指令：`cat`、`grep`、`sed -n`、`ls`、`/proc/mounts`、`/proc/meminfo`、`/proc/<pid>/fd`。沒有寫入、沒有掛載、沒有重啟。brief 第 9 點寫「no ssh」，派工指示允許對 45d7 唯讀；照派工指示做。
  - ⚠️ 一個模擬：WSL 的 user namespace 裡掛 `tmpfs size=16m,nr_inodes=16,mode=0700`，用 Python 的 SQLite 3.45.1 照上游的 pragma、schema、upsert、`DeleteDuplicateMeshNodes` 灌 62 KB 的列。**不是節點、不是 mattn 的 3.53.4**，只當成線索，結論都要由 T41-8 在 45d7 上確認。

## 0. 先前技術（先看）

有，來源清楚：OpenWrt `/tmp`、Linux tmpfs `size=`/`nr_inodes=`、dnsmasq `dhcp-lease-max`、本專案 provd 上傳區先例、SQLite 原子提交、上游 `resetDBOnStart`；專利「沒有遇到」。§2 說明了為什麼掛載放 Batman 自己的 init 而不是 firmware 補丁。沒有重造已解的問題。

provd 先例我在節點上核對過，掛載選項在這顆核心上確實生效：

```
45d7 /proc/mounts: batman-provd-bulk /tmp/run/batman-provd-bulk tmpfs rw,nosuid,nodev,noexec,relatime,size=246700k,nr_inodes=16,mode=700,uid=471,gid=471 0 0
```

補充（不是發現）：資料層也有現成的上限 `PRAGMA max_page_count`（只限主檔、不限 WAL，而且要改上游）；設計選容器層（tmpfs `size=`）是對的，可以在 §1 記一行「為什麼不用它」。

## 1. 「`db/` 的做法」與掛載函式：openmanetd 會不會寫到共用 `/tmp` 或 overlay？

| 要成立的條件 | 結果 | 證據 |
|---|---|---|
| openmanetd 不會自己建資料庫的資料夾 | ✅（1.3.10） | 上游 `MkdirAll` 只出現在 sysupgrade、`handlers.go:808`（設定檔的資料夾）、`whisper.go:167`；`database/db.go:30-80` 只 `sql.Open("sqlite3","file:"+path+...)` + `PingContext` + pragma + DDL，沒有建資料夾 |
| 開不了資料庫 → 程序結束（不是帶著壞連線照跑） | ✅ | `openmanet/openmanet.go:74-77`：`log.Fatal()`。注意 comms（PTT）在這之前就 `Enable()`（`:65-67`），所以 PTT 也跟著程序一起停 |
| procd 在 respawn 上限後停 | ✅ | procd `service/instance.c:865-876`：`respawn_count > respawn_retry` → `halt`；45d7 的 init 是 `respawn 3600 5 5` |
| S98 一定在 S99 openmanetd 之前跑完 | ✅（附條件） | procd `rcS.c:201` `max_running_tasks = 1`（一個接一個）；`rcS.c:161` 每支開機腳本 15 s 逾時，`runqueue.c:260` 用 **SIGKILL** 結束。`S98batman-omd-db` 依字母排在 `S98joinwatch`、`S98sysntpd` 之前 |
| openmanetd 在 S98 之前不會被別人啟動 | ✅ | bat0-up 的 `procd_add_interface_trigger` 是 openmanetd 自己 start 時才註冊（45d7 `/etc/init.d/openmanetd`）；USB hotplug 只處理 `add/remove`，不處理開機的 coldplug（`/etc/hotplug.d/usb/30-openvlm-openmanetd:8-24`）；joinwatch 在 S98 之後才起 |
| 非 root 不能預放連結或資料夾 | ✅ | 45d7 `drwxr-xr-x root root /tmp/run`；`tmp-trust-280` |
| 已掛載的判斷看的是「這個掛載點」而不是「所在的檔案系統是 tmpfs」 | ✅ 先例是對的，設計文字沒寫明 | `batman-provd.init:24`：`awk -v d="$BDIR" '$2 == d {print $3}' /proc/mounts`。若實作改用 `stat -f` 之類看「所在檔案系統」，`/tmp` 本身就是 tmpfs → 沿用 → 在共用 `/tmp` 建 `db/`，整個做法失效（MINOR-5） |

結論：結構上成立。剩下的洞都要 root 才能造成（我們自己的錯），放在 MINOR-4、MINOR-5，用測試擋。

## 2. 16 MB、`nr_inodes=16` 夠不夠；滿了 SQLite 怎麼做

- **inode**：根目錄 + `db/` + `.db` + `-wal` + `-shm` = 5，16 夠。✅
- **正常使用**：WAL 自動 checkpoint 是 1000 頁；`journal_size_limit` 預設 -1，所以 WAL 檔**不會縮回**，停在約 4 MB 的高水位。45d7 今天 `openmanetd.db-wal 177192 B`、`-shm 32768 B`、主檔 4096 B（`ls -la /etc/openmanetd/`）。正常的列只有數百位元組，所以 4 MB（WAL）+ 很小的主檔，遠低於 16 MB。✅
- openmanetd 只開一條連線（`db.go:62` `SetMaxOpenConns(1)`），程序內沒有長時間的讀者擋住 checkpoint；外部讀者（有人手動開 `sqlite3`）才會讓 WAL 長過 4 MB。
- **`-shm` 擴大時不會 SIGBUS**：SQLite 3.53.4 擴大 shm 時逐頁寫一個位元組，失敗回 `SQLITE_IOERR_SHMSIZE`（`sqlite3-binding.c:45376-45383`），不是 mmap 之後才出錯。✅
- **滿了之後**（⚠️ 模擬，見方法）：

```
inserted forged rows: 220 first error: OperationalError('database or disk is full')
   files: {'openmanetd.db-shm': 32768, 'openmanetd.db-wal': 4177920, 'openmanetd.db': 12566528}
updates of existing rows: 50 tried, failed 39 OperationalError('database or disk is full')
new small node insert: OperationalError('database or disk is full')
closed cleanly  →  reopen OK; integrity: ('ok',) count: (225,)
update after reopen: OperationalError('database or disk is full')
(mode=crash, os._exit 中途結束)  →  reopen OK; integrity: ('ok',)
```

  也就是：沒有損壞；滿了之後重開資料庫（respawn、bat0-up、USB hotplug 的 restart）仍然開得起來；但**已有鄰居的更新也大多失敗**，表等於凍結；而且約 220 列就滿，不是 §13 寫的 260 列（WAL 的 4 MB 高水位占掉四分之一）。見 MINOR-1。

## 3. 發現

### MAJOR-1（design，持續狀態的依賴元件）：N1X（掛不上、openmanetd 停）的依賴元件只列了 halow-status；autocommit、meshled 與會再啟動 openmanetd 的幾條路都沒有列，§6a「OTA 試用：不影響提交」在 N1X 時不成立

**情境**：一個新映像的 `batman-omd-db` 有錯（我們自己的錯，這是掛載失敗最可能的來源；設計 §13a 說 tmpfs 掛載「幾乎只會因為記憶體不足失敗」，但 `size=16m` 的 tmpfs 不預先配置記憶體，開機時 ENOMEM 實際上不會發生），經 OTA 進到試用槽 → 每一次開機都是 N1X。

**證據**（45d7 唯讀）：

| 依賴元件 | 原始碼 | N1X 期間它做什麼 | 設計有沒有列 |
|---|---|---|---|
| batman-autocommit | `/usr/bin/batman-autocommit:559`：`for s in mesh11sd openmanetd wpad; do running "$s" \|\| { echo "svc $s down"; return 1; }`；`running` 用 `/etc/init.d/<svc> running`（`:519-522`） | 健康檢查失敗 → 試用槽**不提交** → deadline 後退回舊槽 | 沒有；§6a 反而寫「不影響提交」 |
| meshled | `/usr/bin/meshled:115-117`：`pgrep -x/-f openmanetd \|\| fail "svc:openmanetd"` | LED 顯示失敗 | 沒有 |
| joinwatch（addr-defer reconcile） | `/usr/bin/joinwatch:213-215` 每個 tick 呼叫 `batman-addr-defer reconcile`，在條件成立時對 openmanetd 做一次 detached `start` | 再一輪 respawn 直到上限（有上限，見 decider 的 cap） | 沒有 |
| batman-slot commit | `/usr/sbin/batman-slot:1295`：`setsid /etc/init.d/openmanetd start` | 再一輪 respawn | 沒有 |
| bat0-up 觸發、OpenVLM USB hotplug | 45d7 `/etc/init.d/openmanetd` 的 `procd_add_interface_trigger ... restart`；`30-openvlm-openmanetd:29` | 每次事件再一輪 respawn（每輪最多 6 次、間隔 5 s） | 沒有；狀態圖只畫了「respawn 5 次後停」 |
| halow-status | `/usr/bin/halow-status:111`：`running openmanetd \|\| hc CRIT svc` | CRIT | 有 |

結果大多是好的：**autocommit 的健康檢查讓「掛載壞掉的映像」自動退回**，這正是 fail-closed 在 OTA 上安全的理由，設計應該寫出來當作論據；已提交的槽上 N1X 會一直持續（每次開機都一樣），出口是 OTA，不是「重開」。但依擁有者規則，持續狀態的依賴元件沒有列、沒有測試，就是 MAJOR。

**修法**（不加新機制，只補列與斷言）：
1. §10 為 N1X 補上表中每一列（autocommit、meshled、joinwatch reconcile、batman-slot commit、bat0-up、USB hotplug），各附 `file:line` 與測試。
2. §6a 的 OTA 那一列改成：「掛載正常 → 不影響；N1X → autocommit 不提交 → 退回舊槽（這是想要的）」。§7「死路 N1X 的出路是重開」改成：「暫時原因 → 重開；映像本身的錯 → 試用槽自動退回，已提交的槽要 OTA」。
3. §13a 的 fail-closed 理由改用上面的論據，拿掉「幾乎只會因為記憶體不足」。
4. 測試：T41-5 加斷言——N1X 時 `batman-autocommit` 的 `autocommit.why`（或 log）是 `svc openmanetd down`；meshled 的失敗原因含 `svc:openmanetd`；觸發一次 bat0-up 或 `/etc/init.d/openmanetd start` 後 openmanetd 又停在上限、`/tmp/run/openmanetd/db` 仍不存在。T41-6 加一例：試用槽在 N1X → 不提交、退回（負對照：掛載正常的試用槽提交）。
5. `41-states.mmd`：N1X 加上「[bat0-up／USB／joinwatch／slot commit 的 start] / 再一輪 respawn → N1X」的自迴圈，並在迴圈檢查表寫它的上限（每個事件最多 6 次）。

### MINOR-1（design，依賴元件那一列與實際行為不符）：N2F 不是「新鄰居寫不進、舊列還在」，而是整張表凍結；容量約 220 列，不是 260 列

- ⚠️ 模擬（§2）：滿了之後 50 次既有列的更新有 39 次 `database or disk is full`，重開資料庫之後更新仍然失敗。所以 N2F 期間**真實鄰居的位置與 IP 也不再更新**，只是舊值還在。
- 容量：`journal_size_limit` 預設 -1，WAL 停在約 4 MB（模擬 4,177,920 B），剩下約 12 MB 給主檔 → 約 220 列 62 KB 的偽造列。
- 誰受影響：讀這張表的只有 openmanetd 的節點 API（`server/handlers/node.go:22`）與位址保留（`address_reservation.go:55`，#463 延後）。App 不讀（A8）。所以影響仍然只在 openmanetd 自己的 API，嚴重度不變。

**修法**：§10 N2F、§13「約 260 列」、L41-2、`41-states.mmd` 的 N2F 說明改成「表凍結（新增與更新都失敗），舊值保留，約 220 列」。T41-8 加斷言：滿了之後，一個既有鄰居的 `updated_at` 是否還會變（記下實際結果）；`kill` openmanetd 讓它 respawn 一次 → 照樣起得來、`PRAGMA integrity_check` = ok。

### MINOR-2（design，安全宣稱）：R103 寫「符合」說過頭——有上限的是儲存，不是速率與 CPU

R103（`255-threat-model.md:1215`）要「size and rate limits … CPU and memory stay within the stated bound」。本設計把**儲存**限在 16 MB，但：
- 每一筆收到的 alfred 節點資料都跑一次 upsert 加一次 `DeleteDuplicateMeshNodes`（`mgmt/node.go:257-281`；`query.sql` 的那句要對整張表做 `GROUP BY` 再 join 回主表讀 `updated_at`）。62 KB 的列把 `updated_at` 推到溢位頁之後，每次都要讀過整張表（約 12 MB）。⚠️ 推論，沒量。
- 每一筆失敗都寫一行錯誤 log（`node.go:270`）。
- 筆數由 alfred 決定：來源數沒有上限、600 s 過期（設計 A12）。

**修法**：§13 R103 改成「部分符合：落地的空間有上限；處理速率與 CPU 沒有（上游）」，§17 威脅模型的註記照這個寫；T41-8 在表滿時從本機 alfred 送一批（例如 1000 筆）節點資料，量 openmanetd 的 CPU 與 logd 每分鐘行數，記下數字。若 CPU 長時間滿載，向上游開的 issue 一併寫進去（不在本設計加機制）。

### MINOR-3（design，契約；r3 MINOR-3 沒有真正關閉）：§5「`config.yml` 壞掉」那一列說「`dbFile` 仍會被補上，所以資料庫回到 tmpfs」——不成立

上游 `cmd/root.go:94`：`if err := viper.ReadInConfig(); err == nil { ... }`——解析失敗**靜靜地**全部用預設值。檔案壞在非受管理的行時，`omWith` 原樣保留那些行，再在最後補上受管理的鍵（`ckeys/files.go:173-196`），整份檔仍然解析不了 → 補上的 `dbFile` 讀不到 → 資料庫回到預設的 `/etc/openmanetd/openmanetd.db`（overlay），每次開機如此，到 OTA 或 F6 為止。

**修法**：§5 改成「0 位元組或只壞在受管理的鍵 → 下一次 converge 修回，資料庫回到 tmpfs；壞在其他行 → 整份讀不到，資料庫回到 overlay，持續到 OTA／F6（bench 上 guard 會紅；現場看不到）」。T41-1 照 r3 的修法加兩個輸入（0 位元組、壞在非受管理的行），斷言「輸出能被 YAML 解析」——後者預期不能，記成已知限制。

### MINOR-4（implementation detail）：T41-4 與 T41-5 的斷言分不出「專屬 tmpfs」與「共用 `/tmp` 裡的同名資料夾」；T41-5 的做法在真機上做不到

- T41-4 用 `/proc/<pid>/fd` 比對路徑，但不論有沒有掛上，路徑都是 `/tmp/run/openmanetd/db/openmanetd.db`。要比的是**裝置**：`stat -c %d` 該檔 = 該掛載點，且 ≠ `/tmp/run`（或讀 `/proc/<pid>/mountinfo`）。
- 「`db/` 只存在於掛上的 tmpfs」依賴上游**不會**替 `dbFile` 建資料夾（1.3.10 ✅，§1）。這是供應鏈的假設，上游升版就要重驗：T41-5 在 N1X 時斷言 `/tmp/run/openmanetd/db` 不存在、openmanetd 沒有在 `/tmp` 任何地方開出資料庫檔。這是「fail-closed」這個宣稱的負對照。
- T41-5 寫「開機前先在掛載點放一個普通檔佔住」：`/tmp` 是 RAM，開機前放不了。在 bench 上改成：停 openmanetd → `umount /tmp/run/openmanetd` → 放一個普通檔 → `/etc/init.d/batman-omd-db start`（應拒絕）→ `/etc/init.d/openmanetd start`（應停在上限）→ 清掉 → 重開。
- 測試：上述三點就是 T41-4、T41-5 的斷言；負對照是故意在 `/tmp/run/openmanetd`（普通資料夾）裡先建 `db/` 時，T41-4 的裝置比對必須 FAIL。

### MINOR-5（implementation detail）：掛載函式要寫明的幾個條件

照 provd 先例，但 §0、§11 的文字要具體到能測：
1. 「已掛載」只看 `/proc/mounts` 第 2 欄**完全等於** `/tmp/run/openmanetd`（`batman-provd.init:24` 的寫法），不能用「所在檔案系統是 tmpfs」。
2. 沿用既有 tmpfs 前，確認選項含 `size=16384k` 與 `nr_inodes=16`；不符 → 不沿用、記 log（N1X）。否則一個沒有上限的 tmpfs（root 手動、或未來別的腳本）會讓上限悄悄失效。
3. `mkdir db` 之前，確認那個資料夾的裝置號 ≠ `/tmp/run` 的裝置號（確定是在掛載裡面）。
4. 不寫 `stop()`／不 `umount`（openmanetd 開著檔，`umount` 會 EBUSY；強制卸載會讓 openmanetd 寫到底下的普通資料夾）。
5. §11 的中斷表加上 procd 開機逾時：15 s 後 **SIGKILL**（`rcS.c:161`、`runqueue.c:260`），留下的狀態與表中各列相同。

**測試**：T41-9 各加一例：沿用一個沒有 `size=` 的 tmpfs → 拒絕；掛載點是普通資料夾且已含 `db/`、mount 失敗 → 函式回失敗且不碰 `db/`（記為「root 才造得出來」的殘餘）；`/proc/mounts` 有 `/tmp` 但沒有 `/tmp/run/openmanetd` 那一行 → 會去掛，不沿用。

### MINOR-6（implementation detail）：#280 的 `/tmp` 檢查會擋下新的路徑字面值；放寬 allowlist 依 REVIEW.md 是 L3 項目，§18 沒列

`scripts/check-tmp-trust.sh:11,16` 要求每個 `/tmp` 字面值都在 `scripts/tmp-trust-allowlist.txt` 有一行；ckeys 的 `dbFile` 常數與 `batman-omd-db` 的掛載點都是新的字面值（現有的只有 `depersonalise.sh` 那一行 `/tmp/run/openmanetd\.db`，`allowlist:13`）。REVIEW.md 把「widening an allowlist」列為削弱驗證關卡（L3 觸發）。**修法**：§18 列出要加的兩行與理由（照 provd 那兩行的寫法）。**測試**：CI 的 `check-tmp-trust`／`test-tmp-trust` 在沒有這兩行時 FAIL（內建的負對照）。

### MINOR-7（implementation detail）：表滿時，列出節點的查詢會把暫存檔放到共用 `/tmp`，也會讓 openmanetd 的記憶體暫時變大

- SQLite 的暫存目錄依序是 `SQLITE_TMPDIR`、`/var/tmp`、`/usr/tmp`、`/tmp`（`sqlite3-binding.c:46460-46473`）；OpenWrt 的 `/var` 在 `/tmp` 上。`ListMeshNodes` 是 `ORDER BY hostname`（`query.sql`），約 12 MB 的列超過排序器預設約 2 MB 的記憶體 → 溢寫到共用 `/tmp` 的暫存檔（開了就刪，`find` 看不到）。只有一條連線，所以一次最多一份。⚠️ 推論。
- 同一個查詢把整張表讀進 Go 的記憶體再編碼成 JSON。
- 都有上限、都是暫時的，不改變 #264 的結論（約 200 MB 餘裕），但 §10 的 #264 那一列只算了 16 MB。
- **測試**：T41-8 在表滿時呼叫一次節點 API（127.0.0.1:8087），記 `df /tmp` 的峰值與 openmanetd 的 `VmHWM`；§10 #264 那一列寫「16 MB + 查詢時暫時 X MB（T41-8 實測）」。

### MINOR-8（design，狀態圖）：`41-states.mmd` 與 §7 表不一致

表裡有「N2、N2F [openmanetd 當機] / respawn → 同一狀態」，圖只有 N2 的自迴圈，沒有 N2F 的；也沒有 MAJOR-1 第 5 點的 N1X 再啟動迴圈。A6 只引了 `S11batconverge`、`S99openmanetd`，要補「`S98batman-omd-db` 排在 `S98joinwatch` 之前，rcS 一次跑一支」（`rcS.c:201`）——改名時這個順序會被打破（例如叫 `omd-db` 就會排在 joinwatch 之後）。**修法**：圖與 A6 照補。

## 4. 先前發現是否關閉

| 發現 | 狀態 | 說明 |
|---|---|---|
| r1 MAJOR-1 刪檔 | ✅ | v4 不刪檔 |
| r2 MAJOR-1、r3 MAJOR-1（共用 `/tmp` 滿、RAM 被釘住、全 mesh、OOM） | ✅ 由結構關閉 | 最多 16 MB；`df /tmp` 不受資料庫影響。剩下的見 MINOR-1、2、7 |
| r3 MINOR-1、MINOR-2（靜默、autocommit、重開後再灌滿） | ✅ 不再適用 | 共用 `/tmp` 不會被資料庫撐滿 |
| r3 MINOR-3（`config.yml` 壞在非受管理的行） | ❌ **沒有關閉** | v4 的新文字反而說資料庫會回到 tmpfs（MINOR-3） |
| r3 MINOR-4（「今天 overlay 滿 → 永久 F5」） | ✅ | 已拿掉 |
| r3 MINOR-5（WAL 寫一半） | ✅ | 已拿掉（§8 斷電列改成「沒有東西在寫 overlay」） |
| r3 MINOR-6（guard 沒回應 SKIP） | ⚠️ 部分 | T41-4 沒回應記 FAIL；guard 自己的 SKIP 留著（設計明說不改），可接受，但 guard 是主要回歸防線，建議實作 PR 一起改 |
| r3 MINOR-7（yaml.v3 重排後 ckeys 重寫） | ✅ | §6a 照實寫 |

## 5. 威脅模型

### STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → alfred → openmanetd → 專屬 tmpfs | 偽造鄰居：不變，活到重開 | 以負載 MAC 改別人的列：不變；表滿之後連真實鄰居的更新也停（MINOR-1） | 不適用 | mesh 上本來公開 | 儲存有上限（16 MB）✅；處理速率／CPU 沒有（MINOR-2）；查詢時暫時溢寫共用 `/tmp`（MINOR-7） | 沒有讀者依表做決定（#463） |
| B15 本機非 root → `/tmp/run` | 不能預放連結或資料夾（root 0755） | 不能寫 | 不適用 | 0700，讀不到（比今天 0644 緊） | 不能寫進專屬 tmpfs；`/tmp` 本來就可寫滿（既有，不受本設計影響） | 不適用 |
| B11 手機 AP | 不適用 | 不適用 | 不適用 | API 只聽 loopback | 不變 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增；例外：N2x、S-root、`config.yml` 壞在非受管理行（MINOR-3） | 不適用 | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 各槽各自的狀態 | N1X 的試用槽不提交 → 退回（MAJOR-1，方向安全） | 不適用 |
| 節點內 root（`Persist*`、設定 API、batman-omd-db） | — | 可改 `dbFile`（下一次 converge 蓋回）；可掛一個沒有上限的 tmpfs 讓 init 沿用（MINOR-5） | 漂移記在 converge.log | — | — | root 全權（#423 S-A） |

### R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增鄰居資料到卡上（MINOR-3 的例外） |
| R92 | 改善 | 成員能造成的空間耗用從無上限變成 16 MB |
| R99 | 保持；N1X 時方向安全 | 掛載壞掉的試用槽不提交、退回（MAJOR-1） |
| R103 | **部分符合**（設計寫「符合」） | 儲存有上限；速率與 CPU 沒有（MINOR-2） |
| R110 | 保持 | ckeys 多一個受管理的鍵，失敗路徑不變 |

§10 殘餘風險：S-41a′ 比 v3 小得多；照 MINOR-1、MINOR-2 寫準確即可。

## 6. 依角色攻擊

- **遠端（mesh 上持有密碼的成員，或被移除、還沒換金鑰的成員）**：最多寫滿 16 MB → 表凍結、log 環被洗、可能吃 CPU（MINOR-1、2）。不能讓 openmanetd 停：滿了之後重開資料庫照樣開得起來（⚠️ 模擬，T41-8 驗）。
- **本機無特權程式**：寫不了、讀不了 `/tmp/run/openmanetd`；不能預放連結。
- **被攻破的元件**：openmanetd（root）全權；設定 API 改 `dbFile` 活到下一次 converge。OTS 租戶受 cgroup 限制，碰不到。
- **實體取得卡**：之後不再新增鄰居資料（MINOR-3 的例外）。
- **供應鏈**：上游若在新版替 `dbFile` 建資料夾，`db/` 的做法就悄悄失效 → MINOR-4 的 T41-5 斷言每次升版都要跑。上游改設定鍵名 → T41-4 看得到。
- **我們自己的錯**：init 有錯 → N1X → 試用槽自動退回（MAJOR-1，要寫進設計並測）；掛載的判斷寫錯（看所在檔案系統而不是掛載點）→ 做法失效（MINOR-5）；allowlist 沒加 → CI 紅（MINOR-6）。

## 7. 節點狀態走一遍（`lifecycle-states.md`）

§9 的對照表我逐列看過，與原始碼一致：`batman-omd-db` 不在 gate 的表裡（`gate.sh:8-23`：不在表裡的服務不受管制），所以 F5 也照掛（空的 tmpfs 不占記憶體）；openmanetd 照 gate 的 `om` 那一列只在 valid／f1／factory-pending 起。缺的只有 S-slot 在 N1X 時的行為（MAJOR-1）。

## 8. 負對照

- T41-1、T41-3、T41-4 的負對照設計已列；45d7 今天仍是 T0（`/proc/4357/fd` → `/etc/openmanetd/openmanetd.db{,-wal,-shm}`，`/tmp/run/openmanetd` 不存在、`config.yml` 沒有 `dbFile`）。
- 要補：T41-4 的裝置比對的負對照（MINOR-4）；T41-5 的 N1X 斷言與 T41-6 的「N1X 試用槽不提交」（MAJOR-1）；T41-9 的三個新例（MINOR-5）；`check-tmp-trust` 沒有 allowlist 行時 FAIL（MINOR-6）。
- T41-8 本來就不是修正的證明；要把 MINOR-1、2、7 的量測寫成具體斷言或記錄的數字。

## 9. 結論

**APPROVE-WITH-CHANGES。**

擁有者選的結構可行而且安全：我查過的部分都成立——openmanetd 1.3.10 不會替資料庫建資料夾、開不了就結束；procd 一次跑一支開機腳本，S98 一定在 S99 之前；openmanetd 在 S98 之前沒有別的啟動路徑；provd 先例的掛載選項在這顆核心上生效；inode 與正常使用的空間都夠；滿了之後（模擬）不損壞、重開資料庫照樣開得起來。r2、r3 的 MAJOR 由結構關閉。

仍有 1 個 design MAJOR（MAJOR-1：N1X 的依賴元件沒有列，§6a 對 OTA 的說法在 N1X 時不對）。它不要求改結構或加機制，只要補列、改三句文字、加幾個斷言；而且補上之後反而是 fail-closed 最好的論據（autocommit 讓壞掉的映像自動退回）。依擁有者規則，design MAJOR 未關閉要出 v5 並整份重審；因為只是補列，建議擁有者決定 v5 的重審範圍。

Design MINOR（1、2、3、8）在 v5 一起改。Implementation detail（4、5、6、7）連同它們的測試放進實作 PR 的檢查清單。
