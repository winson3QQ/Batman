# #255 SL-3 S8：延續類進 R（規則；2026-12-02 凍結）

這是公開層，只寫規則、契約與測項。完整設計（prior art、DFD、STRIDE、安全分析、兩輪審查、真機探查）在私有 repo `Batman-P` 的 `design/255-s8-carried/`（`s8-design-v3.md`），因為安全分析描述了一個還沒修的弱點。
上一層：`255-state-layout.md` §6（第 65、67 行）、`255-sl3-write-side.md` §2、§12.1。下一層：`255-state-layout-trace.md` §10。
審查紀錄：兩位審查者、兩輪；第 2 輪都是 APPROVE-WITH-CHANGES，沒有 design BLOCKER / MAJOR；實作細節的發現是 §8 的清單。

## 1. 要解的問題
- 每個新 overlay（新卡、OTA 換槽）節點的位址都變，openmanetd 保留位址後多重開一次；SSH 主機金鑰每個新 overlay 由 dropbear 重新產生。
- 讀的那一半已在 main（S11 會把 R 的延續值與主機金鑰寫回 overlay），但沒有程式把值寫進 R。
- main 的 `continuity()` 只寫 5 個鍵；openmanetd 的位址保留實際上還改 `dhcp.ahwlan` 的範圍並刪掉 `lan` 區段，所以照 main 的寫法還原會不完整。

## 2. 資料
| 類 | 內容 | 誰決定值 | 進 R 的路 |
|---|---|---|---|
| R 說了算 | 存取類、無線類、成員紀錄等 | 擁有者 / 管理員簽的命令 | 動詞 |
| R 說了算（節點產生） | `auth.hostkeys`：dropbear 主機金鑰（ed25519、rsa） | helper，認領時產生一次 | `claim.verify` 的同一次提交 |
| 延續類（收下） | `auth.cont`：名稱組（hostname）、位址組（ahwlan 位址、DHCP 起點），兩組各自獨立 | openmanetd 與登入後的網頁 | helper 的延續類提交（§4） |

- `auth.cont` = `{1: hostname 或 null, 2: addr 或 null}`，`addr = {1: ipaddr, 2: dhcp_start}`；兩組都沒有 → null。固定值（proto、netmask、DHCP 範圍大小 16、`lan` 移除）不存。openmanetd 的其他一次性旗標不帶。
- 檔內 schema 2 → 3（auth.cbor 與 cfg.cbor 一起）。這一版的映像讀 2 和 3、一律寫 3，並把「太新」對到 `f5 too-new`。S7 映像讀到 3 的實際判定是 `f5 broken`（上鎖、不改寫 R）。
- `rstore` 的結構檢查：hostname `^[A-Za-z0-9_-]{1,63}$`；ipaddr 是 IPv4；dhcp_start 是 1–65535。網段規則不在 `rstore`（否則整份 auth 判壞），在收下與套用兩處。

## 3. 主機金鑰：認領時產生
- `claim.verify` 的所有驗證與去重都過了之後、提交之前，helper 執行 `/rom/usr/bin/dropbearkey`（ed25519、rsa），在 RUNDIR 下新建的 0700 目錄裡產生、驗一次、讀進記憶體、刪目錄；兩把放進同一次認領提交。
- 任何一步失敗 → 認領失敗，什麼都不提交。驗證沒過的請求不會執行 `dropbearkey`。helper 啟動時清掉殘留的暫存目錄。
- `claim.replay` 沿用 R 裡的金鑰。S8 之前認領、R 裡沒有金鑰的節點不補（行為同以前）。
- 金鑰內容不進紀錄、不回給手機、不進診斷包；紀錄只寫型別與公鑰指紋。
- 移除擁有者、重設 root 密碼不換主機金鑰；恢復原廠後再認領是新的一把。

## 4. 延續類提交（CC）
helper 自己的計時器：開機滿 600 秒（單調時鐘）時第一次看，之後每 60 秒再看，直到這次開機做過一次。
1. 這一輪做不做（任一不成立 → 跳過，60 秒後再看）：判定是 `valid`；不是 OTA 試用開機；R 接得上且 HEAD 是一個世代；沒有未持久的關；`last_op` 不是 pending；不在維護模式、沒有 OTA 進行中或已 arm。
2. 逐鍵 `uci get` 讀 overlay 的來源鍵，讀兩次、中間隔 5 秒，兩次相同才往下。
3. 兩組各自判：
   - 名稱組：符合 `^[A-Za-z0-9_-]{1,63}$` → 收；否則 null。
   - 位址組，全部成立才收，否則 null：`dhcpconfigured` = 1；`proto` = static；`netmask` = 255.255.0.0；`network.lan` 不存在；位址在 10.41.0.0/16、第三段 1–252、第四段 1–254；`dhcp.ahwlan.limit` = 16；`dhcp_start` ≥ 1 且 `start + 15` ≤ 65534。gateway 節點（10.41.0.x）這一版不收。
4. R 跟著正在跑的 overlay：算出來的 cont 與 R 相同 → 不寫；不同 → `rwrite.Carry`（上鎖、重讀、鎖內再判第 1 步、HEAD 是 factory 就不做、只換 `auth.cont`、compare-and-commit）。不重開、不動 `last_op`。某一組現在不合條件，R 的那一組就變 null。換回舊槽時，舊槽的值在 600 秒後寫回 R。
5. 做完（提交成功或相同不寫）→ RUNDIR `cc-done`（內容是 boot_id）。提交失敗 → 60 秒後再試，同一原因每次開機只記一行。
6. 紀錄寫在 p6 的開機紀錄：哪一組變了、新舊值；不合條件時只記是哪一條。
7. R 每次開機最多被 CC 寫一次，而且要開機滿 600 秒。

## 5. S11 套用
- 位址組：overlay 是 bootstrap（`dhcpconfigured` 缺或是 0）、R 有位址組、通過 §4-3 的同一組條件 → 兩步：
  1. 寫並 commit 位址保留的完整結果（`network.ahwlan`、`dhcp.ahwlan`、刪 `network.lan` 與 `dhcp.lan`；`ip6class` 是 list）。
  2. 在標記還沒寫的狀態下讀回比對每一個鍵，全對才寫 `dhcpconfigured=1`，再讀回標記。
  - 中途斷電 → 標記沒寫 → 下次開機重套。寫入失敗或讀回不符 → 這次開機 `f5 internal`（試用中 → OTA 退回）。
  - R 的位址組不合條件 → 當作沒有：留 bootstrap，openmanetd 重新保留；不上鎖。
  - overlay 不是 bootstrap → 不寫。
- 名稱組：bootstrap 標記成立、R 有 hostname、與 overlay 不同 → 寫 uci 並同時寫核心 hostname；標記已是 1 → 不寫。
- 主機金鑰：不變（valid 且 R 有 → R 的內容寫回 overlay，0600）。

## 6. 擁有權
| 資源 | 寫入者 | 只讀 |
|---|---|---|
| R `auth.hostkeys` | helper（`claim.verify`） | converge |
| R `auth.cont` | helper（CC） | converge |
| overlay 主機金鑰檔 | converge（valid 且 R 有時）；dropbear init 只在缺或驗不過時重產生 | dropbear |
| overlay 的 ahwlan 位址、`dhcp.ahwlan`、`lan`、`dhcpconfigured` | 新 overlay 的 uci-defaults（S10）→ converge（S11，bootstrap 時）→ 之後 openmanetd | helper（CC）、`halow-status`、`joinwatch` |
| overlay hostname、核心 hostname | 99-halow-identity、`system` init → converge（S11，bootstrap 時）→ openmanetd 網頁 | helper（CC）、openmanetd、mDNS |
| RUNDIR `cc-done`、金鑰暫存目錄 | helper | helper |

## 7. 功能 × 功能（摘要）
| 組合 | 結果 |
|---|---|
| CC × OTA 試用、判定不是 valid | 不做 |
| CC × 維護模式、OTA 進行中或已 arm、`last_op` pending、未持久的關 | 這輪不做，60 秒後再看 |
| CC × `reset` | HEAD 是 factory → 不做事 |
| 換回舊槽 | S11 不寫；600 秒後 R 變成舊槽的值 |
| 網頁改 hostname | CC 還沒做過 → 這次收；做過了 → 下次開機收 |
| S11 套位址組：uci 失敗 | `f5 internal` |
| S11 套位址組：值不合條件 | 當作沒有，不上鎖 |
| 認領 × 金鑰產生失敗 | 認領失敗，不提交 |
| T8 / 轉讓 | cont 與 hostkeys 隨 auth 清掉（T8 在 ⑦） |

## 8. 測項（N76–N86）與實作清單
| 測項 | 內容 |
|---|---|
| N76 離線 | 收下條件逐條；兩組獨立；R 原有值而 overlay 不合 → 那一組變 null；openmanetd 自己產生的值（3–30 台依序加入）全部收下 |
| N77 離線 | CC 的時機與條件：600 秒前不做、600 秒時確實做一次、每次開機一次、鎖內重判、兩次讀不同就跳過、失敗紀錄一行、換回舊槽 |
| N78 離線 | S11 兩步套用：內容等於真機保留後的 golden（綁 openmanetd 版本）；中途失敗的判定與標記；名稱組的規則 |
| N79 離線 | 認領產生兩把金鑰；失敗不提交；驗證不過不執行；紀錄無私鑰；`claim.replay` 沿用；啟動清殘留 |
| N80 真機 | 改名後 OTA：位址、DHCP 起點、hostname（uci 與核心）、主機金鑰指紋與檔名集合都不變；新舊槽的設定逐鍵相同（`network.ahwlan.dns` 除外）；沒有保留重開 |
| N81 真機 | 非 root 帳號寫不到來源檔、`/tmp/.uci`、金鑰檔，也無法經本機介面塞進鄰居資料 |
| N82 真機 | R 的寫入頻率上限（細節在私有層） |
| N85 離線 + 真機 | R 的位址組不合條件 → S11 當作沒有 |
| N86 離線 | schema：S7 的 stage 1 讀 S8 的世代 → `f5 broken`、R 不變；S8 讀 schema 4 → `f5 too-new`；S8 讀 schema 2 → valid |
| N15（既有） | 樣式加上主機金鑰位元組 |
| rootfs lint | rom 沒有可執行的 `usr/bin/dropbearkey` → FAIL |

這一版不做：恢復原廠後再認領是新金鑰的真機測試（要 T8，⑦）；gateway 節點；量產 rom 上的 N80；真機斷電（併入 S9：CC 提交中、認領提交中、S11 兩步之間）。

## 9. 對凍結設計的修訂
1. `255-sl3-write-side.md` §2：檔內 schema 2 → 3；`auth.cont` 的形狀如 §2。§12.1：`auth.cont` 的寫入條件如 §4-1。
2. `255-state-layout.md` 第 67 行：用 R 蓋的是保留的完整結果，分兩步；R 的值不合條件時當作沒有；認領提交只帶主機金鑰，延續類由認領後的 CC 帶。
3. `255-state-layout.md` §14「換到舊槽後的延續值處理」：正在跑的 overlay 為準。
4. `security-architecture.md`：新增不變量 I-14（見該文件）。
