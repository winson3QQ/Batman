# #41 設計 v6 審查 — 審查者 F（新結構的第 3 輪，整份重審）

- 審查對象：`docs/design/41-volatile-design-v6.md`（branch `design/41-volatile`，commit `0d0d00e`），連同 `41-states.mmd`、`41-ladders.mmd`。
- 依據：擁有者全域規則「Design review」、`41-reviews/brief-v6.md`、`review-v4-D.md`、`review-v5-E.md`。
- 擁有者決定，不重議：
  - 專屬 16 MB tmpfs，由 `batman-omd-db` 掛載，`db/` 建在 tmpfs 裡；
  - 掛載在 **S88**；
  - ckeys 設 `dbFile`；
  - 不做 47ee 的 OOM 測試；
  - 掛載缺少時 fail-closed。
- 方法：
  - 讀本 worktree 的原始碼。
  - 讀 WSL 裡的 procd `procd-2026.03.14~c59f2d80`（`rcS.c`、`state.c`、`plug/coldplug.c`、`plug/hotplug.c`、`plug/udevtrigger.c`）和 libubox `2025.07.23~49056d17`（`runqueue.c`）。
  - 讀上游 openmanetd 1.3.10（`internal/openmanet/openmanet.go`）。
  - 在 45d7（`<45d7 address>`，uptime 約 3.7 小時，verdict `valid`）只跑唯讀指令：`ls`、`cat`、`sed -n`、`awk`、對單一檔的 `grep`、`/proc`、`logread`、`dmesg`、`ubus call service list`。
  - 沒有寫入、掛載、重啟或 kill，也沒有用 `grep -r`。
  - 開機時的 log 和 dmesg 已經被 `br-ahwlan ... own address` 洗掉（logread 只剩 777 行）。我改讀 p6 上留存的 log 環 `/opt/batdata/log/shutdown_20261213-000234_72e1d16b.log`。那是一次**未認領（factory-pending → f1）的開機**，而且當時 OpenVLM 有接在 USB 上。

## 0. 先前技術

- §1、§2 完整，沿用 v5：OpenWrt `/tmp`、tmpfs 的 `size=` 和 `nr_inodes=`、dnsmasq `dhcp-lease-max`、provd 上傳區先例、SQLite，以及不用 `max_page_count` 的理由。
- 沒有重造已解的問題。
- 沒有遇到專利。
- provd 先例在 45d7 上再核對一次：
  - `/etc/init.d/batman-provd:23-27` 只看 `$2 == d`，從不疊掛；
  - `/proc/mounts` 的選項格式是 `rw,nosuid,nodev,noexec,relatime,size=246700k,nr_inodes=16,mode=700,...`；
  - 所以 §5 寫的 `size=16384k`、`nr_inodes=16`、`mode=700` 這幾個字串，在這顆核心（6.6.138）上就是這個寫法。

## 1. S88 這個選擇：我自己核對的結果

| 問題 | 結論 | 證據 |
|---|---|---|
| `/tmp/run` 在 S88 已存在嗎 | ✅ 是 | 45d7 `/etc/init.d/boot:26` `mkdir -p /var/run`；`/var -> tmp`（`ls -la /var`）；`/tmp/run` 是 `drwxr-xr-x root root` |
| S11–S89 的開機腳本有沒有啟動 openmanetd，或碰 `/tmp/run/openmanetd` | ✅ 沒有 | 逐一讀 45d7 `/etc/rc.d/S11*`–`S89*` 指向的檔：只有 `batconverge:3`、`batdata-mount:238,240,297` 提到 openmanetd，都是註解或開機原因的分類字串。S88 目前沒有別的腳本 |
| S11 的 converge 會不會叫服務 start | ✅ 不會 | `converge.go:624-626` 只在 `e.Services != nil` 時呼叫；只有 S89 的 `nodeS89Env`（`s89.go:112`）有設 `Services` |
| uci-defaults（S10boot 的 `uci_apply_defaults`） | ✅ 不會 start | 45d7 `/rom/etc/uci-defaults/*` 裡提到 openmanetd 的只有 `95-batman-storage`（註解）和 `99-halow-identity:25`（`uci set ...dhcpconfigured='0'`）。而且在 S11 之前，gate 一律拒絕（下一列） |
| preinit | ✅ 不碰 | 45d7 `/lib/preinit/*` 都沒有 `openmanetd` |
| S10boot 結尾的 `/sbin/reload_config` | ✅ 無關 | 這時 openmanetd 還沒註冊成 procd 服務，沒有觸發器可以觸發 |
| procd 觸發器（bat0-up、reload trigger） | ✅ 只在 openmanetd 啟動後才註冊 | 45d7 `/etc/init.d/openmanetd` 的 `service_triggers`。在 S88 之前，唯一可能的來源是下一列的 hotplug |
| hotplug（coldplug 和真的插拔） | ⚠️ 見 MINOR-1：設計的理由寫錯，結論大致成立 | 開機 coldplug 會送 `add`（`udevtrigger.c:101`）。擋住它的是 gate（S11 之前回 `deny:not-converged`）。S11 之後、S88 之前，真的插拔一次就會早啟動 |
| gate 和 F5 會不會影響 S88 的腳本 | ✅ 不會 | `gate.sh:36-45,89`：`batman-omd-db` 屬於 `none` 類，直接回 0，而且不讀 RUNDIR。F5 只讓 openmanetd 不起；掛載照做（空的 tmpfs 不占記憶體） |
| S88 一定在 S89 provhelper 之前跑完嗎 | ✅ 是 | `rcS.c:200-203`：`max_running_tasks = 1`；腳本的程序結束，才換下一支。provhelper 的 stage 2 在 goroutine 裡跑（E 引的 `main.go:288`），只會更晚 |
| 真實開機的時序 | ✅ 有一次樣本 | p6 留存 log（12-13，factory-pending → f1，OpenVLM 有接）：USB `1-1.3 0d8c:0012` 在核心時間 2.9 s 列舉（:262）；`procd: - init -` 在 10.09 s（:317）；converge 判定在 25.4 s（:623）；第一個 openmanetd 啟動是 `batman-provhelper[5329]: verdict f1: start openmanetd`（:883）；`openmanetd[7177] Database connection established`（:908）。**在這之前沒有任何 openmanetd 的 PID**。（這是今天的映像，還沒有本修正；它證明的是「S89 之前沒有人啟動 openmanetd」） |
| 開機腳本有沒有 15 s 的逾時 | ❌ **沒有**，設計寫錯了，見 MINOR-2 | `rcS.c:160-163`：`run_timeout = 15000` 只設給 `stop` 和 `shutdown`；開機的 `boot` 沒有逾時（libubox `runqueue.c:57-58`：`run_timeout` 是 0 就不設計時器） |

結論：**S88 成立**。v5-E 的 MAJOR-1 由這個位置真正關閉。S89 stage 2 的 start 一定在掛載之後；12-13 那次真實開機也顯示，provhelper 之前沒有別的啟動者。剩下的問題在第 2 節。

## 2. 發現

### MAJOR-1（design，持續狀態的依賴元件和讀者）：認領流程既是 openmanetd 的啟動者，也讀它的 procd 狀態，但 §4、§10、A17、L41-4 都沒有列

**情境**：

1. 一個節點處在 N1X：例如出廠時直接燒錄的映像，它的掛載有錯。直接燒錄的槽從一開始就是已提交的，不經過試用，所以 autocommit 不會把它退回。
2. 擁有者用 App 認領這個節點。
3. helper 在執行中套用：
   - `applyServicesStep`（`applynode.go:432-451`）對 gate 允許、而且已啟用的核心服務跑 `/etc/init.d/openmanetd start`。這是 §4 和 A17 沒列的**啟動者**，會讓 openmanetd 多跑一輪 respawn，最後又 halt。
   - 接著 A11 的判定：`applyJudgeOnce` 的 `kind == "claim"` 那一支設 `f.servicesOK = servicesUpT()`（`applynode.go:398-399`）。
   - `servicesUpT`（`applynode.go:476-489`）和 `servicesUp`（`sl3.go:324`）對每個 gated 服務問 `ubus call service list`。
   - `procdRunning`（`sl3.go:302-321`）在「有實例但 `running` 為假」時回 `configured=true, running=false`。
   - procd 在 respawn 撞到上限 halt 之後，實例還在（`instance.c:870-875`，E 已核對）。
   - 所以 `sl3Judge` 回 **`failed(services)`**（`sl3.go:67-70`）。
4. 開機時 S89 的 `sl3Report` 也用同一個判定（`sl3.go:447-449`）回報上一個操作。
5. 擁有者在 App 看到的結果：認領「失敗」（App 端的 apply 狀態只有 pending、ok、isolated、failed、stuck 這幾種，見 `owner.dart:125`）。v5-D 的 MAJOR-1 補過的其他依賴元件（autocommit、meshled、halow-status）都有列；這個沒有。

**判斷**：

- 這個行為本身是對的：openmanetd 確實沒在跑，回報 `failed(services)` 是照實說。
- 但它是持續狀態 N1X 的依賴元件（讀 openmanetd 的 procd 狀態），也是一個啟動者，設計沒有列，也沒有測試。依擁有者規則，這是 MAJOR。
- 它對使用者的影響比 meshled 那一列大：使用者看到的是「認領失敗」，不是一盞燈。
- ⚠️ 推論，沒有在真機驗：
  - 認領的紀錄是否照樣寫進 R；
  - App 收到 `failed` 之後會不會叫人重試。
  - 這兩點決定擁有者能不能走到出口（OTA 要在維護模式，經 helper）。

**證據**：`applynode.go:369,398-399,432-451,476-489`；`sl3.go:37,67-70,302-327,447-449`；`s89.go:163-172`（`gatedServices` 包含 `openmanetd`）。

**修法**（不加機制）：

1. §4 procd 那列的「會叫它 start 的」補上：`applyServicesStep`（認領時的執行中套用，`applynode.go:432-451`）。A17 一起改。
2. §10 加一列「N1X｜batman-provhelper 認領判定（A11 與 S89 回報）」：
   - 它做什麼：`servicesUp` 為假 → `failed(services)`；
   - 擁有者看到：App 顯示認領失敗；
   - 怎麼結束：同 openmanetd（已提交的槽要 OTA）；
   - 測試：見第 3 點。
   - 另外寫明「認領之後能不能 OTA」，要附證據，或標成待驗。
3. 測試（擇一，或兩個都做）：
   - T41-5 的 N1X 段加一個斷言：`ubus call service list '{"name":"openmanetd"}'` 有 `instance1`，而且 `"running": false`。這就是 `procdRunning` 吃的輸入。
   - 再加一個 Go 單元測試：用這段 JSON 驅動 `servicesUp`，加上 `sl3Judge("claim", ...)`，結果應是 `failed(services)`。
   - 負對照：N2 的 JSON（`running: true`）→ `ok`。
4. L41-4 的參與者加上「provhelper 認領判定」。

**和停止規則的關係**（給擁有者）：這是新結構的第 3 輪（D、E、F）。依規則，第 3 輪還有 design MAJOR 就不再修訂，要整理各輪的共同點，交回擁有者。三輪的共同點：

- D 的 MAJOR-1：N1X 的依賴元件；
- E 的 MAJOR-1：S89 的啟動者；
- 本輪：認領的啟動者和判定。

三個都是同一件事：**「誰會啟動 openmanetd、誰讀它在不在跑」的清單是憑記憶列的，不是機械式找出來的**。它們不是 tmpfs 結構本身的缺陷，而是 fail-closed 讓「openmanetd halt」變成一個持續狀態後，必然要面對的依賴面。

建議擁有者決定：

- 不重做結構；
- 由作者一次做機械式清點，附上指令和輸出：
  - 對 `feed/`、`app/`、firmware 補丁和 45d7 的 `/etc` `/usr` `/lib`（逐檔，不要 `grep -r`），找 `gatedServices`、`servicesUp`、`openmanetd`、`service list` 和 `init.d/openmanetd`；
  - 每一筆都要有一列 §10，或寫明「不相關」和理由；
- 再用 bench 的 T41-5、T41-11 收尾，不必再審一輪。

這符合擁有者偏好的「bench 測試代替再一輪審查」。

### MINOR-1（design，假設的證據）：A17 說 USB hotplug「不處理開機 coldplug」，理由不成立；S11 之後、S88 之前真的插拔一次會早啟動 openmanetd

- **coldplug 那段**：
  - procd 主行程在 STATE_EARLY 載入 `/etc/hotplug.json`，再跑 coldplug（`state.c:133-137`）。
  - coldplug 的 `udevtrigger` 對每個裝置寫 `add`（`udevtrigger.c:101`）。
  - `hotplug.json` 最後一條規則對每個事件都執行 `hotplug-call %SUBSYSTEM%`。
  - 所以 `30-openvlm-openmanetd` 的 `add` 分支**會**在開機時跑。這和它自己第 8-9 行註解的說法相反。
  - 真正擋住它的是：
    - rc.common 的 gate：45d7 `/etc/rc.common:130-142`；`gate.sh:63-64`：S11 寫出 `converged` 之前，回 `deny:not-converged`；
    - 那時 ubus 也還沒起來。
  - hotplug 的執行佇列是一支接一支跑的（`hotplug.c:364-405`）。coldplug 在**最後一個事件**之後 500 ms 就算完成（`hotplug.c:40,534`），不等佇列跑完。所以理論上，佇列尾端的 restart 可能拖到 S11 之後才跑。⚠️ 推論。
  - 12-13 那次真實開機沒有發生這種事（第 1 節）。
- **真的插拔那段**：
  - 開機中（S11 寫出 `converged` 到 S88 之間），有人插上或拔掉 OpenVLM，或 USB 重新列舉。
  - → `restart` 通過 gate（verdict 已是 valid、f1 或 factory-pending）
  - → openmanetd 讀到 `dbFile`，`db/` 還沒有
  - → `log.Fatal`（上游 `openmanet.go:74-77`）→ respawn 最多 6 次、約 25 s
  - → S88 掛好之後，下一次 respawn 就成功；如果已經 halt，S99 的 `start` 會把它叫起來。
  - 結果和 v5-E 的 MAJOR-1 一樣：會自己好，不會寫到錯的地方。只是 logread 多幾行誤導人的錯誤。
  - 觸發條件是人在開機中插拔，頻率低，所以是 MINOR。
- **修法**：
  - A17 改寫成：「S11 之前，任何 start 都被 gate 拒絕（`gate.sh:63-64`），coldplug 也一樣。S11 到 S88 之間，只有 OpenVLM 的實際插拔（或重新列舉）會早啟動，屬於會自己好的暫態」；
  - §10 加一列這個暫態；狀態圖可以畫成 N1 的一條自迴圈。
- **測試**：45d7 本身就接著 OpenVLM（`1-1.3 0d8c:0012`）。所以 T41-11 在 45d7 上跑，就同時涵蓋 coldplug 那段。斷言改成：開機後第一個 openmanetd 的啟動時間晚於 `batman-omd-db` 那一行 log；沒有開不了資料庫的錯誤。插拔那段只記錄，不另外測。

### MINOR-2（design，假設的證據和生命週期）：開機腳本沒有「15 s 逾時、SIGKILL」；真正的風險是反過來：S88 卡住會擋住之後所有的開機腳本

- **證據**：
  - `rcS.c:160-163`：`run_timeout = 15000` 和 `cancel_timeout = 10000`，只在 `param` 是 `stop` 或 `shutdown` 時設定；
  - 開機時 `param` 是 `boot`，沒有設；
  - libubox `runqueue.c:57-58`：`run_timeout` 是 0 就不設計時器。
- **設計裡受影響的地方**：
  - A6（「每支 15 s 逾時 SIGKILL」）；
  - §7 N1 → N1X 的條件；
  - §8 「開機逾時（15 s，SIGKILL）」那一列；
  - §11 中斷表的表頭；
  - §12 L41-0；
  - `41-states.mmd` 的 N1 → N1X；
  - `41-ladders.mmd` 的 procd 參與者和 `alt boot timeout 15 s`；
  - T41-9「各步之後中斷」的理由。
- **實際的情況**：
  - `batman-omd-db` 如果卡住，rcS 就停在 S88。之後的 S89 provhelper、S90 mesh11sd、S92 provd、S99 autocommit 全都不跑，直到斷電。
  - 在試用槽上，這代表 autocommit 的退回看門狗根本沒有啟動。
  - 觸發的可能性極低：腳本只有 `[ -L ]`、`awk /proc/mounts`、`mkdir`、`mount -t tmpfs`、`stat`、`logger`，沒有一個會卡住。
  - 這也是每一支開機腳本都有的既有性質。所以是 MINOR，不必加機制。
- **修法**：
  - 把上面各處的 15 s SIGKILL 拿掉，改成「開機沒有逾時（`rcS.c:160-163`）」；
  - §8 那一列改成「卡住 → S89 以後都不跑；腳本只用不會卡住的指令（不 `sync`、不碰網路和 ubus）」；
  - 中斷表照留：斷電和 TERM、INT、HUP、PIPE 仍然適用。
- **測試**：
  - T41-9 加一個靜態斷言：腳本裡沒有 `sync`、`ubus`、`sleep`、網路指令；
  - 「各步之後中斷」照做，但理由改成斷電和訊號。

### MINOR-3（implementation detail）：`batman-omd-db` 要加進 postinst 的 enable 清單；T41-9 只驗了 `START=88`，沒驗映像裡真的有 rc.d 連結

- **證據**：`feed/batman-provision/Makefile:169`。enable 是一份**寫死的清單**（`batconverge batpower flightrec joinwatch ...`），漏寫就不會產生 `S88batman-omd-db`。
- **結果**：每個節點都進 N1X。
  - 試用槽：會退回。
  - 直接燒錄的映像：每台都壞，而且連帶 MAJOR-1，認領顯示失敗。
- **修法**：加進清單。
- **測試**：
  - T41-4 加斷言：`/etc/rc.d/S88batman-omd-db` 存在，指向 `../init.d/batman-omd-db`；
  - 或在 CI 檢查映像的 rootfs。
  - 負對照：清單裡沒有這一項的建置 → 斷言 FAIL。

### MINOR-4（implementation detail）：比對選項要用逗號切開的完整字樣，不能用子字串

- `nr_inodes=16` 是 `nr_inodes=160` 的子字串；`size=16384k` 也類似。
- 寫法：用 `,` 把選項切開，逐一比對完整字樣。
- 測試：T41-9 加一例「`nr_inodes=160` 的 tmpfs → 拒絕」。

### MINOR-5（implementation detail）：T41-11 的證據要在 log 環被洗掉之前取

- 45d7 的 logread 只剩 777 行，dmesg 也被 `br-ahwlan ... own address` 洗掉了，開機的紀錄留不住（本輪和 E 都遇到）。
- T41-11 的「logread 沒有開不了資料庫的錯誤」：
  - 要在開機後 2 分鐘內讀；
  - 或改讀 p6 的 `shutdown_*.log`（乾淨關機時存下的 log 環，12-13 那份證明可行）。
- 「沒有錯誤」的前提是 log 裡讀得到 `batman-omd-db` 和 `verdict f1: start openmanetd` 這兩行。讀不到就記 FAIL，不能當成 PASS（擁有者規則：空的結果不算通過）。

### MINOR-6（design，圖與表不一致）

- §7 有「N1M、N1X [判定 F5] → 既有 F5」，`41-states.mmd` 沒畫。
- 修法：補一條箭頭，或在圖的註解說明 F5 不在本機制的狀態裡。

## 3. 先前發現的狀態

### review-v5-E

| 發現 | 狀態 | 說明 |
|---|---|---|
| MAJOR-1（S89 provhelper 在掛載前啟動） | ✅ 關閉 | START=88，S89 一定在後面（`rcS.c:200-203`）。真實開機的時序（第 1 節）顯示 S89 之前沒有別的啟動者。T41-11 有負對照（START=98 的建置）。剩下的 hotplug 暫態見本輪 MINOR-1 |
| MINOR-1（joinwatch reconcile 不送 start） | ✅ | §4、§6a、§9、§10、L41-4、狀態圖都改了；`batman-addr-defer:51-59` 我核對過，`why()` 不會輸出 `-`。（另外：`halow-status:168` 的提示文字還寫著「joinwatch retries 3x, then reports HUNG」，是程式裡的舊說法，不屬於本設計，可以順手開 issue） |
| MINOR-2（hold 時不退回） | ✅ | §7、§10、狀態圖都有；`batman-autocommit:100-114` 核對過 |
| MINOR-3（沿用前驗 mode 等選項） | ✅ | §0、§5、§11 一致；T41-9 有 `mode=1777`。子字串的問題見本輪 MINOR-4 |
| MINOR-4（T41-4 的 FAIL 附檔名） | ✅ 已轉入 §19 | — |
| MINOR-5（autocommit 用 dry-run 加 force-trial） | ✅ 已轉入 §19 | `batman-autocommit:27` |
| E 第 1 節表格提到、但沒列成發現的「認領時的執行中套用」 | ❌ 沒處理 | 本輪 MAJOR-1，而且多了判定 `failed(services)` 那一面 |

### review-v4-D

| 發現 | 狀態 |
|---|---|
| MAJOR-1（N1X 依賴元件） | ⚠️ 原本列的都在；同一類的認領判定還漏（本輪 MAJOR-1） |
| MINOR-1、2、3、8 | ✅（E 已確認；v6 沒有退步） |
| MINOR-4～7 | ✅ 在 §19 |
| MINOR-8 的「S98 排在 joinwatch 前」 | 不再適用（S88）；T41-9 斷言 `START=88`，而且小於 89 |
| v3-C MINOR-6（guard 自己 SKIP） | ⚠️ 在 §19，建議實作 PR 改；可接受 |

## 4. 生命週期與節點狀態走一遍

| 路徑或狀態 | 結果 |
|---|---|
| 認領過的節點開機（valid） | S11 → S88 → S99，✅ |
| 未認領、factory-pending、F6 之後的第一次開機 | S11 → S88 → S89 stage 2 start，✅（MAJOR-1 已由 S88 關閉；12-13 的時序支持） |
| F5 | 照掛；openmanetd 不起；gate 不管 `batman-omd-db`，✅ |
| 試用槽 | N2 → 提交；N1X → 退回；有 hold 時持續到重開，✅ |
| 已提交的槽，或直接燒錄 | N1X 持續，出口是 OTA。**依賴元件少了認領判定（MAJOR-1）** |
| 斷電 | RAM 消失，沒有東西寫 overlay，✅ |
| crash | 沿用掛載，✅ |
| 開機腳本卡住 | 設計寫的是「15 s SIGKILL」，實際上沒有逾時（MINOR-2） |
| 依賴元件重啟（procd、alfred、converge） | 和 v5 一樣，✅ |
| 平台 | Pi 4 ✅；Pi 3A+ 由擁有者排除；CM4 不適用 |
| 降版 | 新槽是新的 overlay → T0，✅ |
| 下一次升級時 START 改變 | 98 的建置沒有出貨，不適用。bench 上如果用不帶 `-n` 的方式裝過 98 的建置，overlay 會留下 `S98` 連結，腳本會再跑一次。這時選項相符 → 沿用，無害 ⚠️ 推論 |

## 5. 威脅模型

### STRIDE（每個邊界和流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → alfred → openmanetd → 專屬 tmpfs | 偽造鄰居：不變，活到重開 | 改別人的列：不變；表滿之後，真實鄰居的更新也停 | 不適用 | mesh 上本來公開 | 空間最多 16 MB ✅；速率和 CPU 沒有上限（上游，S-41a′） | 沒有讀者依它做決定（#463） |
| B15 本機非 root → `/tmp/run` | S88 更早掛，在它之前跑的非 root 程式（dnsmasq、avahi 等）都寫不了 root 0755 的 `/tmp/run`（45d7 實查）✅ | 寫不進：mode 檢查已在 §0 和 §11；字樣比對見 MINOR-4 | 不適用 | 0700，讀不到 | 填不了專屬 tmpfs | 不適用 |
| B11 手機 AP | 不適用 | 不適用 | 不適用 | API 只聽 loopback | 不變 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增（§5 ② 的例外） | 不適用 | 不適用 |
| F14 更新與 rollback | 不適用 | 不適用 | 不適用 | 各槽各自 | N1X 的試用槽不提交、會退回；S88 卡住時看門狗不跑（MINOR-2，觸發可能性極低） | 不適用 |
| 節點內 root（provhelper、hotplug、API、`batman-omd-db`） | — | 改 `dbFile`：下一次 converge 蓋回；開機中插拔 → 暫時早啟動（MINOR-1） | converge.log 有漂移紀錄 | — | N1X 時認領顯示失敗（MAJOR-1，照實回報） | root 本來全權（#423 S-A） |

### R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | — |
| R13 | 保持 | #463 |
| R66 | 稍好 | §5 ② 的例外照舊 |
| R92 | 改善 | 空間從無上限變成 16 MB |
| R99 | 保持 | 壞掉的試用槽會退回。直接燒錄的映像沒有試用，靠每日驗證（T41-4）和 MINOR-3 的 rc.d 斷言 |
| R103 | 部分符合 | 和設計一致 |
| R110 | 保持 | — |

殘餘風險：S-41a′ 照設計寫即可。本輪沒有讓任何殘餘風險變大。

## 6. 依角色攻擊

- **遠端（有 mesh 密碼的成員）**：和 D、E 的結論相同。⚠️ CPU 和凍結的行為等 T41-8 量。
- **本機無特權程式**：掛載提前到 S88，對它沒有新的窗口（`/tmp/run` 從 S10 起就是 root 0755）。
- **被攻破的元件**：provhelper 和 openmanetd 都是 root，本來全權。hotplug 是 root。
- **實體取得卡**：同設計。
- **供應鏈**：T41-5 的「上游不建資料夾」斷言還在；T41-11 也會抓到。
- **我們自己的錯**：
  - postinst 漏了 enable（MINOR-3）；
  - 選項用子字串比對（MINOR-4）；
  - 以為開機腳本有逾時（MINOR-2）；
  - 啟動者和讀者的清單靠記憶列（MAJOR-1，三輪的共同點）。

## 7. 負對照

- 設計列的都在。
- 本輪要補的：
  - MAJOR-1：`running:false` → `failed(services)`；`running:true` → `ok`；
  - MINOR-1：在 45d7（接著 OpenVLM）上跑 T41-11，檢查啟動順序；
  - MINOR-3：清單裡沒有這一項 → rc.d 斷言 FAIL；
  - MINOR-4：`nr_inodes=160` → 拒絕；
  - MINOR-5：讀不到 log → FAIL。

## 8. 結論

**APPROVE-WITH-CHANGES**（結構和 S88 都成立），但**本輪觸發停止規則**，請擁有者決定下一步。

- 我核對過的部分都成立：
  - 在 S88 之前，沒有開機腳本、uci-defaults、preinit 或觸發器會啟動 openmanetd；
  - S11 之前的 coldplug hotplug 會被 gate 擋下；
  - `/tmp/run` 在 S10 建立，是 root 0755；
  - rcS 一次跑一支，S88 一定在 S89 之前跑完；
  - 12-13 那次真實的未認領開機，第一個 openmanetd 就是 provhelper 在 S89 啟動的；
  - v5-E 的 MAJOR-1 真正關閉。
- 本輪有 1 個 design MAJOR（MAJOR-1）：
  - 認領流程（`applyServicesStep` 會啟動 openmanetd；A11 和 S89 回報用 `servicesUp` 讀它在不在跑）是 N1X 的依賴元件和啟動者，沒有列，也沒有測試。
  - 修法只是補列和加測試，不加機制。
- Design MINOR-1、2、6 是文字和證據的修正：
  - hotplug 的理由；
  - 開機沒有 15 s 逾時；
  - 圖缺 F5 那條箭頭。
- Implementation detail MINOR-3、4、5 進 §19，各附測試。
- **停止規則**：這是新結構的第 3 輪，仍有 design MAJOR。依規則不再修訂，交回擁有者。三輪 MAJOR 的共同點（第 2 節 MAJOR-1 末段）是：openmanetd 的啟動者和讀者清單沒有用機械式清點。這不是 tmpfs 結構的問題。建議擁有者決定：
  - 是否不重做結構，改由作者附上機械式清點的指令和輸出，補齊 §10；
  - 再用 bench 的 T41-5、T41-11 收尾，不再審一輪。
