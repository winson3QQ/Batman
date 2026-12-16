# #255：節點拒絕裝上另一種的映像（晶片版／檔案版）— 設計 v1（不採用）

> **不採用（擁有者 2026-12-16：記為殘留）**。第 1 輪兩位審查都 REJECT（`255-reviews/image-kind-v1-A.md`、`-B.md`）：sysupgrade 第二階段沒有 `/rom/etc/batman-build`、檢查應在上傳前放進 #405 的簽章 manifest、`tryboot-other` 會開到被拒的槽、12-15 之前的晶片映像沒有這行。量產只有晶片一種，裝錯只在 bench 發生且試用期會退回，所以記為 bench 的已知殘餘（#255）。本文件留作紀錄。

- 需求：winson3QQ/Batman#255 的清單項「節點端拒絕裝錯種類的映像（晶片／檔案；目前只靠 preflight P3 擋）」，來源是 firmware#51 的審查 MINOR。擁有者 2026-12-16：「照做」（#255 第 5 批）。
- 上層：#255（v2.0 成果二）、#75。相關：`255-chip-backend.md` §3.6（後端不符的更新會怎樣）、#405（簽章的 boot.img，成果三，已合併）。
- 一句話：`batman-slot` 在**把另一槽設成試用（arm / apply）**與**退回（rollback）**之前，讀目標槽 rootfs 自己的 `/etc/batman-build`，它的 `BATMAN_PROV_BACKEND` 和正在跑的映像（`/rom/etc/batman-build`）不同就拒絕（rc 13）。做法照 `wbox_gate_target`（同一支腳本已經在讀目標槽的戳記）。

## 1. 為什麼要做、做到哪裡

今天（`255-chip-backend.md` §3.6，✅ 原始碼）裝反時靠試用期擋：
- 晶片版裝到檔案節點：S11 判 `f5 identity`（或 `identity-lost`）→ 永不提交、期限到退回。
- 檔案版（2.0.2 起）裝到晶片節點：helper 沒有金鑰組、不開 socket → `provd-stable` 不寫 → 期限到退回；**擋提交的只有這一道**（provd 停用的節點上 autocommit 只警告）。
- **2.0.2 之前的映像裝到晶片節點：沒有任何機制擋**，靠作業規則（§3.6 第 4 列）。

這些都是「先寫進去、開機試、失敗再退回」：每次多一次重開與一段試用期；最後一列根本沒擋。本設計在寫完、**設成試用之前**就拒絕，三列都擋，而且不重開。

不做：讓映像「轉換種類」的路（檔案節點改成晶片節點）。換種類只能重燒卡（`255-chip-backend.md` §3.6 既有立場）；不加 override。

## 2. Prior art

| 系統 | 怎麼擋裝錯的映像 | 來源 |
|---|---|---|
| RAUC | bundle 的 manifest 有 `compatible=`，安裝前和系統 `system.conf` 的 `compatible` 逐字比對，不同就拒絕；同一硬體的變體用 `variant` | https://rauc.readthedocs.io/en/latest/reference.html#manifest 、https://rauc.readthedocs.io/en/latest/basic.html#compatible |
| SWUpdate | `sw-description` 的 `hardware-compatibility` 清單，和板子的 hwrevision 比對 | https://sbabic.github.io/swupdate/sw-description.html#hardware-compatibility |
| Mender | artifact 帶 `device_type`，客戶端只裝相符的 | https://docs.mender.io/artifact-creation/create-an-artifact |
| OpenWrt sysupgrade | 映像的 metadata `supported_devices` 對 `board_name` | https://openwrt.org/docs/techref/sysupgrade |

共同的模型：**映像自帶一個「相容字串」，安裝端拿自己的值比對，不同就在寫入／啟用前拒絕，不靠開機試。** 本設計照這個模型（RAUC 的 `compatible` 最接近）：相容字串 = 映像 stamp 裡的 `BATMAN_PROV_BACKEND`（`se` 或沒有這行 = 檔案版）。和 RAUC 的差別：值不在 payload 外層的 metadata，而在 rootfs 裡——因為外層 `metadata` 不在 `SHA256SUMS` 裡（✅ 2026-12-16 讀 `2.0.2-wsl.21` 晶片版 payload：`SHA256SUMS` 只列 `root.squashfs` 與 `boot/*`），rootfs 則已逐位元組驗過。

專利：調查中沒有遇到相關專利。這是安裝程式的通用相容性檢查，上面四個開源系統都有。

### 現成平台對照

| 平台／標準 | 提供什麼 | 我們能不能直接用 |
|---|---|---|
| RAUC `compatible`（https://rauc.readthedocs.io/en/latest/basic.html#compatible） | 安裝前逐字比對 | 不換更新框架（我們的是 `batman-slot` + helper，#89、#209、#405）；照它的模型 |
| OpenWrt `supported_devices`（https://openwrt.org/docs/techref/sysupgrade） | sysupgrade 的板子比對 | `batman-slot` 已用 `metadata` 的 `board=` 比 SoC（`batman-slot:615`），但它不在 SHA256SUMS 裡；種類改讀 rootfs |
| 既有 `wbox_gate_target` | 掛上目標槽 squashfs 唯讀、讀 `/etc/batman-build` | 直接沿用同一段做法 |

結論：照 RAUC compatible 的模型，用 `batman-slot` 既有的目標槽戳記讀法實作；不新增欄位、不改 firmware。擁有者決定 2026-12-16：照做（#255 第 5 批，做這一項）；模型與做法由作者依上表定，交審查。

## 3. 擁有權

| 資源 | 唯一的寫者 | 讀者 |
|---|---|---|
| 正在跑的映像的 `/rom/etc/batman-build` | 建置（`stamp-batman-build.sh`，squashfs 唯讀） | `batman-slot`（新：`kind_gate_target`）、`wbox_gate_self`、helper、preflight |
| 目標槽 rootfs 的 `/etc/batman-build` | 建置；寫進槽的是 `batman-slot write/apply`（驗過 SHA256SUMS） | `batman-slot`（`wbox_gate_target`、新：`kind_gate_target`） |
| 暫時掛載點 `/tmp/.rbkind.XXXXXX` | `kind_gate_target`（mktemp -d，0700） | 只有它自己；結束前 umount、rmdir |

沒有新的持久資料、旗標或鎖；鎖用既有的 slot flock（呼叫端已持有）。

## 4. 契約

| 介面 | 寫者 → 讀者 | 何時有效、格式 | 缺／壞時 | 誰能寫 |
|---|---|---|---|---|
| `BATMAN_PROV_BACKEND=` 行（兩份 stamp） | 建置 → `kind_gate_target` | 一行 `BATMAN_PROV_BACKEND=se`，或沒有這行（= 檔案版；2.0.2 之前的映像都沒有） | 檔案讀不到、是 symlink、上一層 `etc` 是 symlink、沒有 `BATMAN_VERSION=` → **拒絕**（fail-closed，同 `wbox_stamp` rc 2）；有這行但值不是 `se` → 當作「其他種類」→ 和 `se` 與「沒有」都不同 → 拒絕 | 只有建置；rootfs 在 arm 前已對 SHA256SUMS 驗過（`BATMAN-VERIFIED`），SHA256SUMS 由簽章的 manifest 綁住（B14） |
| `batman-slot` 的 exit code 13 | `batman-slot` → helper `slotReason`（`node/update.go:56`）→ App | 既有：13 = payload / 讀回 / 名字不對 | 不變：helper 對應 `release.ReasonBad` | — |
| log 行 `st ARM-KIND-GATE …` / `ROLLBACK-KIND-GATE …` | `batman-slot` → `/opt/batdata` 的 OTA 紀錄、harness | `target=A|B running=<se|file> image=<se|file|?> ok=0|1` | — | root |

讀者在另一側的測試：helper 對 rc 13 的處理已有測試（既有 `slotReason`）；App 對 `ReasonBad` 的畫面已有（swupd）。本設計不改 helper 與 App，只新增一個走 rc 13 的原因，所以**沒有新的讀者格式**。App 顯示的是 rc 13 的既有句子；種類寫在節點的 log 行。

## 5. 指令 × 欄位

| 指令 | 讀哪個欄位 | 寫哪個欄位 | 秘密？ | 來自網路？ | 能還原？ |
|---|---|---|---|---|---|
| `batman-slot apply` | 兩份 stamp 的 BACKEND | 不新增（既有：寫目標槽；種類不合時**不 arm**） | 否 | rootfs 來自 App 送來的 payload（已驗） | 不 arm = 沒有改變 |
| `batman-slot arm` | 同上 | 不新增 | 否 | 同上 | 同上 |
| `batman-slot rollback` | 同上 | 不新增 | 否 | 否 | 拒絕 = 沒有改變 |
| `batman-slot write` | 不讀（寫完由 arm 判） | 既有 | 否 | 是 | 既有 |

## 6. 功能 × 功能

| A | B | 規則 |
|---|---|---|
| 種類閘門 | wbox 閘門 | 兩個都在 arm／rollback 前；順序：先 wbox、再種類、再 floor（rollback）。任一拒絕就停 |
| 種類閘門 | 版本下限（SL-7 floor） | 獨立；rollback 都要過 |
| 種類閘門 | #405 的 `arm_checks_405`（Pi 4） | 種類閘門在 `arm_checks_405` 之後、`arm_tryboot` 之前 |
| 種類閘門 | `tryboot-other`（SL-7） | 不加：那是退回到「自己以前跑過的另一槽」的一次性試用，兩槽在正常流程下同種類；若不同，該槽本來就是被種類閘門擋不住的舊東西——見 §9 dead end |
| 種類閘門 | 維護模式、上傳窗 | 不相干：閘門在 arm 時，沿用既有鎖 |

## 7. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機／新卡、認領 | 不經過 arm | 同 | — |
| 一般開機（start） | 不經過 | 同 | — |
| 停止（clean stop）／關機 | 不經過 | 同 | — |
| 重開（reboot） | 不經過 | 同 | — |
| OTA 升級（upgrade）同種類 | arm | arm（多一次唯讀掛載，約 <1 s） | T1 |
| OTA 升級另一種類 | 寫入、試用、失敗退回（或沒擋） | 寫入後 **arm 前拒絕 rc 13**，目標槽留著未 arm 的內容，節點不重開 | T2、T3、T6（真機） |
| rollback（退回）到另一種類的槽 | 允許 | 拒絕 | T4 |
| 降版（downgrade）到 2.0.2 之前的檔案版映像 | 晶片節點：沒擋 | 晶片節點：拒絕；檔案節點：不受種類閘門影響（仍受 floor） | T3 |
| 當機（crash）／kill 在閘門中途 | — | 留下唯讀掛載與暫存目錄：見 §12 | T5 |
| 斷電（power）在閘門中途 | — | 只有讀，沒有寫：重開後掛載與 /tmp 都沒了；目標槽未 arm | — |
| 依賴（dependency）重啟：helper respawn、procd | helper 重送 arm 時重判 | 同 | — |
| 每個平台（platform）：Pi 4 | `arm_checks_405` 路 | 加在 arm_tryboot 前 | T1–T4 |
| 每個平台：Pi 3 | 舊 arm 路 | 加在 arm_tryboot 前 | T1–T4（offline，兩條路都測） |

## 8. 節點狀態圖對照（`v20/state-layout/lifecycle-states.md`）

對照的是唯一的節點狀態圖 `lifecycle-states.md`（§2 的主狀態與試用槽）。


| 狀態 | 本設計做什麼 | 擁有者看到 |
|---|---|---|
| F1 未認領 | 未認領的節點今天能不能經 App 更新：⚠️ 由 helper 的更新動詞決定（要 owner-op，F1 沒有擁有者 → 不會走到）；root 的 sysupgrade 會走到 → 同樣比對 | root 的終端機看到 rc 13 的原因 |
| F3 已認領 | arm 前比對 | App 更新頁顯示 rc 13 的既有句子 |
| F4 網路成員 | 同 F3 | 同 F3 |
| F5 無效（凍結） | 既有：判定非 valid 時 OTA 不開放（維護／ota-gate，rc 19），不會走到閘門 | 不變 |
| F6 恢復原廠中 | 既有：不允許 OTA | 不變 |
| 試用槽（S-slot，OTA trial） | 種類不合的映像**不會進入試用**（被擋在 arm 前） | 「更新失敗」而不是「重開後退回」 |

## 9. 機制狀態機與閉環檢查

這個改動沒有自己的狀態：它是 arm／rollback 前的一次唯讀判斷，不寫任何持久值、不留旗標（掛載與暫存目錄在同一次呼叫內清掉，§12）。節點層級的狀態不增加：試用槽的進入條件多一個「種類相同」。

- 迴圈：無新迴圈。App 重送同一個 payload 會再被拒一次（每次要擁有者按一次，人為上限）。
- dead end：一張卡的兩槽若已是不同種類（只可能是先前手動 sysupgrade 或舊映像），rollback 會被拒；出路 = 重燒卡（同 `255-chip-backend.md` §3.6），擁有者看到 rc 13。

## 10. 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 在這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| 「目標槽已寫入但被種類閘門拒絕」 | helper（更新動詞） | 收到 rc 13 → `ReasonBad`，結束這次更新、不重試 | App：更新失敗（rc 13 的既有句子） | 擁有者換對的檔案再更新；下次 write 覆蓋目標槽 | T6（真機） |
| 同上 | autocommit | 沒有試用，不動作 | — | — | T6 |
| 同上 | App | 顯示更新失敗；不會等重開 | 同上 | 同上 | T6 |
| rollback 被拒 | 呼叫者（root／harness） | rc 13、印原因 | 終端機的原因句 | 重燒卡 | T4 |

## 11. 跨元件對話（階梯圖）

```mermaid
sequenceDiagram
  participant App
  participant provd
  participant helper
  participant slot as batman-slot
  App->>provd: update.apply（owner-op）[B5]
  provd->>helper: ops update.apply [B6]
  helper->>slot: arm <sha> <key8>（exec，同一個信任區：root）
  slot->>slot: arm_checks + kind_gate_target（唯讀掛載目標槽）
  slot-->>helper: rc 0 / rc 13（種類不合：拒絕）
  helper-->>provd: reason 0 / ReasonBad
  provd-->>App: 結果
```

- 限制：helper 等 batman-slot 的上限沿用既有（`node/update.go` 的 slot 呼叫時限，未改）；provd 等 helper 330 s（`provd/server.go:24` `HelperWait`）。閘門本身只多一次 squashfs 唯讀掛載。
- 不回（逾時）：既有路徑，App 收「outcome unknown — re-read info」（`provd/session.go:646`），重讀狀態看到沒有試用。
- 拒絕：新路徑就是 rc 13 → ReasonBad；App 看到失敗，節點不重開。
- 中途重開（節點在閘門中斷電或重開）：沒有 arm → 重開後跑原本的槽；App 重讀看到舊版本。
- 惡意的另一邊：helper→batman-slot 是同一個信任區（root），不跨信任邊界；跨邊界的是 App→provd（B5）與 payload 本身（B14）。惡意或被攻破的 App 送「種類不合但簽章有效」的 payload：閘門拒絕；送「戳記被改過」的 rootfs：過不了 SHA256SUMS 驗證（arm 前已驗），到不了閘門。
- 每段結束時：App 以為「更新失敗」，實際是「目標槽有內容但未 arm、節點跑原本的槽」——一致（App 不假設目標槽是空的）。

## 12. 中斷表

只有一個程序：`kind_gate_target`（mktemp → mount -o ro → 讀 → umount → rmdir）。沒有任何寫入持久儲存。

| 中斷在哪之後 | 留下什麼 | 下次怎麼辦 |
|---|---|---|
| mktemp 之後 | 空的 `/tmp/.rbkind.XXXXXX`（tmpfs） | 無害；重開清掉；下次用新名字 |
| mount 之後、umount 之前（被 TERM／INT／HUP 打斷，或 kill） | 目標槽 squashfs 唯讀掛載、暫存目錄 | 唯讀掛載不影響下次 write？**會**：`batman-slot write` 寫目標槽前要確認它沒被掛載（既有 `tboot_elsewhere` 只看 boot FAT）——**下次 write 要先卸掉 `/tmp/.rbkind.*` 的殘留掛載**；同 `wbox_gate_target` 既有的殘留處理一起做（T5） |
| 斷電（power）任何一步 | 什麼都不留（/tmp 與掛載都沒了） | — |
| 子行程、鎖 | 沒有子行程；slot flock 由呼叫端持有，行程結束核心釋放 | — |
| 訊號（signal）在呼叫端 | 呼叫端 `batman-slot` 既有的 EXIT/HUP trap | 同上 |

## 13. 重開與等待

| 情況 | 指令 | 重開？為什麼 | 等多久 |
|---|---|---|---|
| 種類相同 | arm | 既有：試用要重開進新槽 | 既有：約 100 s 回來（真機實測，`docs/design/255-batch3-results.md`；47ee App OTA 套用到回來 t=106 s） |
| 種類不同 | arm | **不重開**：在 arm 前拒絕 | 0 s（多一次唯讀掛載，預估 <1 s；T6 真機實測） |
| rollback 種類不同 | rollback | 不重開 | 0 s |

## 14. 假設與證據

- 目標槽 rootfs 是 squashfs、可唯讀掛載：✅ `wbox_gate_target`（`feed/batman-provision/files/usr/sbin/batman-slot` 第 1321–1333 行）已這樣做；helper 對 rc 13 的對應在 `feed/batman-prov/src/node/update.go:56`。
- arm 前 rootfs 已對 SHA256SUMS 驗過：✅ `batman-slot:813-815`（Pi 3 路 `BATMAN-VERIFIED`）、`arm_checks_405`（`batman-slot:1140-1141`）。
- 晶片版 stamp 帶 `BATMAN_PROV_BACKEND=se`、檔案版沒有這行：✅ firmware#52 的 `check-chip-backend.sh` 在 `2.0.2-wsl.21` 兩種 rootfs 上實測；建置的 gate 保證「helper 帶晶片後端 ⇔ stamp 寫 se」。
- 2.0.2 之前的映像都沒有這行：✅ 這個 stamp 鍵從 firmware#51（2026-12-15）才有。
- 外層 `metadata` 不在 SHA256SUMS 裡：✅ 2026-12-16 讀實際 payload（§2）。

## 15. 安全

- 資產：節點的身分（晶片或檔案金鑰）不被裝反的映像弄成「不服務」或回到軟體身分；節點的可用性（不為裝錯的映像重開、試用）。
- 行為者：
  - 遠端攻擊者：碰不到 `batman-slot`；能做的只有經 App 送 payload（要 owner-op，B5），結果見 STRIDE。
  - 本機無特權行程：不能執行 `batman-slot`（root）；掛載點 mktemp -d 0700，無法預先放 symlink。
  - 被攻破的元件（provd、App）：能要求更新，但 payload 要過發行簽章（R115：開始安裝已簽章映像的權限不超過簽章者授權的範圍）；種類不合 → 被拒，結果比今天輕（不重開）。
  - 實體取得卡片的人：能直接改兩槽的內容（B8，既有殘留）；本設計不防、也不更糟。
  - 供應鏈（建置出錯，stamp 與 helper 不一致）：firmware#52 的建置閘門擋；節點端再擋一次。
  - 我們自己的錯（把晶片版送到檔案節點）：這正是本設計擋的主要情況。
- 特權：以 root 執行（batman-slot 本來就是 root，要掛載與寫槽）；無特權或被攻破的 peer 最多讓它拒絕一次更新。
- 攻擊面：沒有新的輸入；讀的是已驗過的 rootfs 與唯讀的 `/rom`。目標 stamp 的路徑檢查照 `wbox_stamp`（不跟 symlink，含上一層 `etc`）。
- 權限：root（batman-slot 本來就是 root）；掛載點 mktemp -d 0700，在 `/tmp` 不可被預測。
- 秘密：無。
- 失敗方向：讀不到 → 拒絕（fail-closed）。
- 負向測試：T2、T3（種類不合 → 拒絕）、T5（壞的 stamp → 拒絕）、真機 T6。

### DFD

觸及的邊界：B14（payload 的完整性，閘門依賴它）、B5／B6（拒絕的結果經 helper、provd 回 App，既有路徑）。觸及的流程：F14（更新組織的節點軟體）。新元素：`kind_gate_target`（在 `batman-slot` 內，root）。

### STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| F14 / B14：payload 的 rootfs stamp | 不適用：stamp 不代表身分 | 改 stamp 讓種類「看起來相同」：過不了 SHA256SUMS（簽章綁住） | log 行記下兩邊的種類 | 無秘密 | 持有有效簽章的人可送種類不合的 payload 讓更新失敗：結果 = 不更新、不重開（比今天的試用重開更輕） | 不適用 |
| 新元素 `kind_gate_target` | 不適用 | 掛載點被預測或預先放 symlink：mktemp -d 0700 | 同上 | 無 | 殘留掛載擋住下次 write：T5 | 讀到 live 系統檔：路徑檢查拒 symlink |
| B5／B6 回傳 | 不變 | 不變 | 不變 | 不變 | 不變 | 不變 |

## 16. 測試（先寫，負對照在現在的 main 上）

| # | 測什麼 | 怎麼測 | 負對照 |
|---|---|---|---|
| T1 | 同種類（file→file、se→se）→ 放行並記 `ok=1` | offline：抽出 `kind_gate_target` 跑在 fixture（照 `tests/prov-p1/wbox-gate.sh`） | — |
| T2 | 種類不合（file 節點、se 映像；se 節點、file 映像）→ rc 13、不 arm | offline，同上；另驗 `cmd_arm`、`cmd_apply` 裡它在 `arm_tryboot` 之前 | main：沒有這個函式 → FAIL |
| T3 | 晶片節點裝「沒有 BACKEND 行」的映像（2.0.2 之前）→ 拒絕；檔案節點 → 放行 | offline | 同上 |
| T4 | rollback 到不同種類的槽 → 拒絕；順序 wbox → kind → floor | offline | 同上 |
| T5 | 壞的 stamp（缺檔、symlink、`etc` symlink、沒有 VERSION、值不是 se）→ 拒絕；掛載失敗 → 拒絕；呼叫後不留 `/tmp/.rbkind.*` | offline | — |
| T6 | 真機：把 `2.0.2-wsl.21` 晶片版 payload 經 root 的更新路徑送到 47ee（檔案節點）→ arm 被拒 rc 13、不重開（boot id 不變）、仍跑原槽；再送檔案版 → 照常 | 47ee | 現在的映像：晶片版會被 arm、重開試用、f5 退回 |

T6 要等新的產品映像（這是 `batman-slot` 的改動）：排進下一次建置（v2.0-3 的映像）的驗證。

## 17. 基準文件更新

- 節點狀態圖 `lifecycle-states.md`：加上一句——試用槽的進入條件多「目標映像種類與正在跑的相同」；設計凍結時改。
- 威脅模型 `255-threat-model.md`：新增 F14 殘留欄的一句「種類不合的已簽章 payload：arm 前拒絕」（R115、R77 的旁支：裝得了的映像仍要符合這台節點）；凍結時改。
- 安全架構 `security-architecture.md`：不改——沒有新的金鑰、邊界或保證層級。
- 階梯圖：不改既有的 OTA 階梯，只在 helper→batman-slot 那一步多一個 rc 13 的原因；凍結時在 `255-chip-backend.md` §3.6 的表加「arm 前拒絕」一欄。
