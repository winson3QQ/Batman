# #343：mesh 間 PTT 對講打通 — 設計 v5（語音只走 mesh）

> 狀態：**v5 已凍結（2026-12-17，擁有者）。** 凍結前提 M4 重跑通過（§12a）。剩下的都是實作細節，放在 §16，每一項附測試；追溯表在 `343-traceability.md`（公開版）。凍結後只有在實作時發現設計層級的問題，才重新打開。第五輪（只審 v3 → v5 的差異）：A、B 都判 APPROVE-WITH-CHANGES，沒有 BLOCKER；三個 design MAJOR 已依 D21 改進正文（§0x）。 v3 已審三輪（A：APPROVE；B：APPROVE-WITH-CHANGES）。v4（語音路徑可設定）在第四輪被退回，擁有者改採 D19：網路線和手機 AP 都不傳語音，連 v3 的臨時維修開關也拿掉。v5 = v3 減掉那個開關，加上 2026-12-15 的實測結果與共用有線網路的限制（§0y）。審查等級 **L3**。
> 停止規則：語音路徑這個機制已在第四輪交回擁有者（D19）。v5 只「拿掉」機制，沒有新增；送審時只審 v3 → v5 的差異（§0y）。
> 上游：#343（v2.1）←#75。板級驗證在 #406。v1、v2、三輪審查報告，以及這份設計未刪減的版本，放在私有 repo `Batman-P/design/343-mesh-ptt/`。公開版中的攻擊細節標為「見私有紀錄」。
> 圖：`343-comms-states-v3.svg`（comms 狀態圖，v5 不改）、`343-ladders-v5.mmd`（L1–L9、L11、L12）。
> **凍結前提（D11）**：量測已做（§12a）。M4「一人講話」2026-12-17 重跑 3 輪，ping 掉包 0%，通過條件 ≤ 2%（§12a）。12-15 那次 9% 沒有重現，仍未歸因（❓）。

## 擁有者決定（2026-12-15，全部記在 #343）

| # | 決定 |
|---|---|
| D1 | comms 在所有入網節點一律開啟 |
| D2 | 手機 v2.1 不參與對講，在橋接層擋掉語音；可行性探索記在 #219 |
| D3 | 接受：持有 mesh 金鑰的人能干擾語音頻道（V1） |
| D4 | 介面先給 #255 看，等 ⑧ 之後同一輪合併 |
| D5 | 結構採 B：Batman 對 openmanetd 打補丁（不送回上游，見 D20 與 §2b）；沿用既有的補丁機制（firmware 0014、0016） |
| D6 | 發射上限 120 秒：剩 10 秒時預警，放開再按就重新計時；設定為 0 表示關閉 |
| D7 | 客戶版 comms 永遠開。後果：遇到漏洞或持續干擾時，除了重刷每一台，沒有辦法讓語音下線。「擁有者簽章的語音下線開關」記在 #52 的延伸想法 |
| D8（**被 D19 取代**） | `eth0` 擋語音；另有一個只存在記憶體、會自動逾時、要 root 才能用的維修開關 |
| D9 | 接受殘餘風險 V2（見私有紀錄） |
| D10 | 接受語音是明文；SRTP 記在 #52 的延伸想法 |
| D11 | 空中時間量測是凍結的前提 |
| D12 | 做一次公開資料的專利初步檢索 |
| D13 | 「鎖定先講的人」只防意外；出廠的節點全部打補丁，所以同一講話者最多佔多久由發話端的 P1 保證。有心人的濫用歸入 V1 |
| D15 | 接受殘餘風險 V4（見私有紀錄） |
| D16 | 語音狀態現在就放進鍵 15（第三輪 B 的 MAJOR-1）；App 的畫面在 #219 |
| D14 | 加撞頻音：本機在發射時，如果在同一個 talkgroup 收到別人的合格語音，就在講話者的耳機裡響一聲，每次發射最多響一次 |
| D17（**被 D19 取代**） | 語音路徑依部署設定（`eth0`、手機 AP 可開） |
| D18（**被 D19 取代**） | v2.1 由 root 工具設定 |
| D19 | 2026-12-17：v2.1 **語音只走 `bat0`**。`eth0` 和手機 AP 都不傳語音，沒有任何開關，root 也開不了。「依部署設定」整個移到 #219（擁有者用手機簽章指令設定，存進 R 紀錄）。已知限制見 D21 |
| D20 | 2026-12-17：補丁都不送回上游；依 GPL 隨映像提供原始碼（§2b） |
| D21 | 2026-12-17（第五輪之後）：維持 D19，加上規則：**同一個有線網路只接一台要通話的節點**。接了兩台以上時：它們彼此聽不到；mesh 上其他人講話時，**只有認領那個講話者的那一台聽得到**，其他台聽不到，而且是哪一台可能會變（F23）。操作說明寫明；halow-status 提示。一併接受殘餘風險 V6（見私有紀錄） |
| D22 | 2026-12-17（實作後實機測試，擁有者）：接受殘餘風險 V7（見私有紀錄）。理由：v2.1 是 Pi 4 的驗證版，不是量產機；量產機沒有外露的網路孔；手機熱點的密碼由認領那台的擁有者設。不加新機制 |

## 0. 變更紀錄

### 0x. 第五輪之後（D21）

| 發現 | 怎麼處理 |
|---|---|
| A-M1／B-M2：限制比 v5 寫的大。依 batman-adv 2024.3 `net/batman-adv/bridge_loop_avoidance.c` `batadv_bla_rx()`，第三台節點的廣播在共用有線網路的節點中只交給認領它的那一台，其他台丟掉；原本由那一台經有線轉送，但 D19 擋了有線 | D21：規則「同一個有線網路只接一台要通話的節點」；F23、§3.5 的提示、§6、§7.3、§8、L12（加上第三台 C）、T25（三台）都改 |
| B-M1、A-m2：`eth0` 那一側的殘餘風險寫得不完整 | 新增殘餘風險 V6（見私有紀錄），擁有者 D21 接受 |
| A-m1：§5 把 `autocommit-health-255.sh` 列為 fwcheck 新項目的測項，但它把 `batman_fw_ok` 換成假的 | §5 改列 `tests/w439/fwcheck-439.sh`、`tests/463/fwcheck-463.sh`（兩個都要載入 `batman-comms.nft`） |
| A-m5、B-m3：§1a 還寫「送回上游」；A12 還描述已拿掉的集合 | 改正 |
| 其餘 MINOR（實作細節） | 列進 §16 的檢查清單，各附測項 |

### 0y. v3 → v5（2026-12-15 實機測試；v4 被退回；D19）

| 來源 | v5 怎麼處理 |
|---|---|
| D19 | 拿掉 v3 的 `extra_if` 和 `batman-voice-eth`（§3.3、§3.4）。規則變成單純的「不是 `bat0` 就丟」。v3 中因為這個開關才有的內容一併刪除：T17、L10、R3-A3、R3-A7、STRIDE 那一列、中斷表那一列 |
| v4 第四輪的發現（存檔放進 `ruleset-post` 造成沒有防火牆等） | 都是 v4 的存檔造成的；v5 沒有存檔，不適用。v5 的 nft 檔仍是 rom 裡的固定檔，和 #439、#463 相同 |
| 實機：兩台節點共用有線網路時，語音整個消失（F23） | §6、§8、L12 寫成已知限制（第五輪後依 D21 改寫）；halow-status 顯示提示（§3.5，依 A15）；操作說明寫明 |
| 實機：原版 openmanetd 偵測得到 PTT | 沒有新增補丁（之前提過的「主動輪詢」補丁是我的誤判，已在 #343 撤回） |
| 實機：延遲 | P0 多一個預設值 `playbackLatencyMs: 20`（§3.1） |
| 實機：空中時間與重播次數 | §12a。「同一碰撞範圍約 3–4 台」是推算值；多跳與容量實測移到 #384（擁有者 2026-12-15：只有 2 台節點） |
| 第三輪登記表裡能順手改的文字 | R3-B3／R3-A4（意外佔線也可能沒有上限）已改進 §7.3、§8 |
| design-check 要求的段落（v3 沒有） | 新增 §1a 現成平台對照、§6a 重開與等待、§7a 節點狀態圖對照；§14 逐一走過每種行動者與攻擊面變化 |

### 0a. v2 → v3（第二輪：A 判 APPROVE-WITH-CHANGES，B 判 REJECT）

| 發現 | v3 怎麼處理 |
|---|---|
| B-M1、A-m3：v2 對有心人的防護說得太滿 | D13：P2 只防意外，有心人的濫用歸入 V1。速率與大小限制只防意外（§3.3） |
| A-M1、B-M2：解碼發生在 miniaudio 的 C 執行緒回呼裡，`safeGo` 包不到；`broken` 狀態等於幫攻擊者讓 comms 長時間停擺 | P3：`recover` 放進 malgo 的 `onData`、`captureCallback`，以及三個 timer 回呼。拿掉 `broken`，改成長退避（10 分鐘）。T12 改成在回呼裡注入 panic |
| A-M2、B-M3：狀態檔的寫入端和讀取端對不上；中繼節點會一直出現 WARN；`Enable()` 沒被呼叫時沒有人寫狀態檔；`reason` 是自由文字；voice 的 WARN 會蓋掉其他 WARN | P4：每個狀態都有心跳；新增 `unsupported`、`disabled`、`invalid` 三種狀態；`reason` 限定在固定清單；voice 那一行只會是 OK 或 INFO，不改變 verdict；halow-status 輸出的讀者都列出來並有測項（§5） |
| A-M3（實作）：`Disable()` 會死鎖；失敗原因傳不回來；`ALSA_CARD` 殘留；音效卡仍是依 VID/PID 選 | §3.1 P3、P5 分別寫進規則 |
| A-M4、B-M4：容量量測看不到模型預測的飽和；退路說錯了 | §12 改寫：量出每一路語音的空中時間與重播次數，代入模型，得出「同一無線範圍最多幾台」；退路改成真的能省空中時間的選項 |
| B-M5：殘餘風險寫得不完整 | §14 改寫 V1–V5（見私有紀錄） |
| A-m1：P0 的位置錯了 | `sample_config.yml` 用 board patch 修改（比照 0014）；Go 程式碼用套件補丁 `901-*` |
| A-m2、B-m：meter 沒有逾時也沒有大小上限 | 加 `timeout`、`size`；寫明 set 滿了之後新來源不受限 |
| A-m4：`nft add element` 不會更新既有元素的逾時 | 工具先刪再加 |
| A-m5：L4（兩人同時按 PTT）沒有擁有者決定 | D14 撞頻音 |
| A-m6：只送切換事件的 PTT 來源 | P1 寫明處理方式 |
| A-m7：狀態檔路徑 | 改為 `/tmp/run/openmanetd/`（依 #280）；2026-12-17 勘誤改為 `/tmp/run/openmanetd-comms/`（擁有者決定，見 P4） |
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
| F2 | comms 只聽 RTP 的 5 個 port，並在 `br-ahwlan` 上加入群組 | 節點 C 2026-12-15（臨時空橋）：`netstat`、`ip maddr` |
| F3 | 映像預設 `comms.enable: false`；設定檔是 conffile，由套件安裝 | 節點 C；packages@4736e44 `openmanetd/Makefile:79` |
| F4 | `batman_input` 預設丟棄，沒有放行語音 | `feed/batman-prov/files/batman-input.nft` |
| F5 | comms 啟動時如果沒有介面、沒有 IPv4，或 listen 失敗，就回傳錯誤並停下；`running` 仍是 true，所以再呼叫 `Enable()` 也沒有作用；`Disable()` 拿著 `m.mu` 等 `done` | `lifecycle.go:363`、`device/network.go:12-35`、`network.go:378-383`、`manager.go:133-185` |
| F6 | 沒有 VLM 或 HID 出錯時，事件通道被關掉，comms 整個停掉；原因傳不出來 | `control/openvlm.go:183-185,214-221`、`transmit.go:344-347`、`lifecycle.go:441-443` |
| F7 | procd 觸發器：`bat0` up 時重啟 openmanetd；respawn 參數為 3600/5/5 | 上游 `openmanetd.init`；節點 C |
| F8 | `br-ahwlan` 的埠有手機 AP、`eth0`、`bat0`；`br_netfilter` 已載入 | `254-p3-impl.md:62`；節點 C |
| F9 | 還沒入網的節點沒有 `br-ahwlan` | 節點 C |
| F10 | 半雙工：任何解析得了的 RTP 都會讓本機的 PTT 被拒 400 ms；`openvlm` 沒有發射上限 | `receive.go:256-276`、`half_duplex_gate.go:11,46`、`transmit.go:192-198` |
| F11 | jitter buffer 每個 port 只追蹤一個 SSRC，SSRC 一換就重設，並記一行 Info | `rtp/jitter.go:171-176`、`receive.go:285-290` |
| F12 | 送出用的 socket 綁在啟動時的位址上 | `network.go:313-316,341-342` |
| F13 | 收到的語音在 miniaudio 的播放回呼裡解碼（C 執行緒）；另有 3 個 timer 回呼 | `lifecycle.go:68`、`receive.go:321-345`、`malgo_playback.go:129-138`、`port_channel.go:243`、`rtp/transport.go:106`、`control/openvlm.go:234` |
| F14 | 沒有 strap 的 CM108 也會被拿來當 PTT 來源；音效卡依 VID/PID 選，`ALSA_CARD` 用 `os.Setenv` 設定 | `control/openvlm.go:104-121,372,404-446` |
| F15 | 收方用 `SO_REUSEPORT` 綁 `0.0.0.0` | `network.go:47-58,378` |
| F16 | converge 只改寫自己管的頂層鍵 | `ckeys/files.go:43-55,171-197` |
| F17 | openmanetd 每次開機都把 `multicast_mode` 設回 0（泛洪） | `deploy/provisioning/meshpoint-1.8.0.sh:16` |
| F18 | openmanetd 1.3.10-r2；上游 1.4.0 沒有修這些問題 | 節點 C；1.4.0 原始碼 |
| F19 | Batman 已經對 openmanetd 打過補丁：0014 改 init 檔，0016 是套件補丁 | firmware `patches/ekh-bcm2711/` |
| F20 | 開機順序：`S10boot` → `S19firewall` → `S20network` → `S99openmanetd` | 節點 C |
| F21 | halow-status 的 verdict 只取最差的那一項；node status 只把 verdict 和 `storage` 那一項放進鍵 15 | `halow-status:64-66`；`node/status.go:138-160,227-243` |
| F22 | `CommsSupported()` 沒有 CM4 的型號 | `internal/util/board/supported_features.go:126-140` |
| F23 | 多台節點的 `eth0` 接在同一個有線網路時，batman-adv 的 BLA 把它們當成同一條 backbone 上的閘道。mesh 上某人的廣播，只有「認領」那個來源 MAC 的那一台會收，其他台丟掉，預期由認領的那一台經有線轉送；`batman_comms` 擋了有線那一份，所以其他台聽不到。它們彼此之間也一樣。2026-12-15 兩台實測時互相聽不到，拔掉一台的網路線後語音走 HaLow（收方從 `bat0` 收到 399/399） | 原始碼：batman-adv 2024.3 `net/batman-adv/bridge_loop_avoidance.c` `batadv_bla_rx()`（未認領就由自己認領；別台認領的多播直接丟掉，註解「the responsible gateway is in charge」）；實機：節點 A + 節點 B（#343 留言）。第三台的那一段還沒實測（T25） |
| F24 | rom 的 nft 檔裝在 `/usr/share/nftables.d/ruleset-post/`，由 fw4 和整套規則在同一個 `nft -f` 交易裡載入；其中一個檔有錯，整套失敗（F70） | `feed/batman-prov/Makefile:70-73`；`docs/design/254-p3-impl.md:111,123,470` |

## 1a. 現成平台對照

整個功能是「入網節點之間的按鍵通話（PTT）語音」。先問有沒有現成的平台已經提供。

| 平台／標準 | 提供什麼 | 我們沒有、它有的 | 為什麼用或不用 | 來源 |
|---|---|---|---|---|
| OpenMANET `openmanetd` 的 comms（節點映像已內建） | RTP/Opus 多播、talkgroup、半雙工、OpenVLM 的 PTT 與音效 | — | **採用**：就是它。缺的是預設開啟、防火牆放行、失敗後恢復、發射上限、狀態顯示 | `docs/expansion-gps-ptt.md`；F1–F22 |
| 3GPP MCPTT（off-network，TS 24.379） | 有發言權仲裁、優先權、加密的 PTT | 發言權仲裁、端到端加密 | 不用：要 ProSe 與完整的 IMS 用戶端，節點上沒有；mesh 沒有中心 | https://www.3gpp.org/dynareport/24379.htm |
| Mumble（伺服器加用戶端，ATAK 的語音外掛常用） | 有伺服器的群組語音、加密、存取控制 | 加密、帳號 | 不用：要一台伺服器，網路分開後伺服器那一側以外的人不能講話 | https://www.mumble.info/ |
| RTP 群組會議（RFC 3550） | 無伺服器的多播語音、SSRC、RTCP | — | comms 已經照這個做 | https://www.rfc-editor.org/rfc/rfc3550 |

結論：**採用** openmanetd 的 comms，缺的部分用補丁補上（不送回上游，D20）；防火牆照 Batman 既有的 rom nft 檔做法（#463）。沒有自己另做語音。

擁有者決定 2026-12-15（D5）：採用 openmanetd 的 comms，Batman 打補丁（D20：不送回上游）。擁有者決定 2026-12-17（D19）：v2.1 語音只走 mesh。

## 2. Prior art

| 既有做法 | 怎麼做 | 我們取什麼、哪裡不同 |
|---|---|---|
| Batman 既有的 openmanetd 補丁（F19） | board patch 修改 feed 的檔案（0014）；套件補丁 `900-*`（0016）；用 Batman-Witness 和 `check-board-patches.sh` 確認有套上 | 照用：board patch 0018 改 `sample_config.yml`，同一個 board patch 新增套件補丁 `901-batman-343-comms.patch` |
| nftables bridge family；Freifunk Gluon 的 `gluon-ebtables-filter-multicast`；Batman #463 的 `batman-mesh-dhcp.nft` | 在 bridge 層依埠過濾多播，用到三個 hook | 照 #463 的寫法；我們是讓語音**只能**走 `bat0` |
| Batman 的 `batman_alfred_out` | `meta skuid != 0` 擋掉非 root | 照用 |
| 無線電的發射上限（TOT） | 連續發射超過時間就停；之前有預警音；放開再按就重新計時 | P1（D6）。廠商手冊（2026-12-18 補上）：Kenwood 在到期前 10 秒響預警；Motorola 到期時響持續低音直到放開 PTT；Motorola 頻道忙時按著就一直響忙音。提示音的規格見 P7 之後的勘誤 |
| FM 無線電的撞頻與捕獲效應 | 兩台同時發射時，收方通常只聽到較強的一台，或聽到怪聲 | P2 相當於「先到的贏」；D14 撞頻音補上「聽到怪聲」那條線索 |
| OMA PoC TBCP、3GPP MCPTT、BFCP（RFC 4582） | 由伺服器或仲裁者決定誰有發言權 | 不採用：mesh 沒有中心 |
| batman-adv 的多播最佳化（`multicast_mode`、`multicast_fanout`） | 用 snooping 改成單播或只送給要收的節點 | 依 §12 的量測結果再決定；openmanetd 每次開機都把它設回 0（F17），要改就屬於另一個決定 |
| 程序內的監督機制（Erlang/OTP supervisor、systemd 的 `Restart=` 加退避） | 子系統失敗就退避重啟 | P3 |
| batman-adv Bridge Loop Avoidance | 同一個有線網路上的多台 mesh 節點互相認領，從 mesh 回來的重複廣播被丟掉 | 不改 BLA。共用有線網路時語音不可靠，v2.1 的規則是一個有線網路只接一台要通話的節點（D21）；#219 做「有線也能傳語音」時再處理 |
| Go 的 cgo 回呼裡用 `recover` | panic 不會穿過 C 的堆疊；回呼要自己 recover | P3：每個回呼的入口都 recover |

來源：
- nftables bridge filtering：https://wiki.nftables.org/wiki-nftables/index.php/Bridge_filtering
- Gluon：https://gluon.readthedocs.io/en/latest/package/gluon-ebtables-filter-multicast.html
- batman-adv：https://www.open-mesh.org/projects/batman-adv/wiki/Multicast-optimizations
- procd：https://openwrt.org/docs/guide-developer/procd-init-scripts
- RFC 4582：https://www.rfc-editor.org/rfc/rfc4582
- batman-adv BLA：https://www.open-mesh.org/projects/batman-adv/wiki/Bridge-loop-avoidance-II

專利：檢索結果是法律工作底稿，留在私有紀錄（律師問題 15）。

### 2b. 專利檢索的範圍

依 D12，只檢索我們自己加的部分：
- P1 發射上限加預警與重新計時；
- P2 收方鎖定先講的人；
- D14 撞頻音；
- bridge 埠限制；
- P3 只重啟子系統。

語音方法本身是上游的（openmanetd）。openmanetd 原始碼的 LICENSE 是 **GPLv3**（`openmanetd-1.3.10/LICENSE`；OpenMANET feed 的套件 Makefile 寫 `PKG_LICENSE:=MIT`，以原始碼為準），所以 P0–P7 是 GPLv3 程式的修改：放在 firmware 的 board patch 0018（套件補丁 901），隨映像散布時依 GPL 提供完整對應原始碼。P5 的 strap 檢查不是保護機制，使用者有權改掉它。
- **送回上游（D20，擁有者 2026-12-17）**：都不送。代價：每次上游 openmanetd 改版，補丁都要由我們重新套上並重測（生命週期「上游升級」那一列，R3-B2）。這份檢索不是法律意見；能不能實施（FTO）由擁有者和律師決定。

### 2c. 專利初步檢索結果（2026-12-15）

法律工作底稿，留在私有紀錄（律師問題 15）。檢索範圍見 §2b。

## 3. 設計

### 3.1 openmanetd 補丁（firmware board patch 0018：改 `sample_config.yml`，並新增 `901-batman-343-comms.patch`）

**P0 預設值**：`sample_config.yml` 改成 `comms.enable: true`、`controlSource: openvlm`、`maxTxSeconds: 120`、`playbackLatencyMs: 20`（實測：發話端從 323 ms 降到 128 ms，擁有者聽不出爆音；設 10 時約 83 ms，但偶爾有爆音。⚠️ 鍵名依實機測試時的設定檔，寫補丁時對 openmanetd 原始碼核對，A18）。這一項放在 board patch 的 hunk 裡，比照 0014，不放在原始碼補丁。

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
- 勘誤（2026-12-18，擁有者在場；P1 與 P7 的提示音）：程式沒有照上面的寫法做，三種提示音都只播**一個音框（20 ms）的純正弦波**（firmware#53 的 `batman343_tx.go` `batman343Tones`）。擁有者在 build 27 映像上判定：T11 的預警「太小太不明顯」，T13 的撞頻音「沒聽到」；功能本身有作用（第 120 秒有停、撞頻有計數）。上面「兩聲短嗶」「三聲低音」的寫法也不夠：沒有規定長度和音色。改成下面的規格（擁有者 2026-12-18 同意），依據：
  - 醫療警報 IEC 60601-1-8：用一串脈衝而不是單一個音；每個脈衝帶諧波（基頻 150 Hz～1 kHz，諧波到約 4 kHz），因為純音容易被環境聲蓋掉或在某些位置抵消；中優先的脈衝約 90～200 ms。
  - 工作場所危險信號 ISO 7731：容易辨認、和其他聲音分得開、時間節奏是辨認的關鍵。
  - 專業對講機的慣例（Motorola CLK、GP300 與 Kenwood TK 系列的使用手冊）：到期前有預警（Kenwood 在 10 秒前），到期切斷時響**持續的低音直到放開 PTT**，頻道忙時按著就一直響忙音。

  | 提示 | 什麼時候 | 聲音 |
  |---|---|---|
  | 預警（P1） | 發射到 `max − 10` 秒（預設第 110 秒），`max − 5` 秒再響一次 | 3 個脈衝，每個 160 ms（8 個音框）、間隔 100 ms，基頻 1000 Hz 帶諧波 |
  | 超時（P1） | 到 `max` 秒停止發射時起 | 持續低音（基頻 200 Hz 帶諧波），**一直響到收到 PTTUp**；PTT 已經放開就不響 |
  | 撞頻（P7） | 每次發射第一次撞頻時 | 5 個脈衝，每個 80 ms（4 個音框）、間隔 40 ms，1000 Hz 與 800 Hz 交替，帶諧波 |

  - 音高與音量由擁有者在 VLM 托咪上用耳朵選定（2026-12-18，從錄好的音檔播放比較）：超時音從 400 Hz 降到 200 Hz；撞頻音試過 1000／500、1250／625、1500／750、2000／1000，選 1000／800；音量 0.5 滿刻度（試過 0.2、0.35、0.5、0.7），比開始／結束提示音（0.2）大約 8 dB。開始／結束提示音不變。提示音只在本機播放，不送上 mesh（和原本一樣）。
  - 每個音由基頻加 2～4 次諧波組成（都在 4 kHz 以下），脈衝前後各 5 ms 淡入淡出，避免爆音。播放端每個週期只取一個 20 ms 音框，所以提示音一個音框一個音框排入；播放佇列從 4 加深到 64，裝得下最長的預警（34 個音框）。提示音框會先於語音播放（和原本的開始／結束音一樣），所以超時音響著的時候聽不到別人，放開就恢復。
  - 超時音的停止條件和「已逾時」記號同一個（收到 PTTUp 就清掉）；comms 這一輪結束時（`Disable`、位址變了）也停，不會留在下一輪。
  - 測試（openmanetd 單元測試，追溯表 TN-1～TN-5）：三種音的長度、脈衝數與間隔；每個音含基頻以外的諧波；超時音在 PTT 按住時一直排入、收到 PTTUp 後不再排入；PTT 已放開時逾時不排入超時音。負對照：用舊的單一音框產生器跑同一組測試要 FAIL。

**P3 comms 的監督迴圈**，改 `manager.go`：
- 監督 goroutine 用迴圈呼叫 `start(ctx)`。回傳時如果 ctx 沒被取消，就記下原因、退避後重試：
  - 退避從 2 秒開始加倍，上限 60 秒；
  - 連續成功跑滿 5 分鐘就歸零。
- 同一個原因只有第一次記 Warn，之後記 Debug。
- **狀態存在 atomic 欄位裡，不拿 `m.mu`**，所以 `Disable()` 拿著 `m.mu` 等 `done` 時不會死鎖。`IsRunning()` 只有在 `up` 時回 true。
- **原因傳得回來**：`EventSource` 介面加一個 `Err() error`，事件通道關閉後可以讀到原因（`no_openvlm`、`hid`）；`start` 回傳錯誤時一併帶出原因。
- **`ALSA_CARD`**：每一輪開始時先 `os.Unsetenv`，再偵測。
  - 勘誤（2026-12-18，firmware#55 的兩輪 review）：`controlSource: openvlm` 時，只有 `SelectOpenVLMCard`（檢查過 strap）寫 `ALSA_CARD`。mixer 的偵測（`MixerCardDetector`）和執行中的音效恢復（`tryAudioRecovery`）都不再自己選卡；P5 的 sysfs 修好後，上游的偵測會把任何一顆 CM108 選成音效卡。其他控制來源照舊。拔掉 VLM 後到下一輪開始前 `ALSA_CARD` 仍是舊卡號，記為已接受（#343 清單）。
- **位址監看**：在 `up` 時每 5 秒檢查一次，綁定的位址如果已不在介面上（或介面不見了），就結束這一輪。
- **panic**：
  - 11 個 goroutine 改用 `safeGo` 啟動；
  - malgo 的 `onData`、`captureCallback`，以及 3 個 timer 回呼，入口都加上 `recover`；
  - 回呼裡發生 panic 時，靜音並以不阻塞的方式通知監督迴圈，把這一輪結束；
  - 10 分鐘內 panic 達到 5 次，退避改成 **10 分鐘**，而且之後一直維持 10 分鐘，直到連續成功跑滿 5 分鐘。**不會停住不動**；
  - openmanetd 程序崩潰時由 procd 重啟。
- 勘誤（2026-12-18，實機，firmware#55）：停止 comms 時 stack overflow。上游 `startHardwareAudio` 的具名回傳值 `cleanup` 被 `:=` 寫入，再被 `return wrapped` 換成 wrapped 自己，wrapped 就一直呼叫自己；音效起來過之後，每次結束一輪或停止都會 `fatal error: stack overflow`，procd 再送 SIGKILL。P3 在同一個程序裡結束一輪再重來，所以每一輪結束都會碰到。修正：硬體的 cleanup 用另一個名字。實機負對照：沒修的 7 秒、SIGKILL；修正版 2 秒乾淨結束。測試：`TestBatman343_AudioCleanupRunsOnce`、`TestBatman343_StartHardwareAudioDoesNotCallItsOwnResult`（舊檔案會 FAIL）。
- **一開機就寫狀態**：openmanetd 啟動時，即使不呼叫 `Enable()`，也要寫出狀態：
  - 板子不支援時寫 `unsupported`；
  - `enable=false` 時寫 `disabled`；
  - `Validate` 失敗時寫 `invalid`。

**P4 狀態檔** `/tmp/run/openmanetd-comms/comms-status`（root，0600，資料夾 0700）：
- 勘誤（2026-12-18，擁有者）：原本是 0644。檔案裡有最近講話者的位址，讀它的只有 root（halow-status、DV），所以改成 0600、資料夾 0700；搬出 #41 的 0700 tmpfs 之後它曾經任何人都讀得到。舊版 openmanetd 留下的 0755 資料夾也會被收緊。測試：openmanetd 的狀態檔測試要求 0600／0700（舊模式 FAIL）、DV T16 以 `nobody` 開檔必須被拒（#585）。firmware#58。
- 勘誤（2026-12-17，擁有者）：原本放在 `/tmp/run/openmanetd/` 底下，和 #41 的資料庫 tmpfs（16 MiB，`batman-omd-db`）是同一個掛載。資料庫由 mesh 餵資料、沒有老化，持有 mesh 金鑰的人可以把它塞滿，一直到重開機；塞滿後狀態檔寫不進去，halow-status 15 秒後顯示「status unknown」，看不出原因。改成自己的資料夾 `/tmp/run/openmanetd-comms/`（root 0755，2026-12-18 改為 0700，見上一條；openmanetd 建立；`/tmp/run` 是 root 0755，非 root 不能預先建立）。兩邊的設計都沒有寫到對方，這是 #41 的審查（v2.0-3）發現的。測試：`tests/343/halow-status-voice-343.sh` 的「不在 #41 掛載底下」、openmanetd 的 `TestBatman343_StatusPathOutsideDBMount`、DV T16 的掛載點檢查。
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
- 勘誤（2026-12-18，實機，firmware#55）：上游 `DiscoverCM108` 列 `/sys/bus/usb/devices` 時只收 `IsDir()` 為真的項目，但那裡每一項都是指向 `/sys/devices` 的 symlink，所以一顆 CM108 都找不到。上游找不到時會退回依 VID/PID 開，P5 不退，於是插著有 strap 的 VLM-KW 也停在 `waiting(no_openvlm)`（兩台節點；唯讀探針讀到 GPIO1 為高）。修正：先跟著 symlink 判斷是不是資料夾。測試：`TestBatman343_DiscoverFollowsSysfsSymlinks`（用真的 symlink；拿掉修正時找到 0 顆），DV T17。

**P6 先檢查再算數**：PT 不是 111、payload 為 0 或大於 400 bytes 的封包都丟掉並計數，不標記為忙。⚠️ 這只防意外與畸形封包；格式合法的封包仍會被處理（V1、V2）。

### 3.2 Batman：`batman_input` 加一行（#255 的檔案，依 D4 先給他們看）

```
iifname "br-ahwlan" ip daddr 239.192.41.1 udp dport 38801-38864 accept comment "batman-input: comms"
```

### 3.3 Batman：`batman-comms.nft`（新檔，rom）

語音只可能從 `br-ahwlan` 的三種埠進出：`bat0`（mesh）、`eth0`（網路線）、手機 AP。v2.1 只放行 `bat0`（D19），沒有開關。

```
add table bridge batman_comms
delete table bridge batman_comms
table bridge batman_comms {
	chain forward {
		type filter hook forward priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 iifname != "bat0" counter drop comment "batman-comms: only bat0"
		ether type ip ip daddr 239.192.41.0/24 oifname != "bat0" counter drop
	}
	chain input {
		type filter hook input priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 iifname != "bat0" counter drop
		ether type ip ip daddr 239.192.41.0/24 ip length > 480 counter drop comment "batman-comms: size"
		ether type ip ip daddr 239.192.41.0/24 meter voice_src size 64 { ip saddr timeout 10s limit rate over 120/second burst 60 packets } counter drop comment "batman-comms: rate"
	}
	chain output {
		type filter hook output priority 0; policy accept;
		ether type ip ip daddr 239.192.41.0/24 oifname != "bat0" counter drop
	}
}

add table inet batman_comms_out
delete table inet batman_comms_out
table inet batman_comms_out {
	chain out {
		type filter hook output priority 0; policy accept;
		ip daddr 239.192.41.0/24 meta skuid != 0 counter drop comment "batman-comms: non-root"
		udp dport 38801-38864 meta skuid != 0 counter drop comment "batman-comms: non-root port"
	}
}
```

- 這是 rom 裡的固定檔，和 `batman-mesh-dhcp.nft`（#463）、`batman-http.nft`（#439）同一個目錄、同一種寫法：每次 fw4 載入時先刪表再建表。執行期間沒有任何程式寫它（v4 被退回的原因就是執行期寫進這個目錄的檔）。
- 和 v3 的差別：拿掉 `extra_if` 和它的速率規則（D19）。
- 勘誤（2026-12-17，#572 的 security review）：只擋送往群組的封包不夠。本機非 root 程序可以從節點的另一個位址送 unicast 到 `127.0.0.1` 的語音 port，經 `lo` 進到本機的 comms 接收端（bridge 規則看不到 `lo`，`batman_input` 放行 `lo`）。所以 `batman_comms_out` 也依 port 擋非 root。L8 的意思不變，規則補齊；測試在 `tests/343/comms-filter-343.sh` 的 local 兩項。
- **大小和速率限制只防意外**（D13）：
  - 限制可以被繞過（見私有紀錄）；
  - 數值在 T4、T13 校正。
- IGMPv3 的報告送往 `224.0.0.22`，不受影響。

### 3.4 （刪除）

v3 的 `batman-voice-eth`（`eth0` 的臨時維修開關）依 D19 拿掉。要在節點上聽語音的維修情況，用一台入網的節點加 VLM。

### 3.5 Batman：fwcheck 與 halow-status

- `batman_fw_ok` 多檢查兩張表（`batman-comms: only bat0`、`batman-comms: non-root`）。
- halow-status 新增一項檢查 `voice`，**只會是 OK 或 INFO，所以不改變 verdict**（F21）：
  - `up` → OK「voice: up」；
  - `waiting` 加上原因、`disabled`、`unsupported` → INFO；
  - `backoff_panic` → INFO「voice: recovering after errors」；
  - 本機正在發射 → INFO「transmitting N s」；
  - 有 `rx_from` 時 → INFO「last talker: <節點名或 IP>（可偽造，只當線索）」；
  - 這台看得到同一個有線網路上有別的 batman 節點（`batctl bbt -H` 有任何一行；指令出錯或沒入網時不顯示，A15） → INFO「another node shares this wired network: voice on this node is unreliable — keep one voice node per wired network」。只在開發版看得到 halow-status；客戶版經鍵 15（#219 的畫面）；
  - 狀態檔不存在或超過 15 秒沒更新，而 openmanetd 在跑 → INFO「voice status unknown」。
- **鍵 15（D16）**：`node/status.go` 在讀 `checks[]` 時，除了 `storage`，也把 id 為 `voice` 的那一項訊息放進鍵 15 的 `voice` 欄位（字串，最長 `statusHealthMax` = 200 bytes，和 `storage` 一樣截斷）。這是 #255 的檔案，依 D4 要先給 #255 看。App 要等 #219 才會讀這個欄位。
- 讀狀態檔前先確認它是 root 擁有的一般檔案，而且不是 symlink；`reason` 不在清單內就顯示 `other`。
- `voice` 那一項仍然只輸出一個合併的檢查（R3-B-D16-2）。內容的優先順序：不是 `up` 的狀態 → 共用有線網路的提示 → 最近的講話者。超過 200 bytes 時從後面截掉。

### 3.6 不做的

- 不做語音加密（D10，#52）。
- 不改 `multicast_mode`，依 §12 的量測結果再決定。
- 不碰手機和 App（D2；App 之後要讀 halow-status 的 `voice` 那一項，列在 #219）。
- 不做關閉 comms 的方法（D7，#52）。
- 不做任何語音路徑的開關（D19）：`eth0`、手機 AP 都不傳語音；擁有者設定移到 #219。
- 不改 batman-adv 的 BLA。
- `scripts/depersonalise.sh` 裡設成 web 模式的那一段，改成 `openvlm`。

## 4. 擁有權

| 資源 | 唯一的寫入者 | 只讀的 |
|---|---|---|
| rom 的 `sample_config.yml` | firmware 建置（board patch 0018） | — |
| `/etc/openmanetd/config.yml` | openmanetd（執行期，不是原子寫入）、converge（只寫它管的鍵）。這是既有的兩個寫入者（#439 §170），本設計不新增 | comms |
| comms 生命週期與監督狀態 | CommsManager 的監督迴圈（atomic 欄位） | API、狀態檔 |
| openmanetd 程序 | procd；hotplug `30-openvlm-openmanetd`（OpenMANET packages `boards/bsp-common`） | — |
| `/tmp/run/openmanetd-comms/comms-status` | openmanetd（P4） | halow-status |
| `batman_input` 的 comms 規則；`batman_comms`、`batman_comms_out` | rom 檔，由 fw4 載入 | fwcheck |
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
| halow-status 的 `voice` 檢查 | halow-status → `node/status.go`（鍵 15 的 verdict 不變；D16：`voice` 的訊息放進鍵 15 的 `voice` 欄位）、App（之後經 provd，#219）、DV | `checks[]` 裡的 id `voice`，只會是 OK 或 INFO；v5 多一種訊息（共用有線網路），格式不變 | — | root | `node/status_test.go` 加兩個案例：verdict 不變；鍵 15 帶出 `voice` 欄位，超過 200 bytes 時截斷；`tests/prov-p1/halow-status-txn.sh` 加 voice 那一行；T16 |
| 鍵 15 的 `voice` 欄位（D16） | `node/status.go` → App | 字串，≤ 200 bytes | 沒有這一項時就不帶這個欄位；App 不認識的欄位不使用 | root（provhelper） | App：**missing**，由 #219 的 PR 補上測項（App 讀到 `voice` 並顯示）；節點端由 `node/status_test.go` 負責 |
| `batctl bbt -H` 的輸出（共用有線的提示） | batman-adv → halow-status | 每台別的 backbone 閘道一行；沒有任何一行＝沒有共用 | 指令出錯、沒入網 → 不顯示提示（不猜）。殘餘風險 V6（見私有紀錄） | batman-adv（核心） | halow-status：T25 |
| `batman_fw_ok` 新增兩項 | rom → halow-status、batman-autocommit、DV `web-doors-439` | rc 0 或 1，加上原因 | 失敗 → WARN、不提交、DV FAIL | root | `tests/463/fwcheck-463.sh`、`tests/w439/fwcheck-439.sh` 各加一個案例（兩個都要能載入 `batman-comms.nft`；`autocommit-health-255.sh` 把 `batman_fw_ok` 換成假的，測不到這一項）；T8 |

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
| openmanetd 程序一再崩潰 | procd 重啟，一小時內 5 次後不再重啟（上游既有設定） | 同 | 既有 |
| 依賴重啟：netifd | — | 綁定的位址不見了 → 重建。實測（2026-12-18）：`/etc/init.d/network restart` 重建 br-ahwlan 時，procd 的 bat0 介面觸發器直接重啟 openmanetd，語音 4–10 秒回到 `up`；程式內的位址監看那條路在實機上還沒走到 | T15 |
| bench 換檔還原：只刪 `batman-comms.nft` 再 `fw4 reload` | — | 兩張語音表留在 kernel，直到手動刪或重開機（fw4 不會清掉檔案已不在的 ruleset-post 表；2026-12-17 實機）。A/B 退回、降版會重開機，不受影響 | bench 還原腳本手動刪表 |
| 依賴重啟：fw4 | — | 表先刪再建（rom 檔），規則數不變 | T21、T22 |
| 依賴重啟：VLM | 重啟 openmanetd | 同；重啟後要先放開才能發射 | T6、T11c |
| 依賴活著但不服務：HaLow 卡住 | — | comms 是 `up`，但送不出去 | T10 |
| 依賴活著但不服務：HID 不回應 | — | `waiting(hid)` → 退避 | T6b |
| 無線電靜默（#255） | — | 送不出也收不到；PTT 仍有嗶聲；操作說明會寫 | T10 |
| 多台節點的 `eth0` 接在同一個有線網路（指揮所、實驗台） | 語音關著，沒有這個問題 | **違反 D21 的規則**：它們彼此聽不到；mesh 上別人講話時只有其中一台聽得到（F23）；這幾台的 halow-status 都有提示；拔到只剩一台接網路線後，約 60–100 秒恢復（BLA 的逾時，`main.h:112-113`） | T25 |
| 恢復出廠（#255 owner reset） | — | 沒有影響：v5 沒有存任何語音路徑的設定 | — |
| 每個支援的平台 | bcm2711 | 同；bcm2710 已不支援；**CM4**：`CommsSupported()` 會回 false → 狀態寫 `unsupported`；CM4 映像出現時（#413）要補 | T16（unsupported 的案例用單元測試） |

## 6a. 重開與等待

v5 的任何一個動作都不需要重開機，也沒有讓擁有者等待的指令（沒有設定可改）。

| 情況 | 指令 | 重開幾次，為什麼 | 人等多久，來源 |
|---|---|---|---|
| 入網後 comms 變成 `up` | —（節點自己） | 0：監督迴圈退避重試，因為橋可能比 openmanetd 晚起來 | 最多 60 秒（§3.1 P3 的退避上限）；T3 量 |
| 按下 PTT 到開始送出 | — | 0 | 128 ms（`playbackLatencyMs: 20`，真機 2026-12-15，§12a M5） |
| 位址重選（#463） | — | 0：5 秒內重建綁定（§3.1 P3 的位址監看週期） | 最多 5 秒；T15 量 |

## 7. 機制狀態機與閉環檢查

狀態機只有 comms 一台（S0–S9，從未上電的初始狀態 S0 畫起，圖 `343-comms-states-v3.svg`）。v5 拿掉了 v3 的 `extra_if`，所以沒有語音路徑的狀態；防火牆是 rom 的固定檔，沒有自己的狀態。迴圈與上限的逐一檢查在 7.3。


### 7.1 存的值

| 值 | 在哪裡 | 持久性 | 寫入者 |
|---|---|---|---|
| `comms.enable`、`maxTxSeconds` | `config.yml`；預設值在 rom | 持久，A/B 更新時重設 | 建置、API |
| 監督狀態、原因、退避、panic 次數 | 記憶體（atomic） | 程序存活期間 | P3 |
| 綁定的位址、`ALSA_CARD` | 記憶體、環境變數 | 每一輪 | comms |
| floor、逾時記號、「重啟後要先看到放開」記號、這次發射是否已響過撞頻音 | 記憶體 | 程序或每一輪 | P1、P2、P7 |
| 狀態檔 | tmpfs | 開機期間 | P4 |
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
| S9 | openmanetd 被 procd 放棄（重啟次數用完） |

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
| S5 被**意外**佔住（卡住的 PTT、兩人同時按） | 發話端的 P1（出廠的節點都有，D13） | 120 秒；**互助單位帶進來、沒打補丁的節點如果 PTT 卡住，也是意外，而且沒有上限**（R3-B3） |
| S5 被**有心人**佔住（V1） | — | **沒有上限**（D3、D13） |
| VLM 插拔 → S1 | 人 | 實體，既有行為 |
| 程序一再崩潰 → S9 | procd | 5 次以後就放棄（上游既有設定） |

**死路**：
- S9 要重開機才出得來，halow-status 看得到；
- 「有心人佔住」沒有自動的出路，要把那台節點找出來並把它踢出網路（#255 換金鑰）。
- 多台節點共用有線網路（違反 D21）：沒有自動的出路；halow-status 有提示，要有人拔到只剩一台接網路線。

**這次修掉的**：
- `broken` 的死路改成長退避；
- 回呼裡的 panic；
- 狀態看不到；
- 重啟後的再發射。

## 7a. 節點狀態圖對照

對照 `lifecycle-states.md`（節點狀態圖，只有這一份）的每個狀態。v5 沒有新增或改動任何節點狀態與轉移。

| 節點狀態 | comms | 擁有者看到什麼 |
|---|---|---|
| F1 未認領 | 沒有 `br-ahwlan`（F9）→ `waiting(no_iface)` | INFO「not joined」 |
| F3 已認領、未入網 | 同 F1 | 同 F1 |
| F3-li 上鎖未完成 | 同 F3 | 同 F3 |
| F4 網路成員 | `up`（或 `waiting(no_openvlm)`） | `voice` 那一行（§3.5） |
| F5 無效（凍結） | mesh 不起 → `waiting(no_iface)` | F5 本身的訊息；`voice` 是 INFO |
| F6 恢復原廠中 | 帶著舊設定跑到重開（R1） | — |
| 試用槽（A/B 更新後、還沒提交） | 新 overlay：rom 預設，開；`batman_fw_ok` 要看到新的兩張表才提交（T8） | — |
| F9 暫停（#13，還沒做） | mesh 不起 → `waiting` | — |
| 無線電靜默（旁支狀態） | `up`，但送不出也收不到（T10） | 靜默的訊息 |

## 8. 依賴元件在每個狀態做什麼

「擁有者看到什麼」：開發版看 halow-status；客戶版看鍵 15 的 `voice` 欄位（D16），但要等 #219 的 App 畫面做好才看得到。v2.1 期間，客戶版擁有者**還看不到**。

| 狀態 | 依賴者 | 期間做什麼 | 擁有者看到什麼 | 怎麼結束 | 測項 |
|---|---|---|---|---|---|
| S2 `unsupported`（CM4） | 本機 | 沒有對講 | INFO「voice: unsupported board」 | #413 | T16 |
| S3（`no_openvlm`） | 中繼節點 | 正常，不收也不發 | INFO | 插上 VLM | T6 |
| S3（`no_iface`） | VLM 使用者 | 按了沒有開始音 | INFO「not joined」 | 入網 | T3 |
| S3p | VLM 使用者 | 最多 10 分鐘沒有對講 | INFO「recovering after errors」 | 退避到期 | T12 |
| S5 | 本機使用者 | PTT 被拒，沒有開始音 | — | 對方放開；出廠節點的意外最多 120 秒（沒打補丁的節點沒有上限，R3-B3） | T13 |
| S5（有心人） | 全隊 | 無法發話 | 每一台的 INFO「last talker: …」（可偽造） | 找到那台並踢出 | T14b（記錄現況） |
| S6 | 第二個講話者 | 被 floor 丟掉 | 雙方都會聽到撞頻音：後按的那一位在發射中收到先按的人的封包 | — | T13 |
| S6 | HaLow 通道 | 佔用空中時間 | §12 | — | T19 |
| S7 | 講話者 | 聽到三聲低音 | `tot_trips` | 放開 | T11 |
| S9 | GNSS、alfred、mesh 管理 | 跟著停掉 | halow-status 原有的檢查會顯示 | 重開機 | 既有 |
| 多台共用有線網路（F23，違反 D21） | 這幾台節點的使用者 | 彼此聽不到；別人講話時只有認領的那一台聽得到 | 這幾台都顯示提示 | 拔到只剩一台接網路線，約 60–100 秒後恢復 | T25 |
| 任何狀態 | `eth0`、手機 AP 上的裝置 | 送不進語音也收不到（D19） | — | — | T7 |
| `batman_comms` 沒載入 | 手機 AP、`eth0` | **fail-open**（rom 檔載不起來時 fw4 整套失敗，實際上是整台沒有防火牆，F70；開機的 FB1 檢查與 autocommit 抓得到） | WARN；不提交 | 重開機或重刷 | T8 |

## 9. 中斷表

| 程序 | 中斷在 | 留下什麼 | 下一次怎麼辦 |
|---|---|---|---|
| P4 寫入（暫存檔 → rename） | rename 之前 | 暫存檔 | 下一次覆蓋；tmpfs |
| 監督的一輪 | TERM | 記憶體清空，socket 由核心關閉 | procd |
| openmanetd 寫 `config.yml`（既有） | 寫到一半 | 可能留下不完整的檔案 | 既有風險，建議上游改用原子寫入（§16） |
| 任何程序 | 斷電，或 TERM、INT、HUP、PIPE | 新程式只寫 tmpfs 的狀態檔（P4）；斷電後 tmpfs 清空，開機時 P3 重寫。防火牆是 rom 檔，沒有執行期的寫入 | 開機照常；沒有要清的東西 |

## 10. 跨元件對話（階梯圖）

圖：`343-ladders-v5.mmd`。

| 線 | 限制 | 來源 |
|---|---|---|
| 發話方的 comms | Opus 32 kb/s，20 ms 一幀；最多 120 秒 | `comms.go:16`；D6 |
| 發話方的 `batman_comms_out`、bridge output | 只有 root 能送；只能走 `bat0` | §3.3 |
| batman-adv | 泛洪；重播次數待量（A8） | F17；§12 |
| 收方的 bridge input | 只收 `bat0`；≤ 480 bytes；每個來源 120 pkt/s（只防意外） | §3.3 |
| 收方的 comms | P6 → P2（400 ms）→ 半雙工 → P7 | §3.1 |
| batman-adv BLA | 同一條 backbone 上的節點，從 mesh 回來的那一份被丟掉 | F23；batman-adv 2024.3 `net/batman-adv/bridge_loop_avoidance.c` `batadv_bla_rx()` |

| 階梯 | 情況 | 結局：各方以為的 vs 實際 |
|---|---|---|
| L1 | 正常 | 一致；沒有回應確認，這是無線電的特性 |
| L2 | 收方在 S2、S3、S3p，或在無線電靜默 | 發話方以為對方聽到了，實際沒有；收方的擁有者看得到 |
| L3 | 收方正在發射時，發話方按下 PTT | 發話方本機正在收對方的語音，半雙工拒絕這次 PTT，沒有開始音；發話方知道頻道忙 |
| L4 | 兩人在 400 ms 內先後按下 | 收方鎖定先到的；後到的被丟掉；**兩位發話方都會聽到撞頻音**（D14），所以都知道要重講 |
| L5 | 收方中途重啟 | 漏掉一段 |
| L6 | AP 上的手機，或 `eth0` 上的電腦，送語音（**B11**） | 送不到這台的 comms；另有殘餘風險 V6、V7（見私有紀錄） |
| L7 | 有心人持有金鑰（**B12**） | 收方照播合格的 Opus；能干擾頻道（V1） |
| L8 | 本機非 root 程序（**B15**） | 送不出去，送往群組或任何位址的語音 port 都一樣；殘餘風險 V4（見私有紀錄） |
| L9 | 位址在中途改變 | 5 秒內恢復 |
| L12 | 節點 A、B 的 `eth0` 接在同一個有線網路（違反 D21）。(a) A 講話：B 從 mesh 收到的那一份被 BLA 丟掉，A 的 `eth0` 那一份在 A 的 bridge output 被丟掉；**A 以為 B 聽到了，B 以為沒人講話，兩邊都錯**。(b) mesh 上的 C 講話：C 的來源被 A 認領，A 收到並播放；B 收到的那一份被 BLA 丟掉，A 經有線轉給 B 的那一份被 `batman_comms` 丟掉；**C 以為 A、B 都聽到了，B 實際沒有**。兩台的 halow-status 都有提示。來源：batman-adv 2024.3 `net/batman-adv/bridge_loop_avoidance.c` `batadv_bla_rx()`；(b) 還沒實測（T25） |
| L11 | 惡意封包觸發回呼裡的 panic | 這一輪結束，退避；觸發太多次時，每 10 分鐘試一次；GNSS 等其他功能不受影響（openmanetd 程序崩潰時由 procd 重啟） |

## 11. 假設與證據

| # | 假設 | 證據 | 狀態 |
|---|---|---|---|
| A1 | port 與群組 | 節點 C | ✅ |
| A2 | 開機順序 | 節點 C `/etc/rc.d` | ✅ |
| A3 | rom 預設在首次開機時已存在 | packages@4736e44 `openmanetd/Makefile:79` | ⚠️ T1 |
| A5 | bridge 的 output hook 看得到本機送出的多播 | #463 的 output 鏈；審查者 A 第二輪已核對 | ⚠️ T7 |
| A6 | 經 `bat0` 進來的多播，在 inet 的 iifname 是 `br-ahwlan` | `batman-http.nft` | ⚠️ T4 |
| A7 | 綁在舊位址上的 socket 送出會失敗 | 推論 | ⚠️ T15（無論如何都會重建） |
| A8 | batman-adv 在無線上的重播次數 | Linux 6.6 `net/batman-adv/main.h:89-90`（`BATADV_NUM_BCASTS_WIRELESS 3`）、`hard-interface.c:897-900`、`send.c:814-829`；節點上是 batman-adv 2024.3-openwrt-13（節點 C `modinfo`）。原始碼是每台節點對每個廣播送 3 次，但有些情況會略過重播 | ✅ 原始碼；實際次數由 §12 M3 量測 |
| A9 | 沒人講話時會不會送 RTCP | `rtp/session.go:101-105` | ✅ §12a M1：每台 1.0 pkt/s |
| A10 | Opus 加 FEC 後封包的最大值 | 估計 | ⚠️ T4 |
| A11 | GPIO1 在 EEPROM 空白時也讀到高 | 節點 C：board 1、board 2 | ✅ |
| A12 | nft 的 bridge family 支援 meter | 審查者 A 第二輪已核對 | ⚠️ T21（`nft -c`） |
| A13 | Go 的 panic 不會穿過 cgo 回呼，必須在回呼裡 recover | Go 的 cgo 規則；審查者 A 第二輪 | ⚠️ T12 |
| A15 | 這台看不看得到同一個有線網路上有別的節點，可以從 `batctl bbt -H` 讀出：有共用時每台別的 backbone 閘道一行，rc 0 | 2026-12-17 唯讀實測：節點 A 印出 `BCM2711-節點 B_wlh0 on -1 6.960s (0x0000)`、節點 B 印出 `BCM2711-節點 A_wlh0 …`，兩台 rc 0，`batctl bl` 都是 enabled（兩台的網路線當時接在同一個網路） | ✅ 實機；「沒有共用時沒有任何一行」由 T25 確認 |
| A16 | BLA 對從 mesh 來的多播：來源沒人認領就由自己認領並收下；來源被別台認領就丟掉 | batman-adv 2024.3 `net/batman-adv/bridge_loop_avoidance.c` `batadv_bla_rx()` | ✅ 原始碼；三台的實際表現由 T25 驗證 |
| A18 | `playbackLatencyMs` 是 `comms` 底下的鍵 | 2026-12-15 實機測試時的設定檔 | ⚠️ 寫補丁時對 openmanetd 原始碼核對 |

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

### 12a. 量測結果（2026-12-15，節點 A + 節點 B，`2.0.2-wsl.21`，HaLow 單跳，擁有者在現場）

原始紀錄在 #343 的留言（2026-12-15「實機測試結果」）。工具在 `tests/343/airtime/`。

| 項目 | 結果 | 對照通過條件 |
|---|---|---|
| M1 | ✅ 每台 1.0 pkt/s（5 個 talkgroup 各自 5 秒一個 RTCP），約佔 0.3% 空中時間 | 沒有超過每台每秒 1 個：不加「只在發射時送 RTCP」的補丁 |
| M2、M3 | ✅ 語音 50 pkt/s；3 輪一致：每台節點把每個語音封包在無線上送 3 次（發話端也是）。⚠️ 每台約佔 21% 空中時間是**推算值**：依模型的速率和估計的標頭算，HaLow 驅動不支援 survey，量不到忙碌時間 | 代入模型：一人講話時，同一個碰撞範圍約 3–4 台（推算） |
| M4 | 12-15：沒人講時 0% 掉包，RTT 平均 3.7 ms；兩組同時講時 0% 掉包，RTT 平均 6.4 ms。❓ 一人講的那一輪掉 9%（5/54），只跑過一次。<br>**12-17 重跑**（節點 A 發話，節點 B 收；同一個映像 `2.0.2-wsl.21+221b9cb.fw5a736bc.bench`，兩台都在 B 槽，valid）：<br>✅ 節點 A 拔網路線（只走 HaLow，`bbt` 0 行），一人講 3 輪：IP ping 雙向 60/60，`batctl ping` 58/58，每輪掉包都是 0%；節點 B 在 bat0 收到 2499、2499、2498 個語音封包（發出 2499 個）；12 個 originator 快照裡對方每次都在，throughput 最低 14.3（沒人講時 14.6）。<br>✅ 翻轉對照（只改「兩台共用有線」，`bbt` 各 1 行），一人講 2 輪：也是 0% 掉包，所以 **9% 不能歸因到共用有線**，仍是 ❓。<br>✅ 但共用有線時，節點 B 會把從網路線收到的語音再送上 HaLow：它自己也每秒發 125 幀，空中語音幀從 125/s 變成約 213–218/s。這是實測的 D19／D21 理由。<br>✅ 節點 A 拔線後約 60 秒，節點 B 的 `bbt` 項目才會逾時，這段時間 節點 B 經 mesh 連不到 節點 A（ping 0/3）；之後就恢復。 | **通過**（條件 ≤ 2%）。9% 留在 ❓：12-15 那一輪的原始擷取檔已不在節點上，無從再查；T13、M5 實機驗證時如果再看到就停下來查 |
| M4b | ✅ 兩組同時講的空中時間和兩人同組相同（泛洪不分組）；兩台都收到全部封包 | 給 #219：同時講兩組，空中時間加倍 |
| M5 | ✅ 發話端（按下 PTT 到第一個封包）：預設 323 ms，設 20 時 128 ms，設 10 時約 83 ms。⚠️ 收方播放那一段沒有 log 可量，推估約等於播放緩衝加 jitter buffer | 單跳 ≤ 400 ms：發話端加推估的收方，設 20 時在條件內，但收方那一段不是實測 |
| 掉包與抖動 | ✅ 7 組串流 0% 掉包，抖動 0.32–0.66 ms；8 輪裡有一次 120 ms 的空檔 | — |
| 多跳、5 台同處一個範圍 | ❌ 沒做：擁有者只有 2 台節點 | 移到 #384（擁有者 2026-12-15） |

**結論**：一路語音時，同一個碰撞範圍最多約 3–4 台，**這是推算值，不是實測值**。D1（每台都開 comms）在規模上有風險；實測在 #384，到時候依結果決定要不要用 §12 列的省空中時間做法。

## 13. 對照表

### 13a. 指令 × 欄位

| 寫入者 | 欄位 | 秘密 | 來自網路 | 能還原 |
|---|---|---|---|---|
| 建置（P0） | rom 預設 | 否 | 否 | 重刷 |
| openmanetd API | `comms.*` | 否 | 否（只在本機） | 是 |
| converge | 存取相關的鍵 | 否 | 否 | 不變 |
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
| `batman_comms` | BLA | 共用有線網路時，除了認領的那一台都收不到（F23、L12）；D21 的規則避免 |
| P0 | A/B 更新 | 每次更新後都是開 |
| voice 檢查（只有 OK、INFO） | halow-status 的 verdict 與鍵 15 | 不改變 |

### 13c. DFD 與信任邊界

| 流 | 邊界 | 新或改 |
|---|---|---|
| comms A → `bat0` → mesh → comms B | B12 | 新：威脅模型 §5.6 加 **F19「mesh 語音」**（凍結時加） |
| AP 上的手機 → 語音 | B11 | 擋 |
| `eth0` → 語音 | B11 | 擋（D19，沒有開關） |
| `eth0` 那一側的 BLA 認領表 | B11 | 殘餘風險 V6（見私有紀錄）；對應 T-ND3 |
| 本機非 root → 語音 | B15 | 擋 |
| openmanetd → 狀態檔 → halow-status → node status | 節點內部 | 新 |

## 14. 安全

- **資產**：語音的可用性、語音內容（明文）、節點的 root、openmanetd 其他功能的可用性。
- **輸入檢查的順序**：bridge 的大小與速率 → inet 的位址與 port → P6 → P2 → libopus。

**逐一走過每種行動者**：

| 行動者 | 在這裡能做什麼 |
|---|---|
| 遠端攻擊者（不在 mesh、不在節點的任何埠上） | 到不了：語音只在 `br-ahwlan` 上，位址是多播，節點不把它轉到別的網路 |
| 持有 mesh 金鑰的人（B12） | V1、V2、V3、V5 |
| `eth0` 或手機 AP 上的裝置（B11） | 送不進這台節點的 comms，本機的語音也不從這兩個口送出（T7 本機部分）；殘餘風險 V6、V7（見私有紀錄）。沒有開關能打開（D19） |
| 本機非 root 程序（B15） | 送不出語音（T9）；殘餘風險 V4（見私有紀錄） |
| 被攻破的元件（例如面向網路的 `provd`，非 root） | 同本機非 root。被攻破的 openmanetd（root）本來就能改任何東西 |
| 實體取得節點的人 | 把自己的電腦接上 `eth0`：送不進語音。拿走的節點上有 mesh 金鑰，那是 V1 |
| 供應鏈 | openmanetd 與 libopus 的來源和版本由 firmware 的建置固定（#108 追蹤 CVE）；補丁有沒有套上由 Batman-Witness 和 `check-board-patches.sh` 檢查 |
| 我們自己的錯（誤操作） | 違反 D21，把兩台以上要通話的節點接在同一個有線網路：語音不可靠，有提示（L12）。沒有可以誤開的開關 |

**攻擊面的變化（v3 → v5）**：拿掉 `batman-voice-eth` 這個 root 指令和 `extra_if` 這個集合，**少了兩個輸入**；沒有新增會被我們的程式處理的語音輸入。新增一條讀取：halow-status 讀 `batctl bbt`，只用來決定要不要顯示一段固定的提示文字（相關殘餘風險 V6（見私有紀錄））。


**殘餘風險**：V1–V7，全部已由擁有者接受（D3、D9、D10、D13、D15、D21、D22）。公開版只寫一句：**持有 mesh 金鑰的人能干擾語音頻道（V1）**，解法是把那台踢出並換金鑰（#255），語音加密見 #52。V2–V7 的描述與 D7 的後果留在私有紀錄（擁有者 2026-12-17）。

**負向測試**（negative）：T7（本機部分）、T8、T9、T14、T14b；T7、T5 的其餘部分記錄現況（見私有紀錄）。

**威脅模型的需求**：
- R103：語音不屬於管理輸入，但仍加了大小與速率上限（只防意外）；
- R118：不受影響。

**特權**：
- 狀態檔：root 寫在 tmpfs；讀的一方會檢查擁有者，並確認不是 symlink。

**失敗模式**：`batman_comms` 沒載入時，對手機和 `eth0` 是 **fail-open**，但會 WARN、不提交。其餘都是 fail-closed，或會顯示出來。

### 14a. STRIDE

V1–V7 的描述留在私有紀錄，表裡只寫編號。

| 元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| 語音多播（B12） | V1 | V1 | `rx_from` 只是線索，可偽造 | V5（見私有紀錄） | V1；V3（見私有紀錄） | V2（見私有紀錄） |
| AP／`eth0`（B11） | 本機擋；V7（見私有紀錄） | V6、V7（見私有紀錄） | — 不適用 | 本機收不到；V7（見私有紀錄） | V6、V7（見私有紀錄） | — 不適用 |
| 本機非 root（B15） | 送不出去（T9） | 同 | — 不適用 | V4（見私有紀錄） | V4（見私有紀錄） | — 不適用 |
| 狀態檔 | — 不適用 | 要 root；讀的一方會檢查 | — 不適用 | 只有 IP、節點名、計數 | 寫不了 → INFO「unknown」 | — 不適用 |

## 15. 測項（追溯表：`343-traceability.md`（公開版））

| 測項 | 驗什麼 | 負對照 |
|---|---|---|
| T1 | 首次開機：comms 開、上限 120 秒 | 沒有補丁的映像：關 |
| T3 | 入網後 60 秒內 `up` | 沒有 P3：一直停在錯誤 |
| T4 | 兩台互通；擷取封包看 PT 與大小 | 拿掉 `batman_input` 那一行：收不到 |
| T5 | 雙向（多跳移到 #384，擁有者 2026-12-15） | 兩台的 `eth0` 不能接在同一個網路，否則語音不通（F23）；擷取 `bat0` 確認語音走 HaLow |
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
| T14b | 記錄 V1 的現況（做法見私有紀錄） | — |
| T15 | 講話途中做 `addr/repick`：5 秒內恢復 | 沒有 P3：聽不到 |
| T16 | 每一種狀態都有心跳；halow-status 的 voice 那一行；verdict 不變；鍵 15 帶有 `voice`（只給擁有者）；狀態檔變成 symlink 時拒絕讀取 | 刪掉狀態檔：INFO「unknown」 |
| T18 | A/B 更新後仍是開；退回舊映像後是舊的狀態 | 退回就是負對照 |
| T19 | §12 的 M1–M5 | 沒人講話時的數字當作基準 |
| T20 | 普通 CM108（GPIO1 低）不會被拿來用；音效卡和 HID 是同一顆 | 沒有 P5：會被拿來用 |
| T21 | 三個 nft 檔用 `nft -c` 檢查都是 rc 0（CI） | 故意寫錯的版本：失敗 |
| T22 | 節點上 `fw4 print \| nft -c -f -` 加上 `batman-comms.nft` 是 rc 0；`fw4 reload` 三次與重開機後，`batman_comms` 的規則數不變 | 把檔案故意寫壞：整套失敗（F70，用 #439 既有的 `fw-badinclude` 接縫，只在 wbox 映像） |
| T25 | 三台：A、B 的 `eth0` 接同一台交換器，C 只走 HaLow。A 講 B 聽不到、B 講 A 聽不到；C 講時只有 `batctl cl` 顯示認領 C 的那一台聽得到；A、B 都顯示提示；C 和只有一台時沒有提示。拔掉 B 的網路線後，計時到 A、B 都聽得到 C、提示消失（預計 60–100 秒） | 拔線就是負對照（兩台的部分 2026-12-15 已見，F23）。第三台可用 節點 C（要換新卡，擁有者決定） |
| T5b | mesh 換金鑰：新舊金鑰交替的那段時間和之後都能通話（R3-B2） | 換金鑰前後各通話一次 |
| T6c | 注入「USB 音效活著、但不送音框」：狀態看得到（R3-B2） | 沒有 P3：沒有狀態 |
| T7b | 在 `eth0` 送帶 VLAN 標記的語音：記錄現況（和 #463 相同） | — |
| T9b | V4 的現況（見私有紀錄），halow-status 看得到 | 刪掉狀態檔：INFO「unknown」 |
| T20b | 先插一張普通 CM108，再插一台有 strap 的 VLM，在重啟期間呼叫 mixer：不會選錯（R3-A1） | 沒有共用的 resolver：會選錯 |

（T5b、T6c、T7b、T9b、T20b 是 2026-12-17 寫追溯表時，從 §16 的項目補上的測項；不改設計。）

CI 能跑的：T21，以及 P1、P2、P3、P6、P7 的 Go 單元測試（含 race）。其餘要在節點上跑。

## 16. 發現登記表與實作細節的檢查清單（凍結後放進實作 PR）

**第三輪留下的 design MINOR（登記表）**：
- R3-A1／B-m1 `ALSA_CARD` 有第二個寫入者（mixer 的 `openMixer` 依 VID/PID 偵測）。修法：把「找同一顆裝置」的規則放進唯一一個共用的 resolver，或直接傳 card 編號、不經過環境變數。**實作 PR 之前要先有測試**：插一張普通的 CM108，再插一台有 strap 的 VLM，在重啟期間呼叫 mixer，確認不會選錯。
- R3-A5 `/tmp/bat-hosts` 放在大家都能寫的 `/tmp`，內容來自 mesh 上的其他節點。讀之前先檢查檔案擁有者，名稱要先清理過。查找的鏈是 IP → 鄰居表 → MAC → bat-hosts。
- R3-B2 生命週期再補三列：
  - mesh 換金鑰（V1 唯一的出路）：新舊金鑰交替的那段時間，以及 openmanetd 重啟；
  - USB 音效活著、但不送出音框：講話的人聽到開始音，聲音卻沒有送出去；
  - 上游 openmanetd 升級時，補丁要重新套用並重新檢查。
- R3-B3、R3-A4 §7.3、§8：互助單位沒打補丁的節點如果 PTT 卡住，這也是意外，而且**沒有上限**。文字要更正。
- R3-B4、R3-A6 §14：每 10 分鐘送一個構造過的封包，就能讓所有節點的語音一直停擺；攻擊者也能讓每個講話的人都聽到撞頻音。

**實作細節（每一項都要附測試）**：
- R3-A2 OpenVLM 事件來源開始時 `prevGPIO3=false`，所以「重啟後要先看到放開」這條規則會吞掉重啟後的第一次按下。要讀初始狀態（T11d）。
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
- （v5）共用有線的提示依 A15；讀不到 backbone 表就不做這一條，改寫進操作說明，並在 #343 記一筆。
- （v5）實驗台的兩台節點平常都接在同一個區域網路上：跑 T4、T5、T13 之前先拔掉一台的網路線。
- （第五輪）重跑 M4 時記錄網路線怎麼接，並存 `batctl bbt`、`batctl cl`（A-m8）。✅ 12-17 做了，結果見 §12a M4：共用有線並沒有重現 9%。
- （12-17）在節點上排「之後自動恢復」時，用 `start-stop-daemon -S -b`，不要用 `nohup … &`。12-17 用 nohup 排的恢復程序在 ssh 結束時就消失了；改用 start-stop-daemon，開新連線檢查後還活著。拔網路線之類的動作，先用新連線確認恢復程序還在，再做。
- （第五輪）`batctl bbt` 會印表頭並略過自己：「有共用」的判斷用 `-H` 後還有任何一行（A-m4）。
- （第五輪）`playbackLatencyMs` 是播放緩衝：設 20 會縮小每台收方的欠載餘裕；T13、M5 要看有沒有爆音（A-m4）。
- （第五輪）T22 的 `fw-badinclude` 只在 wbox 映像、非測試對象、擁有者同意、斷開其他網路的節點上做（A-m7）。
- （第五輪）`voice` 的合併文字：提示放在「最近的講話者」之後，避免截斷時把 V1 唯一的線索切掉（B-m2）。
- （第五輪）§7a 補上 S-bypass、S-helper-idle、S-p6、S-joinwatch 四個旁支狀態（A-m6）。

## 17. 基準文件更新（凍結時一起做）

| 基準 | 改什麼 |
|---|---|
| `lifecycle-states.md` | 新增「語音」一節：comms 的 S0–S9 |
| `255-threat-model.md` | 新增：B11、B12、B15 的語音說明；§5.6 加 F19；V1 只寫「持有 mesh 金鑰的人能干擾頻道」；V2–V7 留私有 |
| `security-architecture.md` | 新增兩張表（`batman_comms`、`batman_comms_out`）與 `batman_input` 那一行 |
| 階梯圖集 | L1–L9、L11、L12 |

**基準文件怎麼改**（擁有者 2026-12-17：v2.1 以前的設計公開，V1–V7 的細節留私有）：
- `255-threat-model.md`、`security-architecture.md`：在 #572 一起改；只寫 V 的編號，細節見私有紀錄。
- `lifecycle-states.md`（節點狀態圖）：在私有紀錄，v4.13 新增 §10「語音」。
- 階梯圖：專案還沒有一份共用的階梯圖集，`343-ladders-v5.mmd` 就是這個功能目前唯一的一份。

## 18. 給 #255 看的介面（D4）

1. `batman-input.nft` 加一行；
2. `batman-comms.nft` 加上 Makefile 的 install；
3. `fwcheck.sh` 新增兩項，以及它的三個讀者；
4. halow-status 新增 `voice` 這一項檢查；`node/status.go` 把它放進鍵 15 的 `voice` 欄位（D16），並附測試案例；
5. firmware board patch 0018（不和 0016 重疊）；
6. converge 不變。
