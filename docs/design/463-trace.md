# #463 追溯表（位址規劃與「重選位址」）

設計：[`463-address-plan-design-v3.md`](463-address-plan-design-v3.md)（2026-12-13 凍結，#553）。審查紀錄在私有 repo（Batman-P#37）。上一層：#463 → #255 ⑦ → #75。
狀態圖：`463-diagrams/addr-states.svg`；階梯圖：`463-diagrams/dhcp-ladder.svg`。

**每一列**：設計的一條規則、狀態、轉移、中斷點、契約、擁有權規則或安全主張 → 證明它的測試 → 負向對照（在今天的 main 上，或拿掉這個改動時，測試失敗）。
**順序**：先有這張表；沒有測試的列是缺口，先寫測試、在今天的 main 上記下負向對照，再寫產品程式。
**狀態欄**：`待寫`、`已寫（紅）`＝測試寫好、在今天的 main 上失敗（附出處）、`綠`＝產品程式讓它通過、`真機`＝要上節點、`不在本版`＝附原因。

**實作時要一起改的既有測試**（它們斷言今天的行為，是這次的負向對照）：`ckeys/uci_test.go` 的 `TestUCIContinuity`、`cmd/batman-provhelper/carry_test.go` 的 `TestS8CCRFollowsTheOverlay`、`tests/prov-p1/addr-defer.sh` 的 #439 案例（未保留 → stock）。

**Z3 的確切排法**（設計 §5.2「避開 253、254」的實作）：可用的段 2015 個，`k = (b5·256 + b6) mod 2015`，`k ≥ 2000` 時再加 32（跳過 `10.41.253.x`、`10.41.254.x` 的 32 段）。

**測試放哪裡**：
- Go 單元：`feed/batman-prov/src/ckeys/addr463_test.go`（下稱 **CK**）、`feed/batman-prov/src/cmd/batman-provhelper/addr463_test.go`（**HP**），都帶 `//go:build test463`：今天的 main 上故意是紅的（函式還不存在或行為不同），實作 PR 拿掉 build tag 併進一般測試。
- 殼層：`tests/463/addr-defer-463.sh`（**AD**，`batman-addr-defer`）、`tests/463/dhcp-filter-463.sh`（**DF**，bridge 過濾表 `feed/batman-prov/files/batman-mesh-dhcp.nft`，nft 在 network namespace 裡跑，要 root）。
- provd：`feed/batman-prov/src/provd/addr463_test.go`（**PV**）。node：`feed/batman-prov/src/node/addr463_test.go`（**ND**）。
- 這些測試定下的介面（實作照這個做）：`ckeys.DeriveAddr(mac)`、`ckeys.ZoneOK`、`ckeys.RandomAddr(io.Reader)`、`RSource.EthMAC`、helper 的 `bfDeps`／`backfillRound`、動詞 `addr.repick`（路徑 `addr/repick`，回覆鍵 1 = 新位址），provd 的 `knownTypes`／`allowed`／`forward` 加這個路徑、HTTP 路拒絕它。
- App：`app/rust/batman-proto` 與 Flutter 的測試（**AP**），在動詞的實作 PR。
- 真機（**DV**）：47ee、6c89 與一支 Android 手機；動到節點的項目先問擁有者。

## 1. 位址規則（§5.1、§5.2、§5.6）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| Z1 | 節點位址 = `10.41.(1 + b5 mod 127).(1 + b6 mod 254)`，b5、b6 = eth0 MAC 第 5、6 個位元組 | CK `TestDeriveNodeAddress`：表列的 MAC（含 b5 ∈ {0,126,127,253,254,255}、b6 ∈ {0,253,254,255}）→ 期望位址 | 今天沒有 `DeriveAddr` → 編譯失敗 | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z2 | 碰撞集合：只有 b5 同餘 127 **且** b6 同餘 254 的兩個 MAC 撞 | CK `TestDeriveCollisionSet`：窮舉 b5×b6（65536 個）→ 每個位址的原像都恰好是那個同餘類 | 同上 | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z3 | 手機段 `DHCPStart = 32768 + 16·k`，`k = (b5·256 + b6) mod 2047`，且避開 `10.41.253.x`、`10.41.254.x` | CK `TestDerivePhoneRange`：k 的邊界、落進 253/254 的 k 被跳過、結果過 `ZoneOK` | 同上 | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z4 | `ZoneOK`：節點第三段 1–127、第四段 1–254；`DHCPStart ≥ 32768`、`(DHCPStart−32768) mod 16 = 0`、範圍不碰 253/254、`DHCPStart+15 ≤ 65534` | CK `TestZoneOK`：合法、每一條各一個不合法值 | 今天沒有 `ZoneOK` | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z5 | 每個 `ZoneOK` 的值都過舊映像的 `AddrOK`（降版安全） | CK `TestZoneImpliesAddrOK`：窮舉導出值＋亂數值 1e5 個 | 同上 | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z6 | 重選的亂數值過 `ZoneOK`，且只用本機亂數（不看鄰居資料） | CK `TestRandomAddr`：注入亂數來源，1e5 次都過；來源讀不到 → 錯誤、不回傳值 | 今天沒有 `RandomAddr` | 已寫（紅：main `970a2e91` 上編譯失敗，`DeriveAddr`／`ZoneOK`／`RandomAddr` 不存在） |
| Z7 | 讀不到 eth0 MAC → 認領時用亂數（唯一的 fail-open），並記錄 | HP `TestClaimAddrNoMAC` | 今天認領不寫位址 | 已寫（紅：main 上編譯失敗，`RSource.EthMAC` 不存在；`node/addr463_test.go`） |

## 2. S11 的新契約（§5.4）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| S1 | 判定 valid、R 有位址（過 `AddrOK`）時，S11 **每次開機**照 R 寫 `addrKeys`，**不論 overlay 有沒有保留過** | CK `TestS11WritesRAddrOnReservedOverlay`：overlay `dhcpconfigured=1`、位址與 R 不同 → 寫成 R 的值，沒有 drift | 今天的 `TestUCIContinuity`（`uci_test.go:301`）斷言相反：保留過就不寫、只報 drift | 已寫（紅：main 上 `ip 10.41.99.1 start 116`，保留過的 overlay 沒被覆寫；`ckeys/addr463_s11_test.go`） |
| S2 | 寫入的租約是 1h（`addrKeys` 與讀回兩處） | CK `TestS11LeaseOneHour` | 今天寫 12h（`uci.go:206`） | 已寫（紅：main 上 `leasetime "12h"`） |
| S3 | 判定非 valid（F5）：不寫位址（照今天上鎖） | CK `TestS11LockedWritesNoAddr` | 既有行為，守住 | 已寫（綠：守住既有行為） |
| S4 | R 的位址不過 `AddrOK` → 當作沒有：S11 不寫位址 | CK（沿用 `TestS8BadAddressInRIsAbsent`，`carried_test.go:256`） | 既有 | 已有 |
| S5 | 讀回失敗 → 判定 `f5 internal`（既有規則），讀回改成每次做 | CK `TestS11ReadBackEveryBoot` | 今天讀回只在 bootstrap 時做（`markReserved`，`uci.go:213`） | 已寫（紅：main 上保留過的 overlay 根本不寫，丟掉的寫入不報錯；`ckeys/addr463_s11_test.go`） |
| S6 | 第二次套用不寫任何東西（冪等） | CK（沿用 `TestUCIIdempotent`） | 既有 | 已有 |

## 3. R 的寫入者（§3、§5.6）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| W1 | carried commit **不再抄位址**（只帶 hostname） | HP `TestCarriedCommitNoAddr`：overlay 有保留位址、R 沒有 → 600 s 後 R 的位址仍沒有 | 今天的 `TestS8CCRFollowsTheOverlay`（`carry_test.go:192`）把位址抄進 R | 已寫（紅：main 上 R 的位址被 overlay 的保留值換掉；`cmd/batman-provhelper/addr463_test.go`） |
| W2 | 補導出：R 沒有、或不過 `ZoneOK` → 判定 valid、**已提交**、不在試用時，由 MAC 導出寫 R 一次 | HP `TestBackfillDerives`：四種起點（沒有、`10.41.200.5`、`DHCPStart=116`、`10.41.254.7`）→ R = 導出值 | 今天沒有這個寫入者 | 已寫（紅：main 上編譯失敗，`bfDeps`／`backfillRound` 不存在；`cmd/batman-provhelper/backfill463_test.go`） |
| W3 | 補導出在試用中、判定非 valid、未提交時不寫 | HP `TestBackfillNotInTrial` 等三例 | 同上 | 已寫（同 W2） |
| W4 | 補導出不從 overlay 抄任何值 | HP `TestBackfillIgnoresOverlay`：overlay 放 `10.41.20.5`（過 `ZoneOK`）、R 沒有 → R = 導出值，不是 overlay 的 | 同上 | 已寫（介面本身沒有 overlay 讀取；W2「none」那一例） |
| W5 | 認領時位址隨認領那一次 R 寫入（同一個原子寫） | HP `TestClaimWritesDerivedAddr` | 今天認領不寫位址（等 openmanetd） | 已寫（紅：同 Z7；經 `claim.replay` 走認領的程式，不是直接寫 R） |

## 4. 重選位址（§5.5、§7、§4）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| R1 | owner-op 簽章＋nonce；非擁有者拒絕、R 不變 | HP `TestRepickOwnerOnly`（同既有 owner-op 動詞的測法） | 今天沒有這個動詞 → 未知動詞 | 已寫（紅：同 Z7；`node/addr463_test.go`）＋provd `TestRepickRelayBLE`（紅：main 上 `addr/repick` 是未知型別，回 2） |
| R2 | 成功：亂數值過 `ZoneOK`、原子寫 R、回覆新位址與套用方式 | HP `TestRepickWritesR` | 同上 | 已寫（紅：同 Z7） |
| R3 | 拒絕：試用中、靜默中、busy、F6 R1（恢復原廠已提交） → 不寫 | HP `TestRepickRefusals`（四例） | 同上 | 已寫（紅：同 Z7；試用、靜默、恢復原廠已提交三例；busy 沿用既有機制） |
| R4 | 經 HTTP 路的重選一律拒絕（只收 BLE） | HP／provd `TestRepickNotOverHTTP` | 同上 | 已寫（provd `TestRepickNotOverHTTP`：main 上通過——負向對照在實作時做突變：拿掉 HTTP 的拒絕 → 失敗） |
| R5 | 套用：位址變更**會**觸發 network 與 dnsmasq reload（今天 `radiostep.go:134` 只看 wireless 檔的 hash） | HP `TestApplyReloadsOnAddrChange` | 今天的 `radioStep` 在只換位址時不 reload → 回「已套用」但舊位址還在（實作細節 A-M3） | 已寫（紅：main 上編譯失敗，`radioPlan.NetChanged`／`radioSys.dhcpReload` 不存在；`cmd/batman-provhelper/apply463_test.go`） |
| R6 | 套用的讀回看核心（`ip -4 addr show br-ahwlan`），不看 uci | HP `TestApplyJudgesKernelAddr`（`ip` 替身照真實輸出格式） | 今天的判定（`applynode.go:375-398`）不看位址 | 已寫（紅：同 R5，`parseKernAddr`／`radioSys.kernAddr` 不存在；解析用 47ee 2026-12-13 的真實輸出） |
| R7 | 就地套用失敗 → 退回重開一次；開機時 S11 照 R 寫（S1） | HP＋S1 | — | 由 S1（開機時 S11 照 R 寫）涵蓋；退回重開的路徑沿用 #551 的既有測試 |

## 5. openmanetd（§5.7）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| O1 | `batman-addr-defer why` 回 `ours`，任何狀態都 defer | AD：`dhcpconfigured` 為 0、1、檔案不在、試用與否 → `want=defer` | 今天 `dhcpconfigured=0` 且不在試用 → `why=-`、`want=stock` | 綠（`tests/463/addr-defer-463.sh` 24 例全過；舊的 `tests/prov-p1/addr-defer.sh` 改成新規則後全過，stock 的 reconcile 路徑已不可達，測試裡寫明） |
| O2 | 映像少了 hook 時 worker 會跑 → 出貨映像上的負向測試 | DV T-S1：送假的鄰居資料 → 位址不變（負向對照在私有 repo） | 拿掉 hook → 位址被改（私有 repo 的既有實驗） | 真機 |
| O3 | 精靈的 `SetupDnsmasqInstance`（`uci_dhcp.go:1052`）不可達 | 讀碼證明（呼叫處 `setup_phases.go:1042,1080` 只從精靈的 API 進）＋DV：openmanetd 只聽 loopback | — | 待寫 |

## 6. DHCP 不經 mesh（§5.3）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| P1 | `bat0` 上擋 UDP 67/68、546/547、ICMPv6 RA；三條路（forward、input、output）都擋；`eth0` 不擋 | DF：namespace 裡的 bridge，`bat0`／`eth0`／AP 三個 veth，各送一個 DHCP、DHCPv6、RA → 期望丟或過 | 今天沒有這張表 → 全過 | 表已寫（`batman-mesh-dhcp.nft`，bridge 家族，三條路）。**WSL 跑不了**：WSL 核心沒有 nft 的 bridge 家族（`add table bridge` → `Operation not supported`，2026-12-13 實測）→ 這個測試改在 CI（GitHub 的 Ubuntu runner，`ci.yml` prov-p1 job，sudo）跑：節點上沒有 python3。**CI 通過（`547dead4`，run 49126996727）：`DF-463 cases=14 fails=0`**。**更正（2026-12-13）**：節點核心 6.6 的 bridge 家族就在 `nf_tables` 裡（`nft_chain_filter.c:229`），不需要 `kmod-nft-bridge`（那個套件只帶 meta／reject／conntrack 三個模組，這張表都沒用）；47ee 上 `nft add table bridge` 成功、整個檔 `nft -c -f` rc 0（只驗不載入）。先前加的依賴已拿掉，韌體鎖檔不用改 |
| P2 | ping（ICMP）經 `bat0` 照樣通 | DF 同上 | — | 已寫（綠：ping 經 `bat0` 通，表載入後要仍然通） |
| P3 | 表不在時 `fwcheck.sh` 報 | DF：拿掉表 → 檢查失敗 | 今天沒有這一項 | `fwcheck.sh` 已加（綠：`tests/w439/fwcheck-439.sh` 15 例全過，含新的「mesh 表不在」）；`tests/463/fwcheck-463.sh`（真 nft）同 P1，在節點上跑 |
| P4 | 真機：過濾前後的 DHCP 紀錄（L1 的 NAK 消失）、含開機那幾秒 | DV T-P1 | 2026-12-13 的紀錄（`DHCPNAK … address not available`） | **真機通過（2026-12-13）**：表在 47ee、6c89 還沒有時，手機向 47ee 要 `10.41.0.115` 被 47ee NAK、被 6c89（經 eth 那條路，不經 bat0）ACK；拔掉 47ee 的網路線後，手機只從 47ee 拿到 `10.41.145.127`（47ee：DISCOVER→OFFER→REQUEST→ACK；6c89 沒有新紀錄；`bat0` 的 67/68 丟棄計數 1）。開機那幾秒沒有單獨量 |
| P5 | 真機：47ee 送 RA，6c89 熱點上的手機收不到 | DV T-P4 | 今天收得到（推論） | **測不到（2026-12-13）**：兩台都不送 RA（`dhcp.ahwlan.ra` 沒設；`bat0` 的 RA 丟棄規則計數兩台都 0；手機 wlan0 只有 link-local、沒有 IPv6 預設路由）→ 自然流量驗不了；要靠 P1 的封包測試（送假 RA），那個測試還沒在節點上跑 |
| P6 | 真機：手機拿 `10.41.128.0` 能上線（不行就 k 從 1 開始） | DV | — | 真機 |
| P7 | 租約 1h；手機換熱點後舊租約 1h 內放出 | DV T-P2 | 2026-12-13：12h | 部分：47ee、6c89 的 `dhcp-range` 都是 `…,1h`，手機的租約 `valid_lft` 從 3600 往下數（實測）；「舊租約 1h 內放出」沒有單獨量 |

## 7. 生命週期與中斷（§8、中斷表）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| L1 | 認領：同一次開機換成導出位址 | DV T-C1（boot id 不變、`ip addr` 是導出值） | 今天 openmanetd 約 125 s 後重開 | **真機通過（2026-12-13，6c89）**：恢復原廠 → `f1`、boot `c2496382` → App 認領（認領碼不經過我）→ 15:06:40 `apply claim: published without a reboot` → 同一個 boot `c2496382`、`valid`、`ip=10.41.109.138/16`（eth0 MAC 88:a2:9e:b5:6c:89 的導出值）、`start=58208`、`leasetime=1h`、`why=reserved`。47ee 走的是補寫（back-fill）那條：14:18:31 寫入 R、重開後 `10.41.72.239`（導出值） |
| L2 | 認領或重選後熱點手機多快恢復（A7，最壞約 10 h） | DV T-C2、T-V4：量時間；太慢則重起熱點 | 2026-12-13 沒有踢：重選後手機在 T1 起把續租**單播到舊位址**（沒人回），T2（約 50 分鐘）才廣播 → NAK → Android 自己斷 Wi-Fi（`reason=3 locally_generated=1`） | **綠（2026-12-14，47ee＋Galaxy S20）**：位址生效後 helper 請熱點所有用戶重連（hostapd ubus `del_client`，reason 3、不封鎖；`apkick.go`）。HP `apkick463_test.go` 5 例（位址改且生效後恰一次、只改 Wi-Fi 不踢、位址沒生效不踢、踢失敗不讓套用失敗、`get_clients` 解析與 MAC 檢查）；負向對照：拿掉呼叫 → `hotspot kicks 0, want 1`。真機第二輪：22:54:35.6 按重選 → 43.5 被熱點請下線 → 47.0 自己連回 → 47.4 要舊位址 `10.41.170.15` → NAK → DISCOVER → 51 ACK `10.41.201.223`（新範圍 `10.41.201.208–223`）：**斷線到新位址約 7.5 s、按下到新位址約 15.5 s**。第一輪手機沒自己連回：手機上 47ee 這個網路的「自動重新連線」是關的（設定頁顯示 `Auto reconnect turned off`），擁有者打開後第二輪自動連回。**殘留**：手機若關了自動重連，要手動連回（現場的 Samsung 會不會對沒有網際網路的熱點自己關掉，未知） |
| L3 | 升級（OTA）：R 沒有或不過 `ZoneOK` → 提交後補導出 | DV T-U1：overlay 放 `10.41.200.5`、R 清空 → 升級後位址在節點區 | 升級前：47ee 跑純 wsl.19（換過的檔案還原成 `/rom` 的），overlay 位址改 `10.41.200.5`、重開 → 舊 carried commit 23:12:32 `R now holds … address 10.41.200.5`（第三段 200，不過 `ZoneOK`） | **真機通過（2026-12-14，47ee，完整映像 `2.0.2-wsl.20+d0159d2.fw684de0c.bench`，root sysupgrade `v2-root-ota.sh`）**：試用開機（23:28:04，槽 B）位址 `10.41.200.5`（S11 照 R 寫；試用中不補寫）→ 23:28:50 `AC COMMITTED slot=B` → 23:29:11 `address: R had no address in the zones; derived from eth0 and written (applied at the next boot)` → 重開 → 23:30:48 `10.41.72.239`（導出值）、`start=37232`、租約 1h、bridge 表在、fwcheck 0、mesh 鄰居 1、ping 6c89 通。紀錄 `probes/app255/ota463-up1*.log`。**R 已在區內的升級**（23:53–23:56，wsl.19 → wsl.20 第二次）：試用與提交後都是 `10.41.72.239`，沒有補寫的紀錄（照用），`AC COMMITTED slot=B` 23:56:00；紀錄 `ota463-up2*.log` |
| L4 | 降版：另一槽的舊 overlay 把位址還原（殘留，記錄） | DV T-D1、T-D2 | — | **真機（2026-12-14，47ee，wsl.20 → wsl.19，root sysupgrade）：沒有還原**。sysupgrade 寫目標槽時 overlay 是新的（槽 A 先前保留過、位址 `10.41.200.5` 的 overlay 沒有留下）→ 舊 S11 在新 overlay 上照 R 寫：試用開機 23:35:59 槽 A `10.41.72.239`、`start=37232`（租約回到 12h、bridge 表不在＝舊映像的行為）→ 23:36:52 `AC COMMITTED slot=A` → 舊 carried commit 23:44:45 跑過（`cc-done`＝這次的 boot id）但沒有 `R now holds`（overlay＝R，沒東西寫）→ **T-D1 通過：R 不變、overlay＝R**。T-D2（未套用的重選被還原）：這條路上不會發生（新 overlay 由舊 S11 照 R 寫）；設計說的殘留只在「開回另一槽而保留舊 overlay」的路上，root 與擁有者的 sysupgrade 都不走那條；沒有另外造出那條路。root 路徑接受較舊的版本（沒擋降版；擁有者路徑由 S 鍵 6 決定，沒測）。紀錄 `ota463-down1*.log` |
| L5 | 重選中斷：寫 R 前／後、套用中斷電或 TERM → 開機 S11 照 R 寫 | HP 的故障注入（寫 R 後丟掉套用）＋S1；DV T-I1 斷電（Shelly，先問） | — | 單元：S1＋R5。**真機斷電通過（2026-12-14，47ee＝Shelly 10.0.1.13，先以 CPU 負載重新認定：3.1→5.3 W，.26 不動；擁有者同意「同意斷電測試」；47ee 跑 wsl.20 完整映像）**，腳本 `probes/app255/cut463.sh` 追節點 log、對到那一行就斷電 10 s：① **寫 R 之後、套用之前**：00:58:35.985 對到 `settings committed to R generation 208; applying it in this boot (starts in 3s)` 就斷 → App 顯示「換位址的結果不明（沒有收到節點的回覆）— 請重新整理看節點的位址」→ 開機 `306312d4` valid、核心＝uci＝`10.41.116.231`（新值）、`start=46336`、範圍 `10.41.181.0–15` 一致、R 第 208 代 → App 重新整理顯示 `10.41.116.231`；② **套用中**：01:01:49 對到 `apply: radio step` 就斷 → App 同一句 → 開機 `ea017601` valid、核心＝uci＝`10.41.57.166`（新值）、`start=37952`、範圍 `10.41.148.64–79`、R 第 210 代 → App 顯示 `10.41.57.166`。兩次都沒有半套的狀態、mesh 與 bridge 表在、擁有者備份 sha256 不變。TERM 中斷沒有另做（單元 R5 涵蓋「寫 R 後套用沒做」） |
| L6 | 靜默中的節點：別台不發節點區（兩區不相交） | CK Z4 的推論＋DV T-P3 | — | 真機 |

## 8. 安全（安全一節、STRIDE）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| X1 | 位址的決定不讀 alfred | 讀碼＋CK／HP：導出與亂數的輸入只有 MAC 與本機亂數（函式簽章沒有鄰居資料） | — | 由 X5（導出與亂數的程式不碰網路）＋介面（`DeriveAddr` 只吃 MAC、`RandomAddr` 只吃亂數來源）涵蓋 |
| X2 | 被攻破的 provd 偽造不了重選 | R1 | — | 待寫 |
| X3 | 別台在 mesh 上的假 DHCP、假 RA 到不了這台熱點的手機 | P1、P5 | — | P1、P5；開 PR 前的程式安全審查（2026-12-13，無 HIGH／MEDIUM）的 LOW-1：分片的 DHCPv6／RA 可以避開埠號規則 → 先加了「經 bat0 往 fe80::/10、ff02::/16 的 IPv6 分片一律丟」，**真機上發現它切斷 alfred**（UDP 16962，節點之間分片的單播；47ee 2026-12-13 一分鐘 50 個封包被丟）→ 拿掉，LOW-1 改記為已知殘留（Gluon 同樣有；RA 分片收方本來就丟，RFC 6980；剩分片的 DHCPv6，看收方手機） |
| X4 | 殘留照實寫：L2 鄰居用靜態 IP 佔位址；全網 ping 耗盡；卡片換板；重選讓 ATAK 存的伺服器位址失效 | App 的確認句（AP `TestRepickConfirmText`）；不另測 | — | 待寫 |
| X5 | 永久限制：認領、重選、導出不探測（不 ping、不 ARP） | CK／HP：導出與亂數函式不碰網路（沒有 socket 依賴；用 `go vet` 的 import 檢查） | — | 已寫（守門：main 上通過；突變（加一個 `net.Dial`）→ 失敗，已驗；`ckeys/noprobe463_test.go`） |

## 9. App（§4、依賴元件）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| A1 | 節點頁顯示讀回的位址（狀態回覆的新欄位；舊節點沒有就不顯示） | AP | — | 綠：node `TestStatusKey17Addr`、Rust `addr_of`（`tests/addr463.rs`）、Flutter 節點頁 `test/ui/addr_page_test.dart`；**真機（2026-12-13）**：手機上 A1E1 的節點頁顯示「位址 10.41.72.239」，與節點 `ip addr` 一致 |
| A2 | 重選的確認句寫出「這台若是 TAK 伺服器，隊員要改設定」 | AP `TestRepickConfirmText` | — | 綠：擁有者 2026-12-13 定在「更多」頁第一張卡、國家下面；確認句（Rust `REPICK_CONFIRM`，提到 TAK）；`test/ui/repick_page_test.dart`（列、套用中鎖住、確認頁） |
| A3 | 重選中顯示套用中（#551 的倒數）；結果以讀回為準 | AP | — | 綠：bridge `repick_reply_gives_the_address_and_the_wait`；`test/flows/repick_flow_test.dart` 6 例（就地、讀回不符、重開、卡住、拒絕、沒回）；頁面以讀回為準；**真機（2026-12-13）**：47ee 按下 14:54:42、14:54:57 頁面顯示「新位址 10.41.24.213」，節點同一個 boot `25435530`、`ip addr`、`dhcp-range` 都換了；6c89 15:14:39 按、15:14:54 顯示「新位址 10.41.32.73」 |

## 10. 合併（#463 驗收）

| 列 | 設計 | 測試 | 負向對照 | 狀態 |
|---|---|---|---|---|
| M1 | 兩組各自建立的節點合併後，節點位址與手機位址不重複；故意撞一次，重選解開；加一支持有位址的手機 | DV T-M1（要恢復原廠、重新認領：先問擁有者） | 今天：兩組都從 `10.41.1.1` 排 → 撞 | **部分（2026-12-13）**：做的是「恢復原廠、重新認領的 6c89 加入 47ee 的網路」（不是兩組各自建網再合）：合網後 47ee `10.41.24.213`、發 `10.41.172.176–191`；6c89 `10.41.109.138`、發 `10.41.227.96–111`，互 ping 通；手機在 47ee 熱點上持有 `10.41.145.127`。故意撞：用 ssh 把 6c89 改成 `10.41.24.213`（15:10），ssh 該位址回的是 6c89；App 在 6c89 的「更多」頁看到「現在 10.41.24.213」→ 換一個位址 → 「新位址 10.41.32.73」、同一個 boot、`apply settings: published without a reboot`。**新發現 M2**。兩組各自建網再合（第二支手機或第二組網）沒做。**兩組各自建網再合（2026-12-14，一支手機）**：手機上本來就有好幾個網路紀錄 → 6c89 離開、加入另一個網路 `bm-dc748304ed5e`（47ee 留在 `bm-94676ef40105`）→ 分開時 6c89 `nb=0`、互相不通，各自位址與範圍不重疊（6c89 `10.41.32.73`／`10.41.196.144–159`，47ee `10.41.57.166`／`10.41.148.64–79`）→ 6c89 離開再加入 `bm-94676ef40105`（01:35:58 App「已加入」）→ 兩台 `nb=1`、同一個 boot（沒重開）、位址與範圍都沒變、不重疊。兩個不同擁有者（兩支手機）各自建網再合沒做：位址只由各節點的 MAC 與 R 決定、和誰建網無關，所以位址的結果相同；兩支手機的路徑本身是 #255 的隊員路徑 |
| M2 | 撞號解開後，另一台（沒換的那台）多久連得到 | DV：記錄 batman-adv 分散式 ARP（DAT）表 | — | **真機發現（2026-12-13）**：6c89 換走後，6c89 的 DAT 仍記著 `10.41.24.213 → BCM2711-6c89_bat0`（它自己佔用那幾分鐘留下的），ARP 失敗、ping 不到 47ee；`batctl ping` 47ee 的 MAC 3/3 通。這筆在 5 分鐘到期（batman-adv 的 DAT 逾時）後消失，15:17:56 恢復（重選後約 3 分鐘）。**限制**：真的撞號解開後，最多約 5 分鐘別台可能還把舊位址送到換走的那台；記入設計的殘留。不加機制（等它到期即可；要加也只能是重選後送 gratuitous ARP，屬實作細節，下一輪再判） |
