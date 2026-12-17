# #41 v2.0：openmanetd 的資料庫放記憶體（照 OpenWrt 的模型）— 設計 v1

- 需求：winson3QQ/Batman#41（唯讀 rootfs；v2.0 的範圍見 #75：寫入稽核、易變狀態放 tmpfs、斷電驗證）。上層 #73、#74。
- 狀態：v1，送審查。
- 範圍：rootfs overlay 上唯一的穩定寫入者（openmanetd 的 SQLite）改放 tmpfs；寫入稽核變成回歸測試；斷電驗證的驗收條件。
- 不在範圍：overlay 平常唯讀與 `config commit`（#115，v2.3）；collectd（#14，已在 tmpfs）；低電量有序關機（#239）；上游 openmanetd 原始碼。

## 0. 摘要

1. **事實**（2026-12-17，第三台 Pi 4 45d7，映像 `2.0.2-wsl.22+2ff8e3d.fwf2f4248.bench`，只讀量 10 分鐘）：p2（rootfs + overlay）寫了 360 KiB，p1、p5、p6 都是 0；被改的檔只有 `/overlay/upper/etc/openmanetd/openmanetd.db-wal`、`-shm`。約 2.1 MiB/h。
2. **原因**：9 月的修正（#104，`dbFile` 改到 tmpfs）只寫在 `scripts/depersonalise.sh`（舊的備卡腳本），沒有進映像建置；v2.0 映像用 openmanetd 的預設路徑 `/etc/openmanetd/openmanetd.db`（`config.go:15`）。
3. **做法**：Batman 開機時本來就由 `ckeys` 管理 `config.yml` 的幾個頂層鍵（`files.go:43-55`）。多管一個鍵 `dbFile: /tmp/run/openmanetd.db`，並在同一步刪掉 overlay 上的舊資料庫檔。不新增機制。
4. **為什麼可以放記憶體**：資料庫只有 `mesh_nodes` 一張表（鄰居的 MAC、名稱、IP、GPS、DHCP 範圍，`schema.sql`），鄰居每 60 秒經 alfred 重送（`mgmt.go:16`）；唯一會拿它做決定的「位址保留」在 #463 之後永遠不跑（`463-address-plan-design-v3.md` §0-5，`batman-addr-defer:72-73`）。
5. **回歸**：`scripts/flash-write-guard.sh` 拿掉 openmanetd 的允許例外；新增「overlay 10 分鐘寫入 = 0」的真機測試。
6. **驗收**：同一組 50 次斷電（#114 的腳本）在新映像上再跑一次，**加上離線 fsck**（擁有者拔卡）。

擁有者決定（2026-12-17）：照 OpenWrt 的模型，openmanetd 資料庫放記憶體的 `/tmp/run`；過時的文件一併改。

## 1. 先前技術（Prior art）

| 來源 | 做法 | 我們取用什麼 |
|---|---|---|
| OpenWrt 檔案系統（https://openwrt.org/docs/techref/filesystems） | `/tmp` 是 tmpfs，`/var` 是指向它的連結；執行期狀態不寫 flash | 整個模型：可重建的執行期狀態放 tmpfs |
| OpenWrt dnsmasq 租約（https://forum.openwrt.org/t/is-it-a-good-idea-to-move-leasefile-into-a-non-temp-directory/115760） | 租約檔預設在 `/tmp`，重開後重建；搬到 flash 的代價是磨損 | 「重開後重建」可以接受的判準 |
| OpenWrt procd 監禁的教訓（https://lists.openwrt.org/pipermail/openwrt-devel/2021-October/036765.html） | 放在 `/tmp` 下的子目錄而不是 `/tmp` 本身 | 放 `/tmp/run`（root 專用）而不是 `/tmp` |
| SQLite 原子提交（https://www.sqlite.org/atomiccommit.html） | 斷電不壞要靠 fsync 與磁區寫入假設 | 放 tmpfs 就沒有「寫一半」；代價是整份消失 |
| systemd volatile（https://www.freedesktop.org/software/systemd/man/259/systemd-volatile-root.html） | `systemd.volatile=state`：狀態放 tmpfs、系統不變 | 同一個方向；我們只做一個服務 |

專利：搜尋時沒有遇到任何專利。這裡用的是 tmpfs、設定檔路徑這類長期公開的通用做法。

## 2. 現成平台對照

| 平台／標準 | 提供什麼 | 涵蓋而我們沒有的 | 出處 |
|---|---|---|---|
| OpenWrt 本身 | `/var`→`/tmp` tmpfs；服務的執行期檔案一律在 RAM | overlay 整體唯讀（`extroot`、`overlay` 的唯讀掛載）——我們放到 #115 | https://openwrt.org/docs/techref/filesystems |
| systemd volatile | 開機把狀態目錄換成 tmpfs | 整個 `/var` 的換置與工廠重置 | https://www.freedesktop.org/software/systemd/man/259/systemd-volatile-root.html |

結論：**採用 OpenWrt 的模型**（照它的做法，不另做機制）：只把這一個服務的資料庫路徑設到 tmpfs 的子目錄。整體唯讀屬於 #115。
擁有者決定 2026-12-17：照 OpenWrt 的模型，openmanetd 資料庫放記憶體的 `/tmp/run`。

## 3. 後續工作與這次修正的關係

| 之後的工作 | 碰到同一塊嗎 | 這次的修正 |
|---|---|---|
| #115 overlay 平常唯讀（v2.3） | 是：唯讀之後 openmanetd 寫不了 overlay | 保留；是 #115 的前提 |
| #401／#402 LKG、分級自救（v2.5） | 寫入位置契約 | 不影響；它們的寫入照契約放 p5（`255-state-layout.md`） |
| #14 collectd | 否（已在 `/tmp/rrd`，#41 本文 2026-11-30） | 不影響 |
| 上游 openmanetd 把易變資料分開 | 是 | 本修正不依賴；上游改了也不衝突 |

## 4. 擁有權

| 資源 | 唯一的寫入者 | 只讀者 |
|---|---|---|
| `/etc/openmanetd/config.yml` 的 `dbFile` 鍵 | `ckeys.Apply`（batconverge，S11，root） | openmanetd（S99） |
| `config.yml` 其他非受管理的鍵 | 不變（rom 預設，openmanetd 自己的精靈已關） | openmanetd |
| overlay 上的舊 `openmanetd.db{,-wal,-shm}` | `ckeys.Apply`（只刪） | 無（新映像的 openmanetd 不再開它） |
| `/tmp/run/openmanetd.db{,-wal,-shm}` | openmanetd | openmanetd 自己的 API（127.0.0.1:8087，#439） |
| `scripts/flash-write-guard.sh` 的判定 | 測試台腳本 | 擁有者、每日驗證 |

**發現（不屬於本修正，給審查看）**：openmanetd 的 `AddressReservationWorker` 會在衝突時自己改節點 IP 並重開（`address_reservation.go:36-176`），和 Batman 的位址（R，`carry.go:132`）是同一個資源的第二個寫入者。#463 已讓它永遠不跑（`batman-addr-defer` 對 `ours`／`reserved` 一律 defer）；本修正之後，即使它被誤開，表在開機後是空的，判斷「衝突」要等鄰居資料回來。這不改變 #463 的結論。

## 5. 契約

| 介面 | 誰寫 / 誰讀 | 何時有效、格式 | 缺、過時、壞掉 | 誰能寫（信任邊界） | 另一端的讀者與它的測試 |
|---|---|---|---|---|---|
| `config.yml` 的 `dbFile: /tmp/run/openmanetd.db` | ckeys 寫；openmanetd 讀（viper，鍵名不分大小寫） | 每次開機 S11 之後；YAML 頂層鍵 | 缺 → openmanetd 用預設 `/etc/openmanetd/openmanetd.db`（回到今天的行為，fail-open：服務照跑，guard 會紅） | root（檔案 0600，converge 強制） | openmanetd：T41-4（真機，檔案在 `/tmp/run`）；ckeys 單元：T41-1 |
| `/tmp/run/openmanetd.db` | openmanetd 寫讀 | openmanetd 執行期間 | 不存在 → `sql.Open` 建立，`CREATE TABLE IF NOT EXISTS`（`db.go:30-80`）；壞掉 → 重開後就沒了 | root（`/tmp/run` root 0755，`280-tmp-trust.md:398` 允許清單） | openmanetd 自己；T41-4 |
| overlay 舊資料庫檔的刪除 | ckeys | 只在 `config.yml` 寫好之後 | 不存在 → 什麼都不做；刪一半 → 下次開機再刪 | root | flash-write-guard：T41-3 |
| guard 的結果 | flash-write-guard 寫；擁有者／每日驗證讀 | 每次執行 | ssh 失敗 → exit 2（不是 PASS）；找到任何資料庫檔 → FAIL | 測試台 | T41-3（假 ssh） |

既有讀者的變化：`254-p1-impl.md` 的槽位比對允許清單（`openmanetd.db*` 的內容差異）之後永遠比不到這些檔，保留無害；`255-owner-reset.md` A11（overlay 裡 openmanetd 資料庫內容沒讀過）之後不存在這份檔。

## 6. 指令 × 欄位

| 指令（誰觸發） | 寫的欄位 | 秘密？ | 來自網路？ | 能回復？ |
|---|---|---|---|---|
| 開機 converge（無人觸發） | `config.yml` 的 `dbFile`；刪舊資料庫檔 | 否 | 否（rom 常數） | 降版仍保留這個鍵（§8） |
| openmanetd 收到鄰居資料（alfred，B12） | `/tmp/run` 的 `mesh_nodes` | 否（但含鄰居 GPS） | 是 | 重開即清空 |

## 6a. 功能 × 功能

| 規則 A | 規則 B | 交互 | 結果 |
|---|---|---|---|
| OTA 試用（S-slot） | 本修正 | 試用槽的 overlay 是新的；converge 在試用槽一樣寫 `dbFile` | 不影響提交；試用失敗退回舊槽 → 舊槽的 overlay 與 `config.yml` 原樣 |
| 無線電靜默（S-emcon） | 本修正 | 靜默時 alfred 收不到鄰居 → 表空著 | 沒有讀者依它做決定（#463） |
| 恢復原廠（F6） | 本修正 | overlay 不再有鄰居資料 | 少一份要清的資料（`255-owner-reset.md` A11） |
| `/tmp` 的 `protected_regular=2`（#280 D5） | `/tmp/run` 不是全域可寫目錄 | 不受影響 | — |

## 7. 機制狀態機與閉環檢查

存的值：`config.yml` 的 `dbFile`（overlay，持久）；overlay 上舊資料庫檔是否存在（持久）；`/tmp/run/openmanetd.db`（易失，斷電與重開都消失；警告：不是暖開機保留）。

狀態以「這三個值」定義；圖：`docs/design/41-states.mmd`（黑色＝今天，藍色＝本修正）。初始狀態：OFF（節點未上電，tmpfs 不存在）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| OFF | [上電] / 開機 | BOOT |
| BOOT | [batconverge S11，舊映像] / 不管理 `dbFile` | T0（今天：寫在 overlay） |
| BOOT | [batconverge S11，新映像] / put(`dbFile`)，相同不寫；之後刪舊檔 | N1 |
| N1 | [判定不是 F5，openmanetd S99 啟動] / 建 `/tmp/run/openmanetd.db` | N2 |
| N1 | [判定 F5] / openmanetd 不啟動 | N1F5 |
| N2 | [openmanetd 當機] / procd respawn，重開同一個 RAM 檔 | N2 |
| N2、N1F5、T0 | [斷電、重開、sysupgrade] / RAM 消失 | OFF |
| N2 | [降版到沒有本修正的映像] / 舊 ckeys 保留非受管理的 `dbFile`（`omWith`，`files.go:171-195`） | D1（仍在 `/tmp/run`） |

迴圈檢查：

| 迴圈 | 什麼讓它停 | 上限 |
|---|---|---|
| N2 → N2（openmanetd 當機重生） | procd respawn 參數 3600/5/5（openmanetd.init） | 5 次後停；與今天相同，不因本修正變多 |
| OFF → BOOT → N1 → N2 → OFF（每次開機） | 人或電源；本修正每次開機最多寫 `config.yml` 一次，而且內容相同就不寫 | 首次開機寫一次，之後 0 次 |

沒有新的死路：N1F5 是既有的 F5（出路見 lifecycle-states.md §3）。

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| install / 第一次開機（新卡、認領前） | 資料庫在 overlay | converge 寫 `dbFile`，資料庫在 `/tmp/run` | T41-4 |
| start（一般開機） | 每 15 s 寫 overlay | overlay 0 寫入 | T41-4 |
| clean stop（關機、`reboot`） | WAL 留在 overlay | RAM 消失，無殘留 | T41-4 |
| restart（重開） | 鄰居資料保留 | 鄰居資料 60 s 內重建 | T41-4 |
| upgrade（OTA 到新映像）與 rollback | 新槽 overlay 是新的 | 新槽第一次開機寫 `dbFile`；rollback 回舊槽 → 舊槽原樣（T0） | T41-6 |
| downgrade（降版到沒有本修正的映像） | — | 舊 ckeys 不管理 `dbFile` 但保留它 → 仍在 `/tmp/run`；舊 guard 仍有例外 | T41-6 |
| crash / crash loop（openmanetd 當機） | 重開 overlay 上的檔 | 重開 RAM 上的檔；procd 上限不變 | T41-5（kill 一次） |
| 斷電（power loss） | overlay 上的 WAL 可能寫一半 | 沒有東西在寫 overlay | T41-7（50 次 + 離線 fsck） |
| 網路斷（mesh 斷） | 表保留舊鄰居 | 表在重開後是空的，直到鄰居回來 | 不需另測：沒有讀者依它做決定（#463） |
| 依賴重啟（alfred、batconverge、procd） | — | alfred 重啟 → 鄰居資料晚到；batconverge 只在開機跑 | T41-4 |
| 依賴活著但不服務（alfred 不回、`/tmp/run` 不可寫） | — | 表空著；`/tmp/run` 不可寫 → openmanetd 起不來 → respawn 上限後停（今天在 overlay 寫滿時也一樣） | T41-5 的負對照：真機把 `/tmp/run` 改成不可寫，看 respawn |
| 平台（platform）：Pi 4 bcm2711 | 同上 | 同上 | T41-4 |
| 平台：Pi 3A+ bcm2710 | — | 不再量產支援（擁有者 2026-12-12），共用同一份 feed，行為相同 | 不排真機（擁有者決定） |

## 9. 節點狀態圖對照

對照 `lifecycle-states.md`（v20/state-layout，唯一現行版）§2 主狀態與 §4 旁支：

| 狀態 | 本修正做什麼 | 擁有者看到什麼／能做什麼 |
|---|---|---|
| F1 未認領 | converge 照寫 `dbFile`；openmanetd 起（255-state-layout：F1 起），資料庫在 RAM | 不變 |
| F3 已認領 | 同上 | 不變 |
| F4 網路成員 | 同上；鄰居資料重開後 60 s 內回來 | 不變 |
| F5 無效 | converge 照寫；openmanetd 不起 | 不變 |
| F6 恢復原廠中 | overlay 不再有鄰居資料；恢復時少一份要清 | 不變 |
| S-slot 試用槽 | 試用槽第一次開機寫 `dbFile`；不影響 autocommit | 不變 |

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間它做什麼 | 擁有者看到什麼 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| N2，重開後鄰居資料還沒回來（≤ 60 s） | openmanetd 的 API（127.0.0.1:8087） | 節點清單少了鄰居 | App 不讀這個 API（App 的清單來自 Batman，`app_link.dart` 的 `listNodes`），所以看不到差別 | 鄰居下一次廣播 | T41-4 |
| N1F5 | openmanetd | 不起 | 既有的 F5 畫面 | 既有出路 | 既有 |
| `/tmp/run` 不可寫（假設的故障） | openmanetd | 起不來，respawn 到上限 | halow-status 的既有服務檢查 | 重開 | T41-5 |
| N2 | flash-write-guard | 找不到資料庫檔 → PASS | 每日驗證綠 | — | T41-3 |

## 11. 中斷表

程序 P1（converge 的這一步）：①put `config.yml`（暫存 → fsync → rename）②刪 `openmanetd.db`、`-wal`、`-shm`。

| 做完哪一步 | 被中斷（斷電；或 TERM、INT、HUP、PIPE 結束 converge）留下什麼 | 下次開機做什麼 |
|---|---|---|
| ① 之前 | 舊的 `config.yml`；可能有 ckeys 的暫存檔 `.tmp-*`（`files.go:80-115` 的 CreateTemp） | 照既有規則重寫；暫存檔由既有清理處理 |
| ① 之後、② 之前 | 新的 `config.yml`；舊資料庫檔還在 | 再刪一次（ENOENT 視為完成） |
| ② 刪了一部分 | 部分舊檔 | 再刪其餘 |

沒有掛載、鎖或子程序（ckeys 不起子程序，刪檔不需鎖）。openmanetd 在 S99 才起，P1 執行時它不在，所以不會刪到正在開的檔。

## 12. 跨元件對話（階梯圖）

圖：`docs/design/41-ladders.mmd`。

| 對話 | 線上的限制（出處） | 沒回應 | 拒絕 | 中途重啟 | 敵對的另一端（邊界） | 結束時各自相信什麼 vs 事實 |
|---|---|---|---|---|---|---|
| L41-1 converge → config.yml → openmanetd → /tmp/run | procd respawn 3600/5/5（openmanetd.init）；`busy_timeout=5000`（`dsn_default.go`） | 不適用（檔案） | `/tmp/run` 不可寫 → openmanetd 退出、respawn | openmanetd 重生 → 重開同一個 RAM 檔 | 節點內同一信任區（root）；B15 的其他本機程式無法寫 `/tmp/run`（root 0755） | 兩邊都認為路徑是 `/tmp/run`；一致 |
| L41-2 鄰居 → openmanetd（B12） | 鄰居資料每 60 s（`mgmt.go:16`）；mesh 鄰居 15 s（`mgmt.go:26`） | 表空著，沒有讀者依它決定 | 不適用 | 鄰居重開 → 下一次廣播補上 | B12：偽造的鄰居資料只留在 RAM，重開即消失（今天留在卡上） | openmanetd 相信的鄰居清單可能過時 ≤ 60 s；與今天相同 |
| L41-3 guard → 節點（測試台 ssh） | ssh 逾時 15 s（`flash-write-guard.sh` 的 `timeout 15`） | exit 2（FAIL） | 找到檔 → FAIL | 節點重開 → ssh 失敗 → exit 2 | 測試台內；不涉及產品 | guard 的判定等於 overlay 上的事實 |

每張階梯的結束檢查（以為 vs 實際）：L41-1 結束時 converge 以為 `dbFile` 已是 `/tmp/run`，openmanetd 實際開的也是 `/tmp/run`（T41-4 讀 `/proc/<pid>/fd` 驗）；L41-2 結束時 openmanetd 以為的鄰居清單，實際上可能落後 ≤ 60 s，與今天相同；L41-3 結束時 guard 的判定等於 overlay 上實際的檔案集合。
敵對或被攻破的另一端（惡意但格式正確的訊息）：L41-2 的鄰居送偽造的節點資料——openmanetd 照收（今天也照收，沒有驗證），本修正只讓它不再留在卡上；沒有讀者依它做位址決定（#463）。L41-1 在同一個 root 信任區內，被攻破的 root 本來就能改任何檔，不在本設計的防護範圍（#423 S-A 界線）。

## 13. DFD、STRIDE

邊界與流（`255-threat-model.md` §2、§5.6）：B8（拿到卡的人）、B11（手機 AP 與節點 LAN）、B12（節點之間）、B15（節點上的其他本機程式）；流 F11（恢復原廠與轉賣）、F14（更新）。不新增邊界與流。

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B12 鄰居資料 → `/tmp/run` | 偽造鄰居：不變，但只活到重開 | 同左 | 不適用 | 不變 | 大量鄰居塞滿 RAM：表以 MAC 為主鍵，數量受 mesh 規模限制；tmpfs 預設上限為 RAM 一半 | 不適用 |
| B8／F11 拿到卡 | 不適用 | 不適用 | 不適用 | **改善**：鄰居的 GPS 與名稱不再留在卡上 | 不適用 | 不適用 |
| B15 本機程式 → `/tmp/run` | 不能寫（root 0755） | 同左 | 不適用 | 讀：`/tmp/run` 可列目錄，資料庫檔 0644（openmanetd 建立時的 umask）—— 鄰居資料本來就在 mesh 上公開 | 不適用 | 不適用 |
| ckeys 寫 `config.yml` | 既有：拒絕連結 | 既有 | 既有 | 不適用 | 寫不進去 → 既有的上鎖規則 | 不適用 |


## 13a. 安全

- **資產**：節點能不能開機（可用性）；鄰居的名稱與 GPS（資料）。不碰金鑰與秘密（secret）：`config.yml` 裡的存取鍵照舊由 ckeys 管，本修正只多一個非秘密的路徑鍵。
- **攻擊面**：沒有新的輸入。改變的只有既有輸入（alfred 鄰居資料，B12）落地的位置：從卡上改到 RAM。
- **特權**：ckeys 以 root 跑（它本來就寫 0600 的 `config.yml`）；openmanetd 以 root 跑（不變）。非特權的本機程式（B15）不能寫 `/tmp/run`（root 0755），所以不能預先放連結或檔案搶在 openmanetd 之前（#280 的同一條理由）。
- **逐一看行為者**：
  - 遠端攻擊者（經 mesh，B12）：能送偽造的鄰居資料，與今天相同；差別是重開即消失。
  - 本機無特權程式（B15）：不能寫 `/tmp/run`、不能寫 `config.yml`。
  - 被攻破的元件（root 程式）：本來就能做任何事，不在防護範圍（#423 S-A）。
  - 實體取得卡（B8，F11）：卡上少了鄰居的 GPS 與名稱——**改善**；對應需求 R66（恢復原廠要清掉軟體能清的資料）與 R12（單一節點不持有影響他人的東西）。
  - 供應鏈：openmanetd 是上游套件，版本不變；本修正只改設定。
  - 我們自己的錯：再發生「修正只在腳本、沒進映像」——由 T41-3（guard 不再有例外）與 T41-4（真機 overlay 寫入 = 0）抓。
- **失敗時（fail-open 的理由）**：`dbFile` 缺或讀不到 → openmanetd 用預設路徑照跑（fail-open），因為它管 mesh 的觀測與 API，停掉它比寫卡更糟；guard 會紅讓人看見。`/tmp/run` 不可寫 → openmanetd 起不來（fail-closed，與今天 overlay 寫滿時相同）。
- **負向測試**：T41-3 的負對照（今天的 guard 對 openmanetd 的檔 PASS，改後 FAIL）；T41-5 把 `/tmp/run` 改成不可寫，看 openmanetd 停在 respawn 上限而不是改寫到別處。

## 14. 重開與等待

| 情況 | 動作 | 重開嗎、為什麼 | 等多久 | 出處 |
|---|---|---|---|---|
| 升級到有本修正的映像 | converge 寫一次 `dbFile` | 不另外重開（升級本來就重開） | 0 | — |
| 重開後鄰居清單 | 等鄰居廣播 | 否 | ≤ 60 s | `mgmt.go:16` |

## 15. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 只有 openmanetd 穩定寫 overlay | 45d7 量測 10 分鐘：p2 +360 KiB，只有 `openmanetd.db-wal`、`-shm` 被改（2026-12-17，指令與輸出見 #41 留言） |
| A2 | 資料庫只有 `mesh_nodes` | openmanetd 1.3.10 `internal/database/schema.sql` |
| A3 | 位址保留永遠不跑 | `463-address-plan-design-v3.md` §0-5；`feed/batman-provision/files/usr/libexec/batman-addr-defer:54,72-73` |
| A4 | 檔不存在時 openmanetd 自己建 | `internal/database/db.go:30-80`（`sql.Open` + `CREATE TABLE IF NOT EXISTS`） |
| A5 | `dbFile` 鍵可設 | `internal/config/config.go:15,315-318` |
| A6 | converge 在 openmanetd 之前 | 45d7 `/etc/rc.d`：`S11batconverge`、`S99openmanetd` |
| A7 | 降版時舊 ckeys 保留 `dbFile` | `ckeys/files.go:171-195`（`omWith` 只換 `omKeys` 列出的鍵） |
| A8 | App 不讀 openmanetd 的節點 API | `app/lib/src/nodelink/app_link.dart:19`（清單來自 Batman 的 `listNodes`）；API 只聽回環（#439，`files.go:43-52`） |
| A9 | `/tmp/run` 存在且 root 專用 | 45d7：`drwxr-xr-x root /tmp/run`；`280-tmp-trust.md:398` |

## 16. 測試（追溯表在凍結後另寫；這裡先列）

| 編號 | 測什麼 | 類型 | 負對照（今天的程式要紅） |
|---|---|---|---|
| T41-1 | `omWith` 輸出含 `dbFile: /tmp/run/openmanetd.db`；已有的 `dbFile`（任何大小寫）被換掉；其他鍵保留；相同內容不寫 | Go 單元（ckeys） | main 的 `omWith` 不輸出 `dbFile` |
| T41-2 | 舊資料庫檔存在 → 刪；不存在 → 無錯；是連結 → 只刪連結 | Go 單元（ckeys，t.TempDir） | main 不刪 |
| T41-3 | guard：overlay 有任何資料庫檔 → FAIL；沒有 → PASS；ssh 失敗 → exit 2 | 腳本測試（假 ssh） | main 的 guard 對 openmanetd 的檔 PASS |
| T41-4 | 真機：開機後 `config.yml` 有 `dbFile`；`/tmp/run/openmanetd.db` 存在；overlay 舊檔不在；p2 10 分鐘寫入 = 0 | 真機（45d7） | 今天：p2 +360 KiB／10 分鐘 |
| T41-5 | 真機：kill openmanetd → respawn 後用同一個 RAM 檔；`/tmp/run` 不可寫 → respawn 後停在上限 | 真機 | — |
| T41-6 | 真機：OTA 到新映像（寫 `dbFile`）；rollback 回舊槽 → 舊槽原樣 | 真機 | — |
| T41-7 | 50 次隨機斷電（#114 腳本）+ 離線 fsck（e2fsck／fsck.f2fs） | 真機，擁有者拔卡 | 今天的映像：基準 50/50（overlay 仍在寫） |

## 17. 基準文件更新

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 不改：不新增狀態與轉移；只是 openmanetd 的資料在 F1–F4 改放 RAM |
| 威脅模型 `255-threat-model.md` | 不改邊界與流；B8／F11 的「卡上的資料」少一項（鄰居 GPS），凍結時在 F11 那一列補一句 |
| 安全架構 `security-architecture.md` | 不改：不碰金鑰、權限或信任根 |
| 儲存架構 `docs/storage-architecture.md` | 改：「Known current violator」一段改成「已修：openmanetd 資料庫在 `/tmp/run`（#41）」；寫入位置契約表裡「address reservations」移出 must-persist（#463 之後不存在） |
| 階梯圖 | 不改既有檔；本設計的 `41-ladders.mmd` 凍結時併入 |

基準文件在本設計凍結時更新（`storage-architecture.md` 與過時的說明文件已隨本設計 PR 一起改，見 §18）。

## 18. 過時文件（隨本設計一起改）

- `docs/storage-architecture.md`：見 §17。
- `docs/golden-image.md`、`deploy/provisioning/README.md`：`/tmp/openmanetd.db` → `/tmp/run/openmanetd.db`，並說明 v2.0 映像由 ckeys 設定。
- `scripts/flash-write-guard.sh`：拿掉允許例外——這是程式，跟實作 PR 一起改（T41-3 先寫）。
- `docs/design/255-state-layout.md:56` 的「openmanetd 起（位址保留）」：#463 之後位址保留不跑。這是 #255 的文件，由 #255 那條線改（已通知）。
