# #41 v2.0：openmanetd 的資料庫放記憶體（照 OpenWrt 的模型）— 設計 v3

- 需求：winson3QQ/Batman#41（唯讀 rootfs；v2.0 的範圍見 #75：寫入稽核、易變狀態放 tmpfs、斷電驗證）。上層 #73、#74。
- 狀態：v3，送第三輪審查。v1、v2：`41-volatile-design-v1-history.md`、`41-volatile-design-v2-history.md`；審查：`41-reviews/review-v1-A.md`、`review-v2-B.md`（兩輪都是 APPROVE-WITH-CHANGES，各 1 個 design MAJOR，機制不同：r1 是刪檔、r2 是 `/tmp` 滿的依賴元件）。
- 範圍：rootfs overlay 上唯一的穩定寫入者（openmanetd 的 SQLite）改放 tmpfs；寫入稽核變成回歸測試；斷電驗證的驗收條件。
- 不在範圍：overlay 平常唯讀與 `config commit`（#115，v2.3）；collectd（#14，已在 tmpfs）；低電量有序關機（#239）；上游 openmanetd 原始碼（表沒有老化，見 §13 殘餘 S-41a）。

## v2 → v3 改了什麼（第二輪的發現）

| 發現 | 改法 |
|---|---|
| MAJOR-1：「`/tmp` 滿」是有 mesh 密碼的成員可造成、持續到重開的狀態，§10 只列了 openmanetd | §10 逐一列出共用 tmpfs 的元件；並排寫「今天：overlay 滿 → 永久 F5、要重燒」與「之後：`/tmp` 滿到重開」；新增真機測試 T41-8（root 直接撐滿 `/tmp`，逐一觀察）。**擁有者決定 2026-12-17：S-41a 接受並記錄（做法 A），不另做專屬 tmpfs**；上游請求加上限／老化 |
| MINOR-2：N2x／S-root 留在 overlay 的資料庫不會在下次開機消失 | §10 改正結束條件；guard 分開報「這次開機有寫」與「舊殘留」（T41-3） |
| MINOR-3：缺「`config.yml` 壞掉」那一格；(b) 環境變數的優點沒比較 | §5 補；§2 補比較與仍選 (c) 的理由 |
| MINOR-4：重讀的出處錯 | §4 改正：viper `WatchConfig` 即時重讀，資料庫只在啟動時開一次 |
| MINOR-5：暫存檔「由既有清理處理」不成立 | §11 改正；`.ck-*` 殘留（含 `/etc/shadow` 的）另記給 #255 |
| MINOR-6：`storage-architecture.md` 與 v2 矛盾 | 已改（§18） |
| MINOR-7：缺 R-n 表、STRIDE 少 B11、安全宣稱沒有負向測試、L41-3 邊界編號 | §13 補 R-n 表與 B11；引用 `tmp-trust-280`；L41-3 改正 |
| MINOR-8：§9 缺列；「WAL 可能寫一半」沒有證據 | §9 補齊；狀態圖改寫成不帶未證實的說法 |
| MINOR-9：tmpfs 退回時 guard／T41-4 會 PASS；扇區 > 0 的歸因 | T41-3、T41-4 先驗 `/overlay` 是 loop 上的 f2fs；歸因用翻轉測試 |
| MINOR-10：T41-4 沒進定期驗證 | T41-4 放進 `daily-validation.sh`，與 guard 同一節；節點沒回應記 FAIL |

## v1 → v2 改了什麼（第一輪的發現）

| 發現 | 改法 |
|---|---|
| MAJOR-1：「刪 overlay 舊資料庫檔」沒有現場觸發，卻掛在「失敗就上鎖」的 `ckeys.Apply` 上（`converge.go:114-119`）；§11 說「執行時 openmanetd 不在」不成立（認領那次開機的執行中套用 `applynode.go:246-365` 也呼叫 ckeys） | **拿掉刪檔**。每次寫槽都是 `sysupgrade -n`，新槽的 overlay 是新的，不會有舊檔。ckeys 只多管一個鍵，失敗路徑與今天寫 `config.yml` 完全相同（§11） |
| MINOR-2：降版的 D1 不可能發生 | 降版、rollback 都回到 T0（§7、§8） |
| MINOR-3：STRIDE 的 D 理由不對（表以負載裡的 MAC 為鍵、沒有老化） | 改寫，列為殘餘 S-41a（§13） |
| MINOR-4：實體取得卡的改善說過頭 | 收斂成「之後不再新增」，舊資料的殘留照 F11 既有說法（§13a） |
| MINOR-5：`config.yml` 的其他寫入者沒列；沒比較環境變數與 rom 預設值 | 補進 §4、§2 |
| MINOR-6：狀態與生命週期缺列 | 補進 §8、§9 |
| MINOR-7：T41-7 不是負對照 | 標成驗收；能分辨修正的是 T41-4（§16） |
| MINOR-8：guard 找不到東西時 PASS | 實作項目，T41-3 加兩例（§16） |
| MINOR-9：chmod 擋不住 root | T41-5 只留 kill／respawn；`/tmp` 滿另列（§16） |
| MINOR-10：10 分鐘 = 0 會被別的寫入弄紅 | T41-4 的量測窗從開機穩定後開始，並列出被改的檔（§16） |
| MINOR-11：`280-tmp-trust.md:149` 漏改 | 補進 §18 |

## 0. 摘要

1. **事實**（2026-12-17，第三台 Pi 4 45d7，映像 `2.0.2-wsl.22+2ff8e3d.fwf2f4248.bench`，開機約 17 分鐘後只讀量 10 分鐘）：p2（rootfs + overlay）寫了 360 KiB，p1、p5、p6 都是 0；被改的檔只有 `/overlay/upper/etc/openmanetd/openmanetd.db-wal`、`-shm`。約 2.1 MiB/h。
2. **原因**：9 月的修正（#104）只寫在 `scripts/depersonalise.sh:187`（舊的備卡腳本），沒有進映像建置；v2.0 映像用 openmanetd 的預設 `/etc/openmanetd/openmanetd.db`（上游 `config.go:15`）。
3. **做法**：Batman 開機時本來就由 `ckeys` 管 `config.yml` 的幾個頂層鍵（`files.go:43-55`），多管一個：`dbFile: /tmp/run/openmanetd.db`。不刪檔、不新增機制、不新增失敗路徑。
4. **為什麼可以放記憶體**：只有 `mesh_nodes` 一張表（鄰居的 MAC、名稱、IP、GPS、DHCP 範圍，上游 `schema.sql`），鄰居每 60 s 經 alfred 重送（上游 `mgmt.go:16`）；唯一會拿它做決定的「位址保留」在 #463 之後一律延後（`batman-addr-defer:54,72-73`；#255 那邊的測試 `tests/463/addr-defer-463.sh`）。
5. **回歸**：`scripts/flash-write-guard.sh` 拿掉 openmanetd 的允許例外，並在「讀不到 overlay」時 FAIL；新增「開機穩定後 overlay 寫入 = 0」的真機測試（T41-4，能分辨修正前後）。
6. **驗收**：同一組 50 次斷電（#114 的腳本）在新映像上再跑一次，加上離線 fsck（擁有者拔卡）。

擁有者決定（2026-12-17）：照 OpenWrt 的模型，openmanetd 資料庫放記憶體的 `/tmp/run`；過時的文件一併改。

## 1. 先前技術（Prior art）

| 來源 | 做法 | 我們取用什麼 |
|---|---|---|
| OpenWrt 檔案系統（https://openwrt.org/docs/techref/filesystems） | `/tmp` 是 tmpfs，`/var` 是指向它的連結；執行期狀態不寫 flash | 整個模型：可重建的執行期狀態放 tmpfs |
| OpenWrt dnsmasq 租約（https://forum.openwrt.org/t/is-it-a-good-idea-to-move-leasefile-into-a-non-temp-directory/115760） | 套件出貨的預設就把租約放 `/tmp`，重開後重建 | 「重開後重建」可接受的判準；預設就指向 RAM |
| OpenWrt procd 監禁的教訓（https://lists.openwrt.org/pipermail/openwrt-devel/2021-October/036765.html） | 放在 `/tmp` 下的子目錄而不是 `/tmp` 本身 | 放 `/tmp/run`（root 專用） |
| SQLite 原子提交（https://www.sqlite.org/atomiccommit.html） | 斷電不壞要靠 fsync 與磁區寫入假設 | 放 tmpfs 就沒有「寫一半」；代價是整份消失 |
| systemd volatile（https://www.freedesktop.org/software/systemd/man/259/systemd-volatile-root.html） | `systemd.volatile=state`：狀態放 tmpfs、系統不變 | 同一個方向 |
| 上游 openmanetd 自己的態度 | 有 `resetDBOnStart`（上游 `config.go:321-325`、`openmanet.go:79-84`）：上游也把這份資料庫當成可丟的 | 佐證「重開後重建」可接受 |

專利：搜尋時沒有遇到任何專利。這裡用的是 tmpfs、設定檔路徑這類長期公開的通用做法。

## 2. 現成平台對照

| 平台／標準 | 提供什麼 | 涵蓋而我們沒有的 | 出處 |
|---|---|---|---|
| OpenWrt 本身 | `/var`→`/tmp` tmpfs；服務的執行期檔案預設在 RAM | overlay 整體唯讀——我們放到 #115 | https://openwrt.org/docs/techref/filesystems |
| systemd volatile | 開機把狀態目錄換成 tmpfs | 整個 `/var` 的換置與工廠重置 | https://www.freedesktop.org/software/systemd/man/259/systemd-volatile-root.html |

結論：**採用 OpenWrt 的模型**（照它的做法，不另做機制），只把這一個服務的資料庫路徑設到 tmpfs 的子目錄。
擁有者決定 2026-12-17：照 OpenWrt 的模型，openmanetd 資料庫放記憶體的 `/tmp/run`。

設定放在哪一層（三個現成的做法比較）：

| 做法 | 優點 | 缺點 | 選？ |
|---|---|---|---|
| (a) rom 裡 openmanetd 套件的 `config.yml` 預設值（firmware 補丁） | 最像 OpenWrt「預設就指向 RAM」 | 要在 firmware 補丁鏈上加一個補丁（兩塊板）；ckeys 已經每次開機改寫這個檔，兩處管同一份檔 | 否 |
| (b) procd 環境變數 `DBFILE=`（viper `AutomaticEnv`，上游 `cmd/root.go:91`；先例 #254 的 `ALFRED.DATATYPES.ADDRESSRESERVATION`） | 優先序高於設定檔，設定 API 改不動；**`config.yml` 寫壞了也不受影響** | 同樣要改 firmware 的 openmanetd init 補丁（兩塊板）；值不在設定檔裡，排錯時看不到 | 否 |
| (c) Batman 的 ckeys 管一個頂層鍵 | 同一個寫入者已經在管這份檔（`omKeys`），Go 單元測試現成；只動 Batman | 執行中有人用設定 API 改 `dbFile`，或 `config.yml` 被非原子寫入寫壞，最多活到下一次開機（§4、§5） | **是** |

仍選 (c) 的理由：`config.yml` 壞掉時，壞的不只 `dbFile`——存取與監聽位址等受管理的鍵也一起回到預設，這一段由下一次開機的 converge 修回（`omWith` 重寫受管理的鍵）。(b) 只保住資料庫路徑，其他鍵照樣要靠 converge；它多出的好處只在「壞掉到下一次開機」這段期間資料庫不回到 overlay，不值得為它在 firmware 加一個補丁。

## 3. 後續工作與這次修正的關係

| 之後的工作 | 碰到同一塊嗎 | 這次的修正 |
|---|---|---|
| #115 overlay 平常唯讀（v2.3） | 是：唯讀之後 openmanetd 寫不了 overlay | 保留；是 #115 的前提 |
| #401／#402 LKG、分級自救（v2.5） | 寫入位置契約 | 不影響；它們的寫入照契約放 p5 |
| #14 collectd | 否（已在 `/tmp/rrd`） | 不影響 |
| 上游 openmanetd 把易變資料分開、表加老化 | 是 | 本修正不依賴；上游改了也不衝突 |
| #255 收尾 T12 | 文件 | v2.0-2 改 `255-state-layout.md:56,68` 與 `gate.sh:19` 的「位址保留」理由（openmanetd 在 F1 仍起，`gate.sh:47`） |

## 4. 擁有權

| 資源 | 唯一的寫入者 | 其他會改它的（都會被蓋回） | 只讀者 |
|---|---|---|---|
| `/etc/openmanetd/config.yml` 的 `dbFile` 鍵 | `ckeys.Apply`（開機 converge S11；認領等執行中套用，`applynode.go:246-365`），root | openmanetd 的 `persist.go`（5 個 `Persist*`，以 yaml.Node 改寫整份檔）與設定 API `handleSettingsConfigPost`（`handlers.go:771-814`，要登入、只聽 loopback，#439）；`depersonalise.sh:187`（golden 映像）；root 手改（S-root）。**ckeys 每次 converge 蓋回並記漂移；執行中改了，最多活到下一次開機**。openmanetd 以 viper `WatchConfig` 即時重讀設定（上游 `config.go:277-281`），但資料庫只在啟動時開一次（上游 `openmanet.go:74`），所以路徑的改變要等 openmanetd 重啟才生效（設定 API 的 `restart_service`、bat0 up 的介面觸發器、當機重生）；init 的 `procd_add_reload_trigger "$CONF"` 不會觸發（`reload_config` 只看 `/etc/config/*`，45d7 `/sbin/reload_config:4`） | openmanetd |
| 環境變數 `DBFILE` | 無人設定 | — | openmanetd（若被設，優先於設定檔；init 不設，Batman 不設） |
| `/tmp/run/openmanetd.db{,-wal,-shm}` | openmanetd | — | openmanetd 自己的 API（127.0.0.1:8087，#439） |
| overlay 上的舊 `openmanetd.db*` | 無（不再有人寫或刪）；出現在沒有本修正的槽，或 N2x／S-root 之後留在有本修正的槽 | — | flash-write-guard（分開報「這次開機有寫」與「舊殘留」） |
| `scripts/flash-write-guard.sh` 的判定 | 測試台腳本 | — | 擁有者、每日驗證 |

**發現（不屬於本修正）**：openmanetd 的 `AddressReservationWorker` 是節點位址的潛在第二個寫入者（上游 `address_reservation.go:36-176`）。#463 已讓它一律延後；本修正之後即使它被誤開，表在開機後是空的。不改變 #463 的結論。

## 5. 契約

| 介面 | 誰寫 / 誰讀 | 何時有效、格式 | 缺、過時、壞掉 | 誰能寫（信任邊界） | 另一端的讀者與它的測試 |
|---|---|---|---|---|---|
| `config.yml` 的 `dbFile: /tmp/run/openmanetd.db` | ckeys 寫；openmanetd 讀（viper，鍵名不分大小寫） | 每次 converge 之後；YAML 頂層鍵 | 缺 → openmanetd 用預設 `/etc/openmanetd/openmanetd.db`（今天的行為；fail-open：服務照跑，T41-4／guard 會紅） | root（檔案 0600，converge 強制） | openmanetd：T41-4（真機）；ckeys：T41-1（Go 單元） |
| `config.yml` 壞掉（半份 YAML） | 寫壞的是 openmanetd 自己的 `Persist*` 與設定 API（`os.WriteFile` 直接覆寫，非原子，上游 `persist.go:52`、`handlers.go` 的 `handleSettingsConfigPost`），斷電發生在寫入中 | 觸發是斷電剛好落在音量、GNSS 等設定寫入的瞬間 | viper 讀不到就全部用預設：資料庫回到 overlay、API 改聽 0.0.0.0（既有，nft 擋，#439）——fail-open 到下一次開機；converge 下一次開機用 `omWith` 重寫受管理的鍵 | root | T41-1 加一例：`omWith` 收到壞掉的 YAML 也輸出完整的受管理鍵 |
| `/tmp/run/openmanetd.db` | openmanetd | openmanetd 執行期間；重開即無 | 不存在 → `sql.Open` 建立、`CREATE TABLE IF NOT EXISTS`（上游 `db.go:30-80`）；`/tmp` 滿 → 開機時 DDL 失敗 → `log.Fatal`（`openmanet.go:74-77`）→ respawn 5 次後停；執行中插入失敗只記 log（`node.go:268-270`） | root（`/tmp/run` root 0755，procd `early.c` 建立，`280-tmp-trust.md` A1、:398） | openmanetd 自己；T41-4、T41-5 |
| guard 的結果 | flash-write-guard 寫；擁有者／每日驗證讀 | 每次執行 | ssh 失敗、沒有 `/overlay/upper`、find 出錯 → FAIL（exit 2，不是 PASS）；找到任何資料庫檔 → FAIL | 測試台 | T41-3（假 ssh） |

既有讀者的變化：`254-p1-impl.md` 的槽位比對允許清單（`openmanetd.db*`）之後比不到這些檔，保留無害；`255-owner-reset.md` A11（overlay 裡 openmanetd 資料庫的內容）在有本修正的槽上不再有這份檔。

## 6. 指令 × 欄位

| 指令（誰觸發） | 寫的欄位 | 秘密？ | 來自網路？ | 能回復？ |
|---|---|---|---|---|
| converge（開機；認領等執行中套用） | `config.yml` 的 `dbFile`（相同內容不寫） | 否 | 否（rom 常數） | 降版／rollback 回到沒有本修正的槽 → 那個槽自己的設定 |
| openmanetd 設定 API（登入後、loopback） | 任何鍵，包括 `dbFile` | 否 | 否 | 下一次 converge 蓋回 |
| openmanetd 收到鄰居資料（alfred，B12） | `/tmp/run` 的 `mesh_nodes` | 否（含鄰居 GPS） | 是 | 重開即清空 |

## 6a. 功能 × 功能

| 規則 A | 規則 B | 交互 | 結果 |
|---|---|---|---|
| OTA 試用（S-slot） | 本修正 | 試用槽的 overlay 是新的；converge 在試用槽一樣寫 `dbFile` | 不影響提交；退回舊槽 → 舊槽原樣（T0） |
| 執行中套用（認領、#255 radio-owner §5.2） | 本修正 | ckeys.Apply 在 openmanetd 執行時跑；`dbFile` 已在開機時寫好 → 相同不寫 | 沒有新寫入、沒有新失敗路徑 |
| 無線電靜默（S-emcon） | 本修正 | 收不到鄰居 → 表空著 | 沒有讀者依它做決定（#463） |
| 恢復原廠（F6） | 本修正 | 有本修正的槽上 overlay 沒有鄰居資料 | 少一份要清的資料 |
| `/tmp` 的 `protected_regular=2`（#280 D5） | `/tmp/run` 不是全域可寫目錄 | 不受影響 | — |

## 7. 機制狀態機與閉環檢查

存的值：`config.yml` 的 `dbFile`（overlay，持久，每個槽各一份）；`/tmp/run/openmanetd.db`（易失：斷電與重開都消失）。

狀態以這兩個值定義；圖：`docs/design/41-states.mmd`（黑色＝今天，藍色＝本修正）。初始狀態：OFF（節點未上電，tmpfs 不存在）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF | [上電] / 開機 | BOOT |
| BOOT | [batconverge S11，跑的槽沒有本修正] / 不管理 `dbFile` | T0（今天：寫在 overlay） |
| BOOT | [batconverge S11，跑的槽有本修正] / put(`dbFile`)，相同不寫 | N1 |
| N1 | [判定不是 F5，openmanetd S99 啟動] / 建 `/tmp/run/openmanetd.db` | N2 |
| N1 | [判定 F5（含 S-bypass）] / openmanetd 不啟動 | N1F5 |
| N2 | [openmanetd 當機] / procd respawn，重開同一個 RAM 檔 | N2 |
| N2 | [設定 API 改了 `dbFile`，openmanetd 重啟] / 用新路徑 | N2x（到下一次開機為止） |
| N2、N2x、N1F5、T0 | [斷電、重開、sysupgrade] / RAM 消失 | OFF |
| T0 | [OTA 寫入有本修正的映像，新槽開機] | （新槽）BOOT → N1 |
| N2 | [rollback 或降版到沒有本修正的槽] | （那個槽）BOOT → T0 |

迴圈檢查：

| 迴圈 | 什麼讓它停 | 上限 |
|---|---|---|
| N2 → N2（openmanetd 當機重生） | procd respawn 3600/5/5（openmanetd init） | 5 次後停；與今天相同 |
| OFF → BOOT → N1 → N2 → OFF（每次開機） | 人或電源 | 本修正每次開機最多寫 `config.yml` 一次（第一次之後內容相同不寫） |
| N2 → N2x → OFF → N1（API 改路徑） | 每次開機 converge 蓋回 | 每次開機一次 |

沒有新的死路：N1F5 是既有的 F5（出路見 lifecycle-states.md §3）。

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| install / 第一次開機（新卡、認領前） | 資料庫在 overlay | converge 寫 `dbFile`，資料庫在 `/tmp/run` | T41-4 |
| start（一般開機） | 每 15 s 寫 overlay | overlay 0 寫入（開機穩定後） | T41-4 |
| clean stop（關機、`reboot`） | WAL 留在 overlay | RAM 消失，無殘留 | T41-4 |
| restart（重開） | 鄰居資料保留 | 鄰居資料 60 s 內重建 | T41-4 |
| upgrade（OTA）與 rollback | 新槽 overlay 是新的（`sysupgrade -n`） | 新槽第一次開機寫 `dbFile`；rollback → 舊槽原樣（T0） | T41-6 |
| downgrade（降版到沒有本修正的映像） | — | 新槽 overlay 是新的 → T0；不留任何狀態 | T41-6 |
| sysupgrade stage 2 | openmanetd 在 stage 1 已停；`/tmp` 由 supivot 帶進 ramfs（`280-tmp-trust.md` A2） | 同左；RAM 檔隨後消失 | 不需另測 |
| crash / crash loop（openmanetd 當機） | 重開 overlay 上的檔 | 重開 RAM 上的檔；procd 上限不變 | T41-5 |
| 斷電（power loss） | overlay 上的 WAL 可能寫一半 | 沒有東西在寫 overlay | T41-7（驗收） |
| 網路斷（mesh 斷） | 表保留舊鄰居 | 重開後表空著，直到鄰居回來 | 不另測：沒有讀者依它做決定（#463） |
| 依賴重啟（alfred、batconverge、procd） | — | alfred 重啟 → 鄰居資料晚到；converge 只在開機與執行中套用時跑 | T41-4 |
| 依賴活著但不服務（alfred 不回；`/tmp` 滿） | 今天的同一個攻擊撐滿 overlay → 下次開機 ckeys 的 put 拿到 ENOSPC → 上鎖 F5（`converge.go:114-119`）→ **重開也好不了，要重燒** | 表空著；`/tmp` 滿到重開為止，共用 tmpfs 的元件受影響（§10）；**重開即恢復** | T41-8；殘餘 S-41a（擁有者 2026-12-17 接受） |
| 執行中套用（認領） | ckeys 改寫 `config.yml` | `dbFile` 已存在 → 不寫 | T41-1 |
| 平台（platform）：Pi 4 bcm2711 | 同上 | 同上 | T41-4 |
| 平台：Pi 3A+ bcm2710 | — | 不再量產支援（擁有者 2026-12-12），共用同一份 feed | 不排真機 |
| 平台：CM4（#413，eMMC，v2.3） | — | 不適用：v2.3 的平台，屆時 #115 唯讀一起設計 | — |

## 9. 節點狀態圖對照

對照 `lifecycle-states.md`（v20/state-layout，唯一現行版）§2 主狀態與 §4 旁支：

| 狀態 | 本修正做什麼 | 擁有者看到什麼／能做什麼 |
|---|---|---|
| F1 未認領 | converge 照寫 `dbFile`；openmanetd 起（`gate.sh:47`），資料庫在 RAM | 不變 |
| F3 已認領 | 同上 | 不變 |
| F3-li 上鎖未完成 | 同 F3 | 不變 |
| F4 網路成員 | 同上；鄰居資料重開後 60 s 內回來 | 不變 |
| F5 無效（含 S-bypass） | converge 照寫；openmanetd 不起 | 不變 |
| F6 恢復原廠中 | 有本修正的槽上 overlay 沒有鄰居資料 | 不變 |
| F9 暫停（#13，v2.0 尚無） | 不適用 | — |
| S-slot 試用槽 | 試用槽第一次開機寫 `dbFile`；不影響 autocommit | 不變 |
| S-helper-idle | 判定不變、openmanetd 照跑，資料庫在 RAM | 不變 |
| S-p6 | 不碰 p6 | 不變 |
| S-root | root 手改 `dbFile` → 下一次 converge 蓋回並記漂移 | converge.log 有漂移紀錄 |
| S-pwr | 沒有東西在寫 overlay | 不變 |
| F2 重燒後仍屬原主人（v2.3） | 不適用（v2.3 的狀態） | — |
| F7、F8 格式升級（之後的 R 格式） | 不碰 R | 不變 |
| MM 維護模式 | 不變；但 `/tmp` 滿時 OTA 推不了（§10） | 不變；`/tmp` 滿時更新失敗、App 照既有錯誤顯示 |
| S-ota | 同 MM | 同上 |
| S-emcon 無線電靜默 | 表空著（收不到鄰居）；`/tmp` 滿時進入靜默要寫的 `RUNDIR/closed` 可能失敗（§10） | 正常時不變；`/tmp` 滿時見 §10 |
| S-joinwatch | 不變；`/tmp` 滿時 joinwatch 的狀態檔寫不了（§10） | 不變 |
| S-time | 不碰時間子系統 | 不變 |
| S-chip | 不碰晶片 | 不變 |
| S-bench | bench rom 一樣由 ckeys 設定 | 不變 |
| S-stage | 不碰 HEAD 與設定推導 | 不變 |

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| N2，重開後鄰居資料還沒回來（≤ 60 s） | openmanetd 的 API（127.0.0.1:8087） | 節點清單少了鄰居 | App 不讀這個 API（App 的清單來自 Batman，`app_link.dart:19` 的 `listNodes`），看不到差別 | 鄰居下一次廣播 | T41-4 |
| N1F5 | openmanetd | 不起 | 既有的 F5 畫面 | 既有出路 | 既有 |
| N2x（API 改了路徑）與它留下的殘留 | flash-write-guard | 找到 overlay 上的資料庫 → FAIL，並分開報「這次開機有寫」或「舊殘留」 | 每日驗證紅，附原因 | 寫入：下一次開機；殘留：那個槽被 OTA 重寫、F6，或手動刪除 | T41-3 |
| `/tmp` 滿（殘餘 S-41a；有 mesh 密碼的成員可造成，本機程式今天就能造成） | openmanetd | 執行中插入失敗只記 log（上游 `node.go:268-270`）；下次啟動 DDL 失敗 → respawn 上限後停 | halow-status 的既有服務檢查 | 重開 | T41-8 |
| 同上 | autocommit（試用槽提交） | 狀態檔 `/tmp/run/batman/autocommit.*` 寫不了；提交本身寫 p1 的 `autoboot.txt`（FAT，不在 tmpfs）。預期：寫不了狀態就不提交 → 下次開機退回舊槽（安全的方向） | 試用的更新沒有被提交，回到舊版 | 重開 | T41-8（試用槽開機時撐滿 `/tmp`） |
| 同上 | 無線電靜默的進入（`RUNDIR/closed`，`lifecycle-states.md:198`） | 預期：寫不了就不進入靜默，App 照既有錯誤顯示 | 擁有者按了靜默但沒生效，App 顯示失敗 | 重開 | T41-8 |
| 同上 | OTA（`RAM_ROOT`、`/tmp/sysupgrade*`，`280-tmp-trust.md`） | 映像副本寫不了 → 更新被拒 | App 顯示更新失敗 | 重開後再試 | T41-8 |
| 同上 | helper 的執行中交易、joinwatch、converge.log（`/tmp/run/batman/*`） | 狀態或紀錄寫不了；寫 R 的交易落在 p5（不在 tmpfs）。預期：交易照 p5 的既有規則完成或拒絕；紀錄缺漏 | 換金鑰（踢掉惡意成員的正規做法）要在 T41-8 驗證能不能完成 | 重開 | T41-8 |
| 同上 | dnsmasq 租約（`/tmp/dhcp.leases`） | 租約檔寫不了；dnsmasq 的租約主要在記憶體。預期：已連的手機不受影響、新手機是否拿得到位址要驗 | 手機連不上節點 Wi-Fi 的可能 | 重開 | T41-8 |
| 同上 | collectd `/tmp/rrd`、logd | 監測資料中斷；logd 用自己的記憶體環（不在 `/tmp`） | 監測圖斷掉 | 重開 | T41-8 |
| N2 | flash-write-guard | 找不到資料庫檔 → PASS | 每日驗證綠 | — | T41-3 |

## 11. 中斷表

本修正沒有新的多步程序：ckeys 寫 `config.yml` 用既有的 `put`（暫存檔 → fsync → rename；相同不寫，`files.go:80-115`），只是內容多一行。中斷的結果與今天相同：

| 做完哪一步 | 被中斷（斷電；或 TERM、INT、HUP、PIPE 結束 converge／helper）留下什麼 | 下次開機做什麼 |
|---|---|---|
| put 之前 | 舊的 `config.yml`；可能有暫存檔 `.ck-config.yml.*` | 照既有規則重寫；暫存檔沒有程式清（`put` 只在出錯時刪，`files.go:110-112`），留在 overlay，無害（不是秘密）。同一個 `put` 也寫 `/etc/shadow`、`authorized_keys`，那些的殘留不屬於本修正，已記給 #255 |
| rename 之後 | 新的 `config.yml` | 內容相同不寫 |

沒有掛載、鎖或子程序是本修正新增的。執行中套用時 openmanetd 在跑，但它開的是 RAM 上的檔，`config.yml` 的內容沒變，所以不受影響。

## 12. 跨元件對話（階梯圖）

圖：`docs/design/41-ladders.mmd`。

| 對話 | 線上的限制（出處） | 沒回應 | 拒絕 | 中途重啟 | 敵對的另一端（邊界） | 結束時各自以為什麼 vs 實際 |
|---|---|---|---|---|---|---|
| L41-1 converge → config.yml → openmanetd → /tmp/run | procd respawn 3600/5/5（openmanetd init）；`busy_timeout=5000`（上游 `dsn_default.go`） | 不適用（檔案） | `/tmp` 滿 → DDL 失敗、openmanetd 退出、respawn | openmanetd 重生 → 重開同一個 RAM 檔 | 節點內同一信任區（root）；B15 的本機程式無法寫 `/tmp/run` | converge 以為路徑是 `/tmp/run`，openmanetd 實際開的也是（T41-4 讀 `/proc/<pid>/fd`） |
| L41-2 鄰居 → openmanetd（B12） | 鄰居資料每 60 s（上游 `mgmt.go:16`）；mesh 鄰居 15 s（`mgmt.go:26`） | 表空著，沒有讀者依它決定 | 不適用 | 鄰居重開 → 下一次廣播補上 | B12：惡意成員送格式正確的偽造資料——照收（今天也照收）；表以負載裡的 MAC 為鍵、不老化 → 可無上限長大（殘餘 S-41a） | openmanetd 以為的鄰居清單實際可能落後 ≤ 60 s；與今天相同 |
| L41-3 guard → 節點（測試台 ssh） | ssh 逾時 15 s（`flash-write-guard.sh` 的 `timeout 15`） | exit 2（FAIL） | 找到檔 → FAIL | 節點重開 → ssh 失敗 → exit 2 | 不跨產品的信任邊界：測試台以 lab 公鑰登入 bench rom（S-bench），量產映像沒有這條路 | guard 的判定等於 overlay 上實際的檔案集合 |

被攻破的另一端：L41-1 在 root 信任區內，被攻破的 root 本來就能改任何檔，不在本設計的防護範圍（#423 S-A 界線）。

## 13. DFD、STRIDE

邊界與流（`255-threat-model.md` §2、§5.6）：B8（拿到卡的人）、B11（手機 AP 與節點 LAN）、B12（節點之間）、B15（節點上的其他本機程式）；流 F11（恢復原廠與轉賣）、F14（更新）。不新增邊界與流。

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居資料 → `/tmp/run` | 偽造鄰居：不變，但只活到重開 | 改別人的資料列（以 MAC 為鍵）：不變 | 不適用 | 鄰居資料本來就在 mesh 上公開 | **殘餘 S-41a**：表沒有老化，惡意成員可讓它長大；今天吃 overlay（滿了會讓 overlay 唯讀），之後吃共用的 tmpfs（滿了會讓其他服務的 `/tmp` 寫入失敗）。要有 mesh 密碼（B12 共用密碼，§10-2）才做得到 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增鄰居資料到卡上；舊資料（另一個槽的 overlay、已刪區塊）照 F11 既有說法殘留 | 不適用 | 不適用 |
| B15 本機程式 → `/tmp/run` | 不能預先放連結（root 0755） | 不能寫 | 不適用 | 可讀 0644 的資料庫，與今天 `/etc/openmanetd` 一樣 | 可以寫滿 `/tmp`，讓 openmanetd 下次起不來（今天它碰不到 overlay）——殘餘 S-41a 的一部分 | 不適用 |
| B11 手機 AP／節點 LAN | 不適用 | 不適用 | 不適用 | API 只聽 loopback（#439），App 不讀（A8） | dnsmasq 租約在 `/tmp`，`/tmp` 滿時受影響（§10） | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留它自己的狀態 | 不新增失敗路徑（v1 的刪檔已拿掉）；`/tmp` 滿時 OTA 推不了（§10） | 不適用 |
| 節點內 root（ckeys、openmanetd 設定 API） | — | API 可改 `dbFile`，下一次 converge 蓋回 | 漂移記在 converge.log | — | — | — |

R-n 對照（`255-threat-model.md` §9）：

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增鄰居資料到卡上；N2x 殘留例外；已刪區塊的殘留不變 |
| R92 | **改善** | 今天：成員撐滿 overlay → 下次開機 ENOSPC → 永久 F5、要重燒；之後：重開即恢復。代價是重開前的 `/tmp` 滿（§10） |
| R99 | 保持 | 試用槽寫 `dbFile` 不影響舊槽；`/tmp` 滿時預期不提交、退回（T41-8 驗） |
| R110 | 保持 | 刪檔已拿掉，ckeys 不新增失敗路徑 |

## 13a. 安全

- **資產**：節點能不能開機（可用性）；鄰居的名稱與 GPS（資料）。不碰金鑰與秘密（secret）。
- **攻擊面**：沒有新的輸入；改變的只有既有輸入（alfred 鄰居資料，B12）落地的位置。
- **特權**：ckeys 以 root 跑（它本來就寫 0600 的 `config.yml`）；openmanetd 以 root 跑（不變）。非特權的本機程式（B15）不能寫 `/tmp/run`。
- **逐一看行為者**：
  - 遠端攻擊者（mesh 上）：要先有 mesh 密碼；有的話能送偽造資料、讓表長大（S-41a）。
  - 本機無特權程式（B15）：不能寫 `/tmp/run`、`config.yml`；能寫滿 `/tmp`（S-41a）。
  - 被攻破的元件：openmanetd 的設定 API 能改 `dbFile`，最多活到下一次開機；被攻破的 root 不在防護範圍（#423 S-A）。
  - 實體取得卡（B8，F11）：之後不再新增鄰居資料到卡上；舊資料的殘留不變（R66 稍好，不是抹除）。
  - 供應鏈：openmanetd 是上游套件，版本不變；本修正只改設定。
  - 我們自己的錯：「修正只在腳本、沒進映像」再發生 → T41-4 抓（真機量 overlay，負對照是今天的映像）；guard 讀不到 overlay 時 PASS → T41-3 改成 FAIL。
- **失敗時**：`dbFile` 缺或讀不到 → openmanetd 用預設路徑照跑（fail-open，理由：它管 mesh 的觀測與 API，停掉比寫卡更糟；T41-4／guard 會紅）。`/tmp` 滿 → 開機時 openmanetd 起不來（fail-closed，與今天 overlay 寫滿時相同）。
- **負向測試**：T41-3 的負對照（今天的 guard 對 openmanetd 的檔 PASS，改後 FAIL）；T41-4 的負對照（今天的映像 overlay 有寫入）；「本機無特權程式寫不了 `/tmp/run`」由既有的 `tmp-trust-280`（`daily-validation.sh:2824-2830`，nobody 寫不了執行目錄）證明。
- **殘餘 S-41a（擁有者決定 2026-12-17：接受並記錄）**：`mesh_nodes` 沒有老化、沒有長度檢查（上游 `node.go:229-286`），有 mesh 密碼的成員能把表撐大。今天撐滿的是 overlay → 下次開機永久 F5、要重燒；本修正之後撐滿的是 `/tmp` → 到重開為止共用 tmpfs 的元件受影響（§10），重開即恢復。本機無特權程式今天就能寫滿 `/tmp`（全域可寫），不是新的能力。不另做專屬 tmpfs；向上游請求加上限或老化（實作 PR 時開 upstream issue）。

## 14. 重開與等待

| 情況 | 動作 | 重開嗎、為什麼 | 等多久 | 出處 |
|---|---|---|---|---|
| 升級到有本修正的映像 | converge 寫一次 `dbFile` | 不另外重開（升級本來就重開） | 0 | — |
| 重開後鄰居清單 | 等鄰居廣播 | 否 | ≤ 60 s | 上游 `mgmt.go:16` |

## 15. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 只有 openmanetd 穩定寫 overlay | 45d7 量測 10 分鐘（開機約 17 分鐘後）：p2 +360 KiB，只有 `openmanetd.db-wal`、`-shm` 被改（2026-12-17；審查者另見 `/etc/urandom.seed` 在開機時寫一次） |
| A2 | 資料庫只有 `mesh_nodes` | 上游 openmanetd 1.3.10 `internal/database/schema.sql` |
| A3 | 位址保留一律延後 | `463-address-plan-design-v3.md` §0-5；`batman-addr-defer:54,72-73`；`tests/463/addr-defer-463.sh` |
| A4 | 檔不存在時 openmanetd 自己建 | 上游 `internal/database/db.go:30-80` |
| A5 | `dbFile` 鍵可設；`DBFILE` 環境變數優先 | 上游 `internal/config/config.go:15,315-318`；`cmd/root.go:91` |
| A6 | 開機時 converge 在 openmanetd 之前；執行中套用時 openmanetd 在跑 | 45d7 `/etc/rc.d`：`S11batconverge`、`S99openmanetd`；`applynode.go:246-365` |
| A7 | 每次寫槽 overlay 都是新的 | `sysupgrade -n`（#405 T5 的 ssh 路徑與 App 路徑，2026-12-17 真機） |
| A8 | App 不讀 openmanetd 的節點 API | `app/lib/src/nodelink/app_link.dart:19`；API 只聽回環（#439，`files.go:43-52`） |
| A9 | `/tmp/run` 存在且 root 專用 | 45d7：`drwxr-xr-x root /tmp/run`；`280-tmp-trust.md` A1、:398 |
| A10 | ckeys 寫失敗會上鎖 | `converge.go:114-119` |

## 16. 測試（追溯表在凍結後另寫；這裡先列）

| 編號 | 測什麼 | 類型 | 負對照（今天的程式要紅） |
|---|---|---|---|
| T41-1 | `omWith` 輸出含 `dbFile: /tmp/run/openmanetd.db`；已有的 `dbFile`（任何大小寫、block 或 flow）被換掉；其他鍵保留；第二次相同不寫；收到壞掉的 YAML 也輸出完整的受管理鍵 | Go 單元（ckeys） | main 的 `omWith` 不輸出 `dbFile` |
| T41-3 | guard：先驗 `/overlay` 是 loop 上的 f2fs（不是 tmpfs 退回）；overlay 有任何資料庫檔（包括 `/overlay/upper/etc/openmanetd/`）→ FAIL，分開報「這次開機有寫」（mtime 晚於開機或有人開著）與「舊殘留」；沒有 → PASS；ssh 失敗、`/overlay` 不是 f2fs、沒有 `/overlay/upper`、find 出錯 → FAIL（exit 2） | 腳本測試（假 ssh） | main 的 guard 對 openmanetd 的檔 PASS、tmpfs 退回時 PASS |
| T41-4 | 真機：開機後 `config.yml` 有 `dbFile`；openmanetd 開的是 `/tmp/run/openmanetd.db`（`/proc/<pid>/fd`）；先驗 `/overlay` 是 loop 上的 f2fs、起點檔存在、find 回 0；從 uptime > 5 分鐘起量 10 分鐘，`find /overlay/upper -newer <起點>` 為空、p2 寫入扇區 = 0。扇區 > 0 而檔案清單為空時不直接歸給 GC，要做翻轉測試（同一映像改回舊路徑，其他不變）。**放進 `daily-validation.sh`，與 guard 同一節；節點沒回應記 FAIL，不是 SKIP** | 真機（45d7） | 今天的映像：p2 +360 KiB、`openmanetd.db-wal` 被改 |
| T41-5 | 真機：kill openmanetd → respawn 後開的是同一個 RAM 檔 | 真機 | — |
| T41-6 | 真機：OTA 到新映像（寫 `dbFile`）；rollback 回舊槽 → 舊槽原樣 | 真機 | — |
| T41-7 | **驗收**（不是負對照：今天的映像基準也是 50/50）：50 次隨機斷電（#114 腳本）+ 離線 fsck（e2fsck／fsck.f2fs） | 真機，擁有者拔卡 | — |

| T41-8 | 真機：root 用 `dd` 把 `/tmp` 撐滿（模擬 S-41a，不需第二台送偽造資料），逐一觀察 §10 每一列：openmanetd、試用槽提交（在試用槽開機時撐滿）、靜默進入、OTA、換金鑰、手機拿位址、監測；重開後全部恢復 | 真機（45d7，實作 PR） | 不是修正的證明；是殘餘 S-41a 的記錄 |

## 17. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 不改：不新增狀態與轉移 |
| 威脅模型 `255-threat-model.md` | 不改邊界與流；凍結時在 F11 補「有本修正的槽不再新增鄰居資料到卡上」，§10 殘餘加 S-41a（擁有者接受，2026-12-17），R92 註明改善 |
| 安全架構 `security-architecture.md` | 不改：不碰金鑰、權限或信任根 |
| 儲存架構 `docs/storage-architecture.md` | 改（已隨本設計 PR 改）：openmanetd 一段改成「#41 修正中」；寫入位置契約表的 must-persist 拿掉「address reservations」 |
| 階梯圖 | 不改既有檔；`41-ladders.mmd` 凍結時併入 |

基準文件在本設計凍結時更新；`storage-architecture.md` 與過時的說明文件已隨本設計 PR 一起改（§18）。

## 18. 過時文件

- `docs/storage-architecture.md`：見 §17（已改；v3 改正成「不刪舊檔」的說法）。
- `docs/golden-image.md`、`deploy/provisioning/README.md`：`/tmp/openmanetd.db` → `/tmp/run/openmanetd.db`（已改）。
- `docs/design/280-tmp-trust.md:149`：openmanetd 那一項關閉——golden 映像已是 `/tmp/run`（`depersonalise.sh:187`），v2.0 映像由 ckeys 設定（隨本設計 PR 改）。
- `scripts/flash-write-guard.sh`：拿掉允許例外、讀不到 overlay 時 FAIL——程式，跟實作 PR 一起改（T41-3 先寫）。
- `docs/design/255-state-layout.md:56,68`、`gate.sh:19`：「位址保留」的理由過時（openmanetd 在 F1 仍起，`gate.sh:47`）。這是 #255 的檔，由 v2.0-2 併進 #255 收尾 T12 的 PR。
