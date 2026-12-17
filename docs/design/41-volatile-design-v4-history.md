# #41 v2.0：openmanetd 的資料庫放有上限的專屬 tmpfs — 設計 v4

- 需求：winson3QQ/Batman#41（唯讀 rootfs；v2.0 的範圍見 #75：寫入稽核、易變狀態放 tmpfs、斷電驗證）。上層 #73、#74。
- 狀態：v4，送審查。歷史：v1–v3（`41-volatile-design-v{1,2,3}-history.md`），審查 `41-reviews/review-v{1-A,2-B,3-C}.md`，停止紀錄 `41-stop-round3.md`。
- **結構由擁有者在停止後重選**：擁有者決定 2026-12-17（量測後）：openmanetd 的資料庫放**專屬的 16 MB tmpfs**，不放共用 `/tmp`；不做 47ee 的 OOM 測試。
- 範圍：rootfs overlay 上唯一的穩定寫入者（openmanetd 的 SQLite）改放有上限的 tmpfs；寫入稽核變成回歸測試；斷電驗證的驗收條件。
- 不在範圍：overlay 平常唯讀與 `config commit`（#115，v2.3）；collectd（#14）；低電量有序關機（#239）；上游 openmanetd 原始碼（表的上限或老化另向上游請求）。

## v3 → v4 改了什麼

| 來源 | 改法 |
|---|---|
| 停止紀錄（r2、r3 的 MAJOR 是同一件事：表收 mesh 輸入、沒有上限，放共用 `/tmp` 就吃每台 RAM，可能 OOM） | 資料庫放專屬 tmpfs，`size=16m`；由 Batman 的新 init `batman-omd-db` 在 openmanetd 啟動前掛上（照 provd 上傳區的先例 `batman-provd.init:16-28`）。`dbFile` 改成 `/tmp/run/openmanetd/db/openmanetd.db`。共用 `/tmp` 不再受影響，S-41a 縮小成「openmanetd 自己的表滿了」 |
| 量測（45d7，2026-12-17） | 每列約 62 KB（比資料本身多約 4%）；本機灌入 13 列被收進表；換算表在 §13 |
| r3 MINOR-1、MINOR-2（靜默、autocommit、重開後再被灌滿） | 不再適用：共用 `/tmp` 不會被撐滿 |
| r3 MINOR-3（`config.yml` 壞在非受管理的行修不回） | §5 照實寫：只有受管理的鍵會修回 |
| r3 MINOR-4（「今天 overlay 滿 → 永久 F5」沒證據） | 拿掉這個說法 |
| r3 MINOR-5（WAL 寫一半沒證據） | 拿掉 |
| r3 MINOR-6（guard 沒回應是 SKIP） | T41-4 自己的 suite 沒回應記 FAIL；guard 的既有行為不在本設計改 |
| r3 MINOR-7（yaml.v3 重排後 ckeys 會重寫） | §6a 照實寫（既有行為） |

## 0. 摘要

1. **事實**（2026-12-17，45d7，v2.0 bench 映像，開機約 17 分鐘後只讀量 10 分鐘）：p2（rootfs + overlay）寫了 360 KiB，p1、p5、p6 都是 0；被改的檔只有 `/overlay/upper/etc/openmanetd/openmanetd.db-wal`、`-shm`。
2. **原因**：#104 的修正只寫在 `scripts/depersonalise.sh:187`，沒有進映像建置；v2.0 映像用上游預設 `/etc/openmanetd/openmanetd.db`（上游 `config.go:15`）。
3. **做法**：
   - 新 init `batman-omd-db`（`feed/batman-provision`，`START=98`，openmanetd 是 `S99`）：掛 `tmpfs` 到 `/tmp/run/openmanetd`，`size=16m,nr_inodes=16,mode=0700,nodev,nosuid,noexec`，root；掛上後在 tmpfs 裡建 `db/`。照 provd 的先例：路徑是連結 → 不掛；已經掛著 tmpfs → 沿用；掛著別的 → 不掛。
   - ckeys 多管一個 `config.yml` 頂層鍵：`dbFile: /tmp/run/openmanetd/db/openmanetd.db`。
   - 沒掛上，或在任何一步被打斷 → `db/` 不存在 → openmanetd 開不了資料庫 → 起不來（fail-closed，§11、§13a）。
4. **為什麼可以放記憶體**：只有 `mesh_nodes` 一張表（上游 `schema.sql`），鄰居每 60 s 重送（上游 `mgmt.go:16`），位址保留一律延後（#463，`batman-addr-defer:54,72-73`）。
5. **為什麼要上限**：表收 mesh 上的 alfred 資料，沒有長度檢查、不老化（上游 `node.go:229-286`）。量測每列約 62 KB；放共用 `/tmp`（RAM 一半、沒有 swap）時，有 mesh 密碼的成員以 1 Mbit/s 約 9 小時能撐滿每一台（§13）。放 16 MB 專屬 tmpfs，最壞只占 16 MB。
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
| 本專案先例 provd 上傳區（`254-p3-impl.md:492`，`batman-provd.init:16-28`） | 專屬 tmpfs，init 在服務啟動前掛，`size=`、`nr_inodes=`、`mode=0700`；沒掛上就不用 | 掛載函式的檢查與 fail-closed |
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
| (b) procd 環境變數 `DBFILE=`（上游 `cmd/root.go:91`，先例 #254） | 設定 API 改不動；`config.yml` 壞了也不受影響 | 要改 firmware 的 openmanetd init 補丁；排錯時看不到 | 否 |
| (c) ckeys 管 `dbFile` 鍵 | 同一個寫入者已在管這份檔；只動 Batman | API 改了或 `config.yml` 壞了，最多活到下一次開機（只修回受管理的鍵，§5） | **是** |
| 掛載：firmware 補丁在 openmanetd 的 init 裡掛（像 0014 呼叫 Batman 的判斷程式） | 掛載跟服務同生命週期 | 又一個 firmware 補丁（兩塊板） | 否 |
| 掛載：Batman 自己的 init `batman-omd-db`（S98） | 路徑與空間都歸 Batman；不改 firmware；可單獨測 | 開機才掛（openmanetd 只重啟時沿用既有掛載） | **是** |

## 3. 後續工作與這次修正的關係

| 之後的工作 | 碰到同一塊嗎 | 這次的修正 |
|---|---|---|
| #115 overlay 平常唯讀（v2.3） | 是 | 保留；是 #115 的前提 |
| #401／#402（v2.5） | 寫入位置契約 | 不影響（照契約放 p5） |
| #264 OTS 記憶體預算（6.4 GiB vs 可用 6.6 GiB，`264-ots-eud-patch.md:540`） | 是：RAM | 多 16 MB 上限，在約 200 MB 餘裕內；凍結時在 #264 的預算記一筆 |
| #343 mesh PTT（v2.1，用 openmanetd 的 comms） | openmanetd 起不來時 | 掛載失敗 → openmanetd 起不來 → PTT 也停；§13a 說為什麼仍選 fail-closed |
| 上游表的上限或老化 | 是 | 不依賴；上游改了也不衝突 |
| #255 收尾 T12 | 文件 | v2.0-2 改 `255-state-layout.md:56,68`、`gate.sh:19` 的理由 |

## 4. 擁有權

| 資源 | 唯一的寫入者 | 其他會改它的（都會被蓋回） | 只讀者 |
|---|---|---|---|
| 掛載點 `/tmp/run/openmanetd`（tmpfs，16 MB） | `batman-omd-db`（S98，root） | 無 | openmanetd |
| `config.yml` 的 `dbFile` 鍵 | `ckeys.Apply`（開機 converge S11；認領等執行中套用，`applynode.go:246-365`），root | openmanetd 的 `persist.go` 與設定 API（`handlers.go:771-814`，要登入、只聽 loopback）；`depersonalise.sh:187`；root 手改（S-root）。**ckeys 每次 converge 蓋回受管理的鍵並記漂移**；openmanetd 以 viper `WatchConfig` 即時重讀（上游 `config.go:277-281`），但資料庫只在啟動時開一次（`openmanet.go:74`），路徑的改變要等 openmanetd 重啟才生效；init 的 `procd_add_reload_trigger "$CONF"` 不會觸發（`reload_config` 只看 `/etc/config/*`） | openmanetd |
| `/tmp/run/openmanetd/db/openmanetd.db{,-wal,-shm}` | openmanetd | — | openmanetd 自己的 API（127.0.0.1:8087） |
| overlay 上的舊 `openmanetd.db*` | 無；出現在沒有本修正的槽，或 N2x／S-root 之後留在有本修正的槽 | — | flash-write-guard（分開報「這次開機有寫」與「舊殘留」） |
| 環境變數 `DBFILE` | 無人設定 | — | openmanetd（若被設，優先於設定檔） |

**發現（不屬於本修正）**：openmanetd 的位址保留是節點位址的潛在第二個寫入者（上游 `address_reservation.go:36-176`），#463 已讓它一律延後。

## 5. 契約

| 介面 | 誰寫 / 誰讀 | 何時有效、格式 | 缺、過時、壞掉 | 誰能寫（信任邊界） | 另一端的讀者與它的測試 |
|---|---|---|---|---|---|
| 掛載 `/tmp/run/openmanetd` 與其中的 `db/` | batman-omd-db 寫；openmanetd 用 | 每次開機 S98 之後；`/proc/mounts` 有一行 `tmpfs /tmp/run/openmanetd tmpfs rw,nosuid,nodev,noexec,...size=16384k,nr_inodes=16,mode=700`，且 `db/` 只存在於這個 tmpfs 裡 | 沒掛上（連結、被別的東西占了、mount 失敗）或被打斷 → `db/` 不存在 → openmanetd 起不來（fail-closed）；已掛 tmpfs（例如重跑 init）→ 沿用、補建 `db/` | root；`/tmp/run` 是 root 0755，非 root 不能先放連結（`tmp-trust-280`） | openmanetd：T41-4；init 函式：T41-9 |
| `config.yml` 的 `dbFile: /tmp/run/openmanetd/db/openmanetd.db` | ckeys 寫；openmanetd 讀 | 每次 converge 之後 | 缺 → 預設 `/etc/openmanetd/openmanetd.db`（今天的行為；fail-open，T41-4／guard 會紅） | root（0600） | openmanetd：T41-4；ckeys：T41-1 |
| `config.yml` 壞掉（半份 YAML） | 寫壞的是 openmanetd 的 `Persist*` 與設定 API（`os.WriteFile` 直接覆寫，上游 `persist.go:52`、`handleSettingsConfigPost`），斷電落在寫入中 | — | viper 讀不到就全部預設：資料庫回到 overlay、API 改聽 0.0.0.0（既有，nft 擋，#439）。下一次 converge 只重寫受管理的鍵（`omWith`）；壞在非受管理的行會原樣保留，`dbFile` 仍會被補上，所以資料庫回到 tmpfs；其他壞掉的鍵要等 OTA 或 F6 | root | T41-1：壞掉的 YAML 也輸出完整的受管理鍵 |
| `/tmp/run/openmanetd/db/openmanetd.db` | openmanetd | 執行期間；重開即無 | 不存在 → `sql.Open` 建立（上游 `db.go:30-80`）；**16 MB 滿** → 插入失敗只記 log、照跑（上游 `node.go:268-270`）；開機時一定是空的 tmpfs，所以啟動時的 DDL 不會因為滿而失敗 | root | T41-8 |
| guard 的結果 | flash-write-guard | 每次執行 | ssh 失敗、`/overlay` 不是 loop 上的 f2fs、find 出錯 → FAIL（exit 2）；找到資料庫檔 → FAIL | 測試台 | T41-3 |

## 6. 指令 × 欄位

| 指令（誰觸發） | 寫的欄位 | 秘密？ | 來自網路？ | 能回復？ |
|---|---|---|---|---|
| 開機 `batman-omd-db` | 掛載點 | 否 | 否 | 重開即重來 |
| converge（開機；執行中套用） | `config.yml` 的 `dbFile`（相同不寫） | 否 | 否（rom 常數） | 降版／rollback 回到那個槽自己的設定 |
| openmanetd 設定 API | 任何鍵，包括 `dbFile` | 否 | 否 | 下一次 converge 蓋回 |
| openmanetd 收到鄰居資料（alfred，B12） | 專屬 tmpfs 的 `mesh_nodes` | 否（含鄰居 GPS） | 是 | 重開即清空；最多 16 MB |

## 6a. 功能 × 功能

| 規則 A | 規則 B | 交互 | 結果 |
|---|---|---|---|
| OTA 試用（S-slot） | 本修正 | 試用槽一樣掛載、寫 `dbFile` | 不影響提交；退回舊槽 → 舊槽原樣（T0） |
| 執行中套用（認領） | 本修正 | ckeys.Apply 在 openmanetd 執行時跑；`dbFile` 已在開機時寫好。yaml.v3 重排過的 `config.yml` 會被 ckeys 重寫（既有行為，不動 `dbFile`） | 沒有新失敗路徑 |
| 無線電靜默（S-emcon） | 本修正 | 收不到鄰居 → 表空著；共用 `/tmp` 不受影響 | 不變 |
| 恢復原廠（F6） | 本修正 | overlay 不再有鄰居資料 | 少一份要清的資料 |
| #280 `/tmp` 規則 | 本修正 | 掛載點在 root 專用的 `/tmp/run` 下 | 不受 `protected_regular` 影響 |

## 7. 機制狀態機與閉環檢查

存的值：掛載是否存在（易失，每次開機）；`config.yml` 的 `dbFile`（overlay，每槽一份）；專屬 tmpfs 裡的資料庫（易失）。

圖：`docs/design/41-states.mmd`（黑色＝今天，藍色＝本修正）。初始狀態：OFF（未上電）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF | [上電] / 開機 | BOOT |
| BOOT | [S11 converge，槽沒有本修正] | T0（今天：寫在 overlay） |
| BOOT | [S11 converge，槽有本修正] / put(`dbFile`) | N1 |
| N1 | [S98 batman-omd-db 掛上] | N1M |
| N1 | [S98 掛不上或被打斷] / 記 log | N1X（`db/` 不存在） |
| N1M | [判定不是 F5，S99 openmanetd 啟動] / 建資料庫 | N2 |
| N1M、N1X | [判定 F5] / openmanetd 不啟動 | 既有 F5 |
| N1X | [S99 openmanetd 啟動] / 開不了資料庫 → 退出 → respawn 5 次後停 | N1X（openmanetd 停） |
| N2 | [鄰居資料把 16 MB 寫滿] / 插入失敗、記 log、照跑 | N2F |
| N2、N2F | [openmanetd 當機] / respawn，沿用掛載與檔案 | 同一狀態 |
| N2 | [設定 API 改了 `dbFile`，openmanetd 重啟] | N2x（到下一次開機） |
| 任何狀態 | [斷電、重開、sysupgrade] / RAM 與掛載消失 | OFF |

迴圈檢查：

| 迴圈 | 什麼讓它停 | 上限 |
|---|---|---|
| openmanetd 當機重生（N2、N2F、N1X） | procd respawn 3600/5/5 | 5 次後停；與今天相同 |
| 每次開機 | 人或電源 | 每次開機 `config.yml` 最多寫一次（之後相同不寫），掛載一次 |
| N2F 的 log（每 60 s 每筆鄰居資料一行錯誤） | 重開 | logd 是固定大小的記憶體環，不會吃更多 RAM，但會把較舊的紀錄擠掉（§10） |

死路：N1X（掛不上）——openmanetd 停，出路是重開；擁有者在 halow-status 看到 openmanetd 沒在跑。N2F——表滿，出路是重開。

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| install／第一次開機 | 資料庫在 overlay | 掛載 + `dbFile`，資料庫在專屬 tmpfs | T41-4 |
| start | 每 15 s 寫 overlay | overlay 0 寫入（開機穩定後） | T41-4 |
| clean stop | WAL 留在 overlay | RAM 消失 | T41-4 |
| restart | 鄰居資料保留 | 60 s 內重建 | T41-4 |
| upgrade 與 rollback | 新槽 overlay 是新的（`sysupgrade -n`） | 新槽第一次開機寫 `dbFile`；rollback → 舊槽（T0） | T41-6 |
| downgrade | — | 新槽是新的 overlay → T0 | T41-6 |
| sysupgrade stage 2 | openmanetd 在 stage 1 已停 | 掛載隨 RAM 消失 | 不另測 |
| crash／crash loop（openmanetd） | 重開 overlay 的檔 | 重開 RAM 的檔；上限不變 | T41-5 |
| batman-omd-db 掛不上 | — | openmanetd 起不來（fail-closed） | T41-9（init 函式）＋ T41-5（真機：先占住掛載點） |
| 斷電 | overlay 上的 WAL 在寫 | 沒有東西在寫 overlay | T41-7（驗收） |
| 網路斷 | 表保留舊鄰居 | 重開後空著 | 不另測（#463） |
| 依賴重啟（alfred、converge、procd） | — | alfred 重啟 → 資料晚到；掛載不受影響 | T41-4 |
| 依賴活著但不服務（alfred 不回；16 MB 滿） | 今天表長在 overlay（無上限） | 表空著；16 MB 滿 → 插入失敗、照跑 | T41-8 |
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
| F5（含 S-bypass） | 照掛、照寫；openmanetd 不起 | 不變 |
| F6 恢復原廠中 | overlay 不再有鄰居資料 | 不變 |
| F7、F8 | 不碰 R | 不變 |
| F9（v2.0 尚無） | 不適用 | — |
| MM、S-ota | 不變；共用 `/tmp` 不受影響 | 不變 |
| S-slot | 試用槽一樣掛載、寫 `dbFile` | 不變 |
| S-emcon | 表空著 | 不變 |
| S-helper-idle、S-p6、S-time、S-chip、S-stage、S-joinwatch、S-pwr | 不碰這些子系統 | 不變 |
| S-bench | bench rom 一樣 | 不變 |
| S-root | root 手改 `dbFile` → 下一次 converge 蓋回 | converge.log 有漂移 |

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| N2，重開後鄰居還沒回來（≤ 60 s） | openmanetd API | 清單少了鄰居 | App 不讀這個 API（`app_link.dart:19`），看不到差別 | 下一次廣播 | T41-4 |
| N2F（16 MB 滿，有 mesh 密碼的成員可造成） | openmanetd | 新鄰居寫不進表，舊列還在；每 60 s 每筆一行錯誤 log | 若有讀者看 API：鄰居清單不完整 | 重開 | T41-8 |
| N2F | logd／logread（固定大小的記憶體環） | 被錯誤訊息洗掉較舊的紀錄 | 排錯時 logread 只剩近期的錯誤；開機原因另存在 p6（`boot-reasons.log`），不受影響 | 重開 | T41-8 |
| N2F | 共用 `/tmp` 的元件（autocommit、靜默、OTA、dnsmasq、joinwatch、helper） | 不受影響：資料庫不在共用 `/tmp` | 不變 | — | T41-8 檢查 `df /tmp` 不變 |
| N2F | OTS（#264 的 RAM 預算） | 多占最多 16 MB | 不變（在約 200 MB 餘裕內） | — | T41-8 量 `MemAvailable` |
| N1X（掛不上） | openmanetd | 起不來，respawn 上限後停 | halow-status 的服務檢查顯示 openmanetd 沒在跑；依賴 openmanetd 的功能（位置多播、v2.1 起的 PTT）停 | 重開 | T41-5、T41-9 |
| N2x 與它的殘留 | flash-write-guard | FAIL，分開報「這次開機有寫」與「舊殘留」 | 每日驗證紅，附原因 | 寫入：下一次開機；殘留：該槽被 OTA 重寫、F6 或手動刪除 | T41-3 |
| N2 | flash-write-guard | PASS | 綠 | — | T41-3 |

## 11. 中斷表

程序 P2（`batman-omd-db`）：①檢查 `/tmp/run/openmanetd` 不是連結、沒有別的掛載 ②`mkdir -m 0700 /tmp/run/openmanetd`（掛載點）③`mount -t tmpfs ...` ④在**掛上的 tmpfs 裡** `mkdir -m 0700 db`。`dbFile` 指到 `db/` 底下，所以 openmanetd 只有在 ④ 完成時才開得了資料庫：在共用 `/tmp` 的普通資料夾裡不會有 `db/`。

| 做完哪一步 | 被中斷（斷電；或 TERM、INT、HUP、PIPE 結束 init）留下什麼 | 下次做什麼 |
|---|---|---|
| ① 之後 | 什麼都沒有 | 斷電：開機重來。行程被殺：openmanetd 找不到 `db/` → 起不來（fail-closed） |
| ② 之後、③ 之前 | 共用 `/tmp/run` 下一個空的 0700 掛載點（不是掛載） | 斷電：RAM 消失。行程被殺：裡面沒有 `db/` → openmanetd 起不來（fail-closed）；重跑 init 會在既有的空資料夾上掛 |
| ③ 之後、④ 之前 | 掛載完成，但沒有 `db/` | openmanetd 起不來；重跑 init：已是 tmpfs → 沿用，補建 `db/` |
| ④ 之後 | 完成 | — |

沒有鎖、子程序或暫存檔。掛載在斷電與重開時隨 RAM 消失。

ckeys 的 put 中斷：與今天相同（`.ck-config.yml.*` 留在 overlay，無害；`/etc/shadow` 等的殘留由 #255 修，`fix/255-ckeys-temp`）。

## 12. 跨元件對話（階梯圖）

圖：`docs/design/41-ladders.mmd`。

| 對話 | 線上的限制（出處） | 沒回應 | 拒絕 | 中途重啟 | 敵對的另一端（邊界） | 結束時各自以為什麼 vs 實際 |
|---|---|---|---|---|---|---|
| L41-0 batman-omd-db → `/tmp/run/openmanetd` | `size=16m`、`nr_inodes=16`（本設計）；mount 是同步的 | 不適用 | mount 失敗 → 不掛、記 log | init 被殺 → §11 | 本機無特權程式不能在 root 0755 的 `/tmp/run` 放連結（`tmp-trust-280`） | init 以為掛上了，`/proc/mounts` 實際有那一行（T41-9） |
| L41-1 converge → `config.yml` → openmanetd → 資料庫 | procd respawn 3600/5/5；`busy_timeout=5000`（上游 `dsn_default.go`） | 不適用 | 資料夾不存在 → 開不了 → 退出、respawn | openmanetd 重生 → 沿用 | 同一個 root 信任區 | converge 以為路徑是專屬 tmpfs，openmanetd 實際開的也是（T41-4 讀 `/proc/<pid>/fd`） |
| L41-2 鄰居 → openmanetd（B12） | 鄰居資料每 60 s（上游 `mgmt.go:16`）；alfred 每筆最大約 64 KB、600 s 過期（alfred `alfred.h:30,168`） | 表空著 | 16 MB 滿 → 插入失敗 | 鄰居重開 → 下一次補上 | B12：惡意成員送格式正確的偽造資料——照收，最多 16 MB | openmanetd 以為的清單可能落後 ≤ 60 s，或在滿了之後不完整 |
| L41-3 guard → 節點 | ssh 逾時 15 s（`flash-write-guard.sh`） | FAIL | 找到檔 → FAIL | 節點重開 → FAIL | 測試台以 lab 公鑰登入 bench rom（S-bench），不跨產品邊界 | 判定等於 overlay 上實際的檔案集合 |

被攻破的另一端：root 信任區內被攻破的 root 本來全權（#423 S-A）。

## 13. DFD、STRIDE

邊界與流（`255-threat-model.md` §2、§5.6）：B8、B11、B12、B15；F11、F14。不新增邊界與流。

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居資料 → 專屬 tmpfs | 偽造鄰居：不變，只活到重開 | 改別人的列：不變 | 不適用 | mesh 上本來公開 | **有上限**：最多 16 MB；滿了只影響 openmanetd 自己的表與 log 環（殘餘 S-41a′） | 沒有讀者依它做決定 |
| B11 手機 AP | 不適用 | 不適用 | 不適用 | API 只聽 loopback，App 不讀 | 不變 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | 之後不再新增鄰居資料到卡上（N2x 殘留例外）；已刪區塊的殘留不變 | 不適用 | 不適用 |
| B15 本機程式 → `/tmp/run` | 不能預放連結（root 0755） | 不能寫 | 不適用 | 掛載點 0700，非 root 讀不到資料庫（比今天 `/etc/openmanetd` 的 0644 更緊） | 不能寫進專屬 tmpfs | 不適用 |
| F14 更新／rollback | 不適用 | 不適用 | 不適用 | 另一槽保留它自己的狀態 | 不新增失敗路徑 | 不適用 |
| 節點內 root（API、`Persist*`） | — | 可改 `dbFile`，下一次開機蓋回 | 漂移記在 converge.log | — | — | root 全權（S-A） |

量測與換算（45d7，2026-12-17）：每列約 62 KB。若放共用 `/tmp`（3.8 GiB）：100 kbit/s 約 3.8 天、1 Mbit/s 約 9 小時、5 Mbit/s 約 1.8 小時撐滿（換算）。放 16 MB 專屬 tmpfs：約 260 列就滿，之後只影響這張表。

R-n 對照（`255-threat-model.md` §9）：

| R | 本設計 | 說明 |
|---|---|---|
| R12 | 保持 | 資料庫不含能管別的節點的東西 |
| R13 | 保持 | 沒有決定依鄰居的說法（#463） |
| R66 | 稍好 | 之後不再新增鄰居資料到卡上 |
| R92 | 改善 | 成員能造成的空間耗用從「無上限」變成「最多 16 MB」 |
| R99 | 保持 | 試用槽照常；共用 `/tmp` 不受影響 |
| R103 | **符合** | mesh 輸入落地的空間有上限 |
| R110 | 保持 | ckeys 不新增失敗路徑 |

## 13a. 安全

- **資產**：節點能不能開機與提供服務（可用性）；鄰居的名稱與 GPS（資料）。不碰金鑰與秘密（secret）。
- **攻擊面**：沒有新的輸入；既有輸入（alfred，B12）落地的位置換成有上限的專屬 tmpfs。
- **特權**：`batman-omd-db` 以 root 跑（掛載需要）；ckeys、openmanetd 以 root 跑（不變）。非特權程式（B15）不能寫 `/tmp/run`，也讀不到 0700 的掛載點。
- **逐一看行為者**：
  - 遠端攻擊者（mesh 上，要有 mesh 密碼）：最多寫滿 16 MB；之後新鄰居寫不進表、log 環被洗。
  - 本機無特權程式（B15）：不能預放連結、不能寫、不能讀。
  - 被攻破的元件：openmanetd 的設定 API 能改 `dbFile`，最多活到下一次開機；root 全權不在範圍（#423 S-A）。
  - 實體取得卡（B8、F11）：之後不再新增鄰居資料到卡上。
  - 供應鏈：上游版本不變；上游改資料庫檔名或設定鍵名時，只有 T41-4 看得到（guard 只比對名稱）。
  - 我們自己的錯：「修正只在腳本」由 T41-4 抓；「沒掛上卻寫到共用 `/tmp`」在結構上不會發生（`db/` 只在掛上的 tmpfs 裡），T41-9 驗。
- **失敗時**：掛不上 → openmanetd 不起（fail-closed）。理由：掛不上的時候讓它寫共用 `/tmp`，就回到第 2、3 輪的 MAJOR（無上限）；tmpfs 掛載幾乎只會因為記憶體不足失敗，那時 openmanetd 起來也撐不了。代價：位置多播與 v2.1 的 PTT 跟著停，擁有者在 halow-status 看得到。`dbFile` 缺 → 預設 overlay（fail-open，guard／T41-4 紅）。
- **負向測試**：T41-3（今天的 guard 對 openmanetd 的檔 PASS）；T41-4（今天的映像 overlay 有寫入）；T41-9（連結、別的掛載 → 不掛）；`tmp-trust-280`（nobody 寫不了 `/tmp/run`，`daily-validation.sh:2824-2830`）。
- **殘餘 S-41a′**：有 mesh 密碼的成員能把 openmanetd 的表寫滿 16 MB，到重開為止新鄰居寫不進、log 環被洗。修法在上游（老化或上限），本修正把影響限制在這張表。

## 14. 重開與等待

| 情況 | 動作 | 重開嗎、為什麼 | 等多久 | 出處 |
|---|---|---|---|---|
| 升級到有本修正的映像 | 掛載、寫一次 `dbFile` | 不另外重開 | 0 | — |
| 重開後鄰居清單 | 等廣播 | 否 | ≤ 60 s | 上游 `mgmt.go:16` |

## 15. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 閒置時只有 openmanetd 穩定寫 overlay | 45d7 量測（2026-12-17）；`/etc/urandom.seed` 只在開機寫一次 |
| A2 | 只有 `mesh_nodes` | 上游 `schema.sql` |
| A3 | 位址保留一律延後 | `463-address-plan-design-v3.md` §0-5；`batman-addr-defer:54,72-73` |
| A4 | 檔不存在時 openmanetd 自己建；資料夾要先存在 | 上游 `db.go:30-80`（`sql.Open`，不建資料夾） |
| A5 | `dbFile` 可設；`DBFILE` 優先 | 上游 `config.go:15,315-318`；`cmd/root.go:91` |
| A6 | S11 converge → S98 → S99 openmanetd | 45d7 `/etc/rc.d`：`S11batconverge`、`S99openmanetd` |
| A7 | 每次寫槽 overlay 都是新的 | `sysupgrade -n`（#405 T5，2026-12-17） |
| A8 | App 不讀 openmanetd 的節點 API | `app_link.dart:19`；API 只聽回環（#439） |
| A9 | `/tmp/run` root 0755 | 45d7；`280-tmp-trust.md` A1、:398 |
| A10 | ckeys 寫失敗會上鎖 | `converge.go:114-119` |
| A11 | 每列約 62 KB | 45d7 量測：15 列 checkpoint 後 811,008 B（SQLite 讀副本） |
| A12 | alfred 每筆最大約 64 KB、600 s 過期、來源數無上限 | alfred 2025.5 `alfred.h:30,168`；`recv.c`（沒有數量檢查） |
| A13 | 16 MB 夠正常使用 | 正常每列約數百 B；45d7 閒置時 WAL 約 0.75–1.3 MB；SQLite 自動 checkpoint 約 1000 頁（約 4 MB）⚠️ 100 台以上的 mesh 實測待做 |
| A14 | 滿了之後插入失敗照跑 | 上游 `node.go:268-270`（錯誤只記 log）⚠️ T41-8 驗 WAL 在 ENOSPC 時的行為 |

## 16. 測試（追溯表在凍結後另寫）

| 編號 | 測什麼 | 類型 | 負對照 |
|---|---|---|---|
| T41-1 | `omWith` 輸出 `dbFile: /tmp/run/openmanetd/db/openmanetd.db`；已有的 `dbFile`（任何大小寫、block 或 flow）被換掉；其他鍵保留；相同不寫；壞掉的 YAML 也輸出完整的受管理鍵 | Go 單元（ckeys） | main 不輸出 `dbFile` |
| T41-9 | `batman-omd-db` 的掛載函式：連結 → 不掛；已有 tmpfs → 沿用並補建 `db/`；已有別的掛載 → 不掛；正常 → 掛上且 `/proc/mounts` 的選項為 `size=16384k,nr_inodes=16,mode=700,nosuid,nodev,noexec`，`db/` 在 tmpfs 裡；②、③之後中斷 → 共用 `/tmp` 裡沒有 `db/` | 腳本測試（root，CI 的 root 步驟，unshare） | 沒有這支 init → 沒有掛載 |
| T41-3 | guard：先驗 `/overlay` 是 loop 上的 f2fs；有資料庫檔 → FAIL（分開報這次開機有寫／舊殘留）；沒有 → PASS；ssh 失敗、tmpfs 退回、find 出錯 → FAIL | 腳本測試（假 ssh） | main 的 guard 對 openmanetd 的檔 PASS、tmpfs 退回時 PASS |
| T41-4 | 真機：掛載存在且選項正確；`config.yml` 有 `dbFile`；openmanetd 開的是專屬 tmpfs 的檔（`/proc/<pid>/fd`）；先驗 overlay 掛載與 find 正常；uptime > 5 分鐘起 10 分鐘，`find /overlay/upper -newer` 為空、p2 寫入扇區 = 0（扇區 > 0 而清單空 → 翻轉測試歸因）。**進 `daily-validation.sh`，沒回應記 FAIL** | 真機（45d7） | 今天的映像：p2 +360 KiB |
| T41-5 | 真機：kill openmanetd → 沿用掛載與檔；開機前先在掛載點放一個普通檔佔住 → 不掛、openmanetd 停在 respawn 上限 | 真機 | — |
| T41-6 | 真機：OTA 到新映像；rollback → 舊槽原樣 | 真機 | — |
| T41-8 | 真機：在專屬 tmpfs 裡用 `dd` 放一個填充檔到快滿，再用本機 alfred 灌一筆 → openmanetd 照跑、錯誤記 log；`df /tmp`（共用）不變；`MemAvailable` 少不到 16 MB；重開後恢復 | 真機（45d7，eth0 移出橋接） | — |
| T41-7 | **驗收**：50 次隨機斷電（#114 腳本）+ 離線 fsck | 真機，擁有者拔卡 | — |

## 17. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 不改：不新增狀態與轉移 |
| 威脅模型 `255-threat-model.md` | 不改邊界與流；凍結時在 F11 補「不再新增鄰居資料到卡上」，§10 殘餘加 S-41a′，R103 註明符合 |
| 安全架構 `security-architecture.md` | 不改：不碰金鑰、權限或信任根 |
| 儲存架構 `docs/storage-architecture.md` | 改：openmanetd 一段改成「專屬 16 MB tmpfs」；寫入位置契約表加「網路驅動的易變狀態要有上限的專屬 tmpfs」 |
| #264 OTS 記憶體預算 | 凍結時記一筆：openmanetd 資料庫最多 16 MB |

基準文件在本設計凍結時更新；`storage-architecture.md` 與過時的說明文件隨本設計 PR 一起改。

## 18. 過時文件

- `docs/storage-architecture.md`：改成 v4 的說法（專屬 tmpfs、不刪舊檔、S-41a′）。
- `docs/golden-image.md`、`deploy/provisioning/README.md`：已改成 `/tmp/run/openmanetd.db`；v4 再改成 `/tmp/run/openmanetd/db/openmanetd.db`（golden 映像的 `depersonalise.sh` 仍是 `/tmp/run/openmanetd.db`，註明兩者的差別）。
- `docs/design/280-tmp-trust.md:149`：已關閉；v4 補上路徑。
- `scripts/flash-write-guard.sh`：實作 PR 改（T41-3 先寫）。
- `docs/design/255-state-layout.md:56,68`、`gate.sh:19`：由 v2.0-2 改（#255 收尾 T12）。
