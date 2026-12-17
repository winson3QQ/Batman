# #41 設計 v5 審查 — 審查者 E（新結構的第 2 輪，整份重審）

- 審查對象：`docs/design/41-volatile-design-v5.md`（branch `design/41-volatile`，commit `92c2b4b`），連同 `41-states.mmd`、`41-ladders.mmd`。
- 依據：擁有者全域規則「Design review」、`41-reviews/brief-v5.md`、`review-v4-D.md`。
- 擁有者決定不重議：專屬 16 MB tmpfs，由 `batman-omd-db` 在 S98 掛載，`db/` 建在 tmpfs 裡；ckeys 設 `dbFile`；不做 47ee 的 OOM 測試；掛載缺少時 fail-closed。
- 方法：
  - 讀 Batman 原始碼（本 worktree）、procd `procd-2026.03.14~c59f2d80` 的 `service/instance.c`（WSL `firmware-174`）、上游 openmanetd 1.3.10（WSL `omd-src`）。
  - 在 45d7（`<45d7 address>`，bench rom `2.0.2-wsl.22+2ff8e3d.fwf2f4248.bench`，uptime 3:33，verdict `valid`）只跑唯讀指令：`ls`、`cat`、`sed -n`、`grep`、`find -mmin`、`logread`、`/proc`。
  - 沒有寫入、掛載或重啟。
  - 有一次 `grep -r /etc /usr/... /lib` 在節點上卡住。我在本機停掉那個 ssh，沒有重試，改看原始碼。
  - 開機時的 log 已經被 `br-ahwlan` 的訊息洗掉，所以開機時序只能從原始碼推，標 ⚠️。

## 0. 先前技術

- §1、§2 完整：OpenWrt `/tmp`、tmpfs `size=`/`nr_inodes=`、dnsmasq `dhcp-lease-max`、本專案 provd 上傳區先例、SQLite、`max_page_count` 不用的理由。
- 沒有重造已解的問題。
- 沒有遇到專利。我也沒有查到相關專利。
- provd 先例在節點上核對過：`batman-provd.init:16-28` 只看 `$2 == d`，從不疊掛。

## 1. 從實際使用出發：誰在什麼時候碰 openmanetd

我沒有從變更表出發。我在原始碼裡逐一找會呼叫 `/etc/init.d/openmanetd` 的元件，再對到設計的 A17、§4、§10、L41-4。

| 啟動者 | 原始碼 | 什麼時候 | 設計有沒有列 |
|---|---|---|---|
| rcS `S99openmanetd` | 45d7 `/etc/rc.d` | 每次開機 | 有 |
| **batman-provhelper S89 stage 2** | `s89.go:56-77`：verdict 是 `factory-pending` 時 `stage2.Decide`（`stage2.go:40-50`）；p6 已掛就回 F1。接著 `SetVerdict`（`converge.go:597-628`）呼叫 `e.Services`，也就是 `nodeServices`（`s89.go:185-191`）。它對 gate 允許而且已啟用的服務跑 `/etc/init.d/<n> start`，`openmanetd` 在表裡（`s89.go:165`）。helper 啟動時就 `go runS89(...)`（`main.go:288`），init 是 `START=89`（`batman-provhelper.init:4`） | **未認領節點（F1）每次開機**、F6 完成之後，都是在 S89 之後、**S98 之前** | **沒有**；A17 寫「S98 之前沒有」 |
| batman-provhelper 執行中套用（認領） | `applynode.go:433-451` `applyServicesStep` 對 core 服務 `start` | 認領時 | 沒有（N2 下是 no-op；N1X 下會再一輪） |
| bat0-up 觸發 | 45d7 `/etc/init.d/openmanetd`：`procd_add_interface_trigger "interface.*.up" "bat0" ... restart` | openmanetd 的服務一註冊就生效，**包括 S89 那次 start**；mesh11sd 是 `S90` | 部分：A17 說它只在 openmanetd 自己 start 時才註冊，這沒錯，但那次 start 可能就是 S89 |
| USB hotplug | 45d7 `/etc/hotplug.d/usb/30-openvlm-openmanetd`：`add`/`remove` 時 `restart` | 插拔時；開機時 USB 晚列舉 ⚠️ 沒有量 | 有 |
| joinwatch reconcile | `batman-addr-defer:92-110` | 見 MINOR-1：#463 之後**永遠不會送 start** | 有，但寫錯 |
| `batman-slot commit` | `batman-slot:1295` | 提交時 | 有 |

procd 的行為已核對 `instance.c`：

- `instance_update`（`:1564-1580`）：實例沒在跑或已 halt 時，再一次 `start` 會 `instance_config_move`，再 `instance_start`。
- `instance_config_move` 會讓 respawn 設定重新解析，`respawn_count = 0`（`:1320`）。
- 所以每次外部 start 都是新的一輪，最多 6 次啟動。
- 撞到上限時，`in->halt = 1` 是在 exit handler 裡設的（`:870-875`），實例**不會被刪**，下一次 start 照樣能把它叫起來。
- 設計 §7 的迴圈上限因此成立。

## 2. 發現

### MAJOR-1（design，依賴元件與證據）：A17「S98 之前沒有人會叫 openmanetd start」不成立；provhelper 的 S89 stage 2 在每個未認領節點的開機都會在掛載前啟動 openmanetd

**情境**：

1. 一個未認領的節點（F1），或剛做完 F6 的節點開機。
2. S11 的 verdict 是 `factory-pending`。
3. S89 helper 起來後，第一輪 `s89Step` 判定 F1，跑 `SetVerdict`，再跑 `nodeServices`，對 openmanetd 下 `start`。
4. 這時 rcS 還在 S90–S96，`batman-omd-db`（S98）還沒跑。
5. openmanetd 讀到 `dbFile`（S11 已寫）→ `db/` 不存在 → `log.Fatal` → procd 每 5 s 再試，最多 6 次，大約 25 s 後 halt。
6. 中間 S90 mesh11sd 讓 bat0 up，觸發器又 `restart` 一次（再一輪）。
7. S98 掛好之後：還在 respawn 的話下一次就成功；已經 halt 的話，S99 的 `start` 依 `instance_update` 把它叫起來。

**結果**（⚠️ 從原始碼推，時序沒有量）：

- 不會寫到共用 `/tmp` 或 overlay：`db/` 只會在掛載裡出現，§11 的設計在這裡正好守住。
- 最後應該會自己好。
- 但是：
  - 設計的序列論據（A6、A17、L41-0、L41-1、狀態圖的 N1 → N1M → N2）漏了這條路。
  - 現場的未認領節點**每次開機**都會在 logread 留下「unable to open database file」和 procd 的 crash-loop 行。排錯的人會被誤導。
  - 沒有任何測試驅動這條路。
- 依擁有者規則，介面的另一端（呼叫 openmanetd init 的元件）沒有列、沒有測試，就是 MAJOR。v4-D 的 MAJOR-1 補的是 N1X 的依賴元件，這一列屬於同一類，而且漏在「開機正常」的路上，不是在 N1X。

**證據**：`s89.go:56-77,165,185-191`；`stage2.go:40-50`；`converge.go:597-628`（`e.Services(v, true)` 在 `:625-627`）；`main.go:288`；`batman-provhelper.init:4`；`rstore.go:124,154`（未認領就是 `FactoryPending`）；gate 讓 `factory-pending`/`f1` 起 openmanetd（`gate.sh:19`）；procd `instance.c:870-875,1320,1564-1580`。

**修法**（不加機制）：

1. A17 改寫：S98 之前會叫 start 的有 provhelper S89 stage 2（F1、F6 之後），以及它帶出來的 bat0-up `restart`。§4 procd 那列的「會叫它 start 的」補上 provhelper（S89 與執行中套用）。
2. §7 和狀態圖：
   - 加 `N1 --[S89 nodeServices start（掛載前）]/ log.Fatal, respawn--> N1e`（暫態）；
   - 加 `N1e --[S98 掛好，下一次 respawn 或 S99 start]--> N2`；
   - 迴圈表寫上限：一輪最多 6 次，bat0-up 再一輪；
   - 狀態圖再加一個 N1X 的出口：`N1e --[S98 失敗]--> N1X`。
3. §10 加一列「N1 暫態（S89 已 start、S98 未掛）」：
   - openmanetd：crash-loop 最多 25 s，或 halt 到 S99；
   - 擁有者看到：logread 有開機時的錯誤行；
   - 怎麼結束：S98，再加 S99；
   - 測試：見下。
4. 測試：T41-4 或 T41-5 加一例「未認領（factory-pending）節點開機」。
   - 斷言：開機穩定後 openmanetd 在跑，fd 的裝置號等於專屬掛載；`/tmp` 下沒有 `openmanetd.db*`；記下開機時 `unable to open database` 與 procd crash-loop 的行數。
   - 負對照：同一個節點換成已認領（`valid`，S89 不 start）時行數是 0。
   - 45d7 是 `valid`，要用一台 F1 的 bench 節點，或 F6 之後的第一次開機。
5. 擁有者可選（不是本審查的要求）：
   - 把 `batman-omd-db` 的 START 移到 S89 之前（例如 S88，或併入 S11 之後），這條暫態路就完全消失。
   - 這會動到「S98」這個擁有者決定，所以只列給擁有者決定；保持 S98 也可以，有上面 1–4 就算關閉。

### MINOR-1（design，依賴元件寫錯）：joinwatch 的 addr-defer reconcile 在 #463 之後永遠不會叫 openmanetd start；「3 次後 HUNG」「halow-status addr WARN」都不會發生

- 證據：
  - `batman-addr-defer:51-58`：`why()` 只會輸出 `trial`、`unreadable`、`reserved`、`ours`，不會輸出 `-`。
  - 所以 `want()` 永遠是 `defer`（`:59`）。
  - 所以 `reconcile` 在 `:92` 的 `[ "$w" != stock ]` 就 `exit 0`，走不到 `:110` 的 start。
  - halow-status 的 `want=stock ...` 那列（`halow-status:168`）也一樣不會出現。
- 設計受影響的地方：§6a 第 3 列、§9 S-joinwatch、§10 joinwatch 列、L41-4、`41-states.mmd` 的 N1X 自迴圈（「joinwatch reconcile (max 3)」）、A17。
- 方向是說多了，不是說少了：N1X 期間其實少一個再啟動者，不影響安全。
- 修法：改成「#463 之後 reconcile 不送 start（`batman-addr-defer:51-59,92`）；N1X 不受它影響」，拿掉 HUNG 與 addr WARN 的說法。
- 測試：T41-5 的 N1X 段斷言 joinwatch 期間 `$RUNDIR/addr-defer.starts` 不存在。這也是既有 `tests/463/addr-defer-463.sh` 的範圍，在 T41-5 引用即可。

### MINOR-2（design，持續狀態的出口）：試用槽在 N1X 而操作者設了 hold 時不會退回

- 證據：
  - `batman-autocommit:100-114`：`held()` 認 `/tmp/batman-autocommit.hold`、p6 上的 `autocommit-hold-once`，以及這次開機已消耗的 hold。
  - 看門狗在 `:211`、`:243` 看到 hold 就不退回。
- 結果：N1X 的試用槽留在試用狀態，直到下一次重開。tryboot 是單次的，重開後回到已提交的槽。
- §7 的死路與 §10 的 autocommit 列只寫了「deadline 後退回」。
- 修法：§7、§10 各加一句：「有 hold → 不退回，N1X 持續到下一次重開，重開回到已提交的槽；擁有者看到 `HOLD-CONSUMED` 與 halow-status CRIT」。
- 不需要新測試：hold 是 bench 與操作者的工具，既有 `tests/sl2/autocommit-health-255.sh` 的 hold 路徑涵蓋它。§16 引用即可。

### MINOR-3（implementation detail）：沿用既有 tmpfs 的條件只驗 `size=` 和 `nr_inodes=`，§5 的契約卻列了 `mode=700,nosuid,nodev,noexec`

- 情境（只有 root 造得出來）：一個 `size=16m,nr_inodes=16,mode=1777` 的 tmpfs。依 §0、§11 會被沿用。
- 這時 `/tmp/run` 是 0755，其他人可以進去，就能寫進專屬 tmpfs，破壞 §13 B15「非 root 讀不到、寫不進」的說法。
- 修法：沿用前也驗 `mode=700`、`nosuid`、`nodev`、`noexec`，讓 §0、§11 和 §5 一致。
- 測試：T41-9 加一例 `mode=1777` 的 tmpfs → 拒絕。
- 另外，沿用路徑上 `db/` 可能已經存在，`mkdir` 遇到 EEXIST 要當成成功，但先比裝置號。T41-9 的「選項相符 → 沿用並補建 `db/`」再加一例「`db/` 已存在」。

### MINOR-4（implementation detail）：T41-4「開機穩定後 overlay 寫入 = 0」會被其他一次性寫入者打到

45d7 唯讀量到（uptime 約 2:54–2:56 時寫的）：

```
04:49:49 /overlay/upper/etc/config/network
04:47:43 /overlay/upper/etc/crontabs/root      (*/5 * * * * ( for file in /etc/alfred/* ...)
lrwxrwxrwx ... Dec 17 04:47 /overlay/upper/etc/rc.d/S50cron -> ../init.d/cron
```

- `crontabs/root` 和 `S50cron` 是 alfred 的 init 在第一次以 `vis_enable` 啟動時寫的：45d7 `/etc/init.d/alfred:83-86` 寫 crontab，再 `cron enable`。
- `config/network` 是執行中的 `uci commit`，來源 ❓（可能是同一時段的 bench 操作）。
- 它們都不是穩定寫入者，A1 的結論不變。
- 但 T41-4 要進每日驗證：只要量測窗口和任何改設定的套件或操作重疊，就會 FAIL。
- 修法：
  - T41-4 的 FAIL 一律附 `find -newer` 的檔名清單；
  - 只有資料庫檔算本修正的 FAIL，其他檔名照擁有者規則歸因或標 ❓；
  - 每日驗證的排程避開改設定的套件。
- 測試：T41-4 本身；負對照照舊。

### MINOR-5（implementation detail）：T41-5「autocommit 的健康檢查回 `svc openmanetd down`」要寫明怎麼在已提交的 bench 槽上跑

- `batman-autocommit:27`：只有 `AUTOCOMMIT_DRYRUN=1 AUTOCOMMIT_FORCE_TRIAL=1` 才會在已提交的槽上跑健康檢查。
- `health_ok` 只回第一個失敗（`:559` 前面還有 p6、防火牆、`mesh11sd`），斷言要在這些都正常時才分得出 openmanetd。
- 修法：T41-5 寫明這條指令與前提。
- 測試：T41-5；負對照是掛載正常時 dry-run 不回 `svc openmanetd down`。

## 3. 先前發現的狀態（review-v4-D）

| 發現 | 狀態 | 說明 |
|---|---|---|
| MAJOR-1（N1X 依賴元件） | ⚠️ 大部分關閉 | autocommit、meshled、halow-status、`batman-slot commit`、bat0-up、USB 都補了列、`file:line` 和測試，引用的行號我都對過（`batman-autocommit:519-522,559`、`meshled:115-117`、`halow-status:111`、`batman-slot:1295`）。§6a、§7、§13a 的 fail-closed 論據改得正確。剩下的：joinwatch 那列寫錯（MINOR-1）；同一類的啟動者 provhelper 漏了（MAJOR-1，它在 N1 暫態，不在 N1X） |
| MINOR-1（N2F 表凍結、約 220 列） | ✅ | §5、§10、§13、L41-2、狀態圖都改了；T41-8 有斷言 |
| MINOR-2（R103 部分符合） | ✅ | §13、§17 照寫；T41-8 量 CPU 與 log 行數 |
| MINOR-3（`config.yml` 壞在非受管理的行） | ✅ | §5 ② 照實寫，記為已知限制；T41-1 有兩個輸入 |
| MINOR-4～7（implementation detail） | ✅ 已轉入 §19，各附測試 | MINOR-5 的條件已寫進 §0、§11；仍差 mode 的檢查（本輪 MINOR-3） |
| MINOR-8（狀態圖、A6） | ✅ | 圖有 N2F、N1X 的自迴圈；A6 寫定名稱與順序。仍缺 N1 暫態（MAJOR-1） |
| v3-C MINOR-6（guard 自己 SKIP） | ⚠️ | §19 建議實作 PR 改成 FAIL；可接受 |

## 4. 生命週期與節點狀態走一遍

- install、start、clean stop、restart、upgrade/rollback、downgrade、斷電、平台：§8 完整。
- 缺的只有「未認領節點的開機」這條 start 路徑（MAJOR-1）。
- `lifecycle-states.md` 逐列看：
  - F1、F6 之後的第一次開機要補 MAJOR-1 的暫態；
  - S-slot 要補 hold（MINOR-2）；
  - S-joinwatch 要改（MINOR-1）；
  - 其他列（F3、F4、F5、F7、F8、MM、S-ota、S-emcon、S-root、S-bench 等）我同意設計。
- F5：`batman-omd-db` 不在 gate 表裡（`gate.sh:8-23`），F5 也照掛；identity flag 讓 F1 變 F5 時，`nodeServices` 會 stop openmanetd。掛載留著，無害。

## 5. 威脅模型

### STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → alfred → openmanetd → 專屬 tmpfs | 偽造鄰居：不變，活到重開 | 改別人的列：不變；滿了之後真實鄰居的更新也停 | 不適用 | mesh 上本來公開 | 空間 ≤ 16 MB ✅；速率／CPU 沒有上限（上游，S-41a′）；查詢時暫時溢寫共用 `/tmp` | 沒有讀者依它做決定（#463） |
| B15 本機非 root → `/tmp/run` | 不能預放（`/tmp/run` root 0755，45d7 實查） | 不能寫，**前提是沿用檢查含 mode（MINOR-3）** | 不適用 | 0700，讀不到 | 不能填專屬 tmpfs | 不適用 |
| B11 手機 AP | 不適用 | 不適用 | 不適用 | API 只聽 loopback | 不變 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增（§5 ② 等例外） | 不適用 | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 各槽各自 | N1X 試用槽不提交、退回；有 hold 時持續到重開（MINOR-2） | 不適用 |
| 節點內 root（provhelper、API、`batman-omd-db`） | — | 改 `dbFile`：下一次 converge 蓋回；provhelper 在掛載前 start：不會寫到錯的地方（MAJOR-1，只是暫態） | converge.log 漂移 | — | 開機時的暫態 crash-loop（MAJOR-1） | root 全權（#423 S-A） |

### R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居（#463） |
| R66 | 稍好 | 卡上不再新增鄰居資料（例外照 §5 ②） |
| R92 | 改善 | 空間從無上限變成 16 MB |
| R99 | 保持 | 壞掛載的試用槽不提交、退回 |
| R103 | 部分符合 | 空間有上限；速率與 CPU 沒有（設計已照寫） |
| R110 | 保持 | ckeys 多一個受管理的鍵；`omWith` 的前綴比對要求冒號（`files.go:183-187`），`dbFile` 不會誤刪別的鍵 |

§10 殘餘：S-41a′ 照設計寫即可；本輪沒有讓任何殘餘風險變大。

## 6. 依角色攻擊

- **遠端（有 mesh 密碼的成員）**：與 v4-D 結論相同，最多 16 MB、表凍結、CPU 沒有上限（⚠️ T41-8 待量）。
- **本機無特權程式**：寫不了 `/tmp/run`；唯一的洞是 root 造出寬鬆 mode 的 tmpfs 又被沿用（MINOR-3）。
- **被攻破的元件**：provhelper（root）本來全權；openmanetd 的設定 API 改 `dbFile` 活到下一次 converge。
- **實體取得卡**：同設計。
- **供應鏈**：T41-5 的「上游不建資料夾」斷言還在。MAJOR-1 的未認領開機測試也會在上游升版時抓到「`db/` 被建在共用 `/tmp`」。
- **我們自己的錯**：provhelper 的啟動時機（MAJOR-1）正是這一類：兩個各自正確的元件（S89 照 gate 起服務；S98 掛載）對順序的假設互相衝突。

## 7. 負對照

設計列的負對照都在。本輪要補：

- MAJOR-1：已認領 vs 未認領的開機錯誤行數；
- MINOR-1：`addr-defer.starts` 不存在；
- MINOR-3：`mode=1777` → 拒絕；
- MINOR-5：dry-run 在掛載正常時不回 `svc openmanetd down`。

## 8. 結論

**APPROVE-WITH-CHANGES。**

- 結構仍然可行而且安全。
- v4-D 的 MINOR 都關閉了，MAJOR-1 大部分關閉。
- 本輪有 1 個 design MAJOR（MAJOR-1）：
  - 未認領節點每次開機，provhelper 的 S89 stage 2 都會在 S98 掛載之前啟動 openmanetd。A17 的「S98 之前沒有」不成立。
  - 推論的結果是自己會好的暫態（⚠️ 沒有量）：不寫錯地方，但每次開機留下誤導性的錯誤行。
  - 設計沒有列、沒有測試。
  - 修法只是補列、改 A17 和狀態圖、加一個 F1 開機測試，不加機制。也可以由擁有者決定把 START 移到 S89 之前。
- Design MINOR-1、2 是文字修正。
- Implementation detail MINOR-3、4、5 進 §19，各附測試。
- 依擁有者規則，design MAJOR 未關閉要出 v6 並整份重審。這是新結構的第 2 輪，還沒碰到停止規則。因為修法只是補列，建議擁有者決定 v6 的重審範圍，或直接以 MAJOR-1 第 4 點的 F1 開機測試在 bench 上確認。擁有者偏好用 bench 測試代替再一輪審查。
