# #439：節點上的網頁與 API 服務納入上鎖規則 — 設計 v3（凍結）

日期 2026-12-03。範圍：winson3QQ/Batman #439。審查等級 L3（依 `REVIEW.md` 的觸發條件：動到服務閘門、承載鍵、防火牆；第 1 輪 A-4）。
上游：#75 成果一「節點聽擁有者的，別人改不了」→ #439。基準：`docs/design/255-state-layout.md`（§6 服務閘門、§6.3 承載鍵，已審、不重審）。
私有 repo 的一張安全單（winson3QQ/Batman-P#15，內容不公開）同一趟實作；它的設計、審查意見與證據只放私有 repo，本文件只在 §4.6 留一個不含內容的指標。兩輪審查的紀錄也在私有 repo（內含未修弱點的討論）。
n證據檔的路徑（`evidence/v20/state-layout/…`）指的是私有 repo winson3QQ/Batman-P。

使用者決定（2026-12-03）：**A2** — 已認領的節點不跑網頁伺服器；管理與狀態都走 App；之後的擴充功能加在 App 與 provd 的動詞上。

## 0. v1 → v2 變更（第 1 輪審查，紀錄在私有 repo）

兩位都 APPROVE-WITH-CHANGES，沒有 BLOCKER。主要改動：

1. **多一層網路上的強制**（A-6、B-M1、B-M3）：橋那一側進節點的流量改成預設拒絕 + 允許清單（§4.4）。v1 只靠「服務不在聽」，而 openmanetd 的設定檔讀不到時會退回聽全部介面；有條件才監聽的服務（相機串流等）v1 也沒涵蓋。02 上試過可行（`evidence/v20/state-layout/probes/w439-deny-02.txt`）。
2. **拿掉 bench 旗標**（A-5）：uhttpd、ttyd 在所有映像、所有狀態都不起。bench 除錯用 SSH。
4. 補「App 通道不可用」的列（A-1）、測試不能變空（A-3）、狀態對照缺的列（A-12、B-m5）、第二個寫入者（B-m3）、另一槽是舊映像（B-m4）。
5. B-M2（SSH 是否只收金鑰）是誤報：02 上 `dropbear … -s -g`、`PasswordAuth='off'`（`evidence/v20/state-layout/probes/w439-r1-check-02.txt`）。

## 0b. v2 → v3 變更（第 2 輪審查，最後一輪；紀錄在私有 repo）與凍結

兩位都 APPROVE-WITH-CHANGES，沒有 BLOCKER；A 沒有 design MAJOR，B 的兩個 design MAJOR 以文字、探針與一個使用者決定關閉。2026-12-03 凍結。

1. `batman_input` 改成 **lo 以外所有介面**都套用允許清單，不依賴橋的名稱（B-2、A-5）。允許清單拿掉 udp 547（沒有監聽者）與 6969 的接收（節點不使用收到的位置多播；B-4），加上 wan 側 DHCP 用戶端要的 udp 68、546。
3. 健康檢查兩個表都看（B-10）。
4. 既有驗證工具要改的清單（A-1）；測項 W1、W12、C3 修正（A-6、A-7、B-8）；三條 input 鏈的順序更正（A-4）。
5. 公開版不寫私有單的內容（A-9、B-5）。

## 1. 問題（現況，實查）

兩台 bench 節點（02 = main 前一筆的 SL-4 映像、47ee = S8 映像；都已認領、判定 valid），唯讀、沒有嘗試登入。紀錄 `evidence/v20/state-layout/probes/w439-*.txt`。

- 橋 `br-ahwlan` 的 port 是 `bat0 eth0 phy1-ap0`；zone `ahwlan` 的 input / forward 是 ACCEPT。手機 AP、有線孔、mesh 是同一個 L2，每個服務三側都到得了（從有線側與另一台節點實測；AP 側未實測）。
- 對外監聽：dropbear 22；uhttpd 80 / 443；openmanetd 8080（網頁）、8081（TLS 網頁）、8087（API），全部聽 `0.0.0.0` / `::`；alfred udp 16962；dnsmasq；avahi；openmanetd udp 6969（位置多播）。
- 不登入的回應：`/`、`/cgi-bin/status`、`/cgi-bin/mesh` 200；`/cgi-bin/bundle` 200，90–107 KB（dmesg、logread、join.log）；LuCI 403；8080 200（網頁外殼）；8087 401。
- 登入之後：rpcd 的 `login root` 是 read `*` write `*`；openmanetd 的 API 有 `SysupgradeService`（StartUpgrade、StartLocalUpgrade、PerformFactoryReset）。兩者都用 root 密碼，不需要擁有者金鑰。
- 服務閘門（`gate.sh`）的 web 類（uhttpd rpcd ttyd tailscale）只看「判定是 valid」。認領之後沒有其他限制。

缺口：`255-threat-model.md` 的 T-ND9（橋上的維護服務，每台節點都到得了）與 R118（給 shell、改設定或讀管理狀態的介面，不持有該節點權限的人到不了）目前不成立。

## 2. Prior art

- **接管後本機管理介面消失或縮成狀態頁**：Meraki（本機狀態頁可關；關掉後雲端連不上只能恢復原廠）、Aruba Instant On（本機與雲端管理二選一）、Zyxel Nebula；Starlink、eero 只用 App（後兩者來源為搜尋摘要 / 第三方，未核對）。
- **ETSI EN 303 645 V2.1.1**：5.6-1「All unused network and logical interfaces shall be disabled.」；5.6-2 未驗證的揭露降到最少；5.5-5 能改安全設定的功能必須先驗證。
- **服務不啟動而不是擋 port**：OpenWrt 的作法是 init 不啟動（procd）；綁位址是 uhttpd `-p [addr:]port`、各服務自己的 listen 設定。
- 本設計照第一種模式（接管後只留 App 一條管理通道）。差別：未認領時也不開網頁（基準 §6 已定：F1 不起 web 類），認領走 BLE。
- 來源：Meraki https://documentation.meraki.com/General_Administration/Tools_and_Troubleshooting/Using_the_Cisco_Meraki_Device_Local_Status_Page ；Aruba Instant On https://instant-on.hpe.com/techdocs/en/content/get-started/switch-local-mode.htm ；ETSI https://www.etsi.org/deliver/etsi_en/303600_303699/303645/02.01.01_60/en_303645v020101p.pdf ；rpcd https://github.com/openwrt/rpcd/blob/master/session.c ；uhttpd https://github.com/openwrt/uhttpd 。
- 專利：查詢中沒有遇到主張「接管後關閉本機管理介面」的專利。US 10,623,251（Cisco，“Private network driven hosted network device management”）出現在結果中，沒有讀它的主張，相關性未確認 —— 交使用者判斷是否需要查。沒有做專門的專利資料庫檢索。完整紀錄在私有 repo（`evidence/v20/state-layout/w439/platform-survey.md`）。

## 3. 現成平台對照

| 需要 | 平台現成的 | 用不用 |
|---|---|---|
| 網頁伺服器不提供服務 | procd init 不啟動；我們已有的 `batman_gate`（rc.common 內） | 用：把 uhttpd、ttyd 的閘門規則改成「不起」 |
| openmanetd 的網頁與 API 不對外 | openmanetd 自己的設定鍵 `openmanetFrontendHostPort`、`frontend.tlsHostPort`、`openmanetAPIAddress`（1.3.10 `internal/config/config.go:554-582`） | 用：三個都設成 `127.0.0.1`；由既有的承載鍵（converge 每次開機寫 `config.yml`）管 |
| LuCI 唯讀 | rpcd ACL、`luci-app-acl` | 不用：唯讀的 read 範圍含設定備份下載與檔案列表（luci-mod-system、luci-base 的 ACL），LuCI 維護者稱預設部署以 root 身分執行；它不是安全邊界。A2 之後沒有 LuCI，這條不需要 |
| 進節點的流量預設拒絕 | fw4 / nftables：zone 的 input 政策加允許規則；我們已有的 `ruleset-post` 載入點（`batman-http.nft`） | 用（v2）：rom 的 nft 檔，橋那一側預設拒絕 + 允許清單。放 rom 而不放 uci firewall，是因為 uci 在 overlay、不是承載鍵，rom 檔不會被執行期改掉 |

來源：rpcd ACL 的模型 https://github.com/openwrt/rpcd/blob/master/session.c ；LuCI 的 ACL 檔 https://github.com/openwrt/luci/tree/openwrt-24.10 （`modules/luci-base`、`modules/luci-mod-system` 的 `acl.d`）；LuCI 維護者的說明 https://lists.openwrt.org/pipermail/openwrt-devel/2026-July/044942.html ；openmanetd 的設定鍵是節點映像所用的 1.3.10 原始碼。

結論：採用平台現成的做法（init 不啟動、服務自己的監聽設定）與既有的閘門、承載鍵，沒有新增機制。

使用者決定 2026-12-03：A2（已認領節點不跑網頁伺服器；管理與狀態走 App）。先查過 #403、#390、#382、#392、#393、#14、#52，沒有一張需要節點上的網頁。

## 4. 設計

### 4.1 規則表

「valid」＝已認領或網路成員（F3、F4）。「非 valid」＝F1、factory-pending、F5。規則不分量產與 bench 映像。「到得了」指從橋那一側（手機 AP、有線、mesh）。

| 服務 | Port | 非 valid | valid | 驗證 | 進去之後能改什麼 | 本單改不改 |
|---|---|---|---|---|---|---|
| uhttpd（首頁、狀態頁、全隊頁、診斷包、LuCI、`/ubus`） | 80、443 | 不起 | **不起** | — | — | 改（今天 valid 會起） |
| ttyd | 7681 | 不起 | **不起** | — | — | 改 |
| rpcd | 無（只有本機 ubus socket） | 不起 | 起 | 本機 root | 本機 ubus；對外的入口是 uhttpd 的 `/ubus`，已關 | 不改（openmanetd 要 `ubus call iwinfo`） |
| openmanetd 網頁、TLS 網頁、API | 8080、8081、8087 | **只聽 127.0.0.1**（F5 時 openmanetd 不起） | **只聽 127.0.0.1** | root 密碼（只有本機到得了） | 本機 root 本來就能做的事 | 改 |
| openmanetd 位置多播 | udp 6969 | 同上 | **只送出**；接收被 `batman_input` 丟掉（允許清單沒有 6969，`feed/batman-prov/files/batman-input.nft:22-23`；節點不使用收到的位置多播，B-4） | 無（ATAK 的 SA 多播） | 無設定寫入 | 接收：改（上面第 1 點）；送出：不改 |
| provd（App 通道） | BLE；8095 只在批次作業時、只收手機 AP 來的 | 依基準設計 | 依基準設計 | Noise + 擁有者 / 成員金鑰 | 動詞表（R116） | 不改 |
| dropbear | 22 | 不起（bench：lab 公鑰） | 起，只收金鑰（02 實查：`-s -g`、`PasswordAuth=off`、`RootPasswordAuth=off`） | 擁有者設的 SSH 公鑰 | root（S-A） | 不改 |
| 有條件才監聽的服務：mediamtx、camera-onvif-server、rpi-camera-services、radius（02 上行程在、目前沒有監聽） | 接上相機等才有 | 到不了（§4.4） | 到不了（§4.4） | — | — | 改（由預設拒絕涵蓋）；要不要從映像拿掉屬 #217 |
| 允許清單以外的任何 port | — | 到不了 | 到不了 | — | — | 改 |
| dnsmasq | 53、67 | 起 | 起 | 無 | 無 | 不改 |
| avahi | 5353 | 起 | 起 | 無 | 無 | 不改 |
| alfred | udp 16962 | 起 | 起 | 無（mesh 內的節點資料交換） | 見 §4.6 | 見 §4.6 |
| tailscale | — | 不起 | 起（init 目前 disabled、`blos.enable: false`，實際沒在跑） | tailnet | — | 不改；BLOS 啟用時另開單決定 |
| 酬載（OTS） | 8088、8089、8443 | 不起 | 起 | 酬載自己的（TAK 憑證 / OTS 帳號） | 酬載自己的資料 | 不改；bench 沒有映像，未測 |

權限收回：量產節點上沒有網頁登入，擁有者或成員被移除時沒有網頁權限要收。SSH 公鑰的收回是既有規則（K17），不變。

### 4.2 閘門：uhttpd、ttyd 改成新的一類

`gate.sh` 的 `_bg_class`：

- `uhttpd | ttyd` → 併入既有的 `off` 類（和 dpp-handler 同一類：任何判定、任何映像都拒絕）。
- `rpcd | tailscale` → 留在 `web`（規則不變：valid 才起）。

- helper 的 `gatedServices`（`s89.go:131`）清單已含 uhttpd、ttyd，第二段改判定後照閘門 start / stop，不用改。
- bench 映像沒有例外（第 1 輪 A-5：R118 只允許開發版保留 shell）。要看狀態用 SSH 跑 `halow-status`。

`/www` 的檔案（狀態頁、全隊頁、診斷包 CGI、LuCI）留在映像裡，量產上沒有伺服器提供。#254 D19 的「網頁診斷包門檻」因此不需要另外實作：任何映像上都沒有伺服器。#439 那一格改寫成這個結論。

### 4.3 openmanetd 只聽本機

承載鍵（`ckeys/files.go` 的 `omManaged` / `omKeys`）多管三個鍵，所有判定都相同：

```
openmanetFrontendHostPort: "127.0.0.1:8080"
openmanetAPIAddress: "127.0.0.1:8087"
frontend:
  tlsHostPort: "127.0.0.1:8081"
```

- converge 每次開機寫入、讀回驗證（既有流程；寫不了 → `f5 internal`）。
- 前端連 API 用的 `openmanetCommsAPIAddress` 預設就是 `http://127.0.0.1:8087`，不動。
- bench 映像也一樣只聽本機；要看 openmanetd 的網頁用 `ssh -L`。
- **這一層會 fail-open**（第 1 輪 B-M1）：openmanetd 編譯進去的預設值是 `0.0.0.0`，config.yml 解析失敗（`cmd/root.go:94` 忽略讀檔錯誤）、上游改了鍵名、或環境變數覆蓋時，三個鍵不生效，而 converge 的讀回只比對檔案內容，照樣通過。openmanetd 自己也會重寫 config.yml（`internal/config/persist.go` 的幾個 Persist 函式，非原子寫入）。所以綁本機只是第一層，強制靠 §4.4。
- `frontend` 區塊整塊由 converge 寫（裡面另兩個鍵 `tlsCertFile`、`tlsKeyFile` 回到預設空值 = 自簽）。

### 4.4 橋那一側進節點的流量：預設拒絕 + 允許清單

rom 新增 `/usr/share/nftables.d/ruleset-post/batman-input.nft`（和 `batman-http.nft` 同一個載入點、同樣「先刪再建」的寫法，reload 不會重複）：

```
add table inet batman_input
delete table inet batman_input
table inet batman_input {
	chain input {
		type filter hook input priority 5; policy accept;
		iifname "lo" accept
		ct state established,related accept
		meta l4proto { icmp, ipv6-icmp, igmp } accept
		tcp dport { 22, 53, 8095 } accept
		udp dport { 53, 67, 68, 546, 5353, 16962 } accept
		counter drop comment "batman-input: default-deny"
	}
}
```

- 管的是從 `lo` 以外任何介面進到節點自己的流量（橋、直接從 `wlh0` / `bat0` 來的 link-local、`docker0`、wan、zone `lan`），不依賴介面名稱。轉送（含酬載的 DNAT：8088、8089、8443 走 forward）不受影響。udp 68 / 546 是 wan 側 DHCP 用戶端收回應用的（fw4 原本只對 wan 放行；這裡對所有介面放行，節點上只有用戶端在聽）。容器經 `docker0` 到主機只剩 DNS 與 SSH。
- **三條 input 鏈的關係**（第 2 輪 A-4）：`batman_http_in`（priority -10）、fw4（0）、`batman_input`（5）各自是獨立的 base chain；一條 accept 不會跳過其他條，任何一條 drop 就丟棄。所以要讓一個 port 從網路上到得了，必須改 `batman_input` 的允許清單 —— 在 uci firewall 加放行規則沒有用。
- 驗證工具需要的 port（iperf 的 5399、公鑰探針的 2222）不進允許清單：工具在測試期間自己加一條臨時規則、結束移除。
- 8095 在這裡放行，仍受 `batman_http_in` 的規則限制（只收手機 AP 來的）。
- 允許清單就是 §4.1 表裡「留著」的那幾項；清單以外的東西（openmanetd 設定失效後的 8080 / 8081 / 8087、相機串流、之後誤開的任何服務）從網路上到不了。
- 所有判定、所有映像都一樣（rom 檔）。
- **表沒載入時**（fw4 載入失敗 = 整個防火牆都沒有）：`halow-status` 多一項檢查「`batman_input` 與 `batman_alfred_out` 兩個表存在且各有它的那一條規則」，不在 → 健康等級 WARN，而且排在其他 WARN 之前（判定行只列第一個原因；第 2 輪 B-3）；`batman-autocommit` 的 `health_ok` 也看這一項，所以表載不起來的新映像不會被提交（試用退回）。已提交的節點上表不見了 → 只有回報（擁有者從 App 的 `health` 看到），沒有自動動作。
- 02 實測（scratch 表、240 秒自動移除）：mesh 鄰居、alfred 資料、SSH、ping 正常；被丟的只有我從 PC 打的 80 / 8080 / 8087 與 PC 的 NetBIOS（udp 137）。**沒測到的**：手機經 AP 拿 DHCP 與走 8095、IPv6 的 DHCPv6、ATAK 的位置多播進來、酬載的 DNAT —— 列入 W 與到場測項。

### 4.5 文字與文件

- `halow-status` 那一行「report bundle: /cgi-bin/bundle」改成指向 App 的診斷頁。
- SL-4 設計 §4.4 寫「網頁狀態頁與診斷包有原因」：量產上改由 App（`status.get` 的 `health` / `storage`）與燈號提供；SL-4 設計檔與狀態圖 S-p6 列補一句。
- `docs/design/255-state-layout.md` §6 的閘門表更新 uhttpd、ttyd 兩格。

### 4.5a 驗證用的工具

`scripts/dv/` 裡用到網頁的單元（`prov-bundle-gate-254.sh`、`state-layout-255.sh` 內的 curl）：改成確認連線被拒，需要網頁內容的步驟改用 SSH 跑 `halow-status`。`gate-255.sh` 裡拿 uhttpd 當樣本測 fail-closed 的案例（:57-83）改用 rpcd，否則 uhttpd 永遠被拒、那些案例變成空測（第 1 輪 A-3）。

### 4.6 私有 repo 的同趟修正

winson3QQ/Batman-P#15 的處置在同一個 PR 群實作；設計、測試與證據只放私有 repo。公開側看得到的只有兩處程式：

- `batman-input.nft` 的第二個表 `batman_alfred_out`：只有 root 送得出 alfred 的封包（udp 16962）。
- `/usr/libexec/batman-addr-defer` 多一個條件：已經拿到位址的節點（`openmanetd.config.dhcpconfigured=1`），openmanetd 的位址保留功能保持關閉（和未提交的試用期間同一個開關）。連帶的行為改變：這樣的節點不再自動重選位址；位址怎麼配的根本改法在 #463，App 的提示與重選功能在 #255 ⑦。

## 5. 擁有權

| 資源 | 唯一寫入者 | 讀者 |
|---|---|---|
| `gate.sh`（rom） | 映像建置 | rc.common、helper、converge 的讀回檢查 |
| `batman-input.nft`（rom） | 映像建置 | fw4；halow-status 與 autocommit 檢查表是否存在 |
| `/etc/openmanetd/config.yml` 的 auth / setup / terminal / 三個監聽鍵 | converge（helper，S11，每次開機）。**第二個寫入者**：openmanetd 自己在執行期會整檔重寫（Persist 函式；GNSS、comms、BLOS 等設定被改時）。這是既有狀況、不是本單新增；本單不依賴這個檔保持正確（§4.4 是強制層） | openmanetd |
| uhttpd、ttyd 的行程 | procd（經閘門） | — |

config.yml 有兩個寫入者（上表），其餘資源各一個。

## 6. 契約

| 介面 | 寫 / 讀 | 有效 | 缺少、過期、格式錯 | 誰寫得了 |
|---|---|---|---|---|
| `batman_gate uhttpd|ttyd` 的回傳 | gate.sh / rc.common、helper | 每次 start、reload | 判定缺少或不是這次開機 → 拒絕（fail-closed，既有） | — |
| `batman_input` 表 | fw4 載入 / 核心、halow-status、autocommit | fw4 每次（重新）載入後 | 表不在 → 網路層沒有強制（fail-open），由健康檢查報出、試用中的映像不提交 | root |
| config.yml 的三個監聽鍵 | converge / openmanetd | 每次開機 S11 之後 | 寫不了或讀回不符 → `f5 internal`（openmanetd 不起，既有）；鍵不在（舊映像寫的檔）→ S11 補上；檔案在但 openmanetd 讀不進去 → 退回 0.0.0.0（fail-open），由 §4.4 擋 | root |

## 7. 指令 × 欄位

本單沒有新增或修改動詞，也沒有新增 R 的欄位。存放的值只有下面三項：

| 欄位 | 寫入者 | 秘密 | 來自網路 | 可退回 |
|---|---|---|---|---|
| config.yml 的三個監聽鍵 | converge（rom 常數，和 `auth.enable` 同一類） | 否 | 否 | 隨槽：每個槽的 rom 決定，S11 每次開機重寫 |
| `batman-input.nft` 的允許清單 | 映像建置（rom） | 否 | 否 | 隨槽 |
| gate.sh 的類別表 | 映像建置（rom） | 否 | 否 | 隨槽 |

## 8. 功能 × 功能

| 功能 | 交互 | 結果 |
|---|---|---|
| OTA 試用 | 新映像第一次開機就不起 uhttpd；autocommit 的健康檢查不看 uhttpd（`health_ok` 不含它，實作時以測試確認） | 提交不受影響 |
| 退回舊映像 | 舊槽的 rom 是舊規則：uhttpd 會起、沒有 `batman_input` 表。overlay 隨槽，舊槽的 config.yml 沒有三個監聽鍵 → openmanetd 聽 0.0.0.0 | 回到舊行為，符合「回到之前的狀態」（W6 同時看 uhttpd 與 openmanetd 的監聽） |
| 降到沒有這個改動的映像 | 同上 | 無殘留影響 |
| SL-4 的狀態可見度（§4.4） | 網頁狀態頁在量產上不存在 | 擁有者從 App 與燈號得知；見 §4.4 |
| 全隊頁（`/cgi-bin/mesh`）向別台抓 `status?json` | 沒有 uhttpd | 這一頁不再有人提供；全隊狀態在 App |
| openmanetd 位址保留、GNSS、位置多播 | 不經 8080 / 8087 | 不受影響（假設 A3，真機驗） |
| 第二段判定（pending → F1 / F5） | helper 照閘門 start / stop | uhttpd 在任何判定都不起 |
| App 通道不可用（BLE 卡住、provd 起不來） | autocommit 的 BLE 健康檢查只警告不擋（`batman-autocommit:586-594`，等 Pi 4 BT UART 問題修掉）；A2 之後沒有網頁可退 | 擁有者剩下：SSH（之前用 App 設過公鑰才有）、燈號、reset 鍵長按重開、未提交時自動退回舊槽。**這是 A2 的代價**；把 BLE 檢查改成會擋記到 #255 ⑧（v3.0 前要完成），報告使用者 |
| 另一槽是本改動之前的映像 | F5 自動換槽或手動換槽後，跑的是舊 rom 的規則 | 網頁與 0.0.0.0 監聽回來，直到兩個槽都是新映像（第 1 輪 B-m4）；v3.0 出貨映像兩槽相同 |
| `batman-http.nft`（8095） | 各自獨立的 base chain：`batman_http_in`（-10）先過濾，`batman_input`（5）對 8095 放行 | 不變；helper 依註解檢查 `batman-http` 規則的邏輯不動 |
| 酬載的 DNAT（OTS） | 走 forward，不經 input | 不受影響（bench 無映像，未測） |

## 9. 生命週期

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 安裝 / 第一次開機（未認領） | web 類不起 | 相同；openmanetd（F1 會起）只聽本機 | G1、C1；到場 D2 |
| 開機（已認領） | uhttpd 起、openmanetd 聽全部介面 | uhttpd 不起、openmanetd 只聽本機 | G2、C1、W1–W3 |
| 正常關機 / 重開 | — | 每次開機結果相同 | W4（重開 5 次） |
| 升級（OTA 到本映像）與提交 | — | 試用開機即套用；提交 | W5 |
| 退回 / 降版 | — | 舊行為回來 | W6 |
| uhttpd 被手動 start（root） | 起 | 閘門拒絕（所有映像） | G2、W7 |
| 防火牆重載（`fw4 reload`、network 重啟觸發） | — | 表先刪再建，規則數不變 | W10 |
| crash / crash loop | procd 重啟 uhttpd | 沒有 instance | 不適用 |
| 斷電 | — | 無新的持久狀態（config.yml 每次開機重寫） | C2 |
| 依賴重啟：openmanetd 重啟 | 重新聽 0.0.0.0 | 讀同一份 config.yml，仍只聽本機 | W8 |
| 依賴重啟：rpcd、network | — | 不影響 | 不適用 |
| 平台：Pi 4 / Pi 3 / CM4 | — | 程式不分板子 | G、C 離線；Pi 4 真機 |

## 10. 節點狀態圖對照

對照 `lifecycle-states-v3.md`（§2 主狀態、§4 旁支、§5 轉移）。

| 狀態 / 轉移 | 網頁與 API | 擁有者看到 / 能做 |
|---|---|---|
| F1 未認領 | uhttpd 不起（不變）；openmanetd 起，只聽本機 | 用 App 經 BLE 認領；沒有網頁 |
| F1 → F3（認領） | 判定變 valid 後 uhttpd 仍不起（今天會起） | App 顯示已認領；不會多出一個網頁入口 |
| F3 已認領 | uhttpd、ttyd 不起；openmanetd 只聽本機 | 管理走 App；SSH 用自己設的公鑰 |
| F3-li 上鎖未完成 | 同 F3（閘門只看判定） | 用 `claim.replay` 補完，和網頁無關 |
| F4 網路成員 | 同 F3；mesh 上的別台也到不了這台的網頁 | 成員用 App 看自己那台的狀態（R68） |
| F5 無效 | uhttpd 不起、openmanetd 不起（不變） | 紅燈；依原因處理 |
| F6 恢復原廠中 | 不變（沒有本單的持久狀態要清） | 回到 F1 |
| 試用槽（S-slot） | 新映像的規則從第一次開機生效；未提交退回 → 舊槽的規則 | 退回後舊映像的網頁回來（舊映像本來就有） |
| S-p6（資料區不可用） | 不變；原因不再有網頁可看 | App 的 `health` / `storage` 與紅燈 |
| S-bench | 和量產相同（沒有例外） | 我們用 SSH（lab 公鑰） |
| S-bypass（`batman_bypass=1`） | 上鎖：閘門拒絕全部受閘服務；`batman_input` 表照常載入 | 量產上什麼都不開 |
| S-ota / S-slot（試用） | 表沒載入的新映像 `health_ok` 不過 → 不提交、退回 | 更新失敗的原因在 autocommit 紀錄 |
| S-chip（晶片凍結） | 和網頁無關 | 不變 |
| F7 / F8（轉換中）、F9（暫停） | 閘門只看判定；`batman_input` 與監聽鍵不分狀態 | 不變 |
| T11（換卡 / 重燒） | 新卡 = 新映像的規則 | 不變 |
| S-root | 有 root 的人可以自己起任何服務 | 屬 S-A，不是本設計擋的對象 |

狀態圖要改的地方：S-root 列裡的「LuCI」不再是入口；S-p6 列的「網頁狀態頁」改成 App。

## 11. DFD 與信任邊界

依 `docs/design/255-threat-model.md` §2、§5.6。

- 觸及的邊界：**B11**（手機 AP 的用戶端 ↔ 節點 LAN：AP、有線、bat0 同一個橋）、**B12**（節點 ↔ 節點）、**B15**（節點上其他本機程式）。
- 移除的資料流：B11 / B12 上到 uhttpd（80、443）與 openmanetd（8080、8081、8087）的 HTTP；B15 的容器經 `docker0`（172.17.0.1）到主機 8080 / 8087 的 HTTP（綁本機後也到不了；第 1 輪 B-m8）；B11 / B12 上到允許清單以外任何 port 的流量。
- 觸及的流程：**F12**（成員看自己那台的狀態：只剩 App 一條路）、**F14**（更新：openmanetd 的 `SysupgradeService` 從網路到不了，更新只剩擁有者簽章的 OTA）、**F11**（恢復原廠：`PerformFactoryReset` 從網路到不了）、**F5**（移除人：沒有網頁權限要收）。
- 沒有新的資料流、行程或資料儲存。新元素：一個 rom 的 nft 表。
- 留下的對外輸入：provd（BLE、8095）、dropbear、dnsmasq、avahi、alfred、酬載的 port。6969 位置多播只往外送，節點不收（2026-12-14 更正：原本列在這裡、規則表也寫「送出與接收」，與第 1 點和 `batman-input.nft` 矛盾）。

## 12. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | openmanetd 需要 rpcd（`ubus call iwinfo`） | 原始碼 grep：`ubus call iwinfo info / devices`、`network.wireless status`、`dnsmasq.leases` |
| A12 | 既有驗證工具受影響的清單（第 2 輪 A-1，審查者讀出）：`addr-defer-254.sh:20` 的斷言與新條件相反、reconcile 的白箱測試前提改變、iperf 5399 與 2222 公鑰探針被預設拒絕、`mesh-console-14`、`survey-web` 用到網頁 | ⚠️ 我沒有逐一重讀；實作時逐一改並跑過 |
| A2 | 三個監聽位址由 config.yml 決定 | `internal/config/config.go:554-582`；**02 實測**：設成 127.0.0.1 後三個 port 只在本機，PC 連不上，`ubus call iwinfo` 與 mesh 鄰居正常，已還原（`evidence/v20/state-layout/probes/w439-a2-bind-02.txt`）。openmanetd 整檔重寫時是否保留這三個鍵：⚠️ 未驗（C3） |
| A3 | openmanetd 的位址保留、GNSS、節點資料交換不經 8080 / 8087；節點之間沒有互連這兩個 port | 原始碼的 HTTP client 只有 sysupgrade 下載、whisper 模型、前端 → 本機 API；02 單台試過 mesh 正常；⚠️ 位置多播：試的時候 20 秒 0 個封包，沒有改動前的基準，無結論（W8 先量基準） |
| A4 | 沒有本機程式用節點的非 loopback 位址連 8087 | `/etc`、`/usr/lib/batman`、halow-status grep 無 8087；⚠️ 同 A3 一起驗 |
| A5 | autocommit 的健康檢查不依賴 uhttpd | `batman-autocommit:499-548`（審查者 A、B 都讀過：只看 provhelper、provd、mesh） |
| A6 | App 不連節點的 `/cgi-bin/` | `app/` 的 Dart 檔 grep 無 `cgi-bin`；全隊狀態頁、診斷頁存在（`team_status_page.dart`、`diag_page.dart`）；⚠️ 沒在手機上實際開 |
| A7 | 02 上預設拒絕的允許清單足夠：mesh、alfred、SSH、ping 正常 | `evidence/v20/state-layout/probes/w439-deny-02.txt`（90 秒）；⚠️ 手機 AP 的 DHCP 與 8095、DHCPv6、位置多播、酬載 DNAT 未測 |
| A10 | `dropbear` 只收金鑰 | `evidence/v20/state-layout/probes/w439-r1-check-02.txt` |
| A11 | 相機等服務目前沒有監聽 | `evidence/v20/state-layout/probes/w439-node-02.txt` 的監聽清單 + `w439-r1-check-02.txt` 的行程清單 |
| A8 | ttyd 目前 init enabled 但沒有行程 | 02：`ttyd: enabled`、ps 無 ttyd |
| A9 | ~~驗證工具與每日驗證沒有其他地方依賴節點網頁~~ **不成立**（第 2 輪 A-1），見 A12 | — |

## 13. STRIDE

| 對象 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B11 / B12 → uhttpd | 入口移除 | 入口移除（LuCI 寫設定） | 量產上沒有網頁登入可記（R119 的 web-admin 登入一項不適用） | 診斷包、狀態頁不再對未驗證者揭露（R125、5.6-2） | 入口移除 | root 密碼登入 = root 的入口移除（R118、R82） |
| B11 / B12 → openmanetd 8080 / 8081 / 8087 | 同上 | 韌體更新、恢復原廠的 API 外部到不了 | — | 儀表板狀態（今天不登入可讀）外部讀不到 | 外部無法對登入做嘗試 | 同上 |
| B15 本機非特權程式 → 127.0.0.1:8087 | 仍可連，要 root 密碼 | 同左 | — | `GetDashboardStatus` 不登入可讀（本機） | 可對登入做嘗試（本機） | 密碼 24 字元隨機；殘留風險，見 §14 |
| `batman_input` 表 | — | rom 檔；執行期 root 可 `nft delete`（S-A） | 丟棄有計數 | — | 表不在 = 沒有強制，由健康檢查報出 | — |
| 閘門類別表 | — | rom 檔；overlay 蓋掉會被讀回檢查抓到（既有） | 拒絕有 log | — | — | — |

## 14. 安全

- **資產**：節點的控制權（設定、韌體、恢復原廠）、診斷資料（系統紀錄）。
- **行為者**：
  - 遠端 / 同網段（AP 用戶端、有線、別台節點、被移除的前成員）：網頁入口全部移除。滿足 R46、R103、R118；T-ND9 中 LuCI、狀態頁、全隊頁三項消失（SSH 仍在，依金鑰）。
  - 本機非特權程式：到得了 127.0.0.1 的 openmanetd，需要 root 密碼；不登入只讀得到儀表板狀態。這是殘留風險：要再收緊得改 openmanetd（unix socket 或關閉前端），不在本單。
  - 被攻破的 root、拿得到卡的人：S-A，擋不住（可自己起服務、改 config.yml；下次開機 converge 改回）。
  - 供應鏈：不變。
  - 我們自己的錯：之後的映像多開了一個服務、或上游 openmanetd 改了鍵名 → 允許清單以外的 port 從網路上到不了（§4.4）；監聽清單的測試（W1）會 FAIL。
- **攻擊面增減**：從網路上到得了的 port 從「所有在聽的」變成允許清單（tcp 22、53、8095；udp 53、67、68、546、5353、16962）。沒有新增輸入。
- **權限**：沒有新的特權程式。
- **秘密**：沒有新的秘密。root 密碼不再有網路上的用途（SSH 是金鑰）。
- **失敗模式**：閘門 fail-closed（判定不明 → 不起）。兩處 fail-open，都有理由與偵測：(1) openmanetd 讀不進監聽鍵 → 退回 0.0.0.0，由 `batman_input` 擋；(2) `batman_input` 沒載入 → 沒有網路層強制，健康檢查報出、試用映像不提交。兩層同時失效才會回到今天的暴露。
- **驗證（負向測試）**：W1–W3、W11（見 §15）；同樣的測試在本改動前的映像上得到 200 / 401（負向對照）。SSH：dropbear 帶 `-s -g`（02 實查），W1 加一條「密碼登入被拒」。
- 另兩條免登入的 openmanetd 路徑（`SetupService/GetSetupStatus`、`ApplySetup`，`middleware.go:137-148`）靠 `setup.enabled: false`；和監聽鍵同一個檔，同樣由 §4.4 兜底。

涉及的需求：R46、R82、R103、R116（沒有新請求類型）、R118、R119、R125。

## 15. 測項

離線（先寫，現行 main 上要 FAIL）：

- G1 `gate-255.sh`：既有的 fail-closed 案例改用 rpcd 當樣本（判定缺少 / 過期 / 格式錯 → 拒絕；valid → 放行），確保這些案例仍有鑑別力。
- G2：uhttpd、ttyd 在 valid 拒絕（今天放行 → FAIL），在 f1 / factory-pending / f5 拒絕；bench rom 上也拒絕。
- G5：rpcd、tailscale 在 valid 仍放行；openmanetd、dropbear、payload 類規則不變（回歸）。
- C1 `ckeys` Go 測試：三個判定下 config.yml 都含三個 127.0.0.1 鍵；原檔有 `frontend:` 區塊、0.0.0.0 的值、或鍵名大小寫不同（viper 不分大小寫，`omWith` 分）時結果仍只有一份生效的鍵；其他頂層鍵原樣保留。
- C2：寫到一半中斷（既有 tmp → rename 流程）不留半個檔。
- C3（真機）：經 openmanetd 自己的設定寫入（例如改 GNSS 設定觸發它整檔重寫）之後，看三個監聽鍵還在不在；不在也不算失敗（§4.4 兜底、下次開機 S11 補回），結果記進文件。
- N1：`nft -c -f batman-input.nft` 通過；載入兩次後規則數不變（先刪再建）。
- H1：`halow-status` 的防火牆檢查 —— 表在 → 無訊息；表不在或少了 default-deny 那條 → WARN；`health_ok` 回不健康（修改前沒有這項檢查 → FAIL）。

真機（02 與 47ee，完整映像）：

- W1 **監聽清單**（節點上 `netstat -lntup`）：非 loopback 的 TCP / UDP 監聽必須全部在允許清單內（avahi 的臨時 udp port 以「行程是 avahi-daemon」認定），清單外出現任何一筆就 FAIL；8080 / 8081 / 8087 只在 127.0.0.1；80 / 443 / 7681 沒有人聽。清單讀不到（工具錯誤、空輸出）→ FAIL。另：對 22 以密碼登入被拒。
- W2b 從另一台節點對這台 `wlh0` 的 IPv6 link-local 直接連 80 / 8080 / 8087（不經橋）：不通。容器側（`docker0`）：bench 沒有映像，未測。
- W2 **從外面掃**（PC 有線側；02 ↔ 47ee。兩台 bench 之間有線也相通，所以另做一次拔掉 02 的網路線、只剩 HaLow 的 mesh 側）：TCP 1–10000 與允許清單的 UDP，只有允許清單回應；80 / 443 / 8080 / 8081 / 8087 的結果必須是「逾時或被拒」而且同一次掃描裡 22 有回應（證明主機到得了，不是整台不通）。負向對照：`evidence/v20/state-layout/probes/w439-http-wired.txt`（改動前 200 / 401）。
- W3 手機 AP 側：同 W2（到場）。
- W4 重開 5 次，每次 W1 相同。
- W5 OTA 升級到本映像：試用開機即生效、autocommit 提交。
- W6 退回前一個映像：舊行為回來（uhttpd 200、8080 200、沒有 `batman_input` 表）。
- W7 root 手動 `/etc/init.d/uhttpd start` → 被拒、有 log、沒有行程。
- W8 openmanetd：先在改動前量 6969 多播的基準（60 秒內幾個封包、GPS 有無定位）；改動後相同條件再量；重啟 openmanetd 後仍只聽本機；mesh 鄰居、位址不變；`ubus call iwinfo info` 可用。
- W9 App：全隊狀態頁、診斷頁、`status.get` 可用；手機經節點 AP 拿到 DHCP、8095 的批次作業可用（到場或手機在場時）。
- W10 `fw4 reload` 三次與 network 重啟後，`batman_input` 的規則數不變、W1 相同。
- W11 **兩層各自失效**：(a) 把 config.yml 寫壞（bench、可還原）→ openmanetd 聽 0.0.0.0，但從 PC 連 8080 / 8087 仍不通（`batman_input` 擋）；(b) `nft delete table inet batman_input` → 8080 仍不通（只聽本機），`halow-status` 出現 WARN；還原。
- W12 表載不起來的映像不提交：離線直接測 `health_ok`（H1）；真機用一顆 nft 檔故意寫壞的測試映像走一次 OTA → 不提交、退回（在試用開機手動刪表會被 `fw4 reload` 蓋回，不能當證據；第 2 輪 A-7）。
- 每日驗證：W1、W2（有線側）加進 `scripts/dv/`（新單元 `web-doors-439.sh`）。

到場（和 SL-4 的 D5 同一趟）：

- D1 手機或筆電連節點的 AP → W3、W9 的 AP 部分。
- D2 一張未認領的新卡：F1 時 W1、W2；認領後再一次。
- D3 #438 搬來的 §7 防火牆探針、E-H13 本體（步驟在 `docs/validation/h4-onsite.md`）。

## 16. 不在本單

- openmanetd 的本機 API 再收緊（unix socket、關閉前端）：殘留風險已列，之後需要時另開。
- #14 的全隊主控台：之後做在 App 或另外設計有權限檢查的介面（#14 已留言）。
- tailscale / BLOS 啟用時的規則。
- 酬載（OTS）自己的 port 與驗證：bench 沒有映像，未測；屬酬載的單。
- 沒有 mesh 金鑰的外部無線裝置、節點上的容器對各入口：#460。
