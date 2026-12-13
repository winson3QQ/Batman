# #463 位址規劃與「重選位址」— 設計 v3（凍結 2026-12-13）

- 需求：winson3QQ/Batman#463（位址規劃），併入 #255 ⑦ 的「重選位址」與「位址重複的真機」（擁有者 2026-12-13：#463 提前到 v2.0、和重選一起做）。上層：#255（v2.0 成果二）、#75。
- 狀態：**凍結**（擁有者 2026-12-13「凍結」：兩輪後不審第三輪）。v3。第一輪（v1）：A REJECT、B APPROVE-WITH-CHANGES；第二輪（v2）：A、B 都 APPROVE-WITH-CHANGES（結構不改）。逐項處理見 §14、§15。弱點 P-S8-1 的細節在私有 repo（winson3QQ/Batman-P#15），這份只留指標。
- 範圍：節點在 mesh 上的 IPv4 位址、發給手機的那一段、撞位址時的出路。不在範圍：IPv6（已由 MAC 導出）、節點互驗身分（#16）、上游 openmanetd 原始碼、App 自動偵測撞位址（§13）。

## 0. 摘要（v2 的結構改變用粗體）

1. 節點位址由 eth0 的 MAC 導出（Doodle Labs 的做法），認領時由 helper 算好、隨認領寫進 R（既有欄位 `auth.cont.addr`，格式不變）。**R 是位址的唯一來源：判定為 valid 時 S11 每次開機都照 R 寫，不再看 overlay 有沒有保留過。**
2. **/16 切成兩區（都在舊映像的 `AddrOK` 之內）：節點 `10.41.1–127.x`、手機 `10.41.128.0` 起。**
3. **DHCP 不經 mesh：照 Gluon 的做法在 bridge 上擋住經 `bat0` 進出的 DHCP，每台只服務自己熱點上的手機；`dhcp-authoritative` 保留。**
4. 擁有者動詞「重選位址」（`addr/repick`）：亂數挑一個、寫進 R、就地套用（不行就重開一次）。
5. 上游 openmanetd 的位址保留永遠不跑；carried commit 不再抄位址。
6. 擁有者已選（2026-12-13）：Q1 各台熱點由擁有者自己設定；Q2 節點區一半。
7. **v3：沒有「一次性移轉」。R 沒有、或不在新兩區內的位址，一律由同一個函式從 MAC 導出（`ZoneOK`，§5.6）。**

## 1. 先前技術（Prior art）

| 來源 | 做法 | 我們取用什麼 |
|---|---|---|
| Doodle Labs Mesh Rider（[Advanced Networking Guide](https://techlibrary.doodlelabs.com/advanced-networking-guide)） | IPv4 `10.223.x.y/16`，x.y = MAC 最後兩個位元組；不發 DHCP | 節點位址由 MAC 導出 |
| Silvus StreamCaster（[Embention 整合說明](https://manuals.embention.com/Veronte_Autopilot/en/6.4.90/compatible-devices/silvus-manual/index.html)） | 每台固定 /16 位址 | 每台固定、不靠協調 |
| batman-adv gateway mode（[DHCP Gateway Optimization](https://www.open-mesh.org/doc/batman-adv/Gateways.html)、[kernel 文件](https://kernel.org/doc/html/v5.1/networking/batman-adv.html)） | `gw_mode client` 把熱點用戶端的 DHCP 請求以單播送到選定的 `gw_mode server`，不廣播 | **不採用**：要有一台當 DHCP 伺服器；它走出範圍或網路分割時，別台的手機拿不到位址（我們的節點都會移動）。節點目前 `gw_mode=client`、mesh 上沒有 server（2026-12-13 兩台實查），今天沒有作用 |
| Freifunk Gluon `gluon-ebtables-filter-ra-dhcp`（[文件原始檔](https://gitlab.freifunk-stuttgart.de/firmware/gluon/-/raw/b98956e47e35f8dcaaa4556b4be1a35f81ea02d2/docs/package/gluon-ebtables-filter-ra-dhcp.rst)） | 在 bridge 上用 ebtables 擋 DHCP／RA，不讓一邊的伺服器干擾另一邊 | **照它的模型**：擋經 `bat0` 的 DHCP，每台只服務本機熱點 |
| IPv6 ULA + EUI-64（RFC 4193、RFC 4291；節點上已在用 `fd01:ed20:ecb4::/48`） | 不需協調 | IPv6 不改 |
| RFC 2131 §2.2（[rfc-editor](https://www.rfc-editor.org/rfc/rfc2131)） | 伺服器發位址前可用 ICMP echo 探測 | dnsmasq 的 ping 檢查（1997 年的先前技術） |
| RFC 3927 / RFC 5227（[RFC 5227](https://www.rfc-editor.org/rfc/rfc5227)） | 亂數＋ARP 探測＋自動改挑 | **不採用**：假 ARP 可濫用；且是 US 8116336 的方法類型 |
| dnsmasq（[man page](https://thekelleys.org.uk/dnsmasq/docs/dnsmasq-man.html)） | ping 檢查；`--dhcp-authoritative` 只在「網段上唯一的 DHCP 伺服器」時設 | DHCP 不經 mesh 之後，每台就是它熱點上唯一的伺服器 → 保留 |
| Android MAC 隨機化（[AOSP](https://source.android.com/docs/core/connect/wifi-mac-randomization-behavior)） | 預設每個網路設定（SSID、加密方式）一個固定的隨機 MAC | §11 Q1 |

**專利**（2026-12-13；請求項原文只讀了 US 10255621，其餘為摘要；FTO 由擁有者決定）：

| 專利 | 權利人 / 狀態（Google Patents 標示） | 請求項重點（摘要） | 我們的差異 |
|---|---|---|---|
| US 8385230 | Microsoft；已失效 | MAC 雜湊後段＋前綴為候選，向其他節點確認，衝突時自己換 | 已失效；我們不做自動確認與自動換 |
| US 8116336 | Sony；有效至 2030-05-15 | 請求項 1 前段（第二輪審查者讀了原文前段）：亂數＋預設前綴組成候選位址，**廣播探測訊息**，持有者回衝突訊息，改挑 | 不廣播探測、沒有衝突訊息、不自動改挑；撞位址只由擁有者解開。DHCP 伺服器的 ping 檢查是 RFC 2131 §2.2（1997，早於優先權日 2009-01-27）。**永久限制：認領、重選、導出都不得加「先 ping 或 ARP 再確定」**（那會補上探測要素）。請求項全文（23 項）凍結前讀完（2026-12-13，Google Patents）：獨立項 1、2、8、11、16、20 都要求「廣播候選位址或探測／衝突偵測訊息」並「收到衝突回應後改挑或通知」（項 20：鏈路恢復後廣播衝突偵測訊息）；我們沒有廣播、沒有衝突訊息、沒有自動改挑 |
| US 8838473、US 10255621 | Microsoft；有效 | 服務廣播 | 與位址無關 |

## 2. 現成平台對照

| 平台 / 標準 | 它提供什麼 | 它涵蓋而我們沒有的 | 來源 | 結論 |
|---|---|---|---|---|
| openmanetd 1.3.10 位址保留 | 看鄰居資料挑位址與手機段，撞到重挑並重開 | 自動解衝突 | `internal/network/uci_network.go:689-752`、`uci_dhcp.go:560`、`internal/mgmt/address_reservation.go:69-167`、`internal/mgmt/mgmt.go:122-125` | 不採用：需求「位址的決定不使用任何未經驗證的鄰居資料」（#463 驗收）；另有安全理由，細節在私有 repo（P-S8-1） |
| Doodle Labs | MAC 導出位址 | — | https://techlibrary.doodlelabs.com/advanced-networking-guide | 照它的模型 |
| Gluon ebtables DHCP 過濾 | DHCP 不跨過 mesh | — | https://gitlab.freifunk-stuttgart.de/firmware/gluon/-/raw/b98956e47e35f8dcaaa4556b4be1a35f81ea02d2/docs/package/gluon-ebtables-filter-ra-dhcp.rst | 照它的模型 |
| batman-adv gateway mode | 集中的 DHCP | — | https://www.open-mesh.org/doc/batman-adv/Gateways.html | 不採用：需求是網路分割時每台仍能讓自己的手機上線（節點都會移動） |
| dnsmasq | DHCP、ping 檢查 | — | https://thekelleys.org.uk/dnsmasq/docs/dnsmasq-man.html | 採用 |

擁有者決定 2026-12-13：「業界有標準就用，不要自己發明」；節點位址照「由 MAC 算」；手機那段方向 2（同一網段）；上游自動重選維持關閉；「重選位址」是出路。

## 3. 擁有權

| 資源 | 唯一寫入者 | 讀者（唯讀） |
|---|---|---|
| R `auth.cont.addr` | helper：(a) 認領時導出；(b) `addr/repick`；(c) 補導出（§5.6：R 的值不過 `ZoneOK`、判定 valid、已提交的開機、不在試用時，用同一個導出函式） | S11、App（狀態回覆） |
| uci `network.ahwlan.*`、`dhcp.ahwlan.*`、`openmanetd.config.dhcpconfigured` | **S11（判定 valid 時每次開機照 R 寫）**；applier（就地套用時同一組值） | netifd、dnsmasq、openmanetd、alfred |
| bridge 的 DHCP 過濾表 | rom（映像建置，同 `batman-input.nft` 的做法） | fw4／核心 |
| openmanetd 的位址保留開關 | `batman-addr-defer`（一律 defer） | openmanetd |
| 服務動作：`ubus call network reload`、`/etc/init.d/dnsmasq reload` | applier 是**發起者**（位址變更時）；procd 的介面觸發器（`dnsmasq.init`，ahwlan 事件時 reload dnsmasq）與 openmanetd 啟動時的 `reload_config`（`device.go:266`）也會做同樣的 reload——都是讀同一份 uci，不衝突 | — |

不再是寫入者：openmanetd 保留（永遠不跑：`mgmt.go:122-125` 只在開關為真時啟動 worker）；carried commit 的位址部分（移除）。仍會寫、但在 S11 之前或只在未認領：`99-halow-identity:23-26`（第一次開機的 bootstrap）、`meshpoint-1.8.0:121,152`（bench 工具，不在出貨路徑）。openmanetd 精靈的 `SetupDnsmasqInstance`（`uci_dhcp.go:1052`）：⚠️ 要證明 #439 之後不可達（精靈的 web 介面已關、openmanetd 只聽 loopback），列入實作檢查。

## 4. 契約

| 介面 | 寫 / 讀 | 有效 | 缺少、過期、格式錯 | 誰寫得了 | 另一邊的讀者與測試 |
|---|---|---|---|---|---|
| R `cont.addr` | helper / S11 | 判定 valid | 缺 → §5.6 移轉一次；`AddrOK` 不過 → 當作缺 | root | 新 S11（T-S11a、T-S11b）；**舊映像的讀者**：舊 S11 只在 bootstrap overlay 寫（`uci.go:402-433`）、舊 carried commit 600 s 後把 overlay 抄回 R（`carry.go:24,88-104`）→ 降版時一次還沒套用的重選會被還原（T-D2） |
| `addr/repick` | App / provd→helper（B5、B6） | owner-op 簽章＋nonce（R44） | 錯 → 拒絕、不寫 | 擁有者 | App：讀回（T-V1..V3） |
| 狀態回覆：位址 | helper / App | 每次讀取 | 缺（舊節點）→ App 不顯示 | root | T-A2 |
| bridge DHCP 過濾 | rom / 核心 | 每次開機（fw4 載入之後；開機時 dnsmasq 先起的幾秒仍跨 mesh） | 表不在 → DHCP 又跨 mesh（今天的行為，fail-open，併入既有 `fwcheck.sh` 的規則檢查） | 映像 | 真機 T-P1（含開機那幾秒） |
| **節點位址（跨 mesh 的讀者）** | 位址的使用者 | 位址不變時 | 重選後失效 | — | (1) **ATAK 用戶端存的 TAK 伺服器（OTS，跑在某台節點上）位址** → 那台重選後全隊手機的伺服器設定失效：App 的重選確認要寫出這個後果（T-V5）；(2) provd 的 HTTP 路（`provd/http.go:3-6,146,272-288`，熱點用戶端、退回模式與上傳窗）→ **經 HTTP 的 `addr/repick` 一律拒絕**，只收 BLE（T-V6）；(3) bench 工具用 IP 找節點（照 `.local` 找，既有做法） |

## 5. 做法

### 5.1 兩區與節點位址
- 節點區：`10.41.<1-127>.<1-254>`（32258 個）。`third = 1 + (b5 mod 127)`，`fourth = 1 + (b6 mod 254)`（b5、b6 = eth0 MAC 第 5、6 個位元組）。
- 保證（改正 v1 的錯）：b5 相差不是 127 的倍數、或 b6 相差不是 254 的倍數時不撞。**同一批不一定不撞**；撞位址的機率（不同 MAC 視為隨機）：20 台約 0.6%、100 台約 14%（估算 1−e^(−n²/2N)）。出路：重選。
- 手機區：`10.41.128.0 – 10.41.255.254`。

### 5.2 手機那一段
- 每台 16 個（上游大小，`uci_dhcp.go:20`），起點由同一個 MAC 導出：`k = (b5·256 + b6) mod 2047`，`DHCPStart = 32768 + 16·k`（相對 10.41.0.0）。都在舊 `AddrOK` 之內（`carried.go:47-60`：`DHCPStart+15 ≤ 65534`）→ 降版安全。
- DHCP 不經 mesh（§5.3），所以兩台的段相同時，各自只發給自己熱點上的手機，可能發出同一個位址。擋法：dnsmasq 發位址前的 ping（ping 經 mesh 照樣通；Android 會回 ping，2026-12-13 實查）。段相同的機率：20 台約 9%、100 台約 91%；同段時兩支手機真的拿到同一個位址還要「另一支剛好不回 ping」。殘留：睡著、不回 ping 的手機。
- 租約 1 h（今天 12 h，`uci.go:206`、`uci_dhcp.go:21`）：手機換熱點會換 MAC（2026-12-13 實錄），舊租約佔一個位址 1 h 而不是 12 h。⚠️ 位址池耗盡的算法放實作清單（A-m2）。

### 5.3 DHCP 不經 mesh
- rom 帶一個 bridge 過濾表：在 `br-ahwlan` 上，經 `bat0` 進出的 UDP 67/68、UDP 546/547、ICMPv6 RA 一律丟（經 `eth0` 的照舊，bench 用）。照 Gluon 的模型。規則要涵蓋三條路：bridge forward、`bat0` 進到本機 dnsmasq（input）、本機 dnsmasq 經 `bat0` 出去（output）。
- 效果：L1 的 NAK 來回不再發生（別台根本收不到）；遠端節點不再發租約與閘道／DNS 選項；`dhcp-authoritative` 保留（每台是它熱點上唯一的伺服器），手機帶著段外的舊位址回來時馬上被 NAK、重新要（認領與重選後最快恢復）。
- 證據要補：真機 T-P1（擋之前／之後的紀錄）。

### 5.4 S11 的新契約
- 判定 valid 且 R 有位址時，S11 每次開機把 `addrKeys`（位址、手機段、租約 1 h）寫成 R 的值，並寫 `dhcpconfigured=1`；不再分 bootstrap 與否。讀回照舊（`markReserved` 的讀回改成每次做；`leasetime` 兩處一起改）。
- 非 valid（F5）：照今天上鎖，不寫位址。
- 試用中（S-slot）：照寫（S11 只讀 R、寫 overlay，不寫 R）。

### 5.5 重選位址（`addr/repick`）
- owner-op；helper 檢查：不在試用、不在靜默、沒有別的變更在跑（busy）。亂數挑一個節點區位址＋一個手機段（不看鄰居資料），一次原子寫入 R，回覆新位址。
- 套用：applier 以同一組值改 uci → `ubus call network reload` → `/etc/init.d/dnsmasq reload`；讀回位址。不成就退回重開一次（擁有者 2026-12-13 接受重開一次），開機時 S11 照 R 寫（§5.4，現在成立）。

### 5.6 既有節點與補導出（v3：取代「一次性移轉」）
- `ZoneOK`（比 `AddrOK` 嚴）：節點位址第三段 1–127、第四段 1–254；`DHCPStart ≥ 32768`、`(DHCPStart − 32768) mod 16 = 0`、手機段不落在 `10.41.253.x`、`10.41.254.x`（上游保留，`uci_network.go:676-677,754`；出廠位址 `10.41.254.1`，`random.go:26`）。新寫入一律過 `ZoneOK`；舊映像的 `AddrOK` 也一定過。
- R 沒有位址、或 R 的值不過 `ZoneOK`（舊的、來源不受我們控制的值，或升級後 overlay 是新卡狀態）：helper 在判定 valid、**已提交的開機**、不在試用時，用認領時同一個函式由 MAC 導出，寫一次 R。**不再從 overlay 抄任何值**（第二輪 A-M1、B-M1、B-M2：OTA 之後的 overlay 是新的 bootstrap，抄不到東西；而 overlay 的舊值來源不受我們控制、也可能落在新手機區）。
- 代價：已經在用的節點升級後位址會換一次。v3.0 之前沒有實際部署，只影響 bench。

### 5.7 openmanetd
- `batman-addr-defer` 的 `why` 加 `ours`：任何狀態都 defer。防線是「hook 在」：映像少了 hook 時 worker 會跑 → 出貨映像上跑負向測試 T-S1。

## 6. 指令 × 欄位

| 指令 / 來源 | 寫哪個欄位 | 秘密？ | 來自網路？ | 能還原？ |
|---|---|---|---|---|
| 認領 | R `cont.addr`（導出） | 否 | 否（本機 MAC） | 恢復原廠清掉 |
| `addr/repick` | R `cont.addr`（亂數） | 否 | 否 | 再按一次 |
| 補導出（§5.6） | R `cont.addr`（導出） | 否 | 否（本機 MAC） | 重選 |
| S11 | uci 位址、dhcp、marker | 否 | 否 | 每次開機重寫 |
| carried commit（今天） | R `cont.addr` | 否 | 是 → **v2 移除** | — |

## 7. 功能 × 功能

| A | B | 規則 |
|---|---|---|
| `addr/repick` | 換金鑰、其他變更 | busy 互斥（既有） |
| `addr/repick` | 無線電靜默 | 拒絕（套用要起網路） |
| `addr/repick` | OTA 試用 | 拒絕（試用不寫 R） |
| 認領導出 | 補導出 | 同一個函式；補導出只在已認領、已提交的開機 |
| `addr/repick` | 恢復原廠已提交、等重開（F6 R1） | 拒絕（R 即將清掉） |
| `addr/repick` | 維護模式、上傳窗 | 允許，但只收 BLE（HTTP 路拒絕，§4） |
| DHCP 過濾 | bench 的 eth0 | 只擋 `bat0`；eth0 照舊（bench 靠它） |

## 8. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 第一次開機／新卡 | bootstrap 10.41.254.x | 同 | T-L1 |
| 認領 | openmanetd 約 125 s 後保留並重開 | 認領時導出、寫 R；applier 就地換位址（同一次開機）；熱點上的手機帶 bootstrap 租約 → 續約時被 NAK、重要 | T-C1、T-C2（真機） |
| 一般開機／重開 | S11 只在 bootstrap 寫 | S11 每次照 R 寫 | T-S11a |
| 停止／關機 | — | — | — |
| 升級（OTA，新映像） | — | R 的值過 `ZoneOK` 照用；否則提交後補導出（位址換一次） | T-U1（真機 OTA，R 沒有位址；負向對照：overlay 放 `10.41.200.5`、R 清空 → 升級後位址在節點區） |
| 退回（rollback）／降版到沒有這個變更的映像 | — | 舊映像開在另一槽**上次留下的 overlay**：若那份 overlay 已保留過，舊 S11 不寫、舊 carried commit 600 s 後把它抄回 R → **那一槽上次跑之後的所有位址變更（含重選、補導出）都被還原**（殘留，§10）；租約回 12 h、DHCP 又跨 mesh（舊映像沒有過濾表）→ 混合網路期間有 NAK 來回（今天的行為） | T-D1（另一槽放舊 overlay）、T-D2 |
| 當機／crash loop | — | 位址只在 R 與 uci | — |
| 斷電 | 見中斷表 | 見中斷表 | T-I1 |
| 依賴重啟（netifd、dnsmasq、openmanetd） | — | dnsmasq 重啟後租約檔仍在 /tmp；開機後清 | — |
| 依賴在跑但不服務（dnsmasq 卡住） | 手機拿不到位址 | 只影響這台的熱點（DHCP 不經 mesh） | — |
| 平台：Pi 4、CM4 | — | eth0 MAC 在 OTP（A1） | T-A1 |
| 兩組合併 | 幾乎一定整片重複 | 只有導出值相同的撞；重選解開 | T-M1（真機） |

## 9. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | eth0 MAC 每塊板不同、重燒不變 | 待查（`vcgencmd otp_dump`）；hostname 已用它（`99-halow-identity:9-13`）；2026-12-13 兩台 `d8:3a:dd:f8:47:ee`、`88:a2:9e:b5:6c:89` |
| A2 | 擋了 `bat0` 的 DHCP 後，ping 仍經 mesh | ping 是 ICMP，不受 UDP 67/68 過濾影響；真機 T-P1 |
| A3 | dnsmasq 發位址前先 ping | dnsmasq man page（摘要）、RFC 2131 §2.2；Android 回 ping（2026-12-13 47ee ping 10.41.0.115 rc=0） |
| A4 | openmanetd 其他功能不依賴保留 | 開關只擋 worker（`mgmt.go:122-124`、`openmanet.go:106`）；`ipConflictDetected` 也在 worker 裡（`address_reservation.go:69`）→ 不跑 |
| A5 | 舊映像讀得懂新 R | 欄位與檢查不變：`rstore/authcfg.go:69-79`、`ckeys/carried.go:47` |
| A6 | App 的重選走 BLE | B5 = BLE GATT；HTTP 路也收擁有者動詞（`provd/http.go:3-6,146,272-288`）→ v3 規定 `addr/repick` 只收 BLE（§4） |
| A7 | 認領或重選後，熱點上的手機多快恢復 | ⚠️ 未驗：手機續約是單播到舊伺服器位址（RFC 2131 §4.4.5），NAK 要等 rebind（約租約的 0.875）；bootstrap 租約 12 h → 最壞約 10 h。真機 T-C2、T-V4 量；太慢則 applier 重起熱點（既有的 `wifiUp`） |

## 10. 節點狀態圖對照（`v20/state-layout/lifecycle-states.md` §2）

對照的圖：`v20/state-layout/lifecycle-states.md` §2 的主狀態與 §4 的旁支狀態。

| 狀態 | 這個設計做什麼 | 擁有者看到 |
|---|---|---|
| F1 未認領 | bootstrap，不變 | — |
| F3 已認領 | 位址在 R；S11 每次照 R 寫；可重選 | 節點頁顯示位址（讀回） |
| F4 網路成員 | 同 F3 | 同 |
| F5 無效 | 上鎖，不寫位址，不收重選 | 既有 |
| F6 恢復原廠中 | R 清掉 → F1 | 既有 |
| S-slot 試用 | S11 照 R 寫；重選拒絕 | 「試用中不能變更」 |

殘留（寫給擁有者）：任何 L2 鄰居都能直接用靜態 IP 佔走某個位址（網路層，既有）；手機段同段時睡著的手機可能被發掉位址；任何一台熱點上的惡意用戶端對整個手機區回 ping 或 ARP → **全網**的 DHCP 都發不出位址（R46，v3 比今天更依賴 ping 檢查）；降版時另一槽的舊 overlay 會把位址還原；卡片換到另一塊板子會帶著第一塊板的導出位址，第一塊板重新認領時相撞 → 重選；重選會讓 ATAK 存的 TAK 伺服器位址失效（OTS 那台）。

## 11. 要擁有者選的

**Q1 各台節點的熱點要不要同名同密碼**（擁有者 2026-12-13：每台節點的熱點屬於它的擁有者）

| | A：各自設定（今天） | B：全隊同一組 |
|---|---|---|
| 手機換節點 | 換 MAC、換位址，連 OTS 的連線斷掉重連（2026-12-13 實測 .115 → .107） | 同一個 MAC；但 DHCP 不經 mesh 之後，新節點不認得舊租約 → 仍換位址（除非段相同） |
| 誰擁有 | 每台的擁有者 | 要一個「全隊熱點」的擁有者 → 改變擁有權 |
| 威脅模型 | 符合 R45 | 違反 R45 |

建議 A。v2 的 DHCP 不經 mesh 之後，B 的主要好處也大多消失。

**擁有者決定 2026-12-13：A**（「節點擁有者當然是設定自己 Wi-Fi 熱點的帳密，怎麼會要大家一樣呢?」）。

**Q2 兩區的切法**：節點區一半（建議，撞位址 20 台 0.6%、100 台 14%）或節點區 3/4（撞位址 20 台 0.4%、100 台 10%；手機段 1024 段，同段機率更高、靠 ping 擋）。

**擁有者決定 2026-12-13：節點區一半**（`10.41.1–127.x`）。

## 機制狀態機與閉環檢查

- 存的值：R `cont.addr`（永久）；uci 位址與 dhcp（overlay，永久，但每次開機由 S11 照 R 重寫）；`dhcpconfigured`；租約檔（/tmp）。
- 狀態（定義：R 有沒有位址 × uci 是否等於 R）：A0 未上電／未認領（初始）、A1 bootstrap、A2 R 有位址且 uci = R、A3 R 已寫新位址、uci 還是舊的、A4 已認領但 R 的值不過 `ZoneOK`（沒有、或舊的）、A5 F5/F6。圖：`docs/design/463-diagrams/addr-states.svg`（v2 要更新：A3 的出路「就地套用或下次開機 S11」都成立；A4 改為「R 沒位址 → 一次性移轉」）。

| 從 | [條件] / 動作 | 到 |
|---|---|---|
| A0 | [上電] / bootstrap | A1 |
| A1 | [認領成功] / 導出、寫 R、applier 套用 | A2 |
| A2 | [addr/repick 通過] / 寫 R | A3 |
| A3 | [就地套用成功] 或 [開機，S11 照 R 寫] / uci = R | A2 |
| A4 | [判定 valid、已提交的開機、不在試用] / 由 MAC 補導出、寫 R；S11 照 R 寫 | A2 |
| A2/A3/A4 | [判定非 valid、恢復原廠] / 上鎖 | A5 |
| A5 | [恢復原廠完成] / R 清掉 | A0 |

- 迴圈與上限：A2→A3→A2 每一趟要擁有者按一次（人）；上游的「撞到就重開」迴圈不存在（worker 不跑）。斷電 → 開機 → S11 照 R 寫：一趟，靠 R 停。A4→A2 一次（之後 R 的值過 `ZoneOK`）。
- 死角：撞位址而擁有者沒發現 → 重選；App 自動偵測不在 v2（§13）。

## 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| A3 | App | 讀回舊位址 → 顯示套用中（#551 倒數） | 倒數 | 套用或重開 | T-V3 |
| A3 | 熱點上的手機 | 套用時節點位址變；手機的位址在段外 → 續約被 NAK、重要 | TAK 用戶端重連 | 拿到新段的位址 | T-V4（真機） |
| A2 撞位址中 | 兩台節點、手機 | 往那個位址的封包亂跑 | 症狀待真機 T-M1 | 重選 | T-M1 |
| 靜默（F17）中的節點 | 別台的 dnsmasq | 只發手機區，不會發到節點區（兩區不相交） | — | 靜默結束 | T-P3 |
| A1（未認領） | dnsmasq | 照舊 | — | 認領 | 既有 |
| A2（認領後同一次開機） | openmanetd（F1 起就在跑，`gate.sh:19`） | uci 樹開機時建一次（`mgmt.go:86`），看到的還是 `dhcpconfigured=0`、舊的手機段 → 不發布節點與 gateway 資料（`node.go:79`、`gateway.go:78`）；我們沒有讀者 | — | 下次開機 | T-C1 記錄 |
| A2（重選後） | 全隊的 ATAK 用戶端（若這台跑 OTS） | 連不上舊位址 | App 的確認句寫明 | 改設定 | T-V5 |

## 中斷表

| 程序 | 在哪一步之後 | 斷電或程序被終止（TERM、INT、HUP、PIPE）留下什麼 | 下次怎麼做 |
|---|---|---|---|
| 重選 | 寫 R 之前 | 不變 | 再按 |
| 重選 | 寫 R 之後、套用之前 | R 新、uci 舊（A3） | 開機 S11 照 R 寫 → A2 |
| 重選 | 套用中（uci 寫到一半、netifd 或 dnsmasq reload 中） | uci 可能新舊混；沒有掛載、鎖或子行程留下（applier 既有的中斷處理；reload 由 procd 做） | 開機 S11 整組重寫 |
| 補導出 | 寫 R 之前／之後 | 原子寫：有或沒有 | 沒有 → 下次開機再做一次（同一個結果） |
| 認領 | 同認領既有的中斷表（位址跟著認領那次 R 寫入） | — | — |

## 跨元件對話（階梯圖）

圖：`docs/design/463-diagrams/dhcp-ladder.svg`（L1、L2；v2 要加 L3 認領）。

- **L1 手機的 DHCP**（B11）：v2 之後只有本機熱點的 dnsmasq 收得到（bridge 過濾，B12 不再承載 DHCP）。限制：每台 16 個（`uci_dhcp.go:20`）、租約 1 h、ping 檢查。沒有回答：手機重試、退到 link-local；拒絕：段外舊位址 → NAK → 重新要；節點在對話中途重開：租約檔在 /tmp 會丟，ping 檢查擋住還在用的位址；惡意或被攻破的節點：可在自己的熱點上當假伺服器（既有），不再能跨 mesh 發租約。結束時：手機以為位址 X 是它的；實際上同段的另一台沒把 X 發出去才成立（ping）。
- **L2 重選**（B5、B6）：限制：busy 一次一個；owner-op＋nonce（R44）。沒有回答：App 讀狀態；拒絕：非擁有者、busy、試用、靜默 → 不寫；helper 中途重開：原子寫，讀回決定；被攻破的 provd：偽造不了簽章。**對方位址改變**：App 走 BLE（A6），不受影響；熱點上的手機見「依賴元件」A3 那一列。結束時：App 以為節點是 Y；實際以讀回為準。
- **L3 認領時換位址**（B5、B6、B11）：認領在 BLE 上完成（同一次開機，#255）；helper 導出位址寫 R → applier 改 uci、reload network 與 dnsmasq。熱點上帶 bootstrap 租約的手機：位址在段外，下次續約或重連被 NAK、重要。節點中途重開：認領既有的中斷處理；開機 S11 照 R 寫。結束時：App 以為認領成功、位址 Y；實際以讀回為準。

## DFD / 信任邊界

- 邊界：B5、B6（重選）、B11（手機 DHCP）、B12（v2 起不承載 DHCP）。
- 流程：F1（認領時多寫位址）、新流程 F18 重選位址。F12 不改。
- 新元素：bridge 過濾表（rom）。無新行程、無新埠。

## STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| F18 重選 | 非擁有者 → 簽章（R44） | 改內容 → 簽章涵蓋 | helper 記錄 | 位址不是秘密 | 擁有者反覆重選 → 只影響自己的節點 | 無新權限 |
| L1 DHCP（B11） | 熱點上的假伺服器（既有，限本機熱點） | 假租約（同） | — | — | 熱點上的惡意用戶端對整個手機區回 ping／ARP → **全網** dnsmasq 都不發（ping 經 mesh；R46；1 h 租約不擋主動攻擊） | — |
| B12 不承載 DHCP、RA、DHCPv6 | 過濾表同時擋 UDP 67/68、UDP 546/547、ICMPv6 RA（type 134）（Gluon 同一個套件本來就擋 RA；第二輪 B-m1）→ 消除跨 mesh 的假伺服器與假路由公告 | — | — | — | 過濾表遺失 → 回到今天 | — |
| 認領導出位址 | — | eth0 MAC 只有 root 改得了，導出只在認領一次 | — | 位址可預測：熱點名稱含 MAC 後 4 碼（`99-halow-identity:12-18`）→ 範圍內的人算得出 IP；IP 本來在 L2 可見、不是秘密 | — | — |
| 移除 carried commit 的位址部分 | 處理 P-S8-1 的一部分（細節在私有 repo） | — | — | — | — | — |

需求：R44、R45、R46、R56。威脅模型：`docs/design/255-threat-model.md`。

## 安全

- 資產：節點與 mesh 的可用性。位址不是秘密。
- 行為者：
  - 遠端攻擊者（無 mesh 金鑰）：進不了 B12。
  - 本機非特權程式：送不出 alfred（#439 nft）；不能下重選。
  - 被攻破的節點或元件：能在自己熱點上當假 DHCP、送假 alfred（既有）；位址的決定不看 alfred → 影響不了別台的位址；DHCP 不跨 mesh → 不能對別台的手機發租約。被攻破的 provd 偽造不了重選。
  - 實體取得：讀到位址（無價值）。
  - 供應鏈：兩塊板 MAC 導出值相同 → 撞 → 重選。
  - 我們自己的錯：公式或過濾表寫錯 → T-A1（碰撞集合）、T-P1（過濾前後）；hook 遺失 → T-S1 在出貨映像上跑。
- 攻擊面：新輸入 `addr/repick`（擁有者簽章、經 helper）；rom 的過濾表（只減少輸入）。
- 特權：導出與寫 R 在 helper（root），因為 R 只有 root 能寫；provd 只轉送。
- 秘密：不碰。
- 失敗時：重選的檢查失敗 → fail-closed。fail-open 兩處：認領時讀不到 eth0 MAC → 改用亂數並記錄（位址不是安全邊界，認領不該卡在位址）；過濾表不在 → DHCP 又跨 mesh（今天的行為），halow-status 報。
- 負向測試：非擁有者重選 → 拒絕、R 不變（T-V2）；假 alfred 資料 → 位址不變（T-S1，負向對照在私有 repo）；別台在 mesh 上發的 DHCP 回覆到不了這台熱點的手機（T-P1）。

## 基準文件更新

| 基準 | 改什麼 |
|---|---|
| `v20/state-layout/lifecycle-states.md` | 不改主狀態；§9 補「位址在認領時定、S11 每次照 R 寫、重選是擁有者動詞」 |
| `docs/design/255-threat-model.md` | 新增流程 F18；B12 加註「不承載 DHCP」；§0 的後續項加註「位址決定不看 alfred、DHCP 不跨 mesh」 |
| `docs/design/security-architecture.md` | 不改：不碰秘密與信任錨 |

設計凍結時更新；公開版隨合併設計的 PR。

## 12. 測試（凍結後先寫追溯表與測試）

- T-A1 導出公式：碰撞集合（b5 相差 127 的倍數、b6 相差 254 的倍數）、合法區、`AddrOK` 永遠過。T-A2 App 顯示讀回位址。
- T-S11a 每次開機照 R 寫（含已保留的 overlay）；T-S11b 讀回失敗 → 判定 f5 internal（既有規則）。負向對照：目前程式上重選後重開 uci 仍舊。
- T-U1 升級：R 沒位址、或值不過 `ZoneOK` 的已認領節點 → 提交後補導出，位址在節點區（負向對照：overlay 放 `10.41.200.5`、R 清空）。
- T-D1 降版：R 不變、overlay = R；T-D2 降版時未套用的重選被還原（記錄殘留）。
- T-V1..V4 重選：成功、非擁有者拒絕、套用中顯示、真機熱點手機。
- T-P1 真機：過濾前後的 DHCP 紀錄、ping 仍通；T-P2 1 h 租約；T-P3 靜默中別台不發節點區。
- T-C1、T-C2 真機認領：同一次開機換位址；熱點手機恢復。
- T-M1 真機合併；故意撞一次，重選解開；加一支持有位址的手機。
- T-S1 負向：出貨映像上送假 alfred → 位址不變。
- T-V5 App 的重選確認寫出「這台若是 TAK 伺服器，隊員要改設定」；T-V6 經 HTTP 的重選被拒。
- T-P4 47ee 送 RA，6c89 熱點上的手機收不到。
- T-I1 斷電：重選各步驟。

## 13. 不在 v2

- App 自動偵測撞位址（要讀鄰居資料或 ARP，回到不可信資料）。
- IPv6 規劃。

## 14. 第一輪審查的處理（2026-12-13）

| 編號 | 嚴重度 | 處理 |
|---|---|---|
| A-B1 / B-M1 | BLOCKER / MAJOR | S11 新契約（§5.4）；舊讀者與降版寫進 §4、§8；T-S11a、T-D2 |
| A-M1 / B-M3 | MAJOR | L3 認領、L2「對方位址改變」；A6（App 走 BLE）；applier 加 dnsmasq reload；熱點手機靠 authoritative NAK 恢復 |
| A-M2 / B-M2 | MAJOR | 兩區（§5.1、§5.2）；靜默列；Q2 給擁有者 |
| A-M3 | MAJOR | 先前技術補 batman-adv gateway mode 與 Gluon；採 Gluon 模型（§5.3） |
| A-M4 / B-m6 | MAJOR / MINOR | 一次性移轉（§5.6）；列入擁有權、指令 × 欄位 |
| A-m1 | MINOR | §3 補寫入者；精靈的 dnsmasq 寫入列入實作檢查 |
| A-m2 | MINOR | 實作清單：池耗盡算法、睡眠手機、多跳掉包對 ping 的影響（T-P） |
| A-m3 | MINOR | A4 改為原始碼證明 |
| A-m4 | MINOR | §3、§5.4：marker 由 S11 每次寫 |
| B-m4 | MINOR | STRIDE 的 D 改為「既有、不擋主動攻擊」，對 R46 |
| B-m5 | MINOR | §5.1 改寫保證與碰撞集合 |
| B-m7 | MINOR | `leasetime` 兩處、dnsmasq instance 位置列入實作檢查；降版列寫明 |
| B-m8 | MINOR | STRIDE I 改寫（洩漏途徑是熱點名稱） |
| B-m9 | MINOR | 引用 RFC 2131 §2.2；凍結前讀 US 8116336 請求項原文 |

## 15. 第二輪審查的處理（2026-12-13）

| 編號 | 嚴重度 | 處理 |
|---|---|---|
| A-M1 / B-M1 / B-M2 | MAJOR（design） | 拿掉一次性移轉；`ZoneOK`＋補導出（§5.6）；狀態 A4 的出路改為導出；T-U1 改期望值與負向對照 |
| A-M2 | MAJOR（design） | §4 加「節點位址的跨 mesh 讀者」；經 HTTP 的重選拒絕；App 確認句寫出 TAK 伺服器的後果；T-V5、T-V6 |
| A-M3 | MAJOR（implementation detail） | 實作清單：位址變更要觸發 reload（今天 `radiostep.go:134` 只看 wireless 檔）；讀回改看核心（`ip -4 addr show br-ahwlan`）。負向對照：今天的程式會在舊位址還在時回「已套用」 |
| A-M4 | MAJOR（implementation detail） | §9 A7；T-C2、T-V4 量手機恢復時間；太慢則重起熱點 |
| A-m1 | MINOR | §3 改成「發起者」；T-P1 含開機那幾秒 |
| A-m2 | MINOR | §8 降版列改寫（另一槽的舊 overlay）；T-D1 |
| A-m3 | MINOR | 由 §5.6 的 `ZoneOK` 補導出消除（舊值不再沿用） |
| A-m4 | MINOR | `ZoneOK` 排除 `10.41.253.x`、`10.41.254.x` |
| A-m5 | MINOR | 依賴元件加 openmanetd 那一列（不發布、沒有讀者、下次開機好） |
| A-m6 | MINOR | 殘留加「卡片換板」 |
| A-m7 | MINOR | 功能 × 功能加兩列 |
| B-m1 | MINOR | 過濾表加 RA 與 DHCPv6；T-P4 |
| B-m2 | MINOR | STRIDE 與殘留改為「全網」 |
| B-m3 | implementation detail | 過濾規則涵蓋三條路、併入 `fwcheck.sh`；VLAN 標記的訊框列入實作檢查 |
| B-m4 | implementation detail | 真機測 `10.41.128.0`；不行就讓 k 從 1 開始 |
| B 專利 | — | §1 寫入永久限制（不得加探測）；請求項全文凍結前讀完 |

**凍結的判斷**：兩輪後只剩 implementation detail（A-M3、A-M4、B-m3、B-m4 與實作檢查項），每項都帶真機的負向對照。第二輪的兩個 design MAJOR 的修法是「拿掉一個機制」與「補表格列、一條拒絕規則」，結構與介面不變。依規則，最後一輪後是否不再審第三輪就凍結，由擁有者決定。
