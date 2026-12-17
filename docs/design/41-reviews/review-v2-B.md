# #41 設計 v2 審查 — 審查者 B（第二輪）

- 審查對象：`docs/design/41-volatile-design-v2.md`（branch `design/41-volatile`，commit `b67577e`），連同 `41-states.mmd`、`41-ladders.mmd`。整份重審，不只看 v1→v2 的改動。
- 依據：擁有者全域規則「Design review」、brief-v2（`41-reviews/brief-v2.md`）、`Batman-app/docs/design/REVIEW.md`、`255-threat-model.md`、`lifecycle-states.md`。
- 方法：上游 openmanetd 1.3.10 原始碼（WSL `~/omd-src/openmanetd-1.3.10`）；本 worktree 的 Batman 原始碼；45d7（`<45d7 address>`，v2.0 bench 映像，uptime 約 1 h）只做唯讀指令（cat、ls、grep、df、/proc、`uci show`、`ubus call service list`），沒有寫入、沒有重啟。brief 第 9 點寫「no ssh」，派工指示允許對 45d7 唯讀；照派工指示做，證據都列在下面。
- 第一輪（審查者 A）的發現逐條核對在 §3。

## 0. 先前技術與現成平台（先看）

有，而且夠：OpenWrt 的 tmpfs 模型、dnsmasq 租約預設在 `/tmp`、`/tmp/run` 子目錄的理由、SQLite 原子提交、systemd volatile；記了「沒遇到專利」。§2 比較了三種放設定的位置（rom 預設、procd 環境變數、ckeys），選 ckeys 的理由寫了。沒有重造已解的問題，不構成 MAJOR。

補充一點（不是發現）：上游自己也把這份資料庫當成可丟的——`resetDBOnStart`（`config.go:321-325`、`openmanet.go:79-84`）。可以列進 §1 當「上游的態度」的證據。§2 對 (b) 環境變數的比較漏了一個優點，見 MINOR-3。

## 1. 發現

### MAJOR-1（design，安全／依賴元件）：「`/tmp` 滿」是遠端可造成、持續到重開的狀態，§10 只列了 openmanetd 自己，共用同一個 tmpfs 的 Batman 元件都沒有列

**情境**：一個持有 mesh 密碼的成員（或被移除但還沒換金鑰的成員）在 bat0 上送 alfred 節點資料，每筆換一個負載裡的 MAC、塞長的 hostname／ip 字串。openmanetd 每 60 s 把 alfred 裡所有節點資料寫進 `mesh_nodes`，**沒有長度檢查、沒有老化**；alfred 那邊的紀錄 10 分鐘過期，但資料庫裡的列永遠不刪。本修正之後這些列落在 `/tmp`（tmpfs，上限 RAM 的一半）。`/tmp` 滿了之後一直滿到重開。

這段期間會受影響的，不只 openmanetd：

| 依賴元件（都在同一個 tmpfs） | 證據 | 這段期間會怎樣（設計沒寫） |
|---|---|---|
| autocommit（S-slot 試用槽的提交） | 45d7 `/tmp/run/batman/autocommit.{start,deadline,decided,committed,run,wd,why}` | 試用槽開機後寫不了狀態檔 → 提交是否還會發生？ |
| 無線電靜默的進入（S-emcon） | `lifecycle-states.md:198`：進入＝寫 `RUNDIR/closed` → … | 擁有者要靜默時寫不進去 → 靜默失敗？ |
| OTA（S-ota／MM） | `280-tmp-trust.md` 的表：`RAM_ROOT` = `$RUNDIR/ramroot`；`/tmp/sysupgrade*` 是映像副本 | 推不了新映像 |
| helper 的執行中交易、joinwatch、converge.log | 45d7 `/tmp/run/batman/{joinwatch.state,converge.log,p5w,helper-root.sock,...}` | 換金鑰（踢掉這個惡意成員的正規做法）能不能完成？ |
| dnsmasq 租約（手機 AP） | 45d7 `uci show dhcp`：`leasefile='/tmp/dhcp.leases'` | 手機重新連上時拿不拿得到位址？ |
| collectd `/tmp/rrd`、logd | 45d7 `ls /tmp` | 監測資料中斷 |

證據（openmanetd 端）：`internal/mgmt/node.go:229-286` `RecordNodeData` 直接 `CreateMeshNode`，主鍵 `nodeData.Mac` 來自負載，沒有長度或數量檢查；`internal/database/schema.sql` 只有一張表、沒有過期欄位以外的刪除；`query.sql:49-59` `DeleteDuplicateMeshNodes` 只刪同 MAC 的舊列。45d7：`/tmp` tmpfs 3.8G（RAM 8G）。

**為什麼是 MAJOR**：擁有者規則：「a lasting state … what each dependent component does while it lasts … a dependent with no row … is a MAJOR」。v2 把 r1 MINOR-3 收成殘餘 S-41a 交給擁有者決定，但只寫了 openmanetd 一列；擁有者在不知道「靜默、OTA、換金鑰、試用槽提交在這段期間會不會失敗」的情況下，沒辦法決定要不要接受。

**也要寫出來的好處**：今天同一個攻擊吃的是 overlay（1.3G 可用）；overlay 滿了以後，下一次開機 ckeys 的 `put` 拿到 ENOSPC → `converge.go:114-119` 上鎖 → F5，**重開也好不了**，要重燒。本修正之後重開就清掉。也就是說，對 R92 來說本修正是改善（見 §4），但新的代價是「到重開為止，節點上其他服務寫不了 `/tmp`」。兩邊都要寫出來。

**修法**（不需要新機制，除非擁有者要）：
1. §10 每個依賴元件一列：這段期間做什麼、擁有者看到什麼、怎麼結束、測試。
2. 量增長速度：在一組專用的 bench 節點上，從第二台送偽造的 alfred 節點資料（每筆大小、每 60 s 幾筆），量 `/tmp` 多久會滿。要先問擁有者，因為會把那台的 `/tmp` 撐滿。
3. 把「今天：overlay 滿 → 永久 F5」和「之後：`/tmp` 滿到重開」並排寫進 S-41a，讓擁有者決定接受、還是要求上游加上限或老化（開 upstream issue）。

### MINOR-2（design）：N2x 和 S-root 留下的 overlay 資料庫不會在下一次開機消失；§10 的「怎麼結束」錯了

**情境**：有人用設定 API 把 `dbFile` 改回 overlay（或 root 手改），openmanetd 重啟 → 資料庫寫到 overlay（N2x）。下一次開機 converge 把 `dbFile` 蓋回 `/tmp/run`，**但 overlay 上那份檔沒人刪**（§4：「不再有人寫或刪」）。guard 只看檔案在不在（`flash-write-guard.sh:21`，`find -type f -name "*.db"`），所以從此每天都 FAIL，直到那個槽被 OTA 重寫或恢復原廠。同一份檔也是 F11 的殘留（鄰居的 GPS）。

**證據**：設計 §10「N2x … 怎麼結束：下一次開機」；§4 overlay 舊檔那一列；guard 不看 mtime、也不看有沒有程式開著它。

**修法**：不要把刪檔加回 ckeys（r1 MAJOR-1 的教訓）。改正 §10 那一列（結束於：那個槽被重寫、F6、或手動刪除），並讓 guard 分開報「這次開機有寫」（mtime 晚於開機、或 `/proc/*/fd` 有人開著）和「舊的殘留」，後者寫明原因與處理方法。T41-3 加一例。

### MINOR-3（design，契約）：`config.yml` 壞掉（不是缺）的那一格沒有寫；這一格也是 (b) 環境變數的優點

**情境**：openmanetd 的 5 個 `Persist*` 和設定 API 都用 `os.WriteFile` 直接覆寫 `config.yml`（截斷後再寫，不是暫存檔＋rename）：`internal/config/persist.go:52`（以及 PersistComms*／GNSS／SetupAndAuth 的同一寫法）、`internal/frontend/handlers.go`（`handleSettingsConfigPost`，`os.WriteFile(openmanetdConfigPath, yamlData, 0o644)`）。音量（`comms.go:494` `PersistCommsAudio`）、GNSS 設定都會觸發。寫到一半斷電 → 留下半份 YAML。下一次開機 `omWith`（`files.go:173-197`）只拿掉受管理的頂層鍵、在最後補上 `omManaged`，**不檢查剩下的部分能不能解析**；讀回（`converge.go:142-161`）比對的是位元組，也會過。openmanetd 的 `viper.ReadInConfig()` 失敗時什麼都不說（`cmd/root.go:94-96` 只有成功才印），全部用預設值 → 資料庫回到 overlay（以及 API 改聽 0.0.0.0，`files.go:47-49` 已經承認這一點，由 nft 擋）。

**為什麼要寫**：§5 那一格只寫「缺 → 預設」。「壞掉 → 全部預設」的後果比「缺」大，而且觸發條件正是 #41 要處理的斷電。另外，§2 把 (b) `DBFILE` 環境變數的缺點寫成「排錯時看不到」，卻沒寫它的優點：環境變數不受 `config.yml` 壞掉影響（viper `AutomaticEnv`，`cmd/root.go:91`；先例就是同一個 init 裡的 `ALFRED.DATATYPES.ADDRESSRESERVATION`）。

**修法**：§5 補「壞掉」一格（fail-open，理由，guard／T41-4 會紅）；§2 把這個優點列進比較，再寫為什麼仍選 (c)。要不要讓 ckeys 驗 YAML，是新機制，交給擁有者，不要求。

### MINOR-4（implementation detail）：「openmanetd 只在重啟時重讀」的出處錯了

§4 寫「openmanetd 只在重啟時重讀，`procd_add_reload_trigger`」。實際上：
- `procd_add_reload_trigger "$CONF"`（`$CONF=/etc/openmanetd/config.yml`）**永遠不會觸發**：`reload_config` 只雜湊 `/etc/config/*`（45d7 `/sbin/reload_config:4`；`/tmp/run/config.md5` 裡只有 `/var/run/config.check/*`，其中 `openmanetd` 是 uci 的 `/etc/config/openmanetd`，不是 `config.yml`）。
- openmanetd 其實會**即時**重讀：`config.New` 開了 `v.WatchConfig()`（`internal/config/config.go:277-281`），檔案一變就 `reload()`。只是資料庫在啟動時開一次（`openmanet.go:74`），所以路徑的改變要等 openmanetd 重啟才生效：設定 API 的 `restart_service` 旗標、bat0 up 的介面觸發器（45d7 `/etc/init.d/openmanetd`）、或當機重生。

結論（N2x 從重啟開始）不變，出處和條件要改正。

### MINOR-5（implementation detail）：§11「暫存檔由既有清理處理」不成立

`put` 只有在出錯時才 `os.Remove(tmp)`（`files.go:110-112`）；斷電留下的 `.ck-config.yml.*` 沒有任何程式清（`git grep '\.ck-'` 只找到 `files.go:92` 自己）。對 `config.yml` 來說無害（不是秘密），但 §11 的說法是錯的，要改成「留在 overlay，無害」。**順帶**（不屬於本修正，記進 issue 清單）：同一個 `put` 也寫 `/etc/shadow`、`authorized_keys`，斷電留下的 `.ck-shadow.*`（root 0600）也不會被清。

### MINOR-6（design，文件）：已改的基準文件跟 v2 矛盾

本分支上的 `docs/storage-architecture.md`（`git diff origin/main...HEAD`）還寫「design v1 in review」以及「ckeys … **removes the old overlay files**」。v2 已經拿掉刪檔（r1 MAJOR-1）。改成 v2 的說法。

### MINOR-7（design，安全方法）：沒有 R-n 對照表；STRIDE 少一列；安全宣稱沒有負向測試

- brief 第 4 點要「STRIDE per boundary / flow」與「R-n coverage」兩張表。v2 只有 STRIDE（§13），沒有 R-n 表（第一輪審查者 A 寫了一張，v2 沒收進去）。我的版本在 §4。
- §13 開頭列了 B11，表裡卻沒有 B11 那一列（應寫「App 不讀 openmanetd 的 API，A8」）。
- §13a 宣稱「本機無特權程式不能寫 `/tmp/run`、不能預放連結」，負向測試只列了 T41-3、T41-4，兩者都不是這個宣稱的測試。#280 已有現成的測試（`280-tmp-trust.md` D1 的 parent check：`/tmp/run` 必須 root、非 group／other 可寫，`:70`；`tmp-trust-280`），引用它就好；或者加一個 `nobody` 試 `ln -s` 到 `/tmp/run/openmanetd.db-wal` 必須失敗的測試。
- `41-ladders.mmd` L41-3 寫「B8-adjacent ssh / lab key」，不是威脅模型裡的邊界編號。

### MINOR-8（design）：§9 節點狀態仍缺幾列（r1 MINOR-6 只收了一部分）

`lifecycle-states.md` 裡還有 F2、F7、F8、MM（維護模式）、S-emcon（只在 §6a 出現，§9 沒有）、S-joinwatch、S-time、S-chip、S-bench、S-stage、S-ota。大多是「不變」，但要寫出來；其中 S-slot、S-emcon、S-ota 在 MAJOR-1 的「`/tmp` 滿」下就不是「不變」。另外，`41-states.mmd` 的 `T0 --> OFF : power cut (old DB may be torn)` 和 §8「overlay 上的 WAL 可能寫一半」仍然沒有證據（r1 MINOR-7 指出過；今天的 50/50 斷電基準全過），改成「今天沒觀察到損壞，風險在理論上」。

### MINOR-9（implementation detail）：T41-3、T41-4 還有「什麼都沒找到卻 PASS」的路

- OpenWrt 在 rootfs_data 掛不上時會把 tmpfs 掛在 `/overlay`，這時 `/overlay/upper` **存在而且是空的** → T41-3 列的「沒有 `/overlay/upper` → FAIL」抓不到。要檢查 `/overlay` 是 `/dev/loop*` 上的 f2fs（45d7 `/proc/mounts`：`/dev/loop0 /overlay f2fs`）。r1 MINOR-8 提過這一點，v2 只收了一半。
- T41-4 的 `find /overlay/upper -newer <起點>` 為空也要先證明 find 真的看得到 overlay（同樣的掛載檢查、find 回 0、起點檔存在）。
- T41-4 的「p2 寫入扇區 = 0」：45d7 的 overlay 掛載是 `lazytime,background_gc=on`。如果扇區 > 0 而檔案清單是空的，依規則要做翻轉測試才能歸因，不能直接寫「GC」。實作 PR 的檢查清單寫明這個歸因方法。

### MINOR-10（design，測試）：唯一分得出修正前後的真機測試沒有放進定期驗證

T41-4 是唯一的黑箱回歸。定期驗證裡只有 guard（`daily-validation.sh:487-493`），只跑 `BENCH_NODE` 一台、而且那台沒回應就 SKIP；guard 本身是名稱比對（`*.db` 等）。上游改了資料庫檔名，或改用別的副檔名，guard 就看不到。擁有者規則：每個修正的回歸測試要進定期驗證。§16 要寫 T41-4 放進哪一組（例如 DV 的 #41 測項），T41-1 跟 `go test` 一起跑。

## 2. 查證過的假設

| 設計的假設 | 結果 | 證據 |
|---|---|---|
| A1 只有 openmanetd 穩定寫 overlay | ✅（閒置時） | 45d7 `/overlay/upper/etc/openmanetd/openmanetd.db-wal` mtime 02:52:27（量的當下）、506792 bytes；別的寫入者是事件觸發的：`Persist*`（音量、GNSS、BLOS）、openmanetd 自己的 sysupgrade 失敗紀錄（`openmanet.go:150` `/etc/openmanetd/sysupgrade`）——都不是穩定寫入，但「唯一寫入者」要加「閒置時」 |
| A2 只有 `mesh_nodes` | ✅ | `schema.sql` |
| A3 位址保留一律延後 | ✅ | `batman-addr-defer:51-58,70-75`（`why` 永遠不會是 `-`） |
| A4 不存在就自己建 | ✅ | `db.go:30-42`；`dsn_default.go`（arm64 的 `clearStaleWALDB` 是 no-op） |
| A5 `dbFile` 可設、`DBFILE` 優先 | ✅ | `config.go:315-319`；`config.New(nil)` 用全域 viper，`cmd/root.go:91` `AutomaticEnv` |
| A6 開機 converge 在前；執行中套用時 openmanetd 在跑 | ✅ | 45d7 `/etc/rc.d`：S11batconverge、S99openmanetd |
| 只有 converge 完成才會起 openmanetd | ✅（設計沒寫，但它撐起「openmanetd 在跑 ⇒ `dbFile` 已寫」） | `gate.sh:19,41,57-76`：`om` 類只在 valid／f1／factory-pending 放行；`converge.go:114-119`：ckeys 出錯就 F5 |
| A8 沒有讀者依資料庫做決定 | ✅ | 上游讀者只有 `address_reservation.go:55`、`handlers/node.go:22,49`；45d7 上引用 `8087` 的只有 `config.yml` 和 `batman-provhelper` 裡的 `omManaged` 字串；`halow-status` 只看 openmanetd 有沒有在跑 |
| A9 `/tmp/run` root 0755 | ✅ | 45d7 `drwxr-xr-x root /tmp/run`；#280 的 parent check |
| §4「只在重啟時重讀（reload trigger）」 | ❌ 出處錯 | MINOR-4 |
| §11「暫存檔由既有清理處理」 | ❌ | MINOR-5 |
| §5「缺 → 預設」涵蓋所有失敗 | ❌ 缺「壞掉」 | MINOR-3 |

## 3. 第一輪發現是否關閉

| r1 | 狀態 | 說明 |
|---|---|---|
| MAJOR-1 刪檔掛在上鎖路徑 | ✅ 設計上關閉 | 刪檔拿掉；§11 改正；L41-1 的註記提到執行中套用。殘留：`storage-architecture.md` 還寫刪檔（MINOR-6） |
| MINOR-2 降版 D1 | ✅ | §7、§8、states.mmd 都改成 T0 |
| MINOR-3 STRIDE 的 D | ⚠️ 部分 | 理由改對了、列為 S-41a；但依賴元件沒列 → 本輪 MAJOR-1 |
| MINOR-4 實體取得說過頭 | ✅ | §13 B8 列、§13a |
| MINOR-5 其他寫入者 | ⚠️ 大致 | 寫入者列了；重讀的出處錯（MINOR-4）；寫入者的非原子寫入造成的「壞掉」沒寫（MINOR-3） |
| MINOR-6 狀態列 | ⚠️ 部分 | 還缺 F2、F7、F8、MM、S-emcon、S-joinwatch、S-time、S-chip、S-bench、S-stage、S-ota（MINOR-8） |
| MINOR-7 T41-7 不是負對照 | ✅ | 標成驗收；「WAL 可能寫一半」的說法還在（MINOR-8 末段） |
| MINOR-8 guard 空集合 PASS | ⚠️ 部分 | tmpfs 退回的情況還會 PASS（MINOR-9） |
| MINOR-9 T41-5 | ✅ | |
| MINOR-10 T41-4 量測窗 | ✅ | 歸因方法另見 MINOR-9 |
| MINOR-11 `280-tmp-trust.md:149` | ✅ | 已改 |

## 4. 威脅模型

### STRIDE（每個邊界／流）

| 邊界／流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居 → openmanetd → `/tmp` | 偽造鄰居：不變，只活到重開 | 以負載 MAC 改別人的列：不變 | 不適用 | 不變（mesh 上本來公開） | **改變**：今天 overlay 滿 → 永久 F5；之後 `/tmp` 滿到重開，波及 RUNDIR、OTA、dnsmasq（MAJOR-1） | 沒有讀者依它做決定：不變 |
| B15 本機非 root → `/tmp/run` | 不能預放連結（root 0755） | 不能寫 | 不適用 | 可讀 0644 的資料庫，與今天相同 | 本來就能寫滿 `/tmp`（全域可寫）；openmanetd 多一個受害者 | 不適用 |
| B11 手機 AP／LAN | 不適用 | 不適用 | 不適用 | API 只聽 loopback（#439），App 不讀 | dnsmasq 租約在 `/tmp`，受 MAJOR-1 影響 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增；N2x 的殘留會再新增（MINOR-2） | 不適用 | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留它自己的舊資料庫 | 不新增失敗路徑；`/tmp` 滿時 OTA 推不了（MAJOR-1） | 不適用 |
| 節點內 root（openmanetd 設定 API、`Persist*`） | — | 可改 `dbFile`，下一次開機蓋回；非原子寫入可讓檔案壞掉 → 全部預設（MINOR-3） | 蓋回時記漂移 | 壞掉時 API 改聽 0.0.0.0（既有，nft 擋） | — | root 本來全權（S-A） |

### R-n 對照

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增鄰居資料到卡上；N2x 殘留例外（MINOR-2）；remanence 不變 |
| R92 | **改善** | 今天：成員撐滿 overlay → 下次開機 ENOSPC → 永久 F5，要重燒；之後：重開即恢復。代價是重開前的 `/tmp` 滿（MAJOR-1），要寫出來 |
| R99 | 保持 | 試用槽寫 `dbFile` 不影響舊槽；但 `/tmp` 滿時 autocommit 的行為未寫（MAJOR-1） |
| R110 | 保持 | 刪檔已拿掉，ckeys 不新增失敗路徑 |
| §10-2（共用密碼） | 變化 | 成員能造成的 DoS 從「永久 F5」變成「到重開為止的 `/tmp` 滿」 |

## 5. 依角色攻擊

- **遠端（mesh 上，有密碼的成員或被移除的成員）**：MAJOR-1。沒有新的輸入。
- **本機無特權程式**：寫不了 `/tmp/run`（#280 的 parent check）；寫滿 `/tmp` 是今天就能做的事。
- **被攻破的元件**：openmanetd（root、解析 B12 的輸入）本來就能寫任何檔；設定 API 能改 `dbFile`（N2x，MINOR-2）。provd（uid 471）只能讀 0644 的資料庫，與今天相同。
- **實體取得卡**：MINOR-2 的殘留以外，與設計說的一致。
- **供應鏈**：上游版本不變。上游之後改資料庫檔名或設定鍵名時，guard（只比對名稱）看不到，只有 T41-4 看得到 → MINOR-10。
- **我們自己的錯**：「修正只在腳本」由 T41-4 抓（有負對照）；guard 在 tmpfs 退回時 PASS（MINOR-9）；基準文件寫的跟設計不一致（MINOR-6）。

## 6. 負對照

- T41-1（main 的 `omWith` 不輸出 `dbFile`）、T41-3（main 的 guard 對 openmanetd 的檔 PASS）、T41-4（今天的映像 +360 KiB／10 分鐘）有負對照。
- T41-3 要加：tmpfs 退回的 `/overlay`（MINOR-9）、N2x 殘留分開報（MINOR-2）。
- §13a 的安全宣稱要引用 #280 的測試或加 `nobody` 的負向測試（MINOR-7）。
- T41-5、T41-6、T41-7 不是修正的證明，設計已標明。

## 7. 結論

**APPROVE-WITH-CHANGES**：1 個 design MAJOR（MAJOR-1：`/tmp` 滿的依賴元件沒有列），依規則要出 v3、整份重審。

核心做法成立，而且我查過的部分都對：ckeys 多管一個 `dbFile` 鍵；gate 保證「openmanetd 在跑 ⇒ converge 已經寫好 `dbFile`」；每次寫槽 overlay 都是新的；沒有讀者依資料庫做決定；`/tmp/run` 是 root 專用。MAJOR-1 不要求改結構，要的是把「`/tmp` 滿」這段期間每個依賴元件的列補齊、量一次增長速度，然後讓擁有者決定接受或要求上游加上限。擁有者偏好真機測試，所以第 2 步（在專用 bench 節點上量增長速度）可以跟 v3 一起做，v3 的審查就能拿數字判斷。

Design MINOR（2、3、6、7、8、10）在 v3 一起改。Implementation detail（4、5、9）連同它們的測試放進實作 PR 的檢查清單。
