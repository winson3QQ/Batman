# #41 v2.0：openmanetd 的資料庫放有上限的專屬 tmpfs — 設計 v7

- 需求：winson3QQ/Batman#41（唯讀 rootfs；v2.0 的範圍見 #75：寫入稽核、易變狀態放 tmpfs、斷電驗證）。上層 #73、#74。
- 狀態：**v7，凍結（2026-12-17）**。新結構審了三輪（D、E、F），第三輪觸發停止規則；擁有者決定補完直接凍結、不再送審（`41-stop-round6.md`）。歷史：v1–v6（`41-volatile-design-v{1..6}-history.md`）；審查 `41-reviews/review-v{1-A,2-B,3-C,4-D,5-E,6-F}.md`；停止紀錄 `41-stop-round3.md`、`41-stop-round6.md`。
- **結構由擁有者在停止後重選**（2026-12-17，量測後）：openmanetd 的資料庫放**專屬的 16 MB tmpfs**，不放共用 `/tmp`；不做 47ee 的 OOM 測試。第 4、5 輪（D、E）認為這個結構可行也安全。擁有者決定 2026-12-17（第 5 輪後）：掛載改在 **S88**（provhelper S89 之前）。
- 範圍：rootfs overlay 上唯一的穩定寫入者（openmanetd 的 SQLite）改放有上限的 tmpfs；寫入稽核變成回歸測試；斷電驗證的驗收條件。
- 不在範圍：overlay 平常唯讀與 `config commit`（#115，v2.3）；collectd（#14）；低電量有序關機（#239）；上游 openmanetd 原始碼（表的上限、老化、處理速率另向上游請求）。

## v6 → v7 改了什麼（凍結版）

| 來源（review-v6-F、`41-stop-round6.md`） | 改法 |
|---|---|
| MAJOR-1：認領流程既是啟動者（`applyServicesStep`，`applynode.go:432-451`）也讀 openmanetd 在不在跑（`servicesUpT`／`servicesUp`，`applynode.go:398-399,476-489`、`sl3.go:324-333,447-449`）；N1X 時認領判定 `failed(services)`（`sl3.go:67-70`） | §4、§10、A17、L41-4 補列；新增 T41-12（Go 單元：`ubus service list` 的 JSON 驅動 `servicesUp` + `sl3Judge("claim")`）；T41-5 加 `ubus call service list` 的斷言。依賴元件清單改由**機械式清點**產生，指令與分類在 `41-stop-round6.md` §4，§10 引用 |
| MINOR-1：USB hotplug 擋住 coldplug 的是 gate（`gate.sh:63-64`），不是 hotplug 腳本 | A17 改寫；§10 加「S11–S88 之間實際插拔 OpenVLM」的暫態；T41-11 在接著 OpenVLM 的 45d7 上跑，斷言第一個 openmanetd 晚於 `batman-omd-db` |
| MINOR-2：開機腳本**沒有** 15 s 逾時（`rcS.c:160-163` 只對 stop／shutdown 設） | 拿掉所有「15 s SIGKILL」；§8 改成「卡住 → S89 以後都不跑」；T41-9 加靜態斷言（沒有 `sync`、`ubus`、`sleep`、網路指令） |
| MINOR-6：狀態圖沒有 F5 箭頭 | 補上 |
| MINOR-3～5（implementation detail） | 進 §19，各附測試 |
| 凍結時的更正 | RAM 預算的 issue 是 #195（產品線 RAM 分級），不是 #264；預算檔仍是 `264-ots-eud-patch.md:540` |

## v5 → v6 改了什麼

| 來源（review-v5-E） | 改法 |
|---|---|
| MAJOR-1：A17「S98 之前沒有人叫 openmanetd start」不成立——provhelper（`START=89`）在未認領（factory-pending）的每次開機、F6 後第一次開機，於 S89 stage 2 對 openmanetd 下 start（`s89.go:165,185-191`），早於 S98 的掛載 | **擁有者選擇把 `batman-omd-db` 改成 `START=88`**：排在 S89 provhelper 之前，這條暫態路徑消失，不加機制。A6、A17 重寫：45d7 `/etc/rc.d` 的 S12–S88 沒有任何腳本提到 openmanetd（2026-12-17 唯讀查過）；`/tmp/run` 在 S10boot 建立。加測試 T41-11（未認領節點開機，第一次 start 就開得了資料庫；負對照：START=98 的建置在 logread 有開不了資料庫的錯誤） |
| MINOR-1：#463 之後 joinwatch 的 reconcile 永遠不送 start | §4、§6a、§7、§9、§10、L41-4 拿掉「3 次後 HUNG」「addr WARN」；N1X 的再啟動者剩 bat0-up、USB hotplug、`batman-slot commit` |
| MINOR-2：操作者設了 hold 時 N1X 的試用槽不退回 | §7、§10 補這個出口（引用既有 `tests/sl2/autocommit-health-255.sh` 的 hold 路徑） |
| MINOR-3～5（implementation detail） | 進 §19，各附測試；MINOR-3（沿用前也驗 `mode=700,nosuid,nodev,noexec`）同時寫進 §0、§11，讓三處一致 |

## v4 → v5 改了什麼

| 來源（review-v4-D） | 改法 |
|---|---|
| MAJOR-1：N1X 期間的依賴元件只列了 halow-status；§6a「不影響提交」在 N1X 時不成立 | §10 為 N1X 補上 batman-autocommit、meshled、joinwatch（addr-defer reconcile）、`batman-slot commit`、bat0-up 觸發、OpenVLM USB hotplug，各附 `file:line` 與測試。§6a、§7、§13a 改寫：N1X 的試用槽**不提交、自動退回**，這是 fail-closed 在 OTA 上安全的論據；已提交的槽上 N1X 每次開機都一樣，出口是 OTA。狀態圖加上 N1X 的再啟動自迴圈與上限。T41-5、T41-6 加斷言 |
| MINOR-1：N2F 是整張表凍結；約 220 列就滿 | §5、§10、§13、L41-2、狀態圖改成「新增與更新都失敗，舊值保留，約 220 列」（WAL 停在約 4 MB 高水位）。T41-8 加斷言 |
| MINOR-2：R103「符合」說過頭 | 改成「部分符合：空間有上限；處理速率與 CPU 沒有（上游）」。T41-8 量 CPU 與每分鐘 log 行數 |
| MINOR-3：`config.yml` 壞在非受管理的行時，`dbFile` 補了也讀不到 | §5 照實寫：整份解析不了 → viper 靜靜用預設 → 資料庫回到 overlay，持續到 OTA 或 F6；guard 紅。T41-1 加兩個輸入，記成已知限制 |
| MINOR-8：狀態圖與 §7 表不一致；A6 少了 S98 的順序 | 圖補 N2F 當機自迴圈與 N1X 再啟動自迴圈；A6 補 `S98batman-omd-db` 排在 `S98joinwatch` 之前、rcS 一次跑一支、15 s 逾時 SIGKILL；名稱定死（§15 A6） |
| MINOR-4～7（implementation detail） | 放進 §19「實作 PR 檢查清單」，每項附會抓到它的測試；其中掛載函式的條件（MINOR-5）同時寫進 §0、§11，讓設計文字可測 |
| 補充：`PRAGMA max_page_count` | §1 記一行為什麼不用 |

## 0. 摘要

1. **事實**（2026-12-17，45d7，v2.0 bench 映像，開機約 17 分鐘後只讀量 10 分鐘）：p2（rootfs + overlay）寫了 360 KiB，p1、p5、p6 都是 0；被改的檔只有 `/overlay/upper/etc/openmanetd/openmanetd.db-wal`、`-shm`。
2. **原因**：#104 的修正只寫在 `scripts/depersonalise.sh:187`，沒有進映像建置；v2.0 映像用上游預設 `/etc/openmanetd/openmanetd.db`（上游 `config.go:15`）。
3. **做法**：
   - 新 init `batman-omd-db`（`feed/batman-provision`，`START=88`，provhelper 是 `S89`、openmanetd 是 `S99`）：掛 `tmpfs` 到 `/tmp/run/openmanetd`，`size=16m,nr_inodes=16,mode=0700,nodev,nosuid,noexec`，root；掛上後在 tmpfs 裡建 `db/`。照 provd 的先例（`batman-provd.init:16-28`），條件寫死：
     - 「已掛載」只看 `/proc/mounts` 第 2 欄**完全等於** `/tmp/run/openmanetd`（`batman-provd.init:24` 的寫法），不看「所在檔案系統是不是 tmpfs」——`/tmp` 本身就是 tmpfs；
     - 已掛的是 tmpfs **而且**選項含 `size=16384k`、`nr_inodes=16`、`mode=700`、`nosuid`、`nodev`、`noexec` → 沿用；選項不符或掛的是別的 → 不沿用、不掛、記 log；
     - 路徑是連結 → 不掛；
     - `mkdir db` 之前確認掛載點的裝置號 ≠ `/tmp/run` 的裝置號（確定在掛載裡面）；
     - 沒有 `stop()`、不 `umount`。
   - ckeys 多管一個 `config.yml` 頂層鍵：`dbFile: /tmp/run/openmanetd/db/openmanetd.db`。
   - 沒掛上，或在任何一步被打斷 → `db/` 不存在 → openmanetd 開不了資料庫 → 起不來（fail-closed，§11、§13a）。在試用槽上，這讓 autocommit 的健康檢查失敗 → 不提交 → 退回舊槽（§10）。
4. **為什麼可以放記憶體**：只有 `mesh_nodes` 一張表（上游 `schema.sql`），鄰居每 60 s 重送（上游 `mgmt.go:16`），位址保留一律延後（#463，`batman-addr-defer:54,72-73`）。
5. **為什麼要上限**：表收 mesh 上的 alfred 資料，沒有長度檢查、不老化（上游 `node.go:229-286`）。量測每列約 62 KB；放共用 `/tmp`（RAM 一半、沒有 swap）時，有 mesh 密碼的成員以 1 Mbit/s 約 9 小時能撐滿每一台（§13）。放 16 MB 專屬 tmpfs，最壞只占 16 MB（加上查詢時暫時的溢寫，§10）。
6. **回歸**：guard 拿掉 openmanetd 的例外、讀不到 overlay 時 FAIL；「開機穩定後 overlay 寫入 = 0」的真機測試進每日驗證。
7. **驗收**：50 次斷電 + 離線 fsck（擁有者拔卡）。

擁有者決定（2026-12-17）：照 OpenWrt 的模型，openmanetd 資料庫放記憶體；量測後改成專屬的 16 MB tmpfs；過時的文件一併改。

## 1. 先前技術（Prior art）

| 來源 | 做法 | 我們取用什麼 |
|---|---|---|
| OpenWrt 檔案系統（https://openwrt.org/docs/techref/filesystems） | `/tmp` 是 tmpfs，`/var` 指向它；執行期狀態不寫 flash | 可重建的狀態放 RAM |
| Linux tmpfs（https://docs.kernel.org/filesystems/tmpfs.html） | 每個掛載可設 `size=`、`nr_inodes=`；不設時上限是 RAM 一半，開太大時 OOM 可能釋放不了 | 專屬掛載、明確的上限 |
| dnsmasq `dhcp-lease-max`（https://openwrt.org/docs/guide-user/base-system/dhcp） | 網路驅動的狀態有數量上限，明說是防 DoS | 「放 RAM 也要有上限」 |
| OpenWrt procd 監禁的教訓（https://lists.openwrt.org/pipermail/openwrt-devel/2021-October/036765.html） | 放 `/tmp` 下的子目錄 | 放 `/tmp/run/openmanetd` |
| SQLite 原子提交（https://www.sqlite.org/atomiccommit.html） | 斷電不壞靠 fsync 與磁區假設 | 放 RAM 就沒有「寫一半」 |
| SQLite `PRAGMA max_page_count`（https://www.sqlite.org/pragma.html#pragma_max_page_count） | 資料層的頁數上限 | **不用**：只限主檔、不限 WAL 與暫存檔，而且要改上游的連線設定；容器層（tmpfs `size=`）一次限住全部檔案 |
| 本專案先例 provd 上傳區（`254-p3-impl.md:492`，`batman-provd.init:16-28`） | 專屬 tmpfs，init 在服務啟動前掛，`size=`、`nr_inodes=`、`mode=0700`；只看完全相同的掛載點；沒掛上就不用 | 掛載函式的檢查與 fail-closed |
| 上游 openmanetd 的 `resetDBOnStart`（上游 `config.go:321-325`） | 上游也把這份資料庫當成可丟的 | 「重開後重建」可接受 |

專利：搜尋與重做時都沒有遇到專利。這裡用的是 tmpfs、掛載選項與設定檔路徑這類長期公開的通用做法。

## 2. 現成平台對照

| 平台／標準 | 提供什麼 | 涵蓋而我們沒有的 | 出處 |
|---|---|---|---|
| OpenWrt 本身 | `/tmp` tmpfs；服務的執行期檔案在 RAM | overlay 整體唯讀——#115 | https://openwrt.org/docs/techref/filesystems |
| Linux tmpfs | 每個掛載各自的大小上限 | — | https://docs.kernel.org/filesystems/tmpfs.html |
| systemd volatile | 狀態目錄換成 tmpfs | 整個 `/var` 的換置 | https://www.freedesktop.org/software/systemd/man/259/systemd-volatile-root.html |

結論：**採用 OpenWrt 的模型，加上 Linux tmpfs 的大小上限**（照現成做法，不另做機制）；掛載照本專案 provd 上傳區的先例。
擁有者決定 2026-12-17：照 OpenWrt 的模型放記憶體；量測後選專屬的 16 MB tmpfs。

設定與掛載放哪一層：

| 做法 | 優點 | 缺點 | 選？ |
|---|---|---|---|
| (a) rom 裡 `config.yml` 的預設值（firmware 補丁） | 像 OpenWrt「預設就指向 RAM」 | 要加 firmware 補丁；ckeys 已在改寫這份檔 | 否 |
| (b) procd 環境變數 `DBFILE=`（上游 `cmd/root.go:91`，先例 #254） | 設定 API 改不動；`config.yml` 壞了也不受影響 | 要改 firmware 的 openmanetd init 補丁；排錯時看不到 | 否（`config.yml` 壞掉的情況見 §5，已知限制） |
| (c) ckeys 管 `dbFile` 鍵 | 同一個寫入者已在管這份檔；只動 Batman | API 改了最多活到下一次開機；`config.yml` 壞在非受管理的行時讀不到（§5） | **是** |
| 掛載：firmware 補丁在 openmanetd 的 init 裡掛 | 掛載跟服務同生命週期 | 又一個 firmware 補丁（兩塊板） | 否 |
| 掛載：Batman 自己的 init `batman-omd-db`（S88） | 路徑與空間都歸 Batman；不改 firmware；可單獨測 | 開機才掛（openmanetd 只重啟時沿用既有掛載）；START 必須小於 provhelper 的 89（§15 A6） | **是** |

## 3. 後續工作與這次修正的關係

| 之後的工作 | 碰到同一塊嗎 | 這次的修正 |
|---|---|---|
| #115 overlay 平常唯讀（v2.3） | 是 | 保留；是 #115 的前提 |
| #401／#402（v2.5） | 寫入位置契約 | 不影響（照契約放 p5） |
| #195 RAM 分級／OTS 記憶體預算（6.4 GiB vs 可用 6.6 GiB，`264-ots-eud-patch.md:540`） | 是：RAM | 多 16 MB 上限加查詢時暫時的溢寫（T41-8 量），在約 200 MB 餘裕內；凍結時在 #195 記一筆 |
| #343 mesh PTT（v2.1，用 openmanetd 的 comms） | openmanetd 起不來時 | N1X → openmanetd 起不來 → PTT 也停；§13a 說為什麼仍選 fail-closed |
| 上游表的上限、老化、處理速率 | 是 | 不依賴；上游改了也不衝突 |
| #255 收尾 T12、#571（ckeys 暫存檔清理） | ckeys `files.go`（不同函式） | 實作 PR 以 main 為底，#571 合併後 rebase（v2.0-2 告知，2026-12-17） |

## 4. 擁有權

| 資源 | 唯一的寫入者 | 其他會改它的（都會被蓋回） | 只讀者 |
|---|---|---|---|
| 掛載點 `/tmp/run/openmanetd`（tmpfs，16 MB） | `batman-omd-db`（S88，root） | 無（沒有 stop、不 umount） | openmanetd |
| `config.yml` 的 `dbFile` 鍵 | `ckeys.Apply`（開機 converge S11；認領等執行中套用，`applynode.go:246-365`），root | openmanetd 的 `persist.go` 與設定 API（`handlers.go:771-814`，要登入、只聽 loopback）；`depersonalise.sh:187`；root 手改（S-root）。**ckeys 每次 converge 蓋回受管理的鍵並記漂移**；openmanetd 以 viper `WatchConfig` 即時重讀（上游 `config.go:277-281`），但資料庫只在啟動時開一次（`openmanet.go:74`），路徑的改變要等 openmanetd 重啟才生效；init 的 `procd_add_reload_trigger "$CONF"` 不會觸發（`reload_config` 只看 `/etc/config/*`） | openmanetd |
| `/tmp/run/openmanetd/db/openmanetd.db{,-wal,-shm}` | openmanetd | — | openmanetd 自己的 API（127.0.0.1:8087） |
| SQLite 查詢時的暫存檔（共用 `/tmp`，經 `/var/tmp`） | openmanetd（SQLite 排序器） | — | 無（開了就刪） |
| overlay 上的舊 `openmanetd.db*` | 無；出現在沒有本修正的槽，或 N2x／S-root／`config.yml` 壞掉之後留在有本修正的槽 | — | flash-write-guard（分開報「這次開機有寫」與「舊殘留」） |
| 環境變數 `DBFILE` | 無人設定 | — | openmanetd（若被設，優先於設定檔） |
| openmanetd 的 procd 實例（啟動、respawn） | procd | 會叫它 start 的：S89 provhelper（未認領時，`s89.go:165`）、執行中套用／認領（`applynode.go:432-451`）、S99、bat0-up 觸發、USB hotplug、`batman-slot commit`（§10）；joinwatch 的 reconcile 在 #463 之後不送 start（`batman-addr-defer:51-59`） | autocommit、meshled、halow-status、認領判定 `servicesUp`／`servicesUpT`（只問 running） |

**發現（不屬於本修正）**：openmanetd 的位址保留是節點位址的潛在第二個寫入者（上游 `address_reservation.go:36-176`），#463 已讓它一律延後。

## 5. 契約

| 介面 | 誰寫 / 誰讀 | 何時有效、格式 | 缺、過時、壞掉 | 誰能寫（信任邊界） | 另一端的讀者與它的測試 |
|---|---|---|---|---|---|
| 掛載 `/tmp/run/openmanetd` 與其中的 `db/` | batman-omd-db 寫；openmanetd 用 | 每次開機 S88 之後；`/proc/mounts` 有一行第 2 欄完全等於 `/tmp/run/openmanetd`、第 3 欄 `tmpfs`、選項含 `size=16384k,nr_inodes=16,mode=700,nosuid,nodev,noexec`；`db/` 的裝置號等於該掛載、不等於 `/tmp/run` | 沒掛上（連結、被別的東西占了、選項不符的 tmpfs、mount 失敗）或被打斷 → `db/` 不存在 → openmanetd 起不來（fail-closed，N1X）；選項相符的 tmpfs（例如重跑 init）→ 沿用、補建 `db/` | root；`/tmp/run` 是 root 0755，非 root 不能先放連結或資料夾（`tmp-trust-280`） | openmanetd：T41-4（比裝置號）；init 函式：T41-9 |
| `config.yml` 的 `dbFile: /tmp/run/openmanetd/db/openmanetd.db` | ckeys 寫；openmanetd 讀 | 每次 converge 之後 | 缺 → 預設 `/etc/openmanetd/openmanetd.db`（今天的行為；fail-open，T41-4／guard 會紅） | root（0600） | openmanetd：T41-4；ckeys：T41-1 |
| `config.yml` 壞掉（半份 YAML） | 寫壞的是 openmanetd 的 `Persist*` 與設定 API（`os.WriteFile` 直接覆寫，上游 `persist.go:52`、`handleSettingsConfigPost`），斷電落在寫入中 | — | 上游 `cmd/root.go:94` 在 `ReadInConfig` 失敗時**靜靜地全部用預設值**。① 0 位元組，或只壞在受管理的鍵 → 下一次 converge 重寫成完整的檔，資料庫回到 tmpfs。② 壞在非受管理的行 → `omWith` 原樣保留那些行（`ckeys/files.go:173-196`），整份仍解析不了 → 補上的 `dbFile` 讀不到 → 資料庫回到 overlay、API 改聽 0.0.0.0（既有，nft 擋，#439）；**每次開機如此，到 OTA 或 F6 為止**；bench 上 guard 紅，現場看不到。已知限制，不加機制（改走 (b) 也只修資料庫路徑，不修其他鍵） | root | T41-1：①兩例輸出可解析且含 `dbFile`；②一例記錄「輸出仍不可解析」為已知限制 |
| `/tmp/run/openmanetd/db/openmanetd.db` | openmanetd | 執行期間；重開即無 | 不存在 → `sql.Open` 建立（上游 `db.go:30-80`）；**16 MB 滿** → 插入**與更新**大多失敗、只記 log、照跑（上游 `node.go:268-270`；⚠️ WSL 模擬 50 次更新 39 次失敗，T41-8 驗）；開機時一定是空的 tmpfs，所以啟動時的 DDL 不會因為滿而失敗；滿了之後重開資料庫（respawn、restart）照樣開得起來（⚠️ 模擬，T41-8 驗） | root | T41-8 |
| openmanetd 的 procd 狀態（`/etc/init.d/openmanetd running`） | procd；autocommit、meshled、halow-status 讀 | 隨時 | N1X：respawn 上限後 halt → `running` 為假 → 各讀者照 §10 | root | §10 各列的測試 |
| guard 的結果 | flash-write-guard | 每次執行 | ssh 失敗、`/overlay` 不是 loop 上的 f2fs、find 出錯 → FAIL（exit 2）；找到資料庫檔 → FAIL | 測試台 | T41-3 |

## 6. 指令 × 欄位

| 指令（誰觸發） | 寫的欄位 | 秘密？ | 來自網路？ | 能回復？ |
|---|---|---|---|---|
| 開機 `batman-omd-db` | 掛載點、`db/` | 否 | 否 | 重開即重來 |
| converge（開機；執行中套用） | `config.yml` 的 `dbFile`（相同不寫） | 否 | 否（rom 常數） | 降版／rollback 回到那個槽自己的設定 |
| openmanetd 設定 API | 任何鍵，包括 `dbFile` | 否 | 否 | 下一次 converge 蓋回 |
| openmanetd 收到鄰居資料（alfred，B12） | 專屬 tmpfs 的 `mesh_nodes` | 否（含鄰居 GPS） | 是 | 重開即清空；最多 16 MB |

## 6a. 功能 × 功能

| 規則 A | 規則 B | 交互 | 結果 |
|---|---|---|---|
| OTA 試用（S-slot） | 本修正 | 試用槽一樣掛載、寫 `dbFile` | 掛載正常（N2）→ 不影響提交。**N1X → autocommit 健康檢查 `svc openmanetd down`（`batman-autocommit:559`）→ 不提交 → deadline 後退回舊槽**，這是想要的：掛載壞掉的映像不會被提交。退回的舊槽原樣（T0 或它自己的 N2） |
| 執行中套用（認領） | 本修正 | ckeys.Apply 在 openmanetd 執行時跑；`dbFile` 已在開機時寫好。yaml.v3 重排過的 `config.yml` 會被 ckeys 重寫（既有行為，不動 `dbFile`） | 沒有新失敗路徑 |
| 位址保留延後（#463，joinwatch → addr-defer reconcile） | 本修正 | #463 之後 `want` 一律是 defer（`batman-addr-defer:51-59`），reconcile 不送 start | 不變；N1X 不受它影響 |
| 未認領開機（provhelper S89 stage 2） | 本修正 | provhelper 在 S89 對 openmanetd 下 start（`s89.go:165,185-191`）；掛載在 S88 已完成 | N2：第一次 start 就開得了資料庫。N1X：同 S99 的 start（開不了 → halt） |
| 無線電靜默（S-emcon） | 本修正 | 收不到鄰居 → 表空著；共用 `/tmp` 不受影響 | 不變 |
| 恢復原廠（F6） | 本修正 | overlay 不再有鄰居資料 | 少一份要清的資料；也清掉 §5 ② 的壞 `config.yml` |
| #280 `/tmp` 規則 | 本修正 | 掛載點在 root 專用的 `/tmp/run` 下 | 不受 `protected_regular` 影響；`check-tmp-trust` 的 allowlist 要加兩行（§18、§19） |

## 7. 機制狀態機與閉環檢查

存的值：掛載是否存在、選項（易失，每次開機）；`db/` 是否存在（易失）；`config.yml` 的 `dbFile`（overlay，每槽一份）；專屬 tmpfs 裡的資料庫（易失）；openmanetd 的 procd 實例狀態（running／respawning／halted，易失）；槽的提交狀態（既有，S-slot）。

圖：`docs/design/41-states.mmd`（黑色＝今天，藍色＝本修正）。初始狀態：OFF（未上電）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF | [上電] / 開機 | BOOT |
| BOOT | [S11 converge，槽沒有本修正] | T0（今天：寫在 overlay） |
| BOOT | [S11 converge，槽有本修正] / put(`dbFile`) | N1 |
| N1 | [S88 batman-omd-db 掛上（或沿用選項相符的 tmpfs）並建好 `db/`] | N1M |
| N1 | [S88 掛不上、選項不符或被打斷（斷電、訊號）] / 記 log | N1X（`db/` 不存在） |
| N1 | [S11 之後、S88 之前實際插拔 OpenVLM] / USB hotplug start openmanetd → 開不了 → respawn | N1（暫態；S88 掛好後下一次 respawn 或 S89／S99 的 start 開得了） |
| N1M | [判定不是 F5，S89 provhelper（未認領）或 S99 openmanetd 啟動] / 建資料庫 | N2 |
| N1M、N1X | [判定 F5] / openmanetd 不啟動 | 既有 F5 |
| N1X | [S89 provhelper 或 S99 openmanetd 啟動] / 開不了資料庫 → `log.Fatal` 退出 → respawn 到上限後 halt | N1X（openmanetd 停） |
| N1X | [bat0-up 觸發、USB hotplug、`batman-slot commit` 叫 start] / 再一輪 respawn 到上限 | N1X |
| N1X（試用槽） | [autocommit 健康檢查失敗，deadline 到，沒有 hold] / 不提交、退回 | OFF → 舊槽（既有 S-slot 退回） |
| N1X（試用槽） | [有 hold（`batman-autocommit:100-114`）] / 不提交、不退回 | N1X 到下一次重開；重開回到已提交的槽 |
| N2 | [鄰居資料把 16 MB 寫滿] / 插入與更新失敗、記 log、照跑 | N2F |
| N2、N2F | [openmanetd 當機] / respawn，沿用掛載與檔案 | 同一狀態 |
| N2 | [設定 API 改了 `dbFile`，openmanetd 重啟] | N2x（到下一次開機） |
| 任何狀態 | [斷電、重開、sysupgrade] / RAM 與掛載消失 | OFF |

迴圈檢查：

| 迴圈 | 什麼讓它停 | 上限 |
|---|---|---|
| openmanetd 當機重生（N2、N2F） | procd respawn 3600/5/5 | 5 次後 halt；與今天相同 |
| N1X 的 respawn | procd respawn 3600/5/5 → halt（procd `instance.c:865-876`） | 每一輪最多 6 次啟動、間隔 5 s |
| N1X 的再啟動（外部事件叫 start） | 每個事件一輪 | 每個 bat0-up／USB 事件一輪（事件數由外部決定，每輪有上限）；`batman-slot commit` 每次人呼叫一輪（試用槽在 N1X 不會被 autocommit 提交）；joinwatch 不送 start（#463） |
| 試用槽 N1X → 退回 → 舊槽 | 退回是一次性（S-slot 既有的單次試用旗標） | 1 次；舊槽不受本修正的試用影響 |
| 每次開機 | 人或電源 | 每次開機 `config.yml` 最多寫一次（之後相同不寫），掛載一次 |
| N2F 的 log（每筆收到的鄰居資料一行錯誤） | 重開 | logd 是固定大小的記憶體環，不會吃更多 RAM，但會把較舊的紀錄擠掉（§10）；行數的速率沒有上限（上游，T41-8 量） |

死路：
- N1X，原因暫時（理論上的 ENOMEM 等）→ 重開。
- N1X，原因是映像本身（init 的錯，最可能的來源）→ 試用槽：autocommit 不提交、自動退回（不需要人；有 hold 時不退回，持續到下一次重開，重開回到已提交的槽，擁有者看到 `HOLD-CONSUMED` 與 halow-status CRIT）；已提交的槽（例如人手動 commit）：每次開機都一樣，出口是 OTA。擁有者看到：halow-status `CRIT svc openmanetd not running`、meshled `svc:openmanetd`；試用槽另有 `autocommit.why` = `svc openmanetd down`。
- N2F → 表凍結到重開；擁有者在 logread 看到錯誤行。

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| install／第一次開機 | 資料庫在 overlay | 掛載 + `dbFile`，資料庫在專屬 tmpfs | T41-4 |
| start | 每 15 s 寫 overlay | overlay 0 寫入（開機穩定後） | T41-4 |
| clean stop | WAL 留在 overlay | RAM 消失；掛載留著（沒有 stop） | T41-4 |
| restart（openmanetd） | 鄰居資料保留 | 沿用掛載與檔；資料保留 | T41-5 |
| upgrade 與 rollback | 新槽 overlay 是新的（`sysupgrade -n`） | 新槽第一次開機寫 `dbFile`；rollback → 舊槽（T0） | T41-6 |
| upgrade 到一個掛載壞掉的映像 | — | 試用槽 N1X → autocommit 不提交 → 退回舊槽 | T41-6（N1X 例） |
| downgrade | — | 新槽是新的 overlay → T0 | T41-6 |
| sysupgrade stage 2 | openmanetd 在 stage 1 已停 | 掛載隨 RAM 消失 | 不另測 |
| crash／crash loop（openmanetd） | 重開 overlay 的檔 | 重開 RAM 的檔；上限不變 | T41-5 |
| batman-omd-db 掛不上 | — | openmanetd 起不來（fail-closed，N1X）；依賴元件照 §10 | T41-9（init 函式）＋ T41-5（bench：卸載後放檔再跑 init） |
| batman-omd-db 卡住（開機腳本沒有逾時，`rcS.c:160-163`） | — | rcS 停在 S88：S89 以後（provhelper、autocommit 等）都不跑，到斷電為止；腳本只用不會卡住的指令（`[ -L ]`、`awk /proc/mounts`、`mkdir`、`mount -t tmpfs`、`stat`、`logger`；不 `sync`、不碰網路與 ubus）；與每支開機腳本既有的性質相同 | T41-9（靜態斷言）；各步之後中斷（斷電、訊號） |
| 斷電 | overlay 上的 WAL 在寫 | 沒有東西在寫 overlay | T41-7（驗收） |
| 網路斷 | 表保留舊鄰居 | 重開後空著 | 不另測（#463） |
| 依賴重啟（alfred、converge、procd） | — | alfred 重啟 → 資料晚到；掛載不受影響 | T41-4 |
| 依賴活著但不服務（alfred 不回；16 MB 滿） | 今天表長在 overlay（無上限） | 表空著；16 MB 滿 → 表凍結、照跑 | T41-8 |
| 平台：Pi 4 bcm2711 | — | 同上 | T41-4 |
| 平台：Pi 3A+ bcm2710 | — | 不再量產支援（擁有者 2026-12-12），同一份 feed | 不排真機 |
| 平台：CM4（v2.3） | — | 不適用：屆時與 #115 一起設計 | — |

## 9. 節點狀態圖對照

對照 `lifecycle-states.md`（v20/state-layout，唯一現行版）：

| 狀態 | 本修正做什麼 | 擁有者看到什麼／能做什麼 |
|---|---|---|
| F1 未認領 | 掛載、寫 `dbFile`；openmanetd 起（`gate.sh:47`），資料庫在專屬 tmpfs | 不變 |
| F2（v2.3） | 不適用 | — |
| F3、F3-li | 同 F1 | 不變 |
| F4 網路成員 | 同上；鄰居資料 60 s 內回來 | 不變 |
| F5（含 S-bypass） | 照掛、照寫（`batman-omd-db` 不在 gate 的表裡，`gate.sh:8-23`）；openmanetd 不起 | 不變 |
| F6 恢復原廠中 | overlay 不再有鄰居資料 | 不變 |
| F7、F8 | 不碰 R | 不變 |
| F9（v2.0 尚無） | 不適用 | — |
| MM、S-ota | 不變；共用 `/tmp` 不受影響 | 不變 |
| S-slot | 試用槽一樣掛載、寫 `dbFile`；**N1X 的試用槽不提交、退回** | 試用沒提交，`autocommit.why` 寫原因 |
| S-emcon | 表空著 | 不變 |
| S-helper-idle、S-p6、S-time、S-chip、S-stage、S-pwr | 不碰這些子系統 | 不變 |
| S-joinwatch | reconcile 不送 start（#463），本修正不影響 | 不變 |
| S-bench | bench rom 一樣 | 不變 |
| S-root | root 手改 `dbFile` → 下一次 converge 蓋回 | converge.log 有漂移 |

## 10. 依賴元件在每個狀態做什麼

依賴元件清單由機械式清點產生（`41-stop-round6.md` §4 的指令與分類表）；清點出的每一個啟動者或讀者都在下表有列，只碰設定的元件不列（理由見該表）。

| 狀態 | 依賴元件 | 這段期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| N2，重開後鄰居還沒回來（≤ 60 s） | openmanetd API | 清單少了鄰居 | App 不讀這個 API（`app_link.dart:19`），看不到差別 | 下一次廣播 | T41-4 |
| N2F（16 MB 滿，有 mesh 密碼的成員可造成） | openmanetd | 新的大列寫不進去（`database or disk is full`，只記 log、照跑）；**既有的小列多半仍會更新**（真機 T41-8：表滿後 6c89、47ee 的 `updated_at` 仍在前進），所以真實鄰居的資料大致保持新鮮，被擋的是新來源與大列。每筆收到的資料跑一次全表 `DeleteDuplicateMeshNodes`（上游 `node.go:257-281`）。*凍結後依真機結果修訂（2026-12-17）：原寫「整張表凍結」，取自 WSL 模擬，真機不成立* | 若有讀者看 API：新節點不出現；App 不讀這個 API | 重開 | T41-8 |
| N2F | logd／logread（固定大小的記憶體環） | 被錯誤訊息洗掉較舊的紀錄 | 排錯時 logread 只剩近期的錯誤；開機原因另存在 p6（`boot-reasons.log`），不受影響 | 重開 | T41-8（每分鐘行數） |
| N2F | CPU（openmanetd） | 處理速率沒有上限（上游）；每筆資料讀過整張表 ⚠️ 推論 | 可能看到 openmanetd CPU 高 | 重開 | T41-8（量 CPU） |
| N2F | 共用 `/tmp` 的元件（autocommit、靜默、OTA、dnsmasq、joinwatch、helper） | 資料庫不在共用 `/tmp`；只有列節點的查詢（`ORDER BY`）可能把暫存檔溢寫到共用 `/tmp`（SQLite 暫存目錄 `/var/tmp`，`sqlite3-binding.c:46460-46473`），一次最多一份、查完即刪 ⚠️ 推論 | 不變 | 查詢結束 | T41-8 量 `df /tmp` 峰值 |
| N2F | OTS（#195 的 RAM 預算） | 多占最多 16 MB，加上查詢時 openmanetd 暫時的記憶體與溢寫 | 不變（在約 200 MB 餘裕內） | — | T41-8 量 `MemAvailable`、openmanetd `VmHWM` |
| N1X | openmanetd | 起不來（`openmanet.go:74-77` `log.Fatal`；comms 在這之前已啟動，跟著停），respawn 上限後 halt | 位置多播、v2.1 起的 PTT 停 | 試用槽：退回；已提交：OTA；暫時原因：重開 | T41-5、T41-9 |
| N1X | halow-status | `CRIT svc openmanetd not running`（`halow-status:111`） | 狀態頁 CRIT | 同上 | T41-5 |
| N1X | batman-autocommit | 健康檢查 `running openmanetd` 失敗 → `svc openmanetd down`（`batman-autocommit:519-522,559`）→ 試用槽不提交 → deadline 後退回 | `autocommit.why` 寫 `svc openmanetd down`；退回後跑舊映像 | 退回（自動） | T41-6（N1X 例）、T41-5 |
| N1X | meshled | `pgrep openmanetd` 失敗 → `fail "svc:openmanetd"`（`meshled:115-117`） | LED 顯示失敗 | 同 openmanetd | T41-5 |
| N1X | joinwatch（addr-defer reconcile，`joinwatch:213-215`） | #463 之後 `want` 一律 defer，不送 start（`batman-addr-defer:51-59,92`）；不受 N1X 影響 | 不變 | — | T41-5 斷言 `$RUNDIR/addr-defer.starts` 不存在（另見既有 `tests/463/addr-defer-463.sh`） |
| N1X | provhelper（S89 stage 2，未認領） | 對 openmanetd 下 start（`s89.go:165`）→ 開不了 → 一輪 respawn 到上限 | 同 openmanetd | 同 openmanetd | T41-11 |
| N1X | provhelper 執行中套用／認領（`applyServicesStep`、判定 `servicesUpT`／`servicesUp`） | 認領寫進 R → 套用時叫 openmanetd start（又一輪 respawn 到 halt）→ 服務沒起來時，helper 重開節點一次（`rwrite: this boot committed a change that has not rebooted yet: rebooting again`，開機原因 `trigger=sl3 change`）→ 下次開機由 S89 回報結果。N1X 是暫時的（新開機掛載正常）→ 回報 `ok`；N1X 是持續的（映像本身的錯）→ 未測（預期 `failed(services)`，`sl3.go:67-70`） | App 在認領當下顯示「已加入這支手機」；節點重開一次後回到正常。持續 N1X 時 App 最後看到什麼：未測。*凍結後依真機結果修訂（2026-12-17）：原寫「App 顯示認領失敗」，真機（暫時 N1X）不成立* | 暫時：重開一次後自己好；持續：同 openmanetd（已提交的槽要 OTA） | T41-12（單元）、T41-5（真機，暫時 N1X） |
| N1（S11–S88，暫態） | OpenVLM USB hotplug（實際插拔） | start openmanetd → 開不了 → respawn | logread 有開不了資料庫的錯誤 | S88 掛好後下一次 respawn 或 S89／S99 的 start | T41-11（只記錄插拔，不另測） |
| N1X（試用槽，有 hold） | batman-autocommit | 不提交、不退回（`batman-autocommit:100-114`） | `HOLD-CONSUMED`、halow-status CRIT | 下一次重開回到已提交的槽 | 既有 `tests/sl2/autocommit-health-255.sh` 的 hold 路徑 |
| N1M（開機中，未認領） | provhelper（S89 stage 2） | start openmanetd；掛載在 S88 已完成，第一次就開得了資料庫 | 不變；logread 沒有開不了資料庫的錯誤 | S99 | T41-11 |
| N1X | `batman-slot commit` | 提交後 `setsid /etc/init.d/openmanetd start`（`batman-slot:1295`）→ 再一輪 respawn | 提交成功但 openmanetd 仍停（人手動 commit 時） | 同 openmanetd | T41-5 |
| N1X | bat0-up 觸發、OpenVLM USB hotplug（45d7 `/etc/hotplug.d/usb/30-openvlm-openmanetd:29`，firmware） | 每個事件 restart → 再一輪 respawn 到上限 | 同上 | 同 openmanetd | T41-5（觸發一次 start） |
| N2x 與它的殘留；`config.yml` 壞在非受管理的行 | flash-write-guard | FAIL，分開報「這次開機有寫」與「舊殘留」 | 每日驗證紅，附原因 | 寫入：下一次開機（N2x）或 OTA／F6（壞 `config.yml`）；殘留：該槽被 OTA 重寫、F6 或手動刪除 | T41-3 |
| N2 | flash-write-guard | PASS | 綠 | — | T41-3 |

## 11. 中斷表

程序 P2（`batman-omd-db`）：
1. 檢查 `/tmp/run/openmanetd`：是連結 → 停（記 log）；`/proc/mounts` 有第 2 欄完全相同的行：是 tmpfs 且選項含 `size=16384k`、`nr_inodes=16`、`mode=700`、`nosuid`、`nodev`、`noexec` → 跳到 ④；否則 → 停（記 log）。
2. `mkdir -m 0700 /tmp/run/openmanetd`（掛載點）。
3. `mount -t tmpfs -o size=16m,nr_inodes=16,mode=0700,nodev,nosuid,noexec batman-omd-db /tmp/run/openmanetd`。
4. 確認掛載點的裝置號 ≠ `/tmp/run` 的裝置號，然後在**掛上的 tmpfs 裡** `mkdir -m 0700 db`。

`dbFile` 指到 `db/` 底下，所以 openmanetd 只有在 ④ 完成時才開得了資料庫：在共用 `/tmp` 的普通資料夾裡不會有 `db/`（上游 1.3.10 不替資料庫建資料夾，§15 A4）。沒有 `stop()`、不 `umount`：openmanetd 開著檔時 `umount` 會 EBUSY，強制卸載會讓它寫到底下的普通資料夾。

| 做完哪一步 | 被中斷（斷電；或 TERM、INT、HUP、PIPE 結束 init）留下什麼 | 下次做什麼 |
|---|---|---|
| ① 之後 | 什麼都沒有 | 斷電：開機重來。行程被殺：openmanetd 找不到 `db/` → 起不來（N1X） |
| ② 之後、③ 之前 | 共用 `/tmp/run` 下一個空的 0700 掛載點（不是掛載） | 斷電：RAM 消失。行程被殺：裡面沒有 `db/` → N1X；重跑 init 會在既有的空資料夾上掛 |
| ③ 之後、④ 之前 | 掛載完成，但沒有 `db/` | N1X；重跑 init：選項相符的 tmpfs → 沿用，補建 `db/` |
| ④ 之後 | 完成 | — |

開機腳本沒有逾時（`rcS.c:160-163` 只對 stop／shutdown 設 15 s），不會被 procd 殺；init 沒有 trap，被訊號結束時留下的狀態與表中各列相同。沒有鎖、子程序或暫存檔。掛載在斷電與重開時隨 RAM 消失。

ckeys 的 put 中斷：與今天相同（`.ck-config.yml.*` 留在 overlay，無害；`/etc/shadow` 等的殘留由 #255 修，#571）。

## 12. 跨元件對話（階梯圖）

圖：`docs/design/41-ladders.mmd`。

| 對話 | 線上的限制（出處） | 沒回應 | 拒絕 | 中途重啟 | 敵對的另一端（邊界） | 結束時各自以為什麼 vs 實際 |
|---|---|---|---|---|---|---|
| L41-0 batman-omd-db → `/tmp/run/openmanetd` | `size=16m`、`nr_inodes=16`（本設計）；mount 是同步的；procd 開機腳本一次一支、沒有逾時（`rcS.c:160-163,200-203`） | 卡住 → S89 以後都不跑（§8） | mount 失敗、選項不符、連結 → 不掛、記 log | init 被殺 → §11 | 本機無特權程式不能在 root 0755 的 `/tmp/run` 放連結或資料夾（`tmp-trust-280`）；root 預掛一個沒有上限或 `mode=1777` 的 tmpfs → 選項檢查拒絕 | init 以為掛上了，`/proc/mounts` 實際有那一行、`db/` 在掛載裡（T41-9、T41-4 比裝置號） |
| L41-1 converge → `config.yml` → openmanetd → 資料庫 | procd respawn 3600/5/5；`busy_timeout=5000`（上游 `dsn_default.go`） | 不適用 | `db/` 不存在 → 開不了 → `log.Fatal` → respawn → halt | openmanetd 重生 → 沿用 | 同一個 root 信任區 | converge 以為路徑是專屬 tmpfs；`config.yml` 壞在非受管理的行時 openmanetd 實際用 overlay（§5 ②，guard 紅） |
| L41-2 鄰居 → openmanetd（B12） | 鄰居資料每 60 s（上游 `mgmt.go:16`）；alfred 每筆最大約 64 KB、600 s 過期、來源數無上限（alfred `alfred.h:30,168`） | 表空著 | 16 MB 滿 → 插入與更新失敗（表凍結） | 鄰居重開 → 下一次補上 | B12：惡意成員送格式正確的偽造資料——照收，最多 16 MB（約 220 列）；處理速率無上限 | openmanetd 以為的清單可能落後 ≤ 60 s；滿了之後是凍結的舊值 |
| L41-3 guard → 節點 | ssh 逾時 15 s（`flash-write-guard.sh`） | FAIL | 找到檔 → FAIL | 節點重開 → FAIL | 測試台以 lab 公鑰登入 bench rom（S-bench），不跨產品邊界 | 判定等於 overlay 上實際的檔案集合 |
| L41-4 健康檢查者與啟動者 → procd（openmanetd 是否在跑） | autocommit 試用 deadline（既有）；procd respawn 3600/5/5；認領判定每秒問一次（`applynode.go:476`） | 不適用（ubus 本機） | `running` 為假 → autocommit 不提交（有 hold 時不退回）；meshled、halow-status 顯示失敗；認領判定 `failed(services)` | procd 自己重啟 → 實例重建（既有） | 同一個 root 信任區 | N1X 時：各檢查者以為「不健康」，實際就是不健康（掛載壞）→ 一致；App 以為認領失敗，實際認領的設定可能已寫入（⚠️ 待驗） |

被攻破的另一端：root 信任區內被攻破的 root 本來全權（#423 S-A）。

## 13. DFD、STRIDE

邊界與流（`255-threat-model.md` §2、§5.6）：B8、B11、B12、B15；F11、F14。不新增邊界與流。

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居資料 → 專屬 tmpfs | 偽造鄰居：不變，只活到重開 | 以負載 MAC 改別人的列：不變；表滿之後真實鄰居的更新也停 | 不適用 | mesh 上本來公開 | **空間有上限**：最多 16 MB；**處理速率與 CPU 沒有**（上游）；查詢時暫時溢寫共用 `/tmp`（有上限） | 沒有讀者依它做決定（#463） |
| B11 手機 AP | 不適用 | 不適用 | 不適用 | API 只聽 loopback，App 不讀 | 不變 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增鄰居資料到卡上；例外：N2x、S-root、`config.yml` 壞在非受管理的行（§5 ②）；已刪區塊的殘留不變 | 不適用 | 不適用 |
| B15 本機程式 → `/tmp/run` | 不能預放連結或資料夾（root 0755） | 不能寫 | 不適用 | 掛載點 0700，非 root 讀不到資料庫（比今天 `/etc/openmanetd` 的 0644 更緊） | 不能寫進專屬 tmpfs；共用 `/tmp` 本來就可寫滿（既有，不受本設計影響） | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留它自己的狀態 | N1X 的試用槽不提交 → 退回（方向安全） | 不適用 |
| 節點內 root（API、`Persist*`、batman-omd-db） | — | 可改 `dbFile`，下一次 converge 蓋回；可預掛一個沒有上限的 tmpfs → init 的選項檢查拒絕（N1X） | 漂移記在 converge.log | — | — | root 全權（S-A） |

量測與換算（45d7，2026-12-17）：每列約 62 KB。若放共用 `/tmp`（3.8 GiB）：100 kbit/s 約 3.8 天、1 Mbit/s 約 9 小時、5 Mbit/s 約 1.8 小時撐滿（換算）。放 16 MB 專屬 tmpfs：WAL 停在約 4 MB 高水位（`journal_size_limit` 預設 -1），主檔約 12 MB → **約 220 列就滿**（⚠️ WSL 模擬，SQLite 3.45.1；T41-8 在 45d7 驗），之後表凍結。

R-n 對照（`255-threat-model.md` §9）：

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增鄰居資料到卡上（§5 ② 的例外） |
| R92 | 改善 | 成員能造成的空間耗用從「無上限」變成「最多 16 MB」 |
| R99 | 保持；N1X 時方向安全 | 掛載壞掉的試用槽不提交、退回 |
| R103 | **部分符合** | 落地的空間有上限；處理速率與 CPU 沒有（上游 `node.go:257-281`，每筆一次全表運算加一行 log）。T41-8 量，數字記在 #41；若 CPU 長時間滿載，寫進向上游的請求，不在本設計加機制 |
| R110 | 保持 | ckeys 多一個受管理的鍵，失敗路徑不變 |

## 13a. 安全

- **資產**：節點能不能開機與提供服務（可用性）；鄰居的名稱與 GPS（資料）。不碰金鑰與秘密（secret）。
- **攻擊面**：沒有新的輸入；既有輸入（alfred，B12）落地的位置換成有上限的專屬 tmpfs。
- **特權**：`batman-omd-db` 以 root 跑（掛載需要）；ckeys、openmanetd 以 root 跑（不變）。非特權程式（B15）不能寫 `/tmp/run`，也讀不到 0700 的掛載點。init 只看完全相同的掛載點與它的選項，不信任「所在檔案系統」。
- **逐一看行為者**：
  - 遠端攻擊者（mesh 上，要有 mesh 密碼；或被移除、還沒換金鑰的成員）：最多寫滿 16 MB → 表凍結、log 環被洗、可能吃 CPU（R103 部分符合）。不能讓 openmanetd 停：滿了之後重開資料庫照樣開得起來（⚠️ 模擬，T41-8 驗）。
  - 本機無特權程式（B15）：不能預放連結或資料夾、不能寫、不能讀。
  - 被攻破的元件：openmanetd 的設定 API 能改 `dbFile`，最多活到下一次開機；root 全權不在範圍（#423 S-A）。OTS 租戶受 cgroup 限制，碰不到。
  - 實體取得卡（B8、F11）：之後不再新增鄰居資料到卡上（§5 ② 的例外）。
  - 供應鏈：上游若在新版替 `dbFile` 建資料夾，`db/` 的做法就悄悄失效 → T41-5 在 N1X 時斷言 `/tmp/run/openmanetd/db` 不存在、`/tmp` 下沒有資料庫檔，每次上游升版都要跑。上游改資料庫檔名或設定鍵名 → T41-4 看得到。
  - 我們自己的錯：init 有錯 → N1X → 試用槽自動退回（T41-6）；掛載的判斷寫錯（看所在檔案系統）→ T41-4 的裝置比對與 T41-9 抓；allowlist 沒加 → CI 紅（T41-10）；「修正只在腳本」由 T41-4 抓。
- **失敗時**：掛不上 → openmanetd 不起（fail-closed）。理由：
  1. 掛不上時讓它寫共用 `/tmp`，就回到第 2、3 輪的 MAJOR（無上限）；
  2. 掛載失敗最可能的來源是映像本身的錯（`size=16m` 的 tmpfs 不預先配置記憶體，開機時 ENOMEM 實際上不會發生）；那樣的映像在試用時，autocommit 的健康檢查要求 openmanetd 在跑（`batman-autocommit:559`），所以**不會被提交、會自動退回**——fail-closed 正是讓壞映像退回的條件。fail-open 反而會讓壞映像通過健康檢查、被提交。

  代價：已提交的槽上 N1X（人手動提交了壞映像）時，位置多播與 v2.1 的 PTT 停，到 OTA 為止；擁有者在 halow-status、meshled 看得到。`dbFile` 缺 → 預設 overlay（fail-open，guard／T41-4 紅）。
- **負向測試**：T41-3（今天的 guard 對 openmanetd 的檔 PASS）；T41-4（今天的映像 overlay 有寫入；在普通資料夾裡預建 `db/` 時裝置比對必須 FAIL）；T41-9（連結、別的掛載、選項不符的 tmpfs → 不掛）；T41-6（掛載正常的試用槽提交 vs N1X 的試用槽退回）；`tmp-trust-280`（nobody 寫不了 `/tmp/run`，`daily-validation.sh:2824-2830`）；T41-10（allowlist 沒有那兩行時 CI FAIL）。
- **殘餘 S-41a′**：有 mesh 密碼的成員能把 openmanetd 的表寫滿 16 MB（約 220 列），到重開為止表凍結（新增與更新都失敗）、log 環被洗、openmanetd 的處理速率與 CPU 沒有上限。修法在上游（老化、上限或速率），本修正把**空間**影響限制在這張表。

## 14. 重開與等待

| 情況 | 動作 | 重開嗎、為什麼 | 等多久 | 出處 |
|---|---|---|---|---|
| 升級到有本修正的映像 | 掛載、寫一次 `dbFile` | 不另外重開 | 0 | — |
| 重開後鄰居清單 | 等廣播 | 否 | ≤ 60 s | 上游 `mgmt.go:16` |
| N1X 的試用槽 | 等 autocommit deadline | 是，既有的退回重開 | 試用 deadline（既有） | `batman-autocommit` |

## 15. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 閒置時只有 openmanetd 穩定寫 overlay | 45d7 量測（2026-12-17）；`/etc/urandom.seed` 只在開機寫一次 |
| A2 | 只有 `mesh_nodes` | 上游 `schema.sql` |
| A3 | 位址保留一律延後 | `463-address-plan-design-v3.md` §0-5；`batman-addr-defer:54,72-73` |
| A4 | 檔不存在時 openmanetd 自己建；**資料夾不建**；開不了就 `log.Fatal` | 上游 1.3.10 `db.go:30-80`（只有 open、ping、pragma、DDL）；`MkdirAll` 只在 sysupgrade、`handlers.go:808`、`whisper.go:167`；`openmanet.go:74-77`（review-v4-D 核對）。供應鏈假設：每次上游升版由 T41-5 重驗 |
| A5 | `dbFile` 可設；`DBFILE` 優先；設定檔解析失敗時靜靜用預設 | 上游 `config.go:15,315-318`；`cmd/root.go:91,94` |
| A6 | S10boot 建 `/var/run`（= `/tmp/run`）→ S11 converge → **S88 batman-omd-db** → S89 provhelper → S99 openmanetd，一支跑完才跑下一支；開機時沒有逾時（`rcS.c:160-163` 只對 stop／shutdown 設）。S88 目前沒有別的腳本。**START 必須小於 89**（provhelper），T41-9 斷言 | 45d7 `/etc/rc.d`（2026-12-17）；45d7 `/etc/init.d/boot:26`；procd `rcS.c:160-163,200-203`、libubox `runqueue.c:57-58`；`batman-provhelper.init:4` `START=89` |
| A7 | 每次寫槽 overlay 都是新的 | `sysupgrade -n`（#405 T5，2026-12-17） |
| A8 | App 不讀 openmanetd 的節點 API | `app_link.dart:19`；API 只聽回環（#439） |
| A9 | `/tmp/run` root 0755 | 45d7；`280-tmp-trust.md` A1、:398 |
| A10 | ckeys 寫失敗會上鎖 | `converge.go:114-119` |
| A11 | 每列約 62 KB | 45d7 量測：15 列 checkpoint 後 811,008 B（SQLite 讀副本） |
| A12 | alfred 每筆最大約 64 KB、600 s 過期、來源數無上限 | alfred 2025.5 `alfred.h:30,168`；`recv.c`（沒有數量檢查） |
| A13 | 16 MB 夠正常使用；inode 用 5 個 | 正常每列約數百 B；45d7 今天 WAL 177,192 B、主檔 4,096 B；WAL 高水位約 4 MB；inode：根、`db/`、三個檔。⚠️ 100 台以上的 mesh 實測待做 |
| A14 | 滿了之後照跑、不損壞、重開資料庫開得起來；表凍結 | 上游 `node.go:268-270`（錯誤只記 log）；`-shm` 擴大逐頁寫、失敗回 `SQLITE_IOERR_SHMSIZE`（`sqlite3-binding.c:45376-45383`），不會 SIGBUS；⚠️ WSL 模擬（SQLite 3.45.1）220 列滿、50 次更新 39 次失敗、`integrity_check` ok；T41-8 在 45d7 驗 |
| A15 | procd 在 respawn 上限後 halt；`running` 為假 | procd `instance.c:865-876`；45d7 init `respawn 3600 5 5` |
| A16 | autocommit、meshled、halow-status 都要求 openmanetd 在跑 | `batman-autocommit:519-522,559`；`meshled:115-117`；`halow-status:111` |
| A17 | 啟動 openmanetd 的：S89 provhelper（未認領，`s89.go:112,185-186`）、**執行中套用／認領**（`applyServicesStep`，`applynode.go:432-451`）、S99、bat0-up 觸發、USB hotplug、`batman-slot commit`。讀它在不在跑的：autocommit、meshled、halow-status、**認領判定 `servicesUp`／`servicesUpT`**。S11 之前任何 start 都被 gate 拒絕（`gate.sh:63-64`），開機 coldplug 的 USB `add` 也一樣；S11–S88 之間只有實際插拔 OpenVLM 會提早 start（暫態）；joinwatch reconcile 在 #463 之後不送 | **機械式清點**（`41-stop-round6.md` §4：原始碼全文、45d7 映像逐檔、`gatedServices` 的呼叫者）；45d7 `/etc/rc.d` 的 S11–S89 只有註解提到 openmanetd；12-13 未認領開機的 p6 log：第一個 openmanetd 是 `verdict f1: start openmanetd`（review-v6-F）；`batman-addr-defer:51-59,92`；`batman-slot:1295`；45d7 `/etc/hotplug.d/usb/30-openvlm-openmanetd:8-24,29`（firmware）；bat0-up 觸發是 openmanetd 自己 start 時才註冊 |
| A18 | SQLite 暫存檔放 `/var/tmp`（共用 `/tmp`） | `sqlite3-binding.c:46460-46473`；OpenWrt `/var` → `/tmp`。⚠️ 溢寫量 T41-8 量 |

## 16. 測試（追溯表：[`41-trace.md`](41-trace.md)）

| 編號 | 測什麼 | 類型 | 負對照 |
|---|---|---|---|
| T41-1 | `omWith` 輸出 `dbFile: /tmp/run/openmanetd/db/openmanetd.db`；已有的 `dbFile`（任何大小寫、block 或 flow）被換掉；其他鍵保留；相同不寫；0 位元組與只壞在受管理鍵的輸入 → 輸出可被 YAML 解析且含 `dbFile`；壞在非受管理行的輸入 → 記錄「輸出仍不可解析」（已知限制，§5 ②） | Go 單元（ckeys） | main 不輸出 `dbFile` |
| T41-9 | `batman-omd-db` 的掛載函式：連結 → 不掛；選項相符的 tmpfs → 沿用並補建 `db/`；沒有 `size=` 的 tmpfs → 拒絕；`mode=1777` 的 tmpfs → 拒絕；`nr_inodes=160` 的 tmpfs → 拒絕（選項逗號切開逐字比對）；選項相符而 `db/` 已存在 → 沿用、不重建；已有別的掛載 → 不掛；`/proc/mounts` 有 `/tmp` 但沒有 `/tmp/run/openmanetd` 那一行 → 會去掛、不沿用；普通資料夾已含 `db/` 且 mount 失敗 → 回失敗、不碰 `db/`（root 才造得出來的殘餘）；正常 → 掛上且選項為 `size=16384k,nr_inodes=16,mode=700,nosuid,nodev,noexec`，`db/` 裝置號等於掛載；①②③之後中斷 → 共用 `/tmp` 裡沒有 `db/`；腳本名是 `batman-omd-db`、`START=88`（< provhelper 的 89）、沒有 `stop()`；靜態斷言腳本裡沒有 `sync`、`ubus`、`sleep`、網路指令 | 腳本測試（root，CI 的 root 步驟，unshare） | 沒有這支 init → 沒有掛載 |
| T41-3 | guard：先驗 `/overlay` 是 loop 上的 f2fs；有資料庫檔 → FAIL（分開報這次開機有寫／舊殘留）；沒有 → PASS；ssh 失敗、tmpfs 退回、find 出錯 → FAIL | 腳本測試（假 ssh） | main 的 guard 對 openmanetd 的檔 PASS、tmpfs 退回時 PASS |
| T41-4 | 真機：`/etc/rc.d/S88batman-omd-db` 存在且指向 `../init.d/batman-omd-db`；掛載存在且選項正確；`config.yml` 有 `dbFile`；openmanetd 開的檔的**裝置號**等於專屬掛載、不等於 `/tmp/run`（`/proc/<pid>/fd` + `/proc/<pid>/mountinfo`）；先驗 overlay 掛載與 find 正常；uptime > 5 分鐘起 10 分鐘，`find /overlay/upper -newer` 為空、p2 寫入扇區 = 0（扇區 > 0 而清單空 → 翻轉測試歸因）。FAIL 一律附 `find -newer` 的檔名清單：只有資料庫檔算本修正的 FAIL，其他檔名照規則歸因或標 ❓；排程避開會改設定的套件。**進 `daily-validation.sh`，沒回應記 FAIL** | 真機（45d7） | 今天的映像：p2 +360 KiB；在普通資料夾 `/tmp/run/openmanetd` 預建 `db/` 時裝置比對 FAIL |
| T41-5 | 真機（bench）：kill openmanetd → 沿用掛載與檔。N1X：停 openmanetd → `umount /tmp/run/openmanetd` → 放一個普通檔 → `/etc/init.d/batman-omd-db start`（應拒絕）→ `/etc/init.d/openmanetd start`（應 halt 在上限）→ 斷言：`/tmp/run/openmanetd/db` 不存在、`/tmp` 下沒有 `openmanetd.db*`；halow-status `CRIT svc openmanetd`；meshled 的原因含 `svc:openmanetd`；以 `AUTOCOMMIT_DRYRUN=1 AUTOCOMMIT_FORCE_TRIAL=1 batman-autocommit`（`batman-autocommit:27`）在 p6、防火牆、mesh11sd 都正常的前提下，健康檢查回 `svc openmanetd down`；joinwatch 期間 `$RUNDIR/addr-defer.starts` 不存在；`ubus call service list '{"name":"openmanetd"}'` 有 `instance1` 且 `"running": false`（存下來給 T41-12）；以 App 認領一次（bench，45d7 不入網），記下 App 的結果與 R 是否有認領紀錄；再觸發一次 `/etc/init.d/openmanetd start`（代表 bat0-up／USB／commit）→ 又 halt、`db/` 仍不存在 → 清掉 → 重開 | 真機（45d7） | 掛載正常時同一套斷言都反過來 |
| T41-6 | 真機：OTA 到新映像；rollback → 舊槽原樣。N1X 例：試用槽的 `batman-omd-db` 故意壞掉（bench 映像）→ autocommit 不提交、`autocommit.why` = `svc openmanetd down` → 退回舊槽 | 真機（45d7） | 掛載正常的試用槽提交 |
| T41-8 | 真機：在專屬 tmpfs 裡用 `dd` 放一個填充檔到快滿，再用本機 alfred 灌資料 → openmanetd 照跑、錯誤記 log；記下：既有鄰居的 `updated_at` 是否還會變；`kill` 讓它 respawn → 起得來、`PRAGMA integrity_check` = ok；表滿時送一批（1000 筆）→ openmanetd CPU、logd 每分鐘行數；呼叫一次節點 API → `df /tmp` 峰值、openmanetd `VmHWM`；`df /tmp`（共用）平常不變；`MemAvailable` 少不到 16 MB + 溢寫；重開後恢復 | 真機（45d7，eth0 移出橋接） | — （量測；數字寫進 #41 與 #264 那一列） |
| T41-11 | 真機：未認領（factory-pending）的節點開機（45d7 以 bench 恢復原廠，或認領前的新卡）→ provhelper 在 S89 的 start 第一次就開得了專屬 tmpfs 的資料庫；開機後 2 分鐘內讀 `logread`（或乾淨關機後讀 p6 的 `shutdown_*.log`）：必須讀得到 `batman-omd-db` 與 `verdict f1: start openmanetd` 兩行，且前者在前；沒有開不了資料庫的錯誤；openmanetd 的 respawn 次數 = 0。讀不到那兩行 → FAIL。45d7 接著 OpenVLM，所以同時涵蓋開機 coldplug | 真機（45d7） | 同一映像改成 START=98 的 bench 建置：logread 有開不了資料庫的錯誤、respawn > 0 |
| T41-12 | Go 單元（provhelper）：`ubus call service list '{"name":"openmanetd"}'` 的 JSON（實例在、`running: false`，取自 T41-5 的真機輸出）驅動 `procdRunning`／`servicesUp` 與 `sl3Judge("claim", ...)` → `failed(services)` | Go 單元 | 同一 JSON 改成 `running: true` → `ok` |
| T41-10 | CI：`check-tmp-trust`／`test-tmp-trust` 對新的兩個 `/tmp` 字面值（ckeys 的 `dbFile`、init 的掛載點） | CI | allowlist 沒有那兩行 → FAIL |
| T41-7 | **驗收**：50 次隨機斷電（#114 腳本）+ 離線 fsck | 真機，擁有者拔卡 | — |

## 17. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 不改：不新增節點狀態與轉移（N1X 的試用槽走既有的 S-slot 退回） |
| 威脅模型 `255-threat-model.md` | 不改邊界與流；凍結時在 F11 補「不再新增鄰居資料到卡上（§5 ② 例外）」，§10 殘餘加 S-41a′（空間有上限、速率與 CPU 沒有），R103 註明**部分符合** |
| 安全架構 `security-architecture.md` | 不改：不碰金鑰、權限或信任根 |
| 儲存架構 `docs/storage-architecture.md` | 改：openmanetd 一段改成「專屬 16 MB tmpfs」；寫入位置契約表加「網路驅動的易變狀態要有上限的專屬 tmpfs」 |
| #195 RAM 分級／OTS 記憶體預算 | 凍結時記一筆：openmanetd 資料庫最多 16 MB，加查詢時暫時的溢寫與記憶體（T41-8 實測後補數字） |

基準文件在本設計凍結時更新；`storage-architecture.md` 與過時的說明文件隨本設計 PR 一起改。

## 18. 過時文件與關卡

- `docs/storage-architecture.md`：改成 v5 的說法（專屬 tmpfs、不刪舊檔、S-41a′）。
- `docs/golden-image.md`、`deploy/provisioning/README.md`：路徑 `/tmp/run/openmanetd/db/openmanetd.db`（golden 映像的 `depersonalise.sh` 仍是 `/tmp/run/openmanetd.db`，註明兩者的差別）。
- `docs/design/280-tmp-trust.md:149`：已關閉；指到本設計。
- `scripts/flash-write-guard.sh`：實作 PR 改（T41-3 先寫）。
- `scripts/tmp-trust-allowlist.txt`：加兩行（照 provd 那兩行的寫法）——ckeys 的 `dbFile` 常數、`batman-omd-db` 的掛載點。**放寬 allowlist 依 `REVIEW.md` 是削弱驗證關卡（L3）**：理由是兩者都在 root 專用的 `/tmp/run` 下（A9），由 `tmp-trust-280` 保證非 root 不能預放；實作 PR 照 L3 送審。
- `docs/design/255-state-layout.md:56,68`、`gate.sh:19`：由 v2.0-2 改（#255 收尾 T12）。

## 19. 實作 PR 檢查清單（implementation detail，凍結後帶進實作 PR）

| 來源 | 項目 | 抓它的測試（真機負對照） |
|---|---|---|
| review-v4-D MINOR-4 | T41-4 比裝置號，不比路徑；T41-5 的 N1X 斷言（上游不建資料夾）；T41-5 改用 bench 卸載後放檔的步驟 | T41-4（預建 `db/` → FAIL）；T41-5 |
| review-v4-D MINOR-5 | 掛載函式：完全相同的掛載點；沿用前驗 `size=16384k`、`nr_inodes=16`；`mkdir db` 前比裝置號；沒有 stop、不 umount；開機腳本沒有逾時，只用不會卡住的指令 | T41-9 各例 |
| review-v4-D MINOR-6 | `tmp-trust-allowlist.txt` 加兩行，PR 照 L3 送審 | T41-10 |
| review-v4-D MINOR-7 | 表滿時列節點查詢溢寫共用 `/tmp`、openmanetd 記憶體暫增：量出數字寫進 #195 | T41-8 |
| review-v5-E MINOR-3 | 沿用前也驗 `mode=700,nosuid,nodev,noexec` | T41-9（`mode=1777` → 拒絕） |
| review-v5-E MINOR-4 | T41-4 的 FAIL 附檔名、只算資料庫檔；每日驗證排程避開改設定的套件 | T41-4 |
| review-v5-E MINOR-5 | T41-5 用 dry-run + force-trial 跑 autocommit 健康檢查，前提寫明 | T41-5（掛載正常時不回 `svc openmanetd down`） |
| review-v6-F MINOR-3 | `feed/batman-provision/Makefile:169` 的 enable 清單加 `batman-omd-db` | T41-4（rc.d 連結；負對照：清單沒有這一項的建置 → FAIL） |
| review-v6-F MINOR-4 | 選項逗號切開、逐字比對 | T41-9（`nr_inodes=160` → 拒絕） |
| review-v6-F MINOR-5 | T41-11 在 log 環被洗掉前取證，讀不到就 FAIL | T41-11 |
| review-v3-C MINOR-6（部分） | guard 自己沒回應仍記 SKIP：建議實作 PR 一起改成 FAIL | T41-3 |
