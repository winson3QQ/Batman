# #41 停止紀錄：第三輪之後仍有 design MAJOR（2026-12-17）

依擁有者全域規則「Stop rule」：同一個設計在第三輪審查後仍有 design MAJOR，不再改版；寫出各輪發現的共同點，重做先前研究，把結構帶回擁有者。

## 1. 三輪的結果

| 輪 | 審查者 | 結論 | design MAJOR |
|---|---|---|---|
| 1（v1） | A | APPROVE-WITH-CHANGES | 刪 overlay 舊資料庫檔掛在「失敗就上鎖」的路徑上 → v2 拿掉（已關） |
| 2（v2） | B | APPROVE-WITH-CHANGES | 「`/tmp` 滿」的依賴元件沒列 → v3 列出，擁有者 2026-12-17 接受 S-41a（做法 A） |
| 3（v3） | C | APPROVE-WITH-CHANGES | 「`/tmp` 滿」其實是**整個 mesh 每台一半 RAM 被占住到重開**：沒有 swap、tmpfs 的頁收不回、alfred `-m` 讓偽造資料同步到每一台；OOM 時 provhelper（換金鑰要用）的分數與其他程式相近，可能被殺 |

查證（45d7 唯讀，2026-12-17）：`MemTotal 7965852 kB`、`SwapTotal 0`、`/tmp` tmpfs `3982924 kB`、`/usr/sbin/alfred -f -i br-ahwlan -m -b bat0`、oom_score：provhelper 667、openmanetd 670、provd 667、dockerd 671。

## 2. 共同點

第 2、3 輪的 MAJOR 是同一件事：**openmanetd 的表收的是 mesh 上的輸入（alfred），沒有長度檢查、沒有老化；放到哪裡，那裡就承受無上限的成長。**
- 放 overlay（今天）：成長吃卡；
- 放共用 `/tmp`（v1–v3）：成長吃每台的 RAM，波及共用 tmpfs 的所有元件，還有 OOM。

v1–v3 照了 OpenWrt「可重建的狀態放 RAM」，但沒照「放進 RAM 的東西要有上限」。擁有者在第 2 輪接受 S-41a 時，拿的比較基準是「今天會讓節點永久 F5」，第 3 輪指出這個基準沒有證據（`put` 內容相同不寫，`files.go:85-87`），而新代價（RAM、全 mesh、OOM）當時不知道。

## 3. 重做先前研究：從網路收進來的狀態放 RAM 時，怎麼設上限

| 來源 | 做法 |
|---|---|
| Linux tmpfs（https://docs.kernel.org/filesystems/tmpfs.html） | 每個 tmpfs 掛載可設 `size=`；不設時上限是 RAM 的一半；文件警告開太大時 OOM 可能釋放不了記憶體 |
| OpenWrt `/tmp`（https://forum.openwrt.org/t/adguard-home-writes-too-much-data-onto-flash-partition/153141/8） | `/tmp` 是不指定大小的 tmpfs（RAM 一半）；要限制單一服務只能另外掛 |
| dnsmasq `dhcp-lease-max`（https://openwrt.org/docs/guide-user/base-system/dhcp、https://lists.thekelleys.org.uk/pipermail/dnsmasq-discuss/2023q2/017110.html） | 網路驅動的狀態有數量上限，明說是為了防 DoS |
| 本專案先例：provd 上傳區（`254-p3-impl.md:492`） | 專屬 tmpfs，`size=` 上限、`mode=0700`、`nr_inodes` 上限，由 init 在服務啟動前掛上 |

結論：成熟做法是**放 RAM，而且有上限**。上限可以在三層：容器（專屬 tmpfs 的 `size=`）、資料（表的筆數或老化，上游）、程序（cgroup 記憶體上限；OpenWrt 上未驗證）。
專利：重做時沒有遇到專利。

## 4. 給擁有者選的結構

| 做法 | 擋得住第 3 輪的 MAJOR 嗎 | 代價 | 證據缺口 |
|---|---|---|---|
| **B. 專屬小 tmpfs（建議）**：Batman 在 openmanetd 啟動前掛 `/tmp/run/openmanetd`（`size=16m`、`mode=0700`、root），`dbFile` 指到裡面 | 擋得住：最壞只占 16 MB；滿了 openmanetd 插入失敗只記 log、照跑（上游 `node.go:268-270`），其他元件與 RAM 不受影響 | 多一個掛載點要管（誰掛、掛失敗怎麼辦）；設計回到 v1 的審查範圍再審一輪 | 16 MB 夠不夠：今天 WAL 754 KB（45d7）；SQLite 自動 checkpoint 約 1000 頁（約 4 MB） |
| A'. 重新確認接受 S-41a | 不擋，只記錄 | 先在專用 bench 節點量成長速度、在 OTS 或 2 GB 的節點跑 T41-8；量測會撐滿那台 | 多久撐滿、OOM 實際殺誰（目前都是推論） |
| C. 維持 overlay（不改） | 不適用（#41 不前進） | #41 原本要解的問題（斷電寫一半）不處理 | — |
| D. 請上游加上限／老化 | 根本解 | 時程不在我們手上 | — |

建議：**B，並同時做 D**（向上游開 issue）。B 是本專案已有先例的做法（provd 上傳區），把 v3 的結構保留（ckeys 管 `dbFile`），只多一個有上限的掛載點；第 2、3 輪的 MAJOR 一起關掉，S-41a 縮小成「openmanetd 自己的表滿了，鄰居清單不完整」。

## 5. 其餘第三輪的發現（不論選哪個做法都要改）

- MINOR-1：靜默那一列與程式相反（寫 `closed` 失敗只記 log、無線電照關，`sl3verbs.go:532-539`）；joinwatch 可能自動重開故意靜默的節點；autocommit 的路徑。
- MINOR-2：「重開就好」只在攻擊者已被排除時成立；換金鑰在 `/tmp` 滿時能不能完成要列為硬條件。
- MINOR-3：`config.yml` 壞在非受管理的行時，`omWith` 照樣保留，修不回。
- MINOR-4：「今天：overlay 滿 → 永久 F5」沒有證據（`files.go:85-87` 內容相同不寫）。
- MINOR-5～7（實作細節）：§8 的「WAL 可能寫一半」；guard 沒回應是 SKIP、T41-4 要 FAIL 的不一致；yaml.v3 重排後 ckeys 會重寫 `config.yml`（既有）。
