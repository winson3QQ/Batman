# #343：mesh 間 PTT 對講打通 — 設計 v3（送第三輪審查）

> 狀態：**v3，第三輪審查完成：A 判 APPROVE，B 判 APPROVE-WITH-CHANGES（D16 之後沒有開著的 design BLOCKER 或 MAJOR）。等 D11 的量測完成後凍結。**審查等級 **L3**。
> 第三輪是「同一機制最多三輪」的最後一輪：如果之後仍有 design 層級的 BLOCKER 或 MAJOR，就停下來，把結構交回擁有者重新決定。
> 上游：#343（v2.1）←#75。板級驗證在 #406。v1、v2、三輪審查報告，以及這份設計未刪減的版本，放在私有 repo `Batman-P/design/343-mesh-ptt/`。公開版中的攻擊細節標為「見私有紀錄」。
> 圖：`343-comms-states-v3.svg`（狀態圖）、`343-ladders-v3.mmd`（L1–L11）。
> **凍結前提（D11）**：見 §12 的空中時間量測。沒有數字之前，這份設計不凍結。

## 擁有者決定（2026-12-15，全部記在 #343）

| # | 決定 |
|---|---|
| D1 | comms 在所有入網節點一律開啟 |
| D2 | 手機 v2.1 不參與對講，在橋接層擋掉語音；可行性探索記在 #219 |
| D3 | 接受：拿到 mesh 金鑰的人就能說話，也能佔住頻道 |
| D4 | 介面先給 #255 看，等 ⑧ 之後同一輪合併 |
| D5 | 結構採 B：Batman 對 openmanetd 打補丁，同時送回上游；沿用既有的補丁機制（firmware 0014、0016） |
| D6 | 發射上限 120 秒：剩 10 秒時預警，放開再按就重新計時；設定為 0 表示關閉 |
| D7 | 客戶版 comms 永遠開。後果：遇到漏洞或持續干擾時，除了重刷每一台，沒有辦法讓語音下線。「擁有者簽章的語音下線開關」記在 #52 的延伸想法 |
| D8 | `eth0` 擋語音；另有一個只存在記憶體、會自動逾時、要 root 才能用的維修開關 |
| D9 | 接受 libopus 以 root 解碼 mesh 輸入的殘餘風險，風險要寫清楚 |
| D10 | 接受語音是明文；SRTP 記在 #52 的延伸想法 |
| D11 | 空中時間量測是凍結的前提 |
| D12 | 做一次公開資料的專利初步檢索 |
| D13 | 「鎖定先講的人」只防意外；出廠的節點全部打補丁，所以同一講話者最多佔多久由發話端的 P1 保證。有心人的濫用歸入 V1 |
| D15 | 接受 V4（本機的非 root 程序可以搶先佔用語音 port） |
| D16 | 語音狀態現在就放進鍵 15（第三輪 B 的 MAJOR-1）；App 的畫面在 #219 |
| D14 | 加撞頻音：本機在發射時，如果在同一個 talkgroup 收到別人的合格語音，就在講話者的耳機裡響一聲，每次發射最多響一次 |

## 0. 變更紀錄

### 0a. v2 → v3（第二輪：A 判 APPROVE-WITH-CHANGES，B 判 REJECT）

| 發現 | v3 怎麼處理 |
|---|---|
| B-M1、A-m3：v2 說 P2 加 P6 能擋有心人，這說錯了；少量合法的封包就能讓收方一直鎖住 | D13：P2 只防意外。V1 寫明「成本很低、沒有聲音」，也寫明互助單位帶進來的未打補丁節點。速率與大小限制只防意外（§3.3） |
| A-M1、B-M2：解碼發生在 miniaudio 的 C 執行緒回呼裡，`safeGo` 包不到；`broken` 狀態等於幫攻擊者讓 comms 長時間停擺 | P3：`recover` 放進 malgo 的 `onData`、`captureCallback`，以及三個 timer 回呼。拿掉 `broken`，改成長退避（10 分鐘）。T12 改成在回呼裡注入 panic |
| A-M2、B-M3：狀態檔的寫入端和讀取端對不上；中繼節點會一直出現 WARN；`Enable()` 沒被呼叫時沒有人寫狀態檔；`reason` 是自由文字；voice 的 WARN 會蓋掉其他 WARN | P4：每個狀態都有心跳；新增 `unsupported`、`disabled`、`invalid` 三種狀態；`reason` 限定在固定清單；voice 那一行只會是 OK 或 INFO，不改變 verdict；halow-status 輸出的讀者都列出來並有測項（§5） |
| A-M3（實作）：`Disable()` 會死鎖；失敗原因傳不回來；`ALSA_CARD` 殘留；音效卡仍是依 VID/PID 選 | §3.1 P3、P5 分別寫進規則 |
| A-M4、B-M4：容量量測看不到模型預測的飽和；退路說錯了 | §12 改寫：量出每一路語音的空中時間與重播次數，代入模型，得出「同一無線範圍最多幾台」；退路改成真的能省空中時間的選項 |
| B-M5：殘餘風險寫得不完整 | §14 改寫 V1–V5：寫明誰能觸發、影響整個 mesh、同時發生、D7 的後果；V4 列為待擁有者決定 |
| A-m1：P0 的位置錯了 | `sample_config.yml` 用 board patch 修改（比照 0014）；Go 程式碼用套件補丁 `901-*` |
| A-m2、B-m：meter 沒有逾時也沒有大小上限 | 加 `timeout`、`size`；寫明 set 滿了之後新來源不受限 |
| A-m4：`nft add element` 不會更新既有元素的逾時 | 工具先刪再加 |
| A-m5：L4（兩人同時按 PTT）沒有擁有者決定 | D14 撞頻音 |
| A-m6：只送切換事件的 PTT 來源 | P1 寫明處理方式 |
| A-m7：狀態檔路徑 | 改為 `/tmp/run/openmanetd/`（依 #280） |
| A-m8：有兩個狀態來源 | App 之後只讀 halow-status（§5）；instrumentation snapshot 不當介面用 |
| B-m：重啟後，卡住的 PTT 又能發 120 秒 | P1：重啟後必須先看到一次放開，才接受按下 |
| B-m：位址監看只比第一個 IPv4 | 改成「綁定的那個位址還在不在介面上」 |
| B-m：`eth0` 的轉送沒有速率上限；fw4 重新載入會默默關掉開關；開關沒有紀錄 | forward 也加速率上限；關掉時 halow-status 會顯示；紀錄寫進 log，並寫明保存期限 |
| B-m：`rx_from` 可被偽造 | 顯示 IP 時同時顯示 bat-hosts 對應的節點名，並標明「可偽造，只當線索」 |
| B-m：HaLow 的空中時間沒有擁有者 | §4 加一列 |
| A、B：負對照不完整 | §15 每一項都補上負對照，或說明為什麼沒有 |
| A：第一輪 m1 說錯了（A 已自行更正） | 已記錄 |

### 0a2. 第三輪之後（擁有者決定 D16）

第三輪：A 判 APPROVE；B 判 APPROVE-WITH-CHANGES，有一個 design MAJOR：客戶版的擁有者看不到任何語音狀態。依停止規則交給擁有者，擁有者選擇 (a)：`node/status.go` 把 halow-status 的 `voice` 檢查也放進鍵 15，做法和 `storage` 相同（§3.5、§5）。

### 0b. v1 → v2

見私有 repo 的 v2 §0。要點如下：
- 結構從「完全不改 openmanetd」改成「補丁加 Batman 防火牆」（D5）；
- 預設開啟改在 rom 的預設設定；
- 加上監督迴圈、發射上限、鎖定先講的人；
- 量測成為凍結前提。

## 1. 問題（現況，實查）

| # | 事實 | 證據 |
|---|---|---|
| F1 | 語音是 RTP/Opus（PT 111），走 UDP 多播 `239.192.41.1`。RTP 用 38801/03/05/07/09，RTCP 用 port+1；上游保留 38801–38864 | `internal/config/multicast.go:22-55`、`rtp/session.go:18`、`network.go:339` |
| F2 | comms 只聽 RTP 的 5 個 port，並在 `br-ahwlan` 上加入群組 | 45d7 2026-12-15（臨時空橋）：`netstat`、`ip maddr` |
| F3 | 映像預設 `comms.enable: false`；設定檔是 conffile，由套件安裝 | 45d7；packages@4736e44 `openmanetd/Makefile:79` |
| F4 | `batman_input` 預設丟棄，沒有放行語音 | `feed/batman-prov/files/batman-input.nft` |
| F5 | comms 啟動時如果沒有介面、沒有 IPv4，或 listen 失敗，就回傳錯誤並停下；`running` 仍是 true，所以再呼叫 `Enable()` 也沒有作用；`Disable()` 拿著 `m.mu` 等 `done` | `lifecycle.go:363`、`device/network.go:12-35`、`network.go:378-383`、`manager.go:133-185` |
| F6 | 沒有 VLM 或 HID 出錯時，事件通道被關掉，comms 整個停掉；原因傳不出來 | `control/openvlm.go:183-185,214-221`、`transmit.go:344-347`、`lifecycle.go:441-443` |
| F7 | procd 觸發器：`bat0` up 時重啟 openmanetd；respawn 參數為 3600/5/5 | 上游 `openmanetd.init`；45d7 |
| F8 | `br-ahwlan` 的埠有手機 AP、`eth0`、`bat0`；`br_netfilter` 已載入 | `254-p3-impl.md:62`；45d7 |
| F9 | 還沒入網的節點沒有 `br-ahwlan` | 45d7 |
| F10 | 半雙工：任何解析得了的 RTP 都會讓本機的 PTT 被拒 400 ms；`openvlm` 沒有發射上限 | `receive.go:256-276`、`half_duplex_gate.go:11,46`、`transmit.go:192-198` |
| F11 | jitter buffer 每個 port 只追蹤一個 SSRC，SSRC 一換就重設，並記一行 Info | `rtp/jitter.go:171-176`、`receive.go:285-290` |
| F12 | 送出用的 socket 綁在啟動時的位址上 | `network.go:313-316,341-342` |
| F13 | 收到的語音在 miniaudio 的播放回呼裡解碼（C 執行緒）；另有 3 個 timer 回呼 | `lifecycle.go:68`、`receive.go:321-345`、`malgo_playback.go:129-138`、`port_channel.go:243`、`rtp/transport.go:106`、`control/openvlm.go:234` |
| F14 | 沒有 strap 的 CM108 也會被拿來當 PTT 來源；音效卡依 VID/PID 選，`ALSA_CARD` 用 `os.Setenv` 設定 | `control/openvlm.go:104-121,372,404-446` |
| F15 | 收方用 `SO_REUSEPORT` 綁 `0.0.0.0` | `network.go:47-58,378` |
| F16 | converge 只改寫自己管的頂層鍵 | `ckeys/files.go:43-55,171-197` |
| F17 | openmanetd 每次開機都把 `multicast_mode` 設回 0（泛洪） | `deploy/provisioning/meshpoint-1.8.0.sh:16` |
| F18 | openmanetd 1.3.10-r2；上游 1.4.0 沒有修這些問題 | 45d7；1.4.0 原始碼 |
| F19 | Batman 已經對 openmanetd 打過補丁：0014 改 init 檔，0016 是套件補丁 | firmware `patches/ekh-bcm2711/` |
| F20 | 開機順序：`S10boot` → `S19firewall` → `S20network` → `S99openmanetd` | 45d7 |
| F21 | halow-status 的 verdict 只取最差的那一項；node status 只把 verdict 和 `storage` 那一項放進鍵 15 | `halow-status:64-66`；`node/status.go:138-160,227-243` |
| F22 | `CommsSupported()` 沒有 CM4 的型號 | `internal/util/board/supported_features.go:126-140` |

## 2. Prior art

| 既有做法 | 怎麼做 | 我們取什麼、哪裡不同 |
|---|---|---|
| Batman 既有的 openmanetd 補丁（F19） | board patch 修改 feed 的檔案（0014）；套件補丁 `900-*`（0016）；用 Batman-Witness 和 `check-board-patches.sh` 確認有套上 | 照用：board patch 0018 改 `sample_config.yml`，同一個 board patch 新增套件補丁 `901-batman-343-comms.patch` |
| nftables bridge family；Freifunk Gluon 的 `gluon-ebtables-filter-multicast`；Batman #463 的 `batman-mesh-dhcp.nft` | 在 bridge 層依埠過濾多播，用到三個 hook | 照 #463 的寫法；我們是讓語音**只能**走 `bat0` |
| Batman 的 `batman_alfred_out` | `meta skuid != 0` 擋掉非 root | 照用 |
| Batman #439 驗證工具的臨時規則 | 執行期間加規則，結束後移除 | D8：用有逾時的 nft set |
| 無線電的發射上限（TOT） | 連續發射超過時間就停；之前有預警音；放開再按就重新計時 | P1（D6）。⚠️ 廠商手冊的引用要在凍結前補上 |
| FM 無線電的撞頻與捕獲效應 | 兩台同時發射時，收方通常只聽到較強的一台，或聽到怪聲 | P2 相當於「先到的贏」；D14 撞頻音補上「聽到怪聲」那條線索 |
| OMA PoC TBCP、3GPP MCPTT、BFCP（RFC 4582） | 由伺服器或仲裁者決定誰有發言權 | 不採用：mesh 沒有中心 |
| batman-adv 的多播最佳化（`multicast_mode`、`multicast_fanout`） | 用 snooping 改成單播或只送給要收的節點 | 依 §12 的量測結果再決定；openmanetd 每次開機都把它設回 0（F17），要改就屬於另一個決定 |
| 程序內的監督機制（Erlang/OTP supervisor、systemd 的 `Restart=` 加退避） | 子系統失敗就退避重啟 | P3 |
| Go 的 cgo 回呼裡用 `recover` | panic 不會穿過 C 的堆疊；回呼要自己 recover | P3：每個回呼的入口都 recover |

來源：
- nftables bridge filtering：https://wiki.nftables.org/wiki-nftables/index.php/Bridge_filtering
- Gluon：https://gluon.readthedocs.io/en/latest/package/gluon-ebtables-filter-multicast.html
- batman-adv：https://www.open-mesh.org/projects/batman-adv/wiki/Multicast-optimizations
- procd：https://openwrt.org/docs/guide-developer/procd-init-scripts
- RFC 4582：https://www.rfc-editor.org/rfc/rfc4582

專利：遇到的專利列在 §2c（最需要注意的是 US7787868）。

### 2b. 專利檢索的範圍

依 D12，只檢索我們自己加的部分：
- P1 發射上限加預警與重新計時；
- P2 收方鎖定先講的人；
- D14 撞頻音；
- bridge 埠限制；
- P3 只重啟子系統。

語音方法本身是上游的（openmanetd，MIT）。這份檢索不是法律意見；能不能實施（FTO）由擁有者和律師決定。

### 2c. 專利初步檢索結果（2026-12-15）

限制：
- 請求項只讀了摘要；
- 專利狀態是 Google 的推定；
- 沒有依 CPC 分類做完整檢索；
- 沒有查同族專利。

| 項目 | 遇到的專利（狀態，推定） | 主張（摘要） | 我們的差異（外行人的讀法） |
|---|---|---|---|
| P1 | **US7787868**（Samsung，優先日 2006-01-13，**推定有效到 2029-03-02**） | PoC 終端依**伺服器**的發言權准許訊息取得發話時間與門檻，並**顯示**剩餘時間 | 我們是本機設定、用聲音提示，沒有伺服器。**最需要律師看** |
| P1 | US7792542（RIM，2004，2025 年已過期） | 最長發話時間加上退避期 | 我們沒有退避期；而且已過期 |
| P1 | US8121583、US7529557 | 終端的 talk timer | 請求項未核實 |
| P2 | US6466550（Cisco，1998，2018 年已過期） | 無伺服器的多播會議，收方依 SSRC 選擇要播哪一路 | **有力的先前技術** |
| P2 | US7408890（Sprint，2003）、US7408948（Nokia，2001），都已過期 | 由伺服器或網路端決定先到先講 | 我們是在收方做 |
| P2 | US8705515（Qualcomm，2005，Google 標示因未繳費失效） | 依來源 ID 把封包分成不同串流 | 只有部分重疊 |
| P2 | US11832299（DMR direct mode，附屬項 12；權利人與狀態未查） | 收方在 hangtime 期間接收第二個來源 ID | ⚠️ 要律師看 |
| P2 | Samsung 的 off-network MCPTT 系列（US11259150 等，狀態未查） | 由講話者的終端仲裁發言權 | 我們是被動的，沒有協商 |
| bridge | US9247397、US9247417（Tropos，狀態未查） | 依多播群組決定轉送，並封裝成單播 | 我們沒有封裝；這部分檢索得不夠深 |
| P3 | 沒有找到 | — | 只檢索了一輪 |
| D14 | US7023821（Symbol，2002，已過期 2023） | WLAN 上的 VoIP 對講機；附屬項：在頻道已被占用時開始發射，就通知使用者 | 最接近的一件，但已過期，可當先前技術 |
| D14 | US4335468（1978，已過期） | 發射中短暫停下來聽，若有其他電台在發射就提醒操作者 | 概念相同，屬射頻層的做法；有力的先前技術 |
| D14 | US8095163、US5691979（請求項與狀態都未核實） | 基地台偵測碰撞後送 lock-out 音；無基礎設施的通話群組信令有碰撞欄位 | 前者要靠基礎設施，我們沒有；⚠️ 未核實 |
| D14 | 沒有找到仍有效、而且獨立項涵蓋「無 floor server 的 IP 多播中，發射端依 SSRC 偵測碰撞、在本機播提示音並計數」的專利 | — | 優先度低。需要正式檢索的範圍：2005 年以後的 off-network MCPTT／DMR direct mode |

先前技術（⚠️ 日期憑記憶，未逐一核實）：
- 無線電的 TOT 與預警嗶聲（TIA-603）；
- OMA PoC 1.0（約 2006）；
- RFC 1889（1996）、RFC 3550（2003）；
- RFC 4582（2006）；
- 3GPP TS 24.379（約 2016）；
- RFC 4541（2006）；
- US5570366（IBM，約 1994）。

## 3. 設計

### 3.1 openmanetd 補丁（firmware board patch 0018：改 `sample_config.yml`，並新增 `901-batman-343-comms.patch`）

**P0 預設值**：`sample_config.yml` 改成 `comms.enable: true`、`controlSource: openvlm`、`maxTxSeconds: 120`。這一項放在 board patch 的 hunk 裡，比照 0014，不放在原始碼補丁。

**P1 發射上限**（D6），在 `transmit.go` 的 Run 迴圈裡實作：
- **只送狀態變化的 PTT 來源**（openvlm、nanoPTT）：
  - 開始發射後，到 `max − 10` 秒時，在本機播兩聲短嗶；
  - 到 `max` 秒時呼叫 `endTransmission`，播三聲低音，並設「已逾時」記號；
  - 記號在的時候，PTTDown 一律忽略，直到收到 PTTUp。
- **只送切換事件的來源**（若有）：每次切換成「開」就當作按下；逾時後設記號，直到下一次切換事件。
- **重啟後的第一次按下**：comms 每一輪開始時，先要看到一次 PTTUp，或讀到 GPIO3 為低，才接受 PTTDown。這樣卡住的 PTT 不會因為重啟又多發 120 秒。
- 設定值：`maxTxSeconds` 為 0 表示關閉；沒設定或超出 0..3600 時用 120。

**P2 鎖定先講的人**（D13，只防意外），在 `receive.go` 裡、P6 之後、`MarkRemoteRx` 之前：
- 每個 port 記錄 `floorSSRC`、`floorLast`；
- 別的 SSRC，而且距離上一個封包不到 400 ms：丟掉，計入 `RxFloorDrops`，不標記為忙，也不進 jitter buffer；
- 其他情況：換成這個 SSRC 並更新時間；
- log 每 10 秒最多一行，包含兩個來源的 IP 和節點名。

**P7 撞頻音**（D14）：
- 本機在 S6（發射中），同一個 talkgroup 的接收路徑收到合格的封包（通過 P6），而且 SSRC 不是自己的：
  - 這次發射還沒響過，就在本機喇叭排入撞頻音（例如兩聲快速的高低音，和其他提示音都不同）；
  - 計入 `collisions`。
- 自己送出去又被收回來的封包，上游已經過濾掉（`receive.go` 依來源 IP 判斷是不是自己）。

**P3 comms 的監督迴圈**，改 `manager.go`：
- 監督 goroutine 用迴圈呼叫 `start(ctx)`。回傳時如果 ctx 沒被取消，就記下原因、退避後重試：
  - 退避從 2 秒開始加倍，上限 60 秒；
  - 連續成功跑滿 5 分鐘就歸零。
- 同一個原因只有第一次記 Warn，之後記 Debug。
- **狀態存在 atomic 欄位裡，不拿 `m.mu`**，所以 `Disable()` 拿著 `m.mu` 等 `done` 時不會死鎖。`IsRunning()` 只有在 `up` 時回 true。
- **原因傳得回來**：`EventSource` 介面加一個 `Err() error`，事件通道關閉後可以讀到原因（`no_openvlm`、`hid`）；`start` 回傳錯誤時一併帶出原因。
- **`ALSA_CARD`**：每一輪開始時先 `os.Unsetenv`，再偵測。
- **位址監看**：在 `up` 時每 5 秒檢查一次，綁定的位址如果已不在介面上（或介面不見了），就結束這一輪。
- **panic**：
  - 11 個 goroutine 改用 `safeGo` 啟動；
  - malgo 的 `onData`、`captureCallback`，以及 3 個 timer 回呼，入口都加上 `recover`；
  - 回呼裡發生 panic 時，靜音並以不阻塞的方式通知監督迴圈，把這一輪結束；
  - 10 分鐘內 panic 達到 5 次，退避改成 **10 分鐘**，而且之後一直維持 10 分鐘，直到連續成功跑滿 5 分鐘。**不會停住不動**；
  - cgo 的 segfault 救不回來（V3）。
- **一開機就寫狀態**：openmanetd 啟動時，即使不呼叫 `Enable()`，也要寫出狀態：
  - 板子不支援時寫 `unsupported`；
  - `enable=false` 時寫 `disabled`；
  - `Validate` 失敗時寫 `invalid`。

**P4 狀態檔** `/tmp/run/openmanetd/comms-status`（root，0644）：
- 每 5 秒寫一次心跳，**每個狀態都寫**；先寫暫存檔再 rename。
- 格式是每行一個 `key=value`：
  - `state`：`up`、`waiting`、`disabled`、`unsupported`、`invalid`、`backoff_panic`
  - `reason`：固定清單 `none`、`no_iface`、`no_ipv4`、`listen`、`no_openvlm`、`hid`、`panic`、`config`
  - `since`、`tx_since`、`rx_from`、`rx_last`、`tot_trips`、`floor_drops`、`collisions`、`panics`
- 所有時間都用 uptime 秒數。

**P5 只認有 strap 的板子**：
- 只用 GPIO1 讀到高的那一顆，用 HID 路徑打開它；
- 音效卡從**同一顆 USB 裝置**的 sysfs 找出對應的 ALSA card，不再依 VID/PID 找；
- 一顆都沒有時，原因記為 `no_openvlm`。

**P6 先檢查再算數**：PT 不是 111、payload 為 0 或大於 400 bytes 的封包都丟掉並計數，不標記為忙。⚠️ 這只防意外與畸形封包；格式合法的封包仍會被處理（V1、V2）。

### 3.2 Batman：`batman_input` 加一行（#255 的檔案，依 D4 先給他們看）

```
iifname "br-ahwlan" ip daddr 239.192.41.1 udp dport 38801-38864 accept comment "batman-input: comms"
```

### 3.3 Batman：`batman-comms.nft`（新檔）

```
add table bridge batman_comms
delete table bridge batman_comms
table bridge batman_comms {
	set extra_if { type ifname; flags timeout; }
	chain forward {
		type filter hook forward priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 iifname != "bat0" iifname != @extra_if counter drop comment "batman-comms: only bat0"
		ether type ip ip daddr 239.192.41.0/24 oifname != "bat0" oifname != @extra_if counter drop
		ether type ip ip daddr 239.192.41.0/24 iifname @extra_if limit rate over 120/second burst 60 packets counter drop comment "batman-comms: extra rate"
	}
	chain input {
		type filter hook input priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 iifname != "bat0" iifname != @extra_if counter drop
		ether type ip ip daddr 239.192.41.0/24 ip length > 480 counter drop comment "batman-comms: size"
		ether type ip ip daddr 239.192.41.0/24 meter voice_src size 64 { ip saddr timeout 10s limit rate over 120/second burst 60 packets } counter drop comment "batman-comms: rate"
	}
	chain output {
		type filter hook output priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 oifname != "bat0" oifname != @extra_if counter drop
	}
}

add table inet batman_comms_out
delete table inet batman_comms_out
table inet batman_comms_out {
	chain out {
		type filter hook output priority 0; policy accept;
		ip daddr 239.192.41.0/24 meta skuid != 0 counter drop comment "batman-comms: non-root"
	}
}
```

- **大小和速率限制只防意外**（D13）：
  - 來源 IP 可以偽造；
  - meter 滿了（64 個來源）之後，新的來源不受限制；
  - 大小是對每個分片各自判斷。
  - 數值在 T4、T13 校正。
- IGMPv3 的報告送往 `224.0.0.22`，不受影響。
- fw4 重新載入時 `extra_if` 會被清空，這時開關就提早關上（fail-closed）。halow-status 會顯示「已關閉」。

### 3.4 Batman：`batman-voice-eth`（`/usr/sbin/`，root 0700）

- `on <分鐘>`：只接受 `eth0`，分鐘數 1..120。**先刪掉舊的元素再加**，所以重設逾時一定生效。log 記下時間、分鐘數，以及 `SSH_CLIENT` 的來源位址。
- `off`：刪除。
- `status`：顯示剩下的時間。
- 規則和紀錄都只在 RAM 裡；log 的保存期限和 logd 的 ring buffer 相同，乾淨關機時存到 p6（既有機制）。

### 3.5 Batman：fwcheck 與 halow-status

- `batman_fw_ok` 多檢查兩張表（`batman-comms: only bat0`、`batman-comms: non-root`）。
- halow-status 新增一項檢查 `voice`，**只會是 OK 或 INFO，所以不改變 verdict**（F21）：
  - `up` → OK「voice: up」；
  - `waiting` 加上原因、`disabled`、`unsupported` → INFO；
  - `backoff_panic` → INFO「voice: recovering after errors」；
  - 本機正在發射 → INFO「transmitting N s」；
  - 有 `rx_from` 時 → INFO「last talker: <節點名或 IP>（可偽造，只當線索）」；
  - `extra_if` 有東西 → INFO「eth0 voice open, N min left」；fw4 重新載入後消失時顯示「eth0 voice closed」；
  - 狀態檔不存在或超過 15 秒沒更新，而 openmanetd 在跑 → INFO「voice status unknown」。
- **鍵 15（D16）**：`node/status.go` 在讀 `checks[]` 時，除了 `storage`，也把 id 為 `voice` 的那一項訊息放進鍵 15 的 `voice` 欄位（字串，最長 `statusHealthMax` = 200 bytes，和 `storage` 一樣截斷）。這是 #255 的檔案，依 D4 要先給 #255 看。App 要等 #219 才會讀這個欄位。
- 讀狀態檔前先確認它是 root 擁有的一般檔案，而且不是 symlink；`reason` 不在清單內就顯示 `other`。

### 3.6 不做的

- 不做語音加密（D10，#52）。
- 不改 `multicast_mode`，依 §12 的量測結果再決定。
- 不碰手機和 App（D2；App 之後要讀 halow-status 的 `voice` 那一項，列在 #219）。
- 不做關閉 comms 的方法（D7，#52）。
- `scripts/depersonalise.sh` 裡設成 web 模式的那一段，改成 `openvlm`。

## 4. 擁有權

| 資源 | 唯一的寫入者 | 只讀的 |
|---|---|---|
| rom 的 `sample_config.yml` | firmware 建置（board patch 0018） | — |
| `/etc/openmanetd/config.yml` | openmanetd（執行期，不是原子寫入）、converge（只寫它管的鍵）。這是既有的兩個寫入者（#439 §170），本設計不新增 | comms |
| comms 生命週期與監督狀態 | CommsManager 的監督迴圈（atomic 欄位） | API、狀態檔 |
| openmanetd 程序 | procd；hotplug `30-openvlm-openmanetd`（OpenMANET packages `boards/bsp-common`） | — |
| `/tmp/run/openmanetd/comms-status` | openmanetd（P4） | halow-status |
| `batman_input` 的 comms 規則；`batman_comms`、`batman_comms_out` | rom 檔，由 fw4 載入 | fwcheck |
| `extra_if` 的內容 | `batman-voice-eth`（root） | halow-status |
| 語音 socket、群組成員資格、綁定的位址 | comms（P3 負責重建） | 核心 |
| floor、逾時記號、撞頻記號 | comms（只在記憶體） | 狀態檔 |
| `ALSA_CARD` 環境變數 | comms 每一輪先清再設 | comms |
| **HaLow 的空中時間** | 沒有單一擁有者，是共享資源；容量上限由 §12 量測定出，D1 依量測結果決定 | — |

## 5. 契約

| 介面 | 寫入者 → 讀者 | 格式與有效期 | 缺少、過期或格式錯 | 誰能寫 | 另一側的讀者與測項 |
|---|---|---|---|---|---|
| `comms.maxTxSeconds` | rom、API → comms | 0..3600 | 超出範圍 → 120（保持有上限） | root | comms：T11、T11b |
| 語音 RTP | 其他節點 → comms | PT 111，1..400 bytes | 格式錯就丟（P6） | 持有 SAE 金鑰的人（B12） | comms：T4、T5、T13、T14 |
| `comms-status` | openmanetd → halow-status | §3.1 P4；15 秒內更新過才算有效 | INFO「unknown」 | root | halow-status：T16 |
| halow-status 的 `voice` 檢查 | halow-status → `node/status.go`（鍵 15 的 verdict 不變；D16：`voice` 的訊息放進鍵 15 的 `voice` 欄位）、App（之後經 provd，#219）、DV | `checks[]` 裡的 id `voice`，只會是 OK 或 INFO | — | root | `node/status_test.go` 加兩個案例：verdict 不變；鍵 15 帶出 `voice` 欄位，超過 200 bytes 時截斷；`tests/prov-p1/halow-status-txn.sh` 加 voice 那一行；T16 |
| 鍵 15 的 `voice` 欄位（D16） | `node/status.go` → App | 字串，≤ 200 bytes | 沒有這一項時就不帶這個欄位；App 不認識的欄位不使用 | root（provhelper） | App：**missing**，由 #219 的 PR 補上測項（App 讀到 `voice` 並顯示）；節點端由 `node/status_test.go` 負責 |
| `batman_fw_ok` 新增兩項 | rom → halow-status、batman-autocommit、DV `web-doors-439` | rc 0 或 1，加上原因 | 失敗 → WARN、不提交、DV FAIL | root | `tests/463/fwcheck-463.sh`、`tests/sl2/autocommit-health-255.sh` 各加一個案例；T8 |
| `extra_if` | 工具 → 核心、halow-status | 介面名稱加逾時 | 不存在時就擋 | root | T17 |

## 6. 生命週期

| 路徑 | 今天 | 改後 | 測項 |
|---|---|---|---|
| 安裝、首次開機 | 關 | rom 預設是開 → `waiting(no_iface)` | T1 |
| 開機（已入網） | 關 | `up`；如果橋比較晚起來，60 秒內會變成 `up` | T3 |
| 在同一次開機裡入網 | 關 | `waiting` → `up`，60 秒內 | T3 |
| 位址重選（#463） | 關 | 5 秒內重建綁定 | T15 |
| 乾淨關機 | — | Disable | — |
| 重開機 | — | 同開機 | T3 |
| 升級：A/B 更新 | — | 新 overlay 用 rom 預設，所以是開；openmanetd 存的音量等設定不會帶過去（上游既有行為） | T18 |
| autocommit 提交與退回 | — | 新表沒載入 → 不提交、退回 | T8 |
| 退回舊 slot、降版（downgrade） | — | 舊映像沒有狀態檔，舊的 halow-status 也沒有 voice 那一行 | T18 |
| 斷電 | — | 新程式不寫任何持久的東西 | — |
| comms 自己失敗（panic、啟動失敗） | 程序倒掉，或停在錯誤 | 退避重試；panic 太多時改成 10 分鐘退避 | T12 |
| openmanetd crash loop（cgo） | procd 5 次後放棄 | 同（V3） | 既有 |
| 依賴重啟：netifd | — | 綁定的位址不見了 → 重建 | T15 |
| 依賴重啟：fw4 | — | 表重建，`extra_if` 清空，halow-status 顯示已關閉 | T17 |
| 依賴重啟：VLM | 重啟 openmanetd | 同；重啟後要先放開才能發射 | T6、T11c |
| 依賴活著但不服務：HaLow 卡住 | — | comms 是 `up`，但送不出去 | T10 |
| 依賴活著但不服務：HID 不回應 | — | `waiting(hid)` → 退避 | T6b |
| 無線電靜默（#255） | — | 送不出也收不到；PTT 仍有嗶聲；操作說明會寫 | T10 |
| 每個支援的平台 | bcm2711 | 同；bcm2710 已不支援；**CM4**：`CommsSupported()` 會回 false → 狀態寫 `unsupported`；CM4 映像出現時（#413）要補 | T16（unsupported 的案例用單元測試） |

## 7. 機制狀態機與閉環檢查

### 7.1 存的值

| 值 | 在哪裡 | 持久性 | 寫入者 |
|---|---|---|---|
| `comms.enable`、`maxTxSeconds` | `config.yml`；預設值在 rom | 持久，A/B 更新時重設 | 建置、API |
| 監督狀態、原因、退避、panic 次數 | 記憶體（atomic） | 程序存活期間 | P3 |
| 綁定的位址、`ALSA_CARD` | 記憶體、環境變數 | 每一輪 | comms |
| floor、逾時記號、「重啟後要先看到放開」記號、這次發射是否已響過撞頻音 | 記憶體 | 程序或每一輪 | P1、P2、P7 |
| 狀態檔 | tmpfs | 開機期間 | P4 |
| `extra_if` | 核心 | 到逾時為止 | 工具 |
| 橋與位址；VLM 與 PTT | 核心；實體 | — | netifd；人 |

### 7.2 狀態與轉移

圖：`343-comms-states-v3.svg`。定義：監督狀態 × 發射接收狀態。

| 狀態 | 定義 |
|---|---|
| S0 | 沒電 |
| S1 | openmanetd 啟動中 |
| S2 | `disabled`、`unsupported` 或 `invalid`（客戶版的 Pi 4 不會發生） |
| S3 | `waiting`（附原因），在退避中 |
| S3p | `backoff_panic`：10 分鐘退避 |
| S4 | `up`，閒置 |
| S5 | `up`，收聽中（floor 已鎖定） |
| S6 | `up`，發射中 |
| S7 | `up`，已逾時，但還按著 |
| S9 | openmanetd 被 procd 放棄（cgo crash，V3） |

| 從 | 條件 / 動作 | 到 |
|---|---|---|
| S1 | 不支援、`enable=false` 或設定錯誤 / 寫狀態 | S2 |
| S1 | 開啟 / 試一輪：成功 | S4 |
| S1 | 開啟 / 試一輪：失敗 | S3 |
| S3 | 退避時間到 / 再試一次 | S4；或回到 S3（退避加倍） |
| S3 或 S4–S7 | 10 分鐘內第 5 次 panic | S3p |
| S3p | 10 分鐘到 / 再試一次 | S4 或 S3p |
| S4 | 收到合格封包 / 鎖定 floor | S5 |
| S5 | 400 ms 沒有封包 / 解鎖 | S4 |
| S5 | 收到別的 SSRC / 丟掉、計數 | S5 |
| S5 | 按下 PTT / 拒絕（半雙工） | S5 |
| S4 | PTTDown，沒有逾時記號，而且已看過一次放開 / 開始發射 | S6 |
| S6 | 收到別人的合格封包 / 撞頻音（每次發射一次）、計數 | S6 |
| S6 | PTTUp / 停止發射 | S4 |
| S6 | 到上限 / 停止發射、播提示音、設記號 | S7 |
| S7 | PTTUp / 清除記號 | S4 |
| S4–S7 | 位址不見、介面不見、HID 錯誤、panic / 結束這一輪 | S3 |
| 任何狀態 | VLM 插拔、`bat0` up | S1 |
| 任何狀態 | 斷電 → S0；重開機 → S1 | — |

### 7.3 閉環檢查

| 循環 | 什麼讓它停 | 上限 |
|---|---|---|
| S3 → S3 | 原因消失 | 間隔最多 60 秒；同一原因只記一次 Warn |
| S3 ↔ S4 來回 | 人 | 退避只在連續成功 5 分鐘後才歸零 |
| panic → S3p → S3p | 攻擊者停手，或缺陷修好 | 每 10 分鐘一輪：攻擊者每 10 分鐘要送一次，comms 才會一直停擺；每輪只記一行 Error |
| S4 → S6 → S7 → S4 | 人放開 PTT | 每次最多 120 秒；重啟後也要先放開 |
| S5 被**意外**佔住（卡住的 PTT、兩人同時按） | 發話端的 P1（出廠的節點都有，D13） | 120 秒 |
| S5 被**有心人**佔住（V1） | — | **沒有上限**（D3、D13） |
| VLM 插拔 → S1 | 人 | 實體，既有行為 |
| cgo crash → S9 | procd | 5 次以後就放棄（V3） |

**死路**：
- S9 要重開機才出得來，halow-status 看得到；
- 「有心人佔住」沒有自動的出路，要把那台節點找出來並把它踢出網路（#255 換金鑰）。

**這次修掉的**：
- `broken` 的死路改成長退避；
- 回呼裡的 panic；
- 狀態看不到；
- 重啟後的再發射。

## 8. 依賴元件在每個狀態做什麼

「擁有者看到什麼」：開發版看 halow-status；客戶版看鍵 15 的 `voice` 欄位（D16），但要等 #219 的 App 畫面做好才看得到。v2.1 期間，客戶版擁有者**還看不到**。

| 狀態 | 依賴者 | 期間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測項 |
|---|---|---|---|---|---|
| S2 `unsupported`（CM4） | 本機 | 沒有對講 | INFO「voice: unsupported board」 | #413 | T16 |
| S3（`no_openvlm`） | 中繼節點 | 正常，不收也不發 | INFO | 插上 VLM | T6 |
| S3（`no_iface`） | VLM 使用者 | 按了沒有開始音 | INFO「not joined」 | 入網 | T3 |
| S3p | VLM 使用者 | 最多 10 分鐘沒有對講 | INFO「recovering after errors」 | 退避到期 | T12 |
| S5 | 本機使用者 | PTT 被拒，沒有開始音 | — | 對方放開；意外的情況最多 120 秒 | T13 |
| S5（有心人） | 全隊 | 一直被拒，**沒有聲音** | 每一台的 INFO「last talker: …」（可偽造） | 找到那台並踢出 | T14b（記錄現況） |
| S6 | 第二個講話者 | 被 floor 丟掉 | 雙方都會聽到撞頻音：後按的那一位在發射中收到先按的人的封包 | — | T13 |
| S6 | HaLow 通道 | 佔用空中時間 | §12 | — | T19 |
| S7 | 講話者 | 聽到三聲低音 | `tot_trips` | 放開 | T11 |
| S9 | GNSS、alfred、mesh 管理 | 跟著停掉 | halow-status 原有的檢查會顯示 | 重開機 | 既有 |
| `extra_if` 開啟中 | `eth0` 上的電腦 | 收得到、也送得進，有速率上限 | INFO 顯示剩下幾分鐘 | 逾時、off、fw4 重新載入 | T17 |
| `batman_comms` 沒載入 | 手機 AP、`eth0` | **fail-open** | WARN；不提交 | 重開機或重刷 | T8 |

## 9. 中斷表

| 程序 | 中斷在 | 留下什麼 | 下一次怎麼辦 |
|---|---|---|---|
| P4 寫入（暫存檔 → rename） | rename 之前 | 暫存檔 | 下一次覆蓋；tmpfs |
| `batman-voice-eth on`（先刪再加） | 刪之後、加之前 | 沒有元素，等於關閉（fail-closed） | 重跑一次 |
| 監督的一輪 | TERM | 記憶體清空，socket 由核心關閉 | procd |
| openmanetd 寫 `config.yml`（既有） | 寫到一半 | 可能留下不完整的檔案 | 既有風險，建議上游改用原子寫入（§16） |

## 10. 跨元件對話（階梯圖）

圖：`343-ladders-v3.mmd`。

| 線 | 限制 | 來源 |
|---|---|---|
| 發話方的 comms | Opus 32 kb/s，20 ms 一幀；最多 120 秒 | `comms.go:16`；D6 |
| 發話方的 `batman_comms_out`、bridge output | 只有 root 能送；只能走 `bat0` | §3.3 |
| batman-adv | 泛洪；重播次數待量（A8） | F17；§12 |
| 收方的 bridge input | 只收 `bat0`；≤ 480 bytes；每個來源 120 pkt/s（只防意外） | §3.3 |
| 收方的 comms | P6 → P2（400 ms）→ 半雙工 → P7 | §3.1 |

| 階梯 | 情況 | 結局：各方以為的 vs 實際 |
|---|---|---|
| L1 | 正常 | 一致；沒有回應確認，這是無線電的特性 |
| L2 | 收方在 S2、S3、S3p，或在無線電靜默 | 發話方以為對方聽到了，實際沒有；收方的擁有者看得到 |
| L3 | 收方正在發射時，發話方按下 PTT | 發話方被拒，沒有開始音；發話方知道頻道忙 |
| L4 | 兩人在 400 ms 內先後按下 | 收方鎖定先到的；後到的被丟掉；**兩位發話方都會聽到撞頻音**（D14），所以都知道要重講 |
| L5 | 收方中途重啟 | 漏掉一段 |
| L6 | AP 上的手機（**B11**） | 被丟掉 |
| L7 | 有心人持有金鑰（**B12**） | 收方照播合格的 Opus；送少量封包就能讓收方一直鎖住，而且沒有聲音（V1） |
| L8 | 本機非 root 程序（**B15**） | 送不出去；如果搶先佔住 port → `waiting(listen)`（V4） |
| L9 | 位址在中途改變 | 5 秒內恢復 |
| L10 | `batman-voice-eth on` | 放行到逾時、off 或 fw4 重新載入為止 |
| L11 | 惡意封包觸發回呼裡的 panic | 這一輪結束，退避；觸發太多次時，每 10 分鐘試一次；GNSS 等其他功能不受影響（cgo crash 除外，V3） |

## 11. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | port 與群組 | 45d7 | ✅ |
| A2 | 開機順序 | 45d7 `/etc/rc.d` | ✅ |
| A3 | rom 預設在首次開機時已存在 | packages@4736e44 `openmanetd/Makefile:79` | ⚠️ T1 |
| A5 | bridge 的 output hook 看得到本機送出的多播 | #463 的 output 鏈；審查者 A 第二輪已核對 | ⚠️ T7 |
| A6 | 經 `bat0` 進來的多播，在 inet 的 iifname 是 `br-ahwlan` | `batman-http.nft` | ⚠️ T4 |
| A7 | 綁在舊位址上的 socket 送出會失敗 | 推論 | ⚠️ T15（無論如何都會重建） |
| A8 | batman-adv 在無線上的重播次數 | Linux 6.6 `net/batman-adv/main.h:89-90`（`BATADV_NUM_BCASTS_WIRELESS 3`）、`hard-interface.c:897-900`、`send.c:814-829`；節點上是 batman-adv 2024.3-openwrt-13（45d7 `modinfo`）。原始碼是每台節點對每個廣播送 3 次，但有些情況會略過重播 | ✅ 原始碼；實際次數由 §12 M3 量測 |
| A9 | 沒人講話時會不會送 RTCP | `rtp/session.go:101-105` | ⚠️ §12 M1 |
| A10 | Opus 加 FEC 後封包的最大值 | 估計 | ⚠️ T4 |
| A11 | GPIO1 在 EEPROM 空白時也讀到高 | 45d7：board 1、board 2 | ✅ |
| A12 | nft 的 bridge family 支援 ifname 型別的 timeout set、`iifname != @set`、meter | 審查者 A 第二輪已核對 | ⚠️ T21（`nft -c`） |
| A13 | Go 的 panic 不會穿過 cgo 回呼，必須在回呼裡 recover | Go 的 cgo 規則；審查者 A 第二輪 | ⚠️ T12 |

## 12. 容量（凍結前提，D11）

**模型**（`scripts/mesh-scale-model.py:39-49`，審查者 A 的估計）：
- 一路語音約佔 7.6% 的空中時間（只送一次的情況）；
- 如果每台都重播 3 次，就會變成每台約 23%；
- 同一個無線範圍裡大約 4 台就飽和。

**工具**：`tests/343/airtime/`（`capture.sh` 在節點上跑，`analyze.py` 在 PC 上跑，`README.md` 是操作步驟）。

**量測**：至少 3 台已入網的節點，其中一次要走多跳。可行的話，在同一個無線範圍內放 5 台。

| 項目 | 方法 | 結果怎麼用 |
|---|---|---|
| M1 沒人講話時的背景封包 | 在 `bat0` 上數 10 分鐘 | 超過每台每秒 1 個，就改成「只在發射時送 RTCP」（補丁 P8，到時候再加） |
| M2 一路語音的空中時間 | 在一台節點旁用 monitor 模式擷取，或讀 survey 的 busy time，量出每台的佔用比例 | 代入模型 |
| M3 重播次數（A8） | 擷取封包，數同一個序號出現幾次 | 代入模型 |
| M4 對其他流量的影響 | 一人講、兩人講；同時跑 ping、alfred；看 `batctl o` 的 TQ 和鄰居是否消失 | 通過條件：ping 掉包 ≤ 2%；任何鄰居的 TQ 不會掉到 0、不會從 originator 表中消失 |
| M4b 兩組同時講話 | 兩個 talkgroup 各有一人在講，量測項目同 M4 | 給 #219 的指揮所情境：能不能同時講兩組，空中時間是不是加倍 |
| M5 延遲 | 從 GPIO3 的時間戳記量到對方的錄音 | 單跳 ≤ 400 ms；多跳 ≤ 600 ms |

**結論的格式**：「一路語音時，同一個無線範圍最多 N 台；兩路時最多 M 台」。

**N 不夠時，真正省空中時間的做法**（請擁有者選）：
- 降低 Opus 的位元率，或拉長每一幀的長度（只改設定）；
- 開啟 batman-adv 的多播最佳化（要改 openmanetd 每次開機都把它設回 0 的行為）；
- 調整重播次數。

（v2 寫的「只讓插了 VLM 的節點加入群組」在泛洪模式下不會省空中時間，已刪除。）

通過條件是我提的初稿，凍結前由擁有者確認。

## 13. 對照表

### 13a. 指令 × 欄位

| 寫入者 | 欄位 | 秘密 | 來自網路 | 能還原 |
|---|---|---|---|---|
| 建置（P0） | rom 預設 | 否 | 否 | 重刷 |
| openmanetd API | `comms.*` | 否 | 否（只在本機） | 是 |
| converge | 存取相關的鍵 | 否 | 否 | 不變 |
| `batman-voice-eth` | `extra_if` | 否 | 否 | 逾時、off |
| fw4 | 三張表 | 否 | 否 | 重刷 |

### 13b. 功能 × 功能

| A | B | 交互作用 |
|---|---|---|
| comms 永遠開（D7） | 無線電靜默 | 靜默時無效；操作說明會寫 |
| P1 | P3 重啟 | 重啟後要先放開 |
| P2 | 半雙工 | 同樣用 400 ms |
| P7 撞頻音 | P2 | 撞頻音在發射中觸發；P2 在收聽時作用；兩者不衝突 |
| `batman_comms` | #463、`batman_http`、`batman_alfred_out` | 沒有重疊 |
| P3 | VLM hotplug | 並存 |
| `extra_if` | fw4 重新載入 | 開關提早關上，halow-status 會顯示 |
| P0 | A/B 更新 | 每次更新後都是開 |
| voice 檢查（只有 OK、INFO） | halow-status 的 verdict 與鍵 15 | 不改變 |

### 13c. DFD 與信任邊界

| 流 | 邊界 | 新或改 |
|---|---|---|
| comms A → `bat0` → mesh → comms B | B12 | 新：威脅模型 §5.6 加 **F19「mesh 語音」**（凍結時加） |
| AP 上的手機 → 語音 | B11 | 擋 |
| `eth0` → 語音 | B11 | 擋；`extra_if` 開啟時放行 |
| 本機非 root → 語音 | B15 | 擋 |
| openmanetd → 狀態檔 → halow-status → node status | 節點內部 | 新 |

## 14. 安全

- **資產**：語音的可用性、語音內容（明文）、節點的 root、openmanetd 其他功能的可用性。
- **輸入檢查的順序**：bridge 的大小與速率 → inet 的位址與 port → P6 → P2 → libopus。

**殘餘風險**（全部已由擁有者接受，各附決定編號）：
- **V1（D3、D13）語音頻道被佔住、被插話**
  - 誰：持有 mesh 金鑰的人。包括已離隊、但密碼還沒換掉的人，被撿走的節點，互助單位，以及互助單位帶進來、沒打補丁的節點（這種節點沒有發射上限）。
  - 能做什麼：插話、冒充、一直講；或者**只送少量合法的封包，就讓全隊在每個 talkgroup 上都無法講話，而且沒有任何聲音**（成本很低；數字與做法見私有紀錄）。
  - 範圍：整個 mesh，所有節點同時受影響。
  - 線索：`rx_from` 的 IP 和節點名（可偽造）。
  - 解法：把那台踢出並換金鑰（#255）。語音加密（#52）可以讓「有 mesh 密碼、但沒有語音金鑰」的人做不到。
- **V2（D9）libopus 以 root 解碼 mesh 上的輸入**
  - 誰：同 V1，都是持有 mesh 金鑰的人。
  - 能做什麼：如果 libopus 有記憶體漏洞，一個構造過的封包經過多播，可能**同時在所有節點上取得 root**。
  - 降低機率：P6、大小上限、固定 libopus 版本並追蹤 CVE（#108）、建議上游做 fuzz。這些都**只降低機率，不能排除**。
  - 根本解法（解碼放進低權限程序）是延伸想法。
  - ⚠️ libopus 的版本號在凍結前寫進這裡。
- **V3 cgo 內的 crash**
  - 誰：同 V1。
  - 能做什麼：讓所有節點的 openmanetd **同時**倒掉；連續 5 次後 procd 就放棄，GNSS、alfred、mesh 管理都停到重開機。
  - P3 救不了 C 層的 crash。
- **V4（D15）**：前提是一個被入侵的非 root 常駐程式，例如面向網路的 `provd`；不需要拿到 root。這樣的本機非 root 程序可以在 openmanetd 重啟的空檔先綁住語音 port。之後 comms 一直是 `waiting(listen)`，而且那個程序能偷聽。前提是這台節點已經被入侵。狀態看得到。
- **V5（D10）**：語音是明文，持有 mesh 金鑰的人都聽得到，包括已離隊的人、被撿走的節點、互助單位。
- **D7 的後果**：發生 V1、V2、V3 時，除了重刷每一台，**沒有辦法讓語音下線**（開關記在 #52 的延伸想法）。

**負向測試**（negative）：T7、T8、T9、T14、T14b、T17。

**威脅模型的需求**：
- R103：語音不屬於管理輸入，但仍加了大小與速率上限（只防意外）；
- R118：不受影響。

**特權**：
- `batman-voice-eth`：root，只執行 nft 指令；
- 狀態檔：root 寫在 tmpfs；讀的一方會檢查擁有者，並確認不是 symlink。

**失敗模式**：`batman_comms` 沒載入時，對手機和 `eth0` 是 **fail-open**，但會 WARN、不提交。其餘都是 fail-closed，或會顯示出來。

### 14a. STRIDE

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 語音多播（B12） | 可冒充（V1） | 可插話（V1） | `rx_from` 只是線索，可偽造 | 明文（V5） | 送少量封包就能讓全隊無聲（V1）；cgo crash 會讓整個 mesh 的 openmanetd 停掉（V3） | libopus 以 root 解碼（V2） |
| AP／`eth0`（B11） | 擋（T7） | 擋 | — 不適用：送不進來 | 收不到（T7） | 送不進來 | — 不適用 |
| 本機非 root（B15） | 送不出去（T9） | 同 | — 不適用 | 搶先綁 port 就能偷聽（V4） | 搶先綁 port 就讓 comms 停擺（V4） | — 不適用 |
| `batman-voice-eth` | — 不適用：要 root | 要 root | 有 log，含 `SSH_CLIENT` | — 不適用 | 誤開最多 120 分鐘，而且有速率上限 | 參數白名單 |
| 狀態檔 | — 不適用 | 要 root；讀的一方會檢查 | — 不適用 | 只有 IP、節點名、計數 | 寫不了 → INFO「unknown」 | — 不適用 |

## 15. 測項（追溯表在凍結後寫）

| 測項 | 驗什麼 | 負對照 |
|---|---|---|
| T1 | 首次開機：comms 開、上限 120 秒 | 沒有補丁的映像：關 |
| T3 | 入網後 60 秒內 `up` | 沒有 P3：一直停在錯誤 |
| T4 | 兩台互通；擷取封包看 PT 與大小 | 拿掉 `batman_input` 那一行：收不到 |
| T5 | 雙向，以及多跳 | 拿掉中間節點的 `bat0`：收不到（證明真的走多跳） |
| T6 | 沒插 VLM → `waiting(no_openvlm)`，log 不會洗版；插上 → `up` | 沒有 P3：沒有狀態，也不會恢復 |
| T6b | 注入 HID 錯誤 → `waiting(hid)` → 恢復 | 沒有 P3：停住 |
| T7 | AP、`eth0`：送不進來也收不到 | 拿掉表：收得到也送得進 |
| T8 | 拿掉表：fwcheck rc 1、WARN、不提交、DV FAIL | 同一個案例就是負對照 |
| T9 | 用 `nobody` 送語音：收不到 | 拿掉 `batman_comms_out`：收得到 |
| T10 | 無線電靜默時按 PTT：沒有封包從 HaLow 出去 | 結束靜默：有封包出去 |
| T11 | 按住 130 秒：110 秒時預警，120 秒時停止；放開再按就能講 | 沒有 P1：一直發 |
| T11b | `maxTxSeconds: 0`：不會停 | — |
| T11c | 按住 PTT 時重啟 openmanetd：沒有發射，直到放開 | 沒有這條規則：重啟後又發 120 秒 |
| T12 | 在**播放回呼裡**以及 goroutine 裡注入 panic：只結束這一輪，GNSS 繼續；第 5 次 → 10 分鐘退避 | 沒有 P3：整個程序倒掉 |
| T13 | 兩人在 400 ms 內先後按：第三台只播先按的那位；兩位講話者都聽到撞頻音 | 沒有 P2、P7：第三台的聲音亂掉，也沒有撞頻音 |
| T14 | PT 不對、超過 400 bytes、空封包：頻道不會變忙 | 沒有 P6：頻道變忙 |
| T14b | 少量合法封包的靜默佔線（做法見私有紀錄）：記錄 V1 的現況 | — |
| T15 | 講話途中做 `addr/repick`：5 秒內恢復 | 沒有 P3：聽不到 |
| T16 | 每一種狀態都有心跳；halow-status 的 voice 那一行；verdict 不變；鍵 15 帶有 `voice`（只給擁有者）；狀態檔變成 symlink 時拒絕讀取 | 刪掉狀態檔：INFO「unknown」 |
| T17 | `on 1`：放行並有速率上限；逾時後擋；再執行一次 `on` 會重設時間；fw4 重新載入後擋，並顯示「已關閉」 | 沒開：擋 |
| T18 | A/B 更新後仍是開；退回舊映像後是舊的狀態 | 退回就是負對照 |
| T19 | §12 的 M1–M5 | 沒人講話時的數字當作基準 |
| T20 | 普通 CM108（GPIO1 低）不會被拿來用；音效卡和 HID 是同一顆 | 沒有 P5：會被拿來用 |
| T21 | 三個 nft 檔用 `nft -c` 檢查都是 rc 0（CI） | 故意寫錯的版本：失敗 |

CI 能跑的：T21，以及 P1、P2、P3、P6、P7 的 Go 單元測試（含 race）。其餘要在節點上跑。

## 16. 發現登記表與實作細節的檢查清單（凍結後放進實作 PR）

**第三輪留下的 design MINOR（登記表）**：
- R3-A1／B-m1 `ALSA_CARD` 有第二個寫入者（mixer 的 `openMixer` 依 VID/PID 偵測）。修法：把「找同一顆裝置」的規則放進唯一一個共用的 resolver，或直接傳 card 編號、不經過環境變數。**實作 PR 之前要先有測試**：插一張普通的 CM108，再插一台有 strap 的 VLM，在重啟期間呼叫 mixer，確認不會選錯。
- R3-A3 halow-status 要顯示「eth0 voice closed」，就得記得開關曾經打開過。用一個 marker 檔，放在 `/tmp/run/batman`（#280）。
- R3-A5 `/tmp/bat-hosts` 放在大家都能寫的 `/tmp`，內容來自 mesh 上的其他節點。讀之前先檢查檔案擁有者，名稱要先清理過。查找的鏈是 IP → 鄰居表 → MAC → bat-hosts。
- R3-B2 生命週期再補三列：
  - mesh 換金鑰（V1 唯一的出路）：新舊金鑰交替的那段時間，以及 openmanetd 重啟；
  - USB 音效活著、但不送出音框：講話的人聽到開始音，聲音卻沒有送出去；
  - 上游 openmanetd 升級時，補丁要重新套用並重新檢查。
- R3-B3、R3-A4 §7.3、§8：互助單位沒打補丁的節點如果 PTT 卡住，這也是意外，而且**沒有上限**。文字要更正。
- R3-B4、R3-A6 §14：每 10 分鐘送一個構造過的封包，就能讓所有節點的語音一直停擺；攻擊者也能讓每個講話的人都聽到撞頻音。

**實作細節（每一項都要附測試）**：
- R3-A2 OpenVLM 事件來源開始時 `prevGPIO3=false`，所以「重啟後要先看到放開」這條規則會吞掉重啟後的第一次按下。要讀初始狀態（T11d）。
- R3-A7 `batman-voice-eth on`：刪除一個不存在的元素會報錯。改成同一個 `nft -f` 交易，依序做 add、delete、add。
- R3-A8 寫明 `unsupported`、`disabled`、`invalid` 三種狀態的心跳由哪個 goroutine 寫。
- R3-A9 P7（撞頻音）的判斷要放在 P2（鎖定先講的人）之前。
- R3-B-D16-1 鍵 15 的 `voice` 只放在擁有者（`full`）的分支；`status_test` 要確認隊員的回覆裡沒有這個欄位。
- R3-B-D16-2 halow-status 只輸出一個合併的 `voice` 檢查：不是 `up` 的狀態優先，其次是最近的講話者。
- R3-B6 階梯圖的文字：速率上限寫成「只防意外」；L4 寫明不同的收方可能鎖定不同的人。
- `tests/sl2/autocommit-health-255.sh`（#559 已進 main）：新增 `batman_comms` 案例時，固定的 `up(){ echo 1000; }` stub 保持不動；既有的 14 個案例都依賴它（#255 session 2026-12-15）。#255 剩下的變更都不碰本設計會改的檔案。
- `config.yml` 不是原子寫入：建議上游改。
- 帶 VLAN 標記的封包不會被過濾（和 #463 相同）。
- 大小、速率、meter 的數值依 T4、T13 校正。
- 補上 TOT 的廠商手冊引用。
- 掉包時 floor 會提早放掉：依 M4 決定要不要把 400 ms 調大。
- instrumentation snapshot 不當作介面使用。

## 17. 基準文件更新（凍結時一起做）

| 基準 | 改什麼 |
|---|---|
| `lifecycle-states.md` | 加 comms 的 S0–S9 |
| `255-threat-model.md` | B11、B12、B15；§5.6 加 F19；V1–V5 |
| `security-architecture.md` | 三張表 |
| 階梯圖集 | L1–L11 |

## 18. 給 #255 看的介面（D4）

1. `batman-input.nft` 加一行；
2. `batman-comms.nft` 加上 Makefile 的 install；
3. `fwcheck.sh` 新增兩項，以及它的三個讀者；
4. halow-status 新增 `voice` 這一項檢查；`node/status.go` 把它放進鍵 15 的 `voice` 欄位（D16），並附測試案例；
5. firmware board patch 0018（不和 0016 重疊）；
6. converge 不變。
