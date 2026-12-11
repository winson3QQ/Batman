# #255 執行中套用（不重開）— 真機量測紀錄

> **2026-12-11 補上 main 的說明。** 這份是 2026-12-07 在晶片節點上做的量測（P1–P28 與 §9–§14 的四個量測），**量測本身仍然有效**，現行設計 `255-radio-owner-design-v3.md` 與 `255-radio-owner-probes.md` 引用它當證據。它原本只在一個沒有推上 GitHub 的本機分支（`feat/255-claim-runtime-open`）裡，所以那些引用在 main 上找不到對象；現在補上。內容除了把實驗台的位址改成文字以外沒有更動。
>
> 文內提到的 `255-live-apply-design-v1/v2/v3.md`、`255-live-apply-stop-rule.md`、`255-live-apply-brief.md` 與各張圖是**被否決的幾輪**，不是有效設計，不放在公開倉庫；它們保存在私有倉庫的 `design/255-rejected-rounds/`。

節點：晶片節點（第三台 Pi 4，`BCM2711-6c89`、node id `d8a528e1fd8ba25b63`、`2.0.2-wsl.10+b81fa45.fw06ef90d.bench`、slot B、verdict `valid`、由使用者手機認領著）。
連線：乙太（實驗台位址）。整段量測期間 **沒有重開**（boot id `3fdd4593-fb25-496c-8aea-c0f6e28d1f66`，uptime 13835 → 15730 s）。
日期：2026-12-07。每一項都附原始命令與輸出；每個探針都有 `trap` 還原，收尾比對 `sha256(/etc/config/wireless)`。

radio0 = `phy1`（brcmfmac，5 GHz）、radio1 = `phy0`（`morse_spi`，HaLow／S1G，產品的 mesh 電台，驅動內建、開機 13.5 s 初始化）。
基線檔案雜湊 `bb84272de23d340c8c2b63c014671948bf368370aa036f66224712b7fe7be42e`（下稱 `bb8427…`），量測結束仍是它。

## 1. 閘門（`/usr/lib/batman/gate.sh`）

| id | 事實 | 證據 |
|---|---|---|
| P1 | **無線閘門只比 `wireless-verified`（這次開機的 boot id ＋ 檔案 sha256），不看 verdict、不看 `converged`** | 下面的狀態矩陣 |
| P2 | **閘門是整個檔案一把，不是每支電台一把**：改 radio1 的 channel，radio0 的閘門也關；重新上膛一次兩支都開 | 改 `wireless.radio1.channel=42` → `gate radio0 rc=1`、`gate radio1 rc=1`；re-arm → 兩支 rc=0 |
| P3 | 閘門被 **`/lib/netifd/netifd-wireless.sh:441`** 在 setup dispatch 問到（rom 對 netifd 的修補，在各驅動 handler 之前），所以 morse 與 brcmfmac 共用同一道閘門；`/lib/netifd/wireless/*.sh` 自己都沒有 source 它 | `( . /usr/lib/batman/gate.sh && command -v batman_wireless_gate >/dev/null && batman_wireless_gate "$1" )` |
| P4 | **執行中重寫 `wireless-verified` 就能讓閘門重新放行**（rc 1 → rc 0）。所以「只能開機套用」不是閘門造成的，是 `wireless-verified` 的寫入者只有 S11 | 手寫 `"<boot_id> <新 sha>"` → `gate rc=0` |

**狀態矩陣**（用一個 0700、root、父目錄為 `/tmp/run` 的假 RUNDIR 問閘門，活的狀態沒有動）：

| RUNDIR 狀態 | 無線閘門 | 服務閘門（dropbear） |
|---|---|---|
| valid ＋ converged ＋ verified | rc 0 | rc 0 |
| **`converged` 不在（＝ re-converge 視窗）** | **rc 0（放行）** | **rc 1（拒絕）** |
| `wireless-verified` 不在 | rc 1 | rc 0 |
| verified 的 sha 不符 | rc 1 | rc 0 |
| verified 是別次開機的 | rc 1 | rc 0 |
| verdict f1 | **rc 0** | rc 0 |
| verdict f5 | **rc 0** | rc 0 |
| verdict 壞掉／不在 | **rc 0** | rc 1 |

⚠️ 前兩次做這張表都無效（假 RUNDIR 沒過 `batman_rundir` 的檢查：父目錄 group/other-writable、目錄非 0700），全部回 rc 1。第三次把假目錄放在 `/tmp/run` 下、`mkdir -m 700` 才有效。`batman_rundir` 的檢查在 `rundir.sh:24-34`。

**對設計的意思**：re-converge 視窗裡**兩道閘門意見相反**——服務被擋、電台卻放行。所以視窗期間「電台不會上來」不能靠無線閘門，必須明確把電台 down 掉。

## 2. netifd 的套用與恢復語意（r5 MAJOR-2、r6 MAJOR-1）

| id | 事實 | 證據（radio0，檔案全程未改） |
|---|---|---|
| P5 | `wifi down <radio>` 把電台下掉並且把 **`autostart` 設成 false** | `up=false autostart=false` |
| P6 | **`wifi reload` 不會把 down 過的電台拉回來** | reload 後仍 `up=false autostart=false`（r5 MAJOR-2 首次上機證實） |
| P7 | `wifi up <radio>` 會拉回來並清掉 latch | `up=true autostart=true retry_setup_failed=false` |
| P8 | 電台還 up 著時，`wifi reload` **會**吃進執行中改掉的設定 | `channel 36 → 40` 出現在 `ubus … status` 的 `config.channel`（修正 r6 MAJOR-1 後半的推測） |
| P9 | 閘門關著時 `wifi up` 被擋，並留下 **`retry_setup_failed=true`** 這個 latch | radio0 與 radio1 都一樣 |
| P10 | netifd 的 in-memory 設定會與檔案不一致：還原檔案後 `ubus … status` 仍報 `disabled: false`，要 `wifi reload` 才更正 | 見 §4 的收尾 |

## 3. 執行中套用在 HaLow mesh 電台上成立（radio1 = morse）

啟用 `radio1` 與 `default_radio1`（mode mesh、encryption sae、隨機金鑰在節點上產生、未印出、量完刪除）：

```
uci commit wireless          → sha=e706280f…   gate r1 rc=1
手寫 wireless-verified(新 sha) → gate r1 rc=0
wifi up radio1  rc=0         → up=true  section=default_radio1  ifname=wlh0
iwinfo wlh0                  → Mode: Mesh Point   Tx-Power: 27 dBm   HW Mode(s): 802.11ah
iw dev wlh0 info             → type mesh point    txpower 27.00 dBm
```

**時間（n=1，`/proc/uptime` 的 10 ms 解析度）**：寫檔＋`uci commit` 0.01 s、讀回＋重新上膛 0.00 s、`wifi up` 回來 0.03 s。相較之下**重開是 29–30 s（節點側）／54 s（App 側）**。
「netifd 回報 up=true」**已重量**：在 20 次 `wifi up radio1` 裡，1 秒輪詢第一次就看到 `up=true` 的有 19 次、2 秒 1 次（arm A／C／D 與 8 次連續試驗的 `up_after`）。所以**一次執行中套用全程約 1 秒**，對比重開 29–30 s。
（先前寫的 0.50 s 是壞的量測——輪詢迴圈撞到 120 round 的上限才離開，不是等到 up=true；`date +%s%3N` 在 BusyBox 上也不支援，要用 `/proc/uptime`。）
⚠️ 「在空中」的證據是驅動／netifd 自己回報的（Mesh Point、27 dBm、netdev 存在、peers 0）。**沒有第二台 HaLow 收 beacon**（02 沒電、47ee 離線），所以沒有空中側的獨立證據。`iw` 把 S1G 報成 channel 153 / 5765 MHz，頻率數字不要引用。

## 4. 失敗路徑：閘門關上**不會**把已在空中的電台拉下來（r5 BLOCKER-1）

兩支電台都重現：

```
radio0（AP 在空中）  改檔 → gate rc=1，仍 up=true ifname=phy1-ap0
radio1（mesh 在空中）改檔 → gate rc=1，仍 up=true ifname=wlh0
ubus call network.wireless down → up=false（radio0 上量到有效）
```

**P11（當天最重要的一條，已用 flip test 歸因）**：**在 netifd 還在 setup 時（`pending=1`）下 `wifi down`，約一半機率把 mesh 介面留在空中**；等電台穩定後再下則每次都乾淨。兩種情況 **netifd 都回報 `up=false`**，所以 netifd 的回答不能當成「電台已不在空中」的證據。

| 臂 | 唯一的差別 | `wlh0` 在 down ＋5 s 後還在 |
|---|---|---|
| **C** | `wifi up` 之後**立刻** `wifi down`（量到 `pending=1`） | **2 / 4**，且 `ip link` 是 **UP** |
| D | 等 `ubus … status` 回報 `up=true` 之後才 down | 0 / 4 |
| A | 同 D，但檔案仍寫 `radio1.disabled=0` | 0 / 4 |
| B | 同 D，但先把檔案還原成 `radio1.disabled=1` 才 down | 0 / 4 |
| 先前的連續試驗 | 同 D | 0 / 8 |

先被推翻的假設（記錄下來，免得再走一次）：我原先以為條件是「`wifi down` 當下檔案說 `disabled=1`」——A／B 兩臂各 0/4，**推翻**。真正的條件是 setup 在飛。這也對上 `15-morse-wifi-re-enable` 自己對 `pending=1` 的註解（「介面正在被重新設定」）。

**對設計的意思**：結構 A 的失敗路徑正好發生在 setup 在飛的那一刻（剛 `wifi up`、發現不對要收手），所以「失敗就 `wifi down`」是 **fail-open**。要先 `ubus call network.wireless down`，再**驗證 netdev 本身**（`ip link` 的 state，不是 netifd 的 `up`），必要時 `ip link set wlh0 down`（rc 0）＋ `iw dev wlh0 del`（morse 支援，rc 0）＋ `wifi reload radio1`（讓 netifd 的 in-memory 設定對上檔案）。

**P12 殘留**：`iw dev <iface> del` 在 **morse 可以**（rc 0），在 **brcmfmac 不行**（rc 244 / ENOTSUPP）→ radio0 那輪留下的 `phy1-ap0` 刪不掉（admin DOWN、無 SSID、Tx 0 dBm、netifd 不認、沒有 hostapd 實例，不發射），下次重開才會消失。

## 5. 同一份設定的其他寫入者（r5 MAJOR-3）

**P13**：專案的無線單一寫入者鎖是 **`$RUNDIR/halow-setkey.lock`**（`halow-setkey:23`「One writer at a time (#254 §6)」，`99-batman-chanfix` 也拿它）。而 **converge／ckeys 完全沒有拿這把鎖**：`grep -rn "halow-setkey.lock"` 在整個 Go 側 **0 命中**。真機驗證：

```
另一個寫入者持鎖（flock）中 → uci set wireless… + uci commit wireless → rc 0、sha 改變、閘門關上
```

開機 S11 時沒有別人在跑，所以這不是問題；**執行中套用一開始就是兩個寫入者**。（量測前這把鎖檔不存在 → `halow-setkey` 這次開機沒有跑過。）

**P14**：節點上會寫 wireless 的 shell（只掃 shell 檔，跳過二進位）：

| 檔案 | #255 守衛 | 問閘門 | 拿鎖 |
|---|---|---|---|
| `/etc/init.d/boot` | 0 | 0 | 0 |
| **`/etc/hotplug.d/ieee80211/14-morse-migrate-configs`** | 0 | 0 | 0 |
| **`/etc/hotplug.d/ieee80211/15-morse-wifi-re-enable`** | 0 | 0 | 0 |
| `/sbin/wifi` | 0 | 0 | 0 |
| `/usr/bin/halow-setkey` | 6 | 0 | 6 |
| `/usr/bin/joinwatch` | 13 | 0 | 0 |
| `/usr/bin/meshled`（唯讀 LED） | 7 | 0 | 0 |
| `/usr/bin/meshpoint-1.8.0`（舊工具） | 0 | 0 | 0 |
| `/lib/netifd/wireless/morse.sh` | 1 | 0 | 0 |

兩支 morse hotplug 腳本是 prior-art §3 只寫成「hotplug」的那一項，現在有名字了：

- `14-morse-migrate-configs`（ieee80211 `add`）：migrating 時複製 `country`／`disabled`、跑 `morse-wireless-defaults`，然後 **`uci commit wireless`**。
- `15-morse-wifi-re-enable`（`add`／`remove`）：migrating 時 `uci delete` 兩個 section ＋ `uci commit wireless` ＋ `/sbin/wifi up`；平常對 s1g 電台則是——`pending=1` → 不動；**`autostart=0` → 不動**（原文：「如果你用 wifi down 把無線關掉，hotplug 不該把它打開」）；否則 **`wifi up <radio>`**。

**對設計有利的一條**：那個 `autostart=0` 的互鎖正好配上 P5（`wifi down` 會把 autostart 設成 false）→ **只要是用 `wifi down` 關的，hotplug 不會把它打開**；只改檔案不足以防這件事。

**P15 `mesh11sd` 不是無線寫入者**：它在跑（`/bin/sh /usr/sbin/mesh11sd daemon`，開機啟用）、而且在 `wlh0` 起來時動過自己的 uci 暫存，但 `set wireless`／`commit wireless` 0 命中。

## 6. `uci -t <私有目錄>` 不隔離（r5 MAJOR-4）— 真機確認

```
另一個寫入者 uci set wireless.radio1.probe_la2=1（只暫存、不 commit）→ 檔案不變
我們 uci -t /tmp/la2-priv -q get wireless.radio1.probe_la2  → '1'      ← 讀到別人的暫存
我們 uci -t /tmp/la2-priv commit wireless                   → rc 0
檔案裡出現 probe_la2，sha 變成 4cca5c4b…，閘門關上               ← 把別人的改動提交上去了
```

所以執行中套用的 `uci commit wireless` 會**連帶把別人暫存但還沒提交的無線改動一起送上空中**。
⚠️ 量測當下 `/tmp/.uci` 裡 `firewall`／`mesh11sd`／`wireless` 三個檔案**都是 0 bytes**（空的標記，沒有待提交的改動），所以「現在就有別人的改動等著被我們提交」**不成立**；成立的是「只要有人暫存了，窗口就在」。

## 7. 還沒量到的（進 v2 的假設與測項）

**openmanetd 不量，理由是觸發條件不存在（擁有者 2026-12-07 指出，我從合併的程式確認）**：它的網頁（8080）、TLS 網頁（8081）與 API（8087）是承載鍵，converge 每次開機寫成 `127.0.0.1`（`ckeys/files.go:47-49`，引 `439-web-services.md` §4.3，鍵名出自 openmanetd 1.3.10 `internal/config/config.go:554-582`），而真正強制的是 rom 的 `feed/batman-prov/files/batman-input.nft` 允許清單（`439-web-services.md:142`；02 實測從 PC 打 80／8080／8087 全被丟，`:145`）。使用者到不了那個介面，而「操作員從介面動一下」就是唯一要量的觸發。它自己的 `config.yml` 也只有 `gnss`／`blos`／`comms`／`auth`／`setup`／`terminal` 幾段，沒有管無線的段；60 秒取樣沒看到它寫、沒有開著 `/etc/config` 的 fd。執行檔裡確實有 `config/wireless`×1、`wifi-iface`×6、`network.wireless`×4、`uci`×286，所以**它知道怎麼寫**，列為具名假設。

**而且設計不靠這份名單**：執行中套用在 `wifi up` 之前拿 `halow-setkey.lock`，並**驗證檔案 sha256 與我們剛寫出的那一份逐位元組相同**，相同才重寫 `wireless-verified`。任何第三方（openmanetd、兩支 morse hotplug、操作員、未來的服務）在窗口裡動了檔案，sha 就不符 → fail closed。這條同時解掉 §6 的 MAJOR-4（`uci commit` 夾帶別人的暫存改動也會讓 sha 不符）。名單只剩可用性意義（多久撞一次 race），不再是安全前提。

- ❌ 空中側的獨立證據（第二台 HaLow 收 beacon）：要等 02 有電或 47ee 焊完。
- ❌ P11 在**其他驅動／其他介面模式**（AP、sta）上的表現：只在 morse mesh 上量過。
- ❌ 連續多次執行中套用（soak）、以及套用與 `claim`／`network/switch` 併發時的行為。

## 8. 收尾（節點回到量測前）

```
sha /etc/config/wireless = bb84272d…（＝ 量測前）        wireless-verified = <本次 boot id> bb84272d…
verdict = v1 … valid    converged = 同 boot id          boot_id 不變、uptime 15730 s（沒有重開）
r0 iface disabled=1 chan=36   r1 radio disabled=1 iface disabled=1 chan=40
檔案裡的探針殘留鍵 0 個        radio1 的 mesh 金鑰 已刪
gate radio0=0  gate radio1=0  svc dropbear=0            wlh0 已刪除
殘留：phy1-ap0（brcmfmac，admin DOWN、不發射、刪不掉，下次重開消失）
探針腳本、備份檔、我的測試建立的 halow-setkey.lock 都已刪；背景看門狗 SIGTERM 後 ps 複查為 0
```

---

# 第二批量測（2026-12-07 晚，停止規則之後）

`255-live-apply-stop-rule.md` §「先量再決定」列的四條，全部在晶片節點（實驗台，ethernet，
`br-ahwlan` 上的 eth0；AP 的 `phy1-ap0` **不在** bridge 裡，站台數 0，所以動 radio0 不會斷我的連線）上單機做完。
每一條都有負向對照；腳本都是 detached ＋ `trap` ＋ 獨立看門狗，恢復不依賴 ssh 連線活著。
量測前後 `sha256(/etc/config/wireless)` 都是 `bb84272de23d340c8c2b63c014671948bf368370aa036f66224712b7fe7be42e`，
`boot_id` 不變（沒有重開），`verdict = v1 <boot> valid`、`converged = <boot>`。

## 9. P16 — 視窗內「沒有被改到」的那支電台會被 latch 到重開（r6 BLOCKER-1 確認回歸）

做法：radio0（5 GHz，`band=5g`，`up=true`）全程不動；只改 radio1（s1g/morse）把它啟用 → 檔案變 → 閘門對**兩支**都關
（`batman-gate: wireless radio0 refused: changed`）。然後在視窗內對 radio0 觸發一次 setup（`wifi up radio0`，
就是 `/etc/hotplug.d/ieee80211/15-morse-wifi-re-enable` 最後那一行的做法）。

| 階段 | `wifi up radio0` | radio0 之後 |
|---|---|---|
| **NC**（閘門開著） | rc=0 | `up=true pending=false autostart=true disabled=false retry_setup_failed=false` |
| **視窗內**（閘門關著） | rc=0 | `up=false pending=false autostart=true disabled=false **retry_setup_failed=true**` |
| 重新上膛後**什麼都不做** 20 s | — | `up=false retry_setup_failed=true`（**不會自己回來**） |
| 重新上膛後再 `wifi up radio0` | rc=0 | `up=true retry_setup_failed=false`（回來了） |

**結論**：latch 真的發生（`retry_setup_failed=true`、`autostart` 仍是 1），**而且重新上膛本身不解除**；
解除需要對每一支該開的電台明確再下一次 `wifi up`。這一步因此是必要的，而且（對這個觸發源）是充分的。

## 10. P17 — 第三方只「暫存不 commit」的無線改動，會被我們自己的 `uci commit` 送上空中

做法：以第三方身分 stage 兩筆後**不** commit：`wireless.radio0.beacon_int=200`（計畫從不碰的電台鍵）＋
一個 `mode=sta` 的 `wifi-iface`（計畫**依設計**跳過 sta：`ckeys/uci.go:277-278`「the field uplink: not a carried key」）。
然後我們做自己的承載鍵改動並 `uci commit wireless`。

```
S1 第三方 stage 後：/tmp/.uci/wireless size=300 lines=8     檔案 sha 不變
                    但 uci -q get wireless.radio0.beacon_int = '200'   ← uci 的視野 = 檔案 + delta
S2 閘門：gate r0 rc=1  gate r1 rc=1      log: wireless radio0 refused: staged   ← 既有的 staged 檢查有效
S3 我們 uci commit wireless：rc=0
   檔案：wifi-iface sections 2 → 3、mode 'sta' 0 → 1、beacon_int 1 → 2 行
S4 我們重新上膛 → gate r0 rc=0  gate r1 rc=0   ← 閘門開始祝福一份含第三方改動的檔案
S5 wifi up radio0 → netifd 的 radio0 介面多了 @wifi-iface[2] mode sta，radio0 up=true
```

**結論三件事**：
1. **夾帶是真的**：我們的 commit 會把第三方的 delta 一起落地，之後 netifd 的下一次 setup 就把它送上空中。
2. **既有的讀回抓不到這一類**：讀回只重新計畫「承載鍵」——電台層只有 `disabled`、`country`，mesh 電台另加
   `channel`/`txpower`（`ckeys/uci.go:338-357`）；`mode=sta` 的 iface 依設計跳過。所以 `beacon_int` 與 sta iface 都在視野外。
   （這一條是**讀源碼**得到的，沒有在節點上跑讀回——節點上沒有乾跑讀回的 CLI。）
3. **但前置檢查已經存在**：閘門的 `why=staged`（`gate.sh:134`）和 helper 的 `uciStagedIn`
   （`cmd/batman-provhelper/status.go:53`、讀回裡的 `converge.go:123`）就是這件事。
   所以正確的做法不是新發明述詞，而是把 `uciStagedIn` 從「commit 之後的讀回」挪成**自己 `uci set` 之前的前置條件**。
4. 誰能 stage？`/tmp/.uci` 必須是 root 的 0700 目錄（`status.go:49-53`），所以**只有 root 寫得進去**。
   也就是說這不是權限提升，而是**單一寫入者（S89）的歸屬問題**：會踩到的是平台自己的腳本
   （`14-morse-migrate-configs`、`mesh11sd`、操作者的手動 uci），不是非特權攻擊者。

## 11. P18 — `converged` 不在時，節點上每一個被閘門管的服務都被拒

`converge.go:10` 自己寫著 `converged` 的意思是「**absent while a re-converge changes keys**」，
`SetVerdict`（`converge.go:529-556`）的既有做法就是 **remove converged → 寫 verdict → 寫回 converged → the services follow**。
所以「視窗」這個概念在程式裡已經有擁有者了。量到它的代價：

| `batman_gate <服務>` | converged 在（NC） | converged 不在 |
|---|---|---|
| dropbear | rc=0 | **rc=1** `refused: verdict deny:not-converged` |
| rpcd | rc=0 | **rc=1** |
| tailscale | rc=0 | **rc=1** |
| openmanetd | rc=0 | **rc=1** |
| dockerd | rc=0 | **rc=1** |
| uhttpd | rc=1 | rc=1（class `off`，與 verdict 無關，兩邊相同 → 非鑑別項） |
| `_bg_code` | `valid` | `deny:not-converged` |
| **無線**閘門 radio0 | rc=0 | **rc=0**（`gate.sh:31` 明寫它不讀 `converged`／`verdict`） |
| `batman-provhelper --ota-gate` | rc=1 | rc=1（兩邊相同 → **非鑑別項**，不能從它推論任何事） |

它只管 start／reload，不會殺掉已經在跑的 dropbear（我的 ssh 沒斷）。移除後 5 秒再看：還是不在，**沒有人會自己把它寫回**。

讀源碼（沒有在節點上跑，因為它們會拿 slot lock、可能停用一個 slot）：
`batman-slot:1038` 與 `:1058` 在 `settled_verdict` 失敗時 `die "no settled verdict this boot — not committing/trying slot"`
→ **視窗內 OTA 的 commit 與 trial 都被拒**。provd 端 `ReadSettled`（`converge/converge.go:439-441`）在 `converged` 不在時回 f5，
`node/node.go:248-253` 於是拒掉所有 `stateChanging` 動詞。

**結論**：v2 設計把狀態 E 當成「可以停留」的狀態是錯的，而且它寫「E 裡 OTA 不被擋」是反的。
正確用法是**和 `SetVerdict` 一樣的有界視窗**：移除 → 套用 → 寫回，視窗長度等於套用本身（量到約 1 秒，§3），
而且**一定**有人寫回。最後的保險是 joinwatch 的有界重開（`T_REBOOT` 預設 3600 s，`joinwatch:37`）——
注意 joinwatch **不讀** `converged`（它讀 `verdict`／`wireless-verified`，`joinwatch:100-131`），
所以移除 `converged` 不會讓它重開；但視窗讓無線閘門關著並讓節點 unjoined 時，
`reboot_helps` 的 `"valid "` 分支＋`jw_unverified` 會在 `T_REBOOT` 之後重開一次。

## 12. P19 — overlay 寫滿時 `uci commit` 回 0 **並把設定檔截成 0 bytes**（r6 審查者 A 的說法成立，而且更糟）

做法：**不**去填節點真正的 overlay。另掛一個 64 KiB 的 tmpfs 當 confdir（`uci -c`），把 `/etc/config/wireless` 複製進去，
填滿它再 commit。節點真正的 `/etc/config` 與 overlay 完全沒動（收尾時 real sha 不變、`/tmp/.uci/wireless` 回到 0 bytes）。

```
NC  有空間：commit rc=0   檔案 1105 → 1130 bytes，值寫進去了
S1  0 free：commit rc=0   檔案 1105 → **0 bytes**（sha = 空字串的 e3b0c442…），config 段落 4 → 0，
                          而且**暫存的 delta 也被吃掉了**（放空空間後再 commit：rc=0、檔案還是 0 bytes）
```

**結論**：不是「rc=0 但沒事」，是「rc=0 而設定被毀，且可重試的 delta 也沒了」。
配上 `radiosUp` 的「none enabled = up」（`cmd/batman-provhelper/sl3.go:90-91`，它讀的是 netifd 的 `network.wireless status`，
不是檔案）：一份沒有任何電台的設定會被回報成「電台都起來了」。
所以執行中套用**必須在 commit 之前檢查剩餘空間**。
（好消息：這一條既有的讀回會抓到——0 bytes 的檔案會讓整個計畫重新非空 → `ur.Changed` 非空 → 讀回失敗；
無線閘門的 sha 比對也會關上。netifd 吃到空設定後 `radiosUp` 真的回 true 這一步**沒有量**，
我不會在這台節點上用空設定 reload netifd。）

## 13. P20 — `uci commit` 在非預設 savedir（`-P`）下回 0 而**什麼都不做**

這是 P19 第一次量壞時用 flip test（只改 `-P` 一個變數）找出來的，本身是一條該記的事實：

```
A  uci -c <dir> set … ; uci -c <dir> commit wireless
   → rc=0，檔案 1105 → 1130，delta 被清掉。delta 寫在**真正的** /tmp/.uci/wireless（savedir 是全域的）
B  uci -c <dir> -P <sav> set … ; uci -c <dir> -P <sav> commit wireless
   → rc=0，**檔案完全沒動**（1105），而且 <sav>/wireless 那 33 bytes 的 delta **還在**
```

意思有兩層：(a) savedir 是**全域共用**的——`-c` 指到別處也一樣寫 `/tmp/.uci`，所以「誰在 stage」永遠只有一個地方；
(b) 任何把 `-P` 當「候選資料庫」用的 S2 變體在這個 build 上**靜默失效**。
S2 要走的是 `UCI_CONF2DIR`／`-c`（confdir）那一條，不是 `-P`。

## 14. 收尾（第二批之後，節點回到量測前）

```
sha /etc/config/wireless = bb84272de23d340c8c2b63c014671948bf368370aa036f66224712b7fe7be42e（＝ 量測前）
/tmp/.uci/wireless = 0 bytes        檔案裡探針殘留鍵 0 個（beacon_int、sta iface 都沒了，wifi-iface 回到 2 段）
verdict = v1 3fdd4593-… valid       converged = 3fdd4593-…（同 boot id，沒有重開）
gate radio0=0  gate radio1=0        svc dropbear/rpcd/tailscale/openmanetd/dockerd 全部 rc=0
radio0 up=true autostart=true retry_setup_failed=false     radio1 disabled=1（＝ 量測前）
/tmp/m4fs 已 umount 並 rmdir，/tmp/m4sav 已刪
殘留：phy1-ap0（brcmfmac，admin DOWN、不發射、刪不掉，下次重開消失）——第一批就有，不是第二批造成的
```

---

# 第三批（2026-12-07 深夜）— `silence.exit` 垂直切片的事前查核

使用者選了 S3（先一個動詞）。下面是在寫 v3 之前對這個動詞做的查核；兩條是量的，兩條是讀源碼讀出來的，
而第 17 節那一條會改變「哪一個動詞才是對的切片」。

## 15. P21 — `silence.enter` 在執行中**不寫任何檔案**，所以同一次開機內的 `silence.exit` 根本不需要走檔案路徑

`radioDown(true)`（`cmd/batman-provhelper/sessions.go:97-110`）就是 `/sbin/wifi down`，註解自己寫著
「uci is not written (S11 applies R at the next boot)」。真機照同樣的做法走一遍（**沒有重開**）：

| | `wifi down`（＝進靜默） | `wifi up`（＝出靜默） |
|---|---|---|
| 呼叫本身 | rc=0，0.02 s | rc=0，0.03 s |
| radio0 | `up=true→false`、`autostart=1→0` | `up=true pending=false autostart=true retry_setup_failed=false`，**從呼叫起 1.05 s** |
| `sha256(/etc/config/wireless)` | **不變** | **不變** |
| `wireless-verified` | **不變** | **不變** |
| 無線閘門 r0／r1 | rc=0／rc=0（**沒關**） | rc=0／rc=0 |
| `verdict`／`converged` | 不變 | 不變 |
| `/tmp/.uci/wireless` | 0 bytes | 0 bytes |

**結論**：同一次開機內的「進靜默 → 出靜默」（案例 A）**完全不碰檔案**：沒有 uci 寫入、閘門沒關過、
不需要 `converged` 視窗、不需要讀回、也完全碰不到第二批量到的四個危險（它們都在寫檔案那條路上）。
案例 A 的出靜默 ＝ **把 R 裡的 EMCON 清掉 ＋ `/sbin/wifi up` ＋ 回報**，1 秒級。

**案例 B（開機時就處於靜默）不同**：那時 S11 已經照 `RadioOff`（`ckeys/desired.go:85` ← `a.EMCON`）
把 `wireless.<radio>.disabled=1` 寫進檔案（`uci.go:340`），出靜默就必須走檔案路徑，四個危險全部適用。
兩者在執行中可以分辨：讀 `uci -q get wireless.<radio>.disabled`（單一非秘密鍵）即可。

一個要注意的副作用：不帶參數的 `/sbin/wifi up` 會把**每一支**電台的 `autostart` 拉成 1，包含
`disabled=1` 的那支（量到 radio1 `autostart=false → true`，但 `disabled=1` 仍然壓著它、沒有上空）。
所以實作要對「該開的那幾支」逐一 `wifi up <radio>`，不要用不帶參數的形式（這也和 §9/P16 收 latch 的做法一致）。

## 16. P22 — `RUNDIR/closed` 有兩個讀者、**全樹沒有任何寫入者**，所以靜默中的節點一小時後會自己重開

```
joinwatch:108-114   jw_closed()  讀 $RUNDIR/closed（註解：「revoke / radio silence」）
joinwatch:152       reboot_helps() 的第一行就是 jw_closed && return 1
meshled:222,228     同一個檔案，決定 LED 的 LOCKED 狀態
全樹 grep 'RUNDIR/closed'、'"closed"' → 只有上面這三個讀的地方，**沒有一處寫**
```

後果（`joinwatch:161-165`）：靜默中 verdict 仍是 `valid `，而 `RDIS` 是從**檔案**讀的
（`joinwatch:61` `uci -q get wireless.$RADIO.disabled`）——案例 A 檔案沒改，所以 `RDIS=0`；
電台下來了所以 `RUP=down`。於是最後一行
`[ GUARD=none ] && [ KEY=SET ] && [ RDIS=0 ] && [ M11=1 ] && { … || RUP=down || … }` 在一台**真正的成員節點**上
會成立 → `reboot_helps` 為真 → 不加入 mesh 達 `T_REBOOT`（預設 3600 s，`joinwatch:37`）後取一次 controlled reboot。
`jw_closed` 本來就是要擋掉這個的，但它永遠是 false。

這台晶片節點量到的是 `KEY=NONE`、`M11=0`（它已認領但**不是**任何 mesh 的成員），所以在**這台**上
`reboot_helps` 為假、不會重開——也就是說**這一條在這台節點上沒有量到，是從源碼推出來的**（⚠️）。
要真機驗證需要一台成員節點（47ee 回來之後）。這是**既有**缺陷，不是執行中套用造成的；
但它就落在這個動詞的路上，所以 v3 必須處理：要嘛成為那個缺掉的寫入者，要嘛明寫為什麼不寫。

順帶：`joinwatch:55` 自己會跑那條專案規則禁止我跑的 uci 無線列舉指令（只取 morse 電台的名字），
`joinwatch:58` 也把 mesh key 讀進變數（只用來分類 NONE／PLACEHOLDER／SET）。既有行為，這次不動。

## 17. P23 — App 端**完全沒有** `silence` 這條路

```
grep -rln 'silence'      app/rust/*/src/   → 無
grep -rin 'emcon'        app/rust/         → 無
grep -rn  '靜默'          app/lib/*.dart    → 無
對照：network/join、network/update、network/leave、settings/set、reset 都有 App 流程
        （join2flow.rs、updflow.rs、owner.rs、flow.rs、resetprobe.rs）
```

而且只有「認領」與「恢復出廠」會讀重開視窗：`flow::down_window_s`（`flow.rs:338`）只有兩個呼叫者，
`claimflow.rs:181` 與 `flow.rs:381`；`settings/set`、`network/update` 的流程**一個鍵都不讀**（沒有 5／6）。
另外 `down_window_s` 把鍵 6 **夾在 [30, 600] 秒**（`flow.rs:326-331`），所以任何「我不重開」都不能只靠回 0——
回 0 會被夾成 30 秒，App 還是會找節點 30 秒。這一條對認領／恢復出廠是真的，對這個切片不是。

**這會改變切片的選擇**：`silence.exit` 是**機制**最小的（案例 A 連檔案都不碰），但 App 叫不到它，
所以它做完是「節點端程式＋測試」，不是使用者看得到的產品行為。要做成使用者摸得到的，
要嘛同時補 App 的靜默入口，要嘛把切片換成 App 已經會叫的動詞（其中最小的是**非成員節點改國碼**
`settings/set`：每支電台一個 `country` 鍵、沒有秘密，而且 `join2flow.rs` 的設定流程本來就會送它）。

---

# 第四批（2026-12-07 深夜）— 「認領可不可以不重開」拆成七塊，逐塊查

使用者的目標是**認領與入網不重開**，不是靜默。把「認領在運作中完成」拆成它實際要做的七件事，
逐件查今天做不做得到。五件已經在運作中做、一件今天量到是免費的、**只剩一件擋路**。

| # | 認領要做的事 | 今天在運作中做得到嗎 | 證據 |
|---|---|---|---|
| 1 | 算出要套用什麼 | **已經在做**：認領當下就跑 C4 乾跑計畫（`Compute(valid)` ＋ 對活的 uci 做計畫，不寫） | `node/sl3.go:173` `Plan: n.r.Plan`；`ckeys/plan.go:22-28` |
| 2 | root 的密碼欄位 ＋ `authorized_keys` | **已經在做**：helper 的執行中寫入，註解寫明「exactly these two」 | `ckeys/files.go:205-207`（SL-3 §7） |
| 3 | 無線（AP 名稱／密碼、網狀、國家、頻道、開啟電台） | **產品裡已經在做**：`halow-setkey` 的「拿鎖 → 等 netifd 安定 → 先驗參數 → 寫 → 重載 → 讀回驗到電台回報的 kHz → 失敗不持久化」 | `usr/bin/halow-setkey` §0／§0b／§1–§3；`usr/lib/batman/wireless-settle.sh` |
| 4 | 主機名稱 | 有 runtime setter，S11 現在就在用 | `cmd/batman-provhelper/converge.go:94-99`（`k.hostname`） |
| 5 | **SSH 主機金鑰** | **今天量到：免費**（見下） | 本節 P24 |
| 6 | 服務跟上（dropbear／rpcd／openmanetd 起來） | 機制已有：「移除 `converged` → 寫 verdict → 寫回 `converged` → the services follow」 | `converge/converge.go:545-553`；服務閘門隨 `converged` 翻，本文件 §11／P18 已量 |
| 7 | **判定 f1 → valid** | **不行——程式明文拒絕** | `converge/converge.go:536-541`：「at runtime a verdict only gets stricter; opening is a commit to R and a reboot」 |

## 18. P24 — 換 SSH 主機金鑰在運作中立刻生效，dropbear 不必重啟、不必重載、不必重開

做法：只把 `/etc/dropbear/dropbear_ed25519_host_key` 換成一把新生成的金鑰，**其他什麼都不動**
（沒有 `restart`、沒有 `reload`、沒有 `kill -HUP`），然後**從這台 PC 用 `ssh-keyscan` 獨立量**節點實際送出哪一把。
金鑰內容從未列印，只列印指紋。腳本 detached ＋ `trap` ＋ 180 s 看門狗，原始金鑰一定會被放回。

```
keyscan #1（換之前） ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMYETUOIu6iDgzTn4f8nlmvULBYzxF2jcynts4Pxf41+
                      節點上的檔案指紋 SHA256:6SBdvvvC97K4xDXDmGOAptATlQO526qZnfsWYdjOdjU
                      dropbear 監聽行程 PID 2072

（只換檔案；新金鑰指紋 SHA256:wIVEYMri61Jzm01l58umSpkQYi5e9ItNE2bwpxUiD7o）

keyscan #2（換之後） ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJ//yPwo+LHQYMFvm1UVuokeEEoySSBuSBYrSaWxBPQR  ← 新的
                      dropbear 監聽行程 PID 2072（**同一個**，沒有重啟）

（把原始金鑰放回）

keyscan #3（放回後） ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIMYETUOIu6iDgzTn4f8nlmvULBYzxF2jcynts4Pxf41+  ← 回到原來
                      檔案 sha256 = 8940b2bff3830911e82b9984e98d3b960ce0b38ccea764e8bd69d6dd3593de49（＝量測前）
                      dropbear 監聽行程 PID 2072，uptime 連續（沒有重開）
```

**負向對照就在同一組數據裡**：唯一改變的變數是那個檔案；換了 → 送出的金鑰變；換回去 → 送回原來那一把。
dropbear 的 PID 全程不變，所以不是「重啟後生效」。原因：這個 build 的 dropbear 是**每條連線**去讀主機金鑰檔，
不是啟動時載入一次。

**對認領的意思**：第 5 塊（換身分金鑰）原本是我標成「沒人做過、真正的未知」的那一塊，實際上**不需要任何新機制**，
把檔案換掉就生效。已經建立的連線不受影響（我自己的 ssh 全程沒斷）。

**⚠️ 這次量測裡作廢的一項**：我在節點腳本裡用 `dbclient` 想自己讀「送出哪一把」，三次都回空字串
（輸出格式不符我的 grep）——那一項**非鑑別、不列為結果**。結論完全建立在 PC 端 `ssh-keyscan` 的三次獨立量測上。

**留下的痕跡**：那個金鑰檔的 mtime 變成放回的時間（內容位元組相同、sha 相同）。`/tmp` 的探針檔已刪（含
`dropbearkey` 另外寫出的 `.pub`）。

## 19. 所以「認領不重開」缺的是什麼

**只剩第 7 塊：把判定從 f1 開成 valid。** 而那不是技術限制，是一條刻意的安全規則——
`SetVerdict` 只准變嚴，「開」被定義成「提交到 R ＋ 重開」。要做到認領不重開，就是要改這一條，
而它是整個上鎖模型的門閂，所以**這是擁有者（和安全審查）的決定，不是我可以自己翻的**。

**端到端的證明還需要兩樣東西**：
1. **一台未認領的節點**。晶片節點已被認領，`claim.verify` 在它上面會被拒（R 也會回「already holds a generation」），
   所以整條鏈在它上面測不了。
2. 第 7 塊的程式改動（連同它的安全審查）。

在那之前，上面七塊裡的 1–6 全部有證據，其中第 5 塊是今天真機量到的。

---

# 第五批（2026-12-07 深夜）— 第一次把執行中套用真的跑在節點上

## 20. P25 — 照開機那套順序做執行中套用，會被 joinwatch 重開（真機，第一次就踩到）

寫了 `converge.Reconverge`，第一版**直接重用 `boot()`**（開機那套順序），加上兩個執行中才需要的步驟
（逐支 `wifi up`、讓服務跟上）。`go vet` 乾淨、`converge` 與 `cmd/batman-provhelper` 兩個套件測試通過，
跨編 arm64 傳上晶片節點，以一次性指令 `--reconverge` 在一台 **verdict 已經是 valid** 的節點上冒煙測試
（R 不變，所以計畫應該是空的、什麼都不該改）。

**結果：節點被重開。** 不是我的程式呼叫重開——是 joinwatch。節點自己的持久紀錄：

```
/opt/batdata/log/join.log:
  20250625-230135 boot=48192f07 up=794s AUTOREBOOT | not joined for 772s — one controlled reboot
/opt/batdata/log/boot-reasons.log:
  20250625-230139 boot_id=ab72d208 prev=CLEAN ... trigger=joinwatch: not joined for 772s
```

**為什麼**：`boot()` 是「先公布、後套用」——它一開始就 `os.Remove(wireless-verified)` 並在套用之前
`writeVerdict`，這樣當機時閘門是關的（開機時這個順序是對的）。但在運作中，這次開機**已經有一個已定案的判定**，
而且有別的元件每 15 秒在讀它：

- `joinwatch:100-107` `jw_settled()` 讀 `RUNDIR/verdict`；讀不到「這次開機的已定案判定」時
  `jw_reboot_after` 回 `T_SHORT`（60 s）而不是 `T_REBOOT`（3600 s），而 `reboot_helps` 的第一個分支
  `jw_v=$(jw_settled) || return 0` 直接回真（註解：「no settled verdict this boot = S11 did not finish」）。
  這台節點本來就沒入網（沒有網狀金鑰），不入網秒數早就超過 60 s → 決定立刻成立。
- `joinwatch:116-131` `jw_unverified()` 讀 `wireless-verified`；它被刪掉的那一刻也獨立觸發同一個分支。
- `meshled:228,235` 讀同樣兩個檔案。

**兩個觸發點都是我自己造成的**，而且這正是害前五輪設計被打回的同一類錯：**改了別的元件正在讀的檔案，
卻沒有去看那個元件怎麼解讀它。** 差別只在這次是在真機上十分鐘抓到，不是花掉一輪審查。

**修法（已經改了，待重測）**：執行中不照 `boot()` 的順序，改成「先做、最後一次性公布」：

```
讀 R（stage 1，填 RUNDIR/r） → 套用承載鍵 → 讀回（它順便上膛 wireless-verified）
  → 一次原子寫入公布 verdict → 逐支 wifi up → 讓服務跟上
```

公布之前的任何失敗都回錯誤、**什麼都不公布**：節點保留原來的判定，而 `readBack` 自己的上鎖已經把上鎖計畫
放回去了（失敗的改動回到先前狀態）。`converged` 完全不動——它已經是這次開機的 id，那正是判定算「已定案」的條件。

**仍然沒解、寫在程式註解裡的兩個缺口**：
1. R 的 `last_op`：`rwrite.go:235` 只在「會重開的改動」才寫，所以執行中的開啟目前**沒有稽核紀錄**、
   也沒有東西給 `sl3Report` 收尾。
2. 當套用**真的會改** `/etc/config/wireless` 時（認領在這台節點上不會——量到 `uci []`），
   檔案雜湊在套用期間會和上膛的那個不符，joinwatch 會看成「閘門拒絕電台」。入網和改國碼會踩到這一條，
   所以這個機制在那兩個動詞上還不能用。

## 21. 我在這一批犯的兩個錯（記下來免得再犯）

1. **裸跑守護行程**：上傳後跑了一次不帶參數的 `/tmp/ph` 想看用法——那個引數組合會啟動**第二個 helper 守護行程**
   （`main.go` 的 `case "":` → `daemon(p)`）。我自己的筆記裡就寫著「探測時不要裸跑守護行程」。
   它忽略 INT 和 TERM，SIGKILL 才停；之後查過 R 的世代、判定、`converged`、root socket、真正的 helper 與 provd
   都完好。**未驗證的一項**：p5 上有沒有留下 `.stage` 殘留（p5 現在沒掛載；設計說 helper 下次提交前會清）。
2. **把量測紀錄寫在 tmpfs**：`--reconverge` 的日誌寫進 `RUNDIR/converge.log`，而 RUNDIR 是 tmpfs，
   那次重開把它清掉了——所以**我自己那一跑的日誌沒有留下來**，原因是靠節點的 p6 持久紀錄反推出來的。
   下一跑的日誌要同時寫到 p6 或 syslog（已經改成同時寫 syslog）。

---

# 第六批（2026-12-07 深夜）— **認領在執行中完成，沒有重開**（真機證明）

## 22. P26 — 執行中讀 R 失敗的真正原因：晶片鎖

執行中的 re-converge 一直回 `R yields f5, not valid`，而同一份 R 在兩分鐘前開機時讀起來是 valid。
原因在源碼裡：「讀 R」（stage 1）是在**子行程**裡跑的，而晶片映像上子行程的 `liveID` 會**重新打開安全晶片**：

```
cmd/batman-provhelper/liveid_se.go:16-23
    b, err := se608.OpenI2C(chipBus) // takes the chip lock, not blocking
```

**搶鎖、不等待。** 開機時 S11 的 stage 1 跑在 helper 守護行程啟動之前，晶片是空的；執行中 helper 自己握著它，
子行程讀不到身分 → stage 1 回 f5。早先我不小心啟動第二個 helper 時它報的 `identity-lost` 是同一個衝突，
當時我沒有把兩件事連起來。

**修法**：執行中的 stage 1 在 **helper 行程內**跑（`converge.Stage1Here`），用守護行程**已經握著**的身分
（`n.KS.DeviceID()`），不開子行程。子行程在開機時的理由是逾時控制與隔離，執行中兩者都不成立。

**代價，要寫進設計而不是註解**：執行中這條路**信任 helper 啟動時載入的身分**，不是在那一刻重讀晶片。
啟動之後被換掉的晶片，這條路不會察覺。

## 23. P27 — 認領在執行中完成，沒有重開（這是使用者要的那件事）

程式：`converge.Reconverge`（先做、最後一次性公布判定）＋`converge.Stage1Here`（行程內 stage 1）＋
`claim.verify` 在 `OpenNow` 有接的時候用 `Reboot: false` 並呼叫它，失敗才退回重開。
建置要加 `-tags prov_se`（晶片映像；Makefile 只在 `--se` 時加），裝進 `/usr/bin/batman-provhelper` 後重啟服務。

流程：手機 App 走完整的恢復出廠 → 節點變未認領（f1）→ 手機 App 走完整的認領（開發用十六進位欄位，
認領碼只經過管線）。節點端的證據：

```
認領之前   boot_id = ae2d7079-9d3d-4130-89f6-2869872c7990   uptime = 91.51 s   verdict = f1   RUNDIR/r 不存在
認領之後   boot_id = ae2d7079-9d3d-4130-89f6-2869872c7990   uptime = 197.72 s  verdict = valid  r/gen = 36
           ^^^ 同一個 boot_id、uptime 只是變大 —— 沒有重開
```

helper 自己的日誌（抓到 p6 的持久檔，不是 tmpfs）：

```
host key made at the claim: ed25519 SHA256:CD6SbREsl7wMtno+NT92aX5J8sY4NNN+V3/6tDp/8aw
host key made at the claim: rsa     SHA256:PJqi/JiHehUqBwyMsOB4AB3c6i3VbWO8FxJ2yDO8twI
drift: carried keys for valid rewritten: uci [] files [etc/dropbear/dropbear_ed25519_host_key
                                                       etc/dropbear/dropbear_rsa_host_key etc/shadow]
carried keys for valid applied: wireless from-r
reconverge: verdict valid published without a reboot
claim committed to R generation 36 and applied at runtime; no reboot
verdict valid: start dropbear / stop uhttpd / start rpcd / stop ttyd / stop dpp-handler
             / start openmanetd / start dockerd
```

其他獨立對照：

- **`/opt/batdata/log/boot-reasons.log` 不存在**——恢復出廠的收尾刪掉了它，而**之後沒有任何重開**把它重建。
- 服務閘門：認領前 `rpcd` rc=1（非 valid），認領後 dropbear／rpcd／openmanetd／dockerd **全部 rc=0**。
- 主機金鑰：節點現在送出的 ed25519 公鑰與金鑰檔指紋都等於**認領當下新造的那一把**
  （`SHA256:CD6SbREs…`），dropbear 沒有重開機就換掉了（接上 §18/P24）。
- 無線設定檔的 sha 全程不變（`bb84272d…`）——再次印證認領不碰無線。
- 認領期間 ssh 短暫斷過，那是**服務跟著新判定重啟**（日誌裡的 `start dropbear`）＋主機金鑰同時換掉，
  不是重開。boot_id 與 uptime 是判準。

**所以：認領可以在執行中完成，沒有重開。** 這是真機、產品路徑（手機簽的 owner-op）、有負向對照
（同一台節點、同一個流程，上一次因為退路而重開並留下 `trigger=sl3 claim: runtime open failed`）。

## 24. 還差的一半：App 仍然告訴使用者「正在重開」

節點不重開了，但手機畫面還是寫「節點正在重開，約 150 秒後回來」。原因在 App 端，而且我早先就從源碼讀到過：

```
app/rust/batman-proto/src/flow.rs:338
    body.get(6).and_then(Value::as_uint).unwrap_or(RESET_DOWN_DEFAULT_S).clamp(30, 600)
```

**鍵 6 缺少時預設 150 秒**，所以「不帶鍵 5／6」在 App 看來和「150 秒」一樣。
而 provd 的回覆白名單只到鍵 7，新鍵會被丟掉；回 0 會被夾成 30 秒。
→ 要讓使用者真的看到「不必等」，**App 端要一起改**（例如把「有鍵 4、沒有鍵 5」明確解讀成「已生效」），
這一側的既有讀者只有認領與恢復出廠兩處（`claimflow.rs:181`、`flow.rs:381`）。

## 25. 仍然沒解、不要當成做完

- R 的 `last_op`：`Reboot: false` 的改動不寫 `last_op`（`rwrite.go:235`），所以**執行中的認領沒有稽核紀錄**，
  也沒有東西給 `sl3Report` 收尾。這是第一個要補的。
- 退路的語意：執行中開啟失敗時 helper 直接重開（實測有效，`boot-reasons.log` 記著
  `trigger=sl3 claim: runtime open failed`），但 App 分不出「本來就要重開」和「退路重開」。
- **入網與改國碼不能照搬**：它們真的會寫無線設定檔，§10/§12/§20 的危險全部適用。
- 節點上跑的是手改安裝的執行檔（`sha a6ae3eeb…`），原始版本備份在節點 `/root/batman-provhelper.orig`。
  程式改動還沒 commit、還沒設計審查。

---

# 第七批（2026-12-08 凌晨）— 節點這半補完整後的重驗

補了三件事之後重跑一次整條：①執行中的改動也留稽核紀錄（`RecordRuntimeOp`，寫**已結案**的結果，不是 `pending`
——第一版寫成 `pending` 時被既有的 `TestC9NoDedupeWithoutReboot` 抓到，因為 `pending` 的意思是「等著它的重開」，
會把 R 卡成忙碌並破壞 C9 的去重規則）；②`RUNDIR/r` 用 `RENAME_EXCHANGE` 原子發布（這個缺陷是**我的改動**
把它從「開機時沒人在看」變成執行中的真競爭，所以由這個改動負責修）；③行程內 stage 1 接回 context 的期限。

## 26. P28 — 第二次真機驗證（最終建置 `58410ac5…`）

```
認領之前   boot_id = 4d736eb8-2714-4554-87cf-9d8b161f636c   uptime = 107.91 s   verdict = f1    RUNDIR/r 不存在
認領之後   boot_id = 4d736eb8-2714-4554-87cf-9d8b161f636c   uptime = 162.56 s   verdict = valid  r/gen = 38
           ^^^ 同一個 boot_id、uptime 只是變大 —— 沒有重開（這次 ssh 連一次都沒斷）
```

helper 的日誌（抓到 p6）：

```
host key made at the claim: ed25519 SHA256:kRa2ovIn…   rsa SHA256:NBmBcsDk…
drift: carried keys for valid rewritten: uci [] files [兩把主機金鑰, etc/shadow]
carried keys for valid applied: wireless from-r
reconverge: verdict valid published without a reboot
claim: last_op recorded as ok (generation 38)          ← 新增的稽核紀錄
claim committed to R generation 38 and applied at runtime; no reboot
```

其他對照：服務跟上（4 個 start、3 個 stop）；四個閘門全部 rc=0；
`boot-reasons.log` **仍然不存在**（恢復出廠刪掉它、之後沒有任何重開把它重建）；
無線設定檔 sha 不變（`bb84272d…`）；`RUNDIR/r` 內容是 `auth.cbor cfg.cbor gen`；
**沒有任何殘留**——`r.new.*` 工作目錄與 `p5.*` 掛載點都是空的，也就是原子發布收尾乾淨。

## 27. 測試覆蓋與它的限制

這個模組有**四種建置組合**（`deps_test.go:35` 自己就在檢查這四種的連結規則：沒有晶片標籤的建置一行晶片程式
都不准連、晶片建置的 helper 必須連、而 provd 在任何情況下都不准連）。我跑過：

| 組合 | 全套測試 ＋ vet |
|---|---|
| （不加標籤） | ✅ |
| `prov_se`（晶片映像，就是這台節點） | ✅ |
| `prov_test` | ⏳ 補跑中 |
| `prov_se,prov_test` | ⏳ 補跑中 |

**一次作廢的量測**：我第一次想用 shell 迴圈補跑後兩種，`$t` 沒有展開，實際上等於把「不加標籤」跑了兩次
——輸出看起來是綠的但**非鑑別**，不列為結果，改成把標籤寫死重跑。

新增的單元測試（都是先寫測試再改程式）：`RecordRuntimeOp` 寫出已結案紀錄且不讓 R 變忙碌、拒絕 `pending`／空結果、
沒有世代時回 `ErrNoReport`；以及「不重開的 `Apply` 確實不寫 `last_op`」這個把 C9 釘住的負向對照。
`RUNDIR/r` 原子發布有兩個測試，而且其中一個會明講這台機器的檔案系統**到底支不支援** `RENAME_EXCHANGE`
——不支援時它會指名說「剛才走的是退路、視窗還開著」。

## 28. 節點這半仍然沒做的（範圍決定，不是忘了）

- `claim.replay` 沒有改成執行中套用：另一個動詞、語意不同、而且**我手上沒有它的任何量測**。進 #255 檢查清單。
- 身分那個代價**關不掉**：要關就得在那一刻重讀晶片，而晶片正是守護行程握著、子行程搶不到的那一個。
  所以剩下的是決定（接受，或另想一條讓守護行程重新驗的路）→ **擁有者與安全審查**。
- **入網與改國碼不能照搬**：它們真的會寫無線設定檔，§10／§12／§20 的三個危險全部適用。
- App 那一半沒做（擁有者指定先做節點）：手機畫面仍然會說「正在重開，約 150 秒」。
