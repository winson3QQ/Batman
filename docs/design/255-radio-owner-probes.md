# #255 執行中套用 — 第三批真機量測（2026-12-11，晶片節點 `BCM2711-6c89`）

目的：設計 v2 要涵蓋改無線的動詞（擁有者 2026-12-11：「都放，不要只挑簡單的做」）。寫 v2 之前先量五件 v1 沒有證據的事。
前兩批在同目錄的 `255-live-apply-probes.md`（P1–P28；2026-12-11 補上 main）；這一批編號 Q1–Q9。

**條件**：映像 `2.0.2-wsl.10+b81fa45`（節點產品檔案＝main）；verdict valid、已認領、非成員；有線連線（`br-ahwlan` 的 eth0）。
radio0＝5 GHz、brcmfmac、AP；radio1＝HaLow、morse、mesh。量測時間 2026-12-10 23:53Z–23:58Z。擁有者核准。
SSID、mesh id、金鑰都在節點上隨機產生，金鑰沒有印出；量完刪除。
每一項由 detached 的腳本執行，帶 trap 與 15 分鐘看門狗；腳本在本機 scratchpad（`la3/lib.sh restore.sh run.sh m1.sh m2.sh m3.sh`）。

**還原（✅）**：`cmp` 無線檔與封印，兩者與量測前的備份逐位元組相同；sha256 `bb84272de23d340c8c2b63c014671948bf368370aa036f66224712b7fe7be42e`；
verdict valid、`converged` 同一個 boot id（`f82b7ad1`，沒有重開，uptime 連續）；四個服務閘門 rc=0；暫存 0 bytes；探針行程 0；`/root/la3` 已刪。
**殘留**：`phy1-ap0`（brcmfmac 的 AP 介面，admin DOWN、無 SSID、`iw dev del` rc=244 刪不掉，下次重開消失；量測前它叫 `wlan0`）。

**作廢的一次**：第一輪 M1 的等待迴圈用了節點上不存在的 `usleep`（BusyBox 也不接受小數的 `sleep`），迴圈空轉，計時無效。改成 1 秒輪詢後重跑；
下面的秒數解析度是 1 秒。另外節點沒有 `nohup`，第一次啟動根本沒跑（用 `setsid`）。

## 結果

| # | 事實 | 證據（原始輸出在下方） |
|---|---|---|
| Q1 | **AP 從關到開**：commit → 重新封印 → `wifi up radio0`，約 4 s 後 `up=true`、SSID 在空中 | M1 步驟 B：`up after 4.06 s`，`operstate=up type=AP` |
| Q2 | **AP 開著時原地改 SSID＋金鑰**：用 `wifi up radio0` 約 5 s；用 `wifi reload` 約 1 s。兩者 hostapd 行程都沒換（設定檔雜湊換了），介面名不變 | M1 步驟 C `5.10 s`、步驟 D `1.13 s`；`hostapd pid before=2277,2221 now=2277,2221` |
| Q3 | **改了檔還沒重新封印時，舊的 AP／mesh 繼續在空中**（閘門只擋新的 setup） | M1 C：`gate r0=1 essid still=[la3a-cb31] up=true`；M3 B：`gate r1=1 still on air … operstate=up` |
| Q4 | **負對照：沒重新封印就 `wifi up` → 被拒並留 latch** | M1 A：`up=false … rsf=true`，`batman-gate: wireless radio0 refused: changed` |
| Q5 | **mesh 從關到開約 2 s；開著時換金鑰**：`wifi up radio1` 約 2 s、`wifi reload` 約 1 s；兩者 `wpa_supplicant_s1g` 都換了行程、設定檔雜湊換了 | M3 A `2.02 s`、B `2.03 s`（pid 21203→22228）、C `1.01 s`（pid 22228→23125） |
| Q6 | **AP（brcmfmac）在 setup 還在飛時被 `wifi down`：4 次有 3 次留在空中**（netdev UP、SSID 還在），而 netifd 回報 `up=false`、而且 5 s 後仍 `pending=true`。等 `up=true` 之後才 down：4 次都乾淨 | M2 C1–C4、D1–D4。P11 原本只在 morse mesh 上量過 |
| Q7 | **mesh（morse）同一件事：4 次有 3 次留在空中**；等安定後 4 次都乾淨（與 P11 的 2/4 一致） | M3 D 段 C1–C4、D1–D4 |
| Q8 | **補救有效**：`ubus call network.wireless down` → `ip link set <dev> down`（→ morse 再 `iw dev del`）。AP 3/3 變成 DOWN、無 SSID（`del` rc=244，介面留著但不發射）；mesh 3/3 介面消失、`wpa_supplicant_s1g` 行程消失 | M2／M3 的 `remedy on …` 與 `after remedy` 行 |
| Q9 | **旁觀的元件**：joinwatch 的狀態檔全程沒變（它這次開機已在 up=3632 s 做過 `NOREBOOT` 決定）。**meshled 約每 5 s 取樣一次，封印對不上超過幾秒就記 `FAULT DARK wireless-refused`**（M1 A 的 4 s 負對照被它看到；C／D 不到 1 s 的沒被看到）；mesh 介面起落時它在 `FAULT DARK no-wlh0`／`OK ALONE`／`OK RF_DEAD` 之間跳。mesh11sd 在 mesh 介面被刪後重新啟動了一次 | M1 E、M3 E |

**注意**：log 裡的 `batman-gate: … refused: changed` 有一部分是探針自己問閘門造成的（`gate()` 會呼叫 `logger`），不能用行數推論 netifd 問了幾次；
Q4 的證據是 netifd 的 `rsf=true`，不是那幾行。

## 對設計的意思

1. 成功路徑不要自己 `wifi down`。原地改設定用「commit → 封印 → 逐支 `wifi up`（或 reload）」就夠，舊設定在空中到新設定接手為止（Q2、Q3、Q5）。
2. **`wifi reload` 比逐支 `wifi up` 快（1 s 對 2–5 s）而且不會把沒動到的電台也 toggle**；但 reload 不會把被 `wifi down` 過的電台拉回來（P6）、也不清 latch（P16）。
   所以：先 reload，再只對「該開而沒起來」的電台補 `wifi up`。這要在 v2 寫成步驟並有測試。
3. 失敗路徑若要把電台拉下來，**不能相信 netifd 的 `up=false`**（Q6、Q7：兩種晶片都是 3/4 留在空中）。要用 Q8 的補救並以核心的 netdev 狀態為準。
   AP 那支刪不掉介面，判準是 `operstate=down` 且沒有 SSID。
4. 套用前先等 netifd 安定（既有的 `wl_wait_settled`）：Q6／Q7 的危險只在 setup 在飛時出現。
5. meshled 會在視窗超過幾秒時閃錯誤燈號（Q9）。視窗內封印對不上的時間在成功路徑上不到 1 s；失敗而走重開時會看到。記錄，不改。

## 這一批沒量到的

- 空中側的獨立證據（第二台節點收到 beacon、兩台真的連上 mesh）：47ee 由 #174 的 session 使用。「在空中」的依據是核心回報的 netdev 與驅動狀態。
- 手機連在被改的 AP 上時的行為（沒有動手機）。
- 改國碼：沒有做發射測試（換國碼會換頻段）。
- Q6 留在空中的 AP 若不補救會維持多久（只看了 down 之後 5 s）。
- 每個數字 n=1（Q1–Q5）或 n=4（Q6–Q8）。

## 原始輸出

### M1（AP：開啟、原地改兩次）
```
6147.39 M1 start sha=bb84272de23d340c r0: up=true pending=false autostart=true rsf=false if=
6147.43   observers: joinwatch.state=[NOT_JOINED 6145 mesh key NONE] jw_gate_r0=0 r1=0
6147.43 A. enable the AP with SSID la3a-cb31 (file changed, NOT resealed) = negative control
6147.45   commit rc=0 sha=97ab5278dc89b05d mode=-rw------- staged=0
6147.49   gate r0=1 r1=1
6147.52   observers: joinwatch.state=[NOT_JOINED 6145 mesh key NONE] jw_gate_r0=1 r1=1
6147.57   wifi up rc=0
6151.59   NC r0: up=false pending=false autostart=true rsf=true if= essid=[] conf=[]
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio1 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio0 refused: changed
6151.61 B. reseal, wifi up radio0
6151.64   gate r0=0 r1=0
6155.73   wifi up rc=0 ; up after 4.06 s
6155.77   r0: up=true pending=false autostart=true rsf=false if=phy1-ap0 essid=[la3a-cb31] netdev=phy1-ap0 operstate=up flags=0x1303 type=AP ssid_or_mesh=la3a-cb31 conf=[hostapd-phy1.conf:50a9716a72bb ]
6155.78   r1 untouched: up=false pending=false autostart=true rsf=false if=
6155.82   observers: joinwatch.state=[NOT_JOINED 6145 mesh key NONE] jw_gate_r0=0 r1=0
6158.83 C. change SSID+key in place to la3b-0579 while the AP is on air; variant X = wifi up radio0
6158.85   commit rc=0 sha=14e4e43a77326237 mode=-rw------- staged=0
6158.89   after commit, before reseal: gate r0=1 essid still=[la3a-cb31] r0: up=true pending=false autostart=true rsf=false if=phy1-ap0
6158.93   observers: joinwatch.state=[NOT_JOINED 6145 mesh key NONE] jw_gate_r0=1 r1=1
6164.34   wifi up rc=0 ; new SSID on air after 5.10 s
6164.39   r0: up=true pending=false autostart=true rsf=false if=phy1-ap0 essid=[la3b-0579] netdev=phy1-ap0 operstate=up flags=0x1303 type=AP ssid_or_mesh=la3b-0579 conf=[hostapd-phy1.conf:a3602cee10c4 ] hostapd pid before=2277,2221 now=2277,2221
6164.47   wdevs: phy1-ap0 
6167.47 D. change again to la3c-458f; variant Y = wifi reload (no explicit up)
6167.49   commit rc=0 sha=4eb0577875a293b7 mode=-rw------- staged=0
6168.79   wifi reload rc=0 ; new SSID on air after 1.13 s
6168.82   r0: up=true pending=false autostart=true rsf=false if=phy1-ap0 essid=[la3c-458f] conf=[hostapd-phy1.conf:03b36ee05c3b ]
6168.89   wdevs: phy1-ap0 
6170.90 E. observers' log lines during the run
Fri Jun 27 16:07:59 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:07:59 2025 user.notice batman-gate: wireless radio1 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio1 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio1 refused: changed
Fri Jun 27 16:09:43 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:09:47 2025 user.notice meshled: FAULT DARK wireless-refused
Fri Jun 27 16:09:52 2025 user.notice meshled: LOCKED DARK
Fri Jun 27 16:09:55 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:09:55 2025 user.notice batman-gate: wireless radio0 refused: changed
Fri Jun 27 16:09:55 2025 user.notice batman-gate: wireless radio1 refused: changed
6170.93 M1 end
DONE m1
6178.17 RESTORED sha=bb84272de23d340c orig=bb84272de23d340c seal=bb84272de23d340c gate r0=0 r1=0
6178.19   r0: up=true pending=false autostart=true rsf=false if=
6178.21   r1: up=false pending=false autostart=true rsf=false if=
6178.28   wdevs: phy1-ap0 
6178.29   verdict: valid converged=f82b7ad1 boot=f82b7ad1
```

### M2（AP：setup 在飛時 down ＋補救）
```
6208.53 M2 start, AP config sealed (SSID la3d-5f96); gate r0=0
6213.67 C1 (down at once, pending was true): netifd up=false pending=false autostart=false rsf=false if= | leftover AP=[phy1-ap0:down:flags=0x1002:ssid= ]
6214.76     remedy on phy1-ap0: link down rc=0 del rc=244
6215.86     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6221.00 C2 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=phy1-ap0 | leftover AP=[phy1-ap0:up:flags=0x1303:ssid=la3d-5f96 ]
6222.37     remedy on phy1-ap0: link down rc=0 del rc=244
6223.46     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6228.61 C3 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=phy1-ap0 | leftover AP=[phy1-ap0:up:flags=0x1303:ssid=la3d-5f96 ]
6229.83     remedy on phy1-ap0: link down rc=0 del rc=244
6230.92     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6236.06 C4 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=phy1-ap0 | leftover AP=[phy1-ap0:up:flags=0x1303:ssid=la3d-5f96 ]
6237.24     remedy on phy1-ap0: link down rc=0 del rc=244
6238.33     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6245.51 D1 (down after up=true, waited 1.01 s): netifd up=false pending=false autostart=false rsf=false if= | leftover AP=[phy1-ap0:down:flags=0x1002:ssid= ]
6246.60     remedy on phy1-ap0: link down rc=0 del rc=244
6247.69     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6254.85 D2 (down after up=true, waited 1.01 s): netifd up=false pending=false autostart=false rsf=false if= | leftover AP=[phy1-ap0:down:flags=0x1002:ssid= ]
6255.94     remedy on phy1-ap0: link down rc=0 del rc=244
6257.03     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6264.19 D3 (down after up=true, waited 1.01 s): netifd up=false pending=false autostart=false rsf=false if= | leftover AP=[phy1-ap0:down:flags=0x1002:ssid= ]
6265.28     remedy on phy1-ap0: link down rc=0 del rc=244
6266.37     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6273.53 D4 (down after up=true, waited 1.02 s): netifd up=false pending=false autostart=false rsf=false if= | leftover AP=[phy1-ap0:down:flags=0x1002:ssid= ]
6274.61     remedy on phy1-ap0: link down rc=0 del rc=244
6275.71     after remedy: leftover=[phy1-ap0:down:flags=0x1002:ssid= ] hostapd bss: 
6275.79 M2 end wdevs: phy1-ap0 
DONE m2
6280.90 RESTORED sha=bb84272de23d340c orig=bb84272de23d340c seal=bb84272de23d340c gate r0=0 r1=0
6280.91   r0: up=true pending=false autostart=true rsf=false if=
6280.93   r1: up=false pending=false autostart=true rsf=false if=
6281.00   wdevs: phy1-ap0 
6281.01   verdict: valid converged=f82b7ad1 boot=f82b7ad1
```

### M3（mesh：開啟、換金鑰兩次、setup 在飛時 down ＋補救）
```
6302.28 M3 start r1: up=false pending=false autostart=true rsf=false if= wdevs: phy1-ap0 
6302.28 A. enable the mesh (mesh id la3m-c4fa), reseal, wifi up radio1
6302.30   commit rc=0 sha=08ac77b061b1cb45
6304.39   up after 2.02 s ; r1: up=true pending=false autostart=true rsf=false if=wlh0 ; netdev=wlh0 operstate=up flags=0x1003 type=mesh_point ssid_or_mesh= pids=20480 peers=0 ; conf=[wpa_supplicant-wlh0.conf:dfcb16801010 ]
6304.41   r0 untouched: up=true pending=false autostart=true rsf=false if=
6304.44   observers: joinwatch.state=[NOT_JOINED 6300 mesh key NONE] jw_gate_r0=0 r1=0
6308.44 B. change the key in place; before reseal:
6308.46   commit rc=0 sha=6aed3e3e556cc3e4
6308.50   gate r1=1 still on air: netdev=wlh0 operstate=up flags=0x1003 type=mesh_point ssid_or_mesh= pids=21203 peers=0
6308.54   observers: joinwatch.state=[NOT_JOINED 6300 mesh key NONE] jw_gate_r0=1 r1=1
6308.54    variant X: reseal + wifi up radio1
6310.71   up after 2.03 s ; r1: up=true pending=false autostart=true rsf=false if=wlh0 ; netdev=wlh0 operstate=up flags=0x1003 type=mesh_point ssid_or_mesh= pids=22228 peers=0 ; conf=[wpa_supplicant-wlh0.conf:a89d2f6da593 ]
6314.71 C. change the key again; variant Y: reseal + wifi reload
6314.73   commit rc=0 sha=96663cfb70f6e474
6316.82   settled after 1.01 s ; r1: up=true pending=false autostart=true rsf=false if=wlh0 ; netdev=wlh0 operstate=up flags=0x1003 type=mesh_point ssid_or_mesh= pids=23125 peers=0 ; conf=[wpa_supplicant-wlh0.conf:504bd412a729 ]
6319.83 D. remedy after a down while setup is in flight (4x) and after settled (4x)
6324.96 C1 (down at once, pending was true): netifd up=false pending=false autostart=false rsf=false if= | leftover mesh=[]
6331.11 C2 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=wlh0 | leftover mesh=[wlh0:up:flags=0x1003 ]
6332.34     remedy on wlh0: link down rc=0 del rc=0
6333.44     after remedy: leftover=[] s1g pids=[]
6339.58 C3 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=wlh0 | leftover mesh=[wlh0:up:flags=0x1003 ]
6340.79     remedy on wlh0: link down rc=0 del rc=0
6341.88     after remedy: leftover=[] s1g pids=[]
6348.02 C4 (down at once, pending was true): netifd up=false pending=true autostart=false rsf=false if=wlh0 | leftover mesh=[wlh0:up:flags=0x1003 ]
6349.28     remedy on wlh0: link down rc=0 del rc=0
6350.37     after remedy: leftover=[] s1g pids=[]
6358.52 D1 (down after up, waited 1.01 s): netifd up=false pending=false autostart=false rsf=false if= | leftover mesh=[]
6366.68 D2 (down after up, waited 1.01 s): netifd up=false pending=false autostart=false rsf=false if= | leftover mesh=[]
6374.84 D3 (down after up, waited 1.02 s): netifd up=false pending=false autostart=false rsf=false if= | leftover mesh=[]
6383.02 D4 (down after up, waited 1.02 s): netifd up=false pending=false autostart=false rsf=false if= | leftover mesh=[]
6384.03 E. observers
Fri Jun 27 16:12:24 2025 user.notice batman-gate: wireless radio1 refused: changed
Fri Jun 27 16:12:39 2025 user.notice meshled: FAULT DARK no-wlh0
Fri Jun 27 16:12:44 2025 user.notice meshled: OK ALONE
Fri Jun 27 16:12:49 2025 user.notice meshled: FAULT DARK no-wlh0
Fri Jun 27 16:12:55 2025 user.notice meshled: OK ALONE
Fri Jun 27 16:13:05 2025 user.notice meshled: OK RF_DEAD
Fri Jun 27 16:13:15 2025 user.notice meshled: FAULT DARK no-wlh0
Fri Jun 27 16:13:25 2025 user.notice meshled: OK ALONE
Fri Jun 27 16:13:29 2025 daemon.notice mesh11sd[4030]: mesh11sd v1.2.0 has started: mesh status mode 0
Fri Jun 27 16:13:31 2025 user.notice meshled: FAULT DARK no-wlh0
6384.15 M3 end wdevs: phy1-ap0 
DONE m3
6389.26 RESTORED sha=bb84272de23d340c orig=bb84272de23d340c seal=bb84272de23d340c gate r0=0 r1=0
6389.27   r0: up=true pending=false autostart=true rsf=false if=
6389.29   r1: up=false pending=false autostart=false rsf=false if=
6389.37   wdevs: phy1-ap0 
6389.37   verdict: valid converged=f82b7ad1 boot=f82b7ad1
```

---

# 第四批（2026-12-11，同一台 `BCM2711-6c89`，擁有者核准；設計 v2 第二輪審查之後補量）

條件同第三批（同一次開機 `f82b7ad1`，沒有重開）。5 GHz AP 發射約 30 秒（uptime 12887–12914 s）。腳本 `la3/m4.sh m5.sh m6.sh`，M4／M6 在同一個還原包裝（`run.sh`）下跑。
**還原（✅）**：`cmp` 無線檔與封印都與備份逐位元組相同（sha `bb84272de23d340c…`）、verdict valid、`converged` 同一個 boot id、`/tmp/.uci` 回到 root 0700 且只有 0 bytes 的檔、
`/etc/config/system` 的 sha 前後相同（`d82cd0133c578fd3`）、探針行程 0、`/root/la3` 已刪。

| # | 事實 | 證據 |
|---|---|---|
| Q10 | **AP 只改金鑰（SSID 不變）：產生的 `hostapd-phy1.conf` 雜湊每次都變**，`wifi reload` 與 `wifi up radio0` 都是；hostapd 行程不換。`wifi up` 那次有完整的重新 setup（netifd「radio0 is now up」、hostapd `HT_SCAN->ENABLED`、`AP-ENABLED`）；`wifi reload` 那次看到 AP 介面重新加入橋接（`br-ahwlan: port 3(phy1-ap0) entered … forwarding state`） | M4 B、C |
| Q11 | **負對照：沒有任何選項改變時**，`uci commit` 不重寫檔（inode 不變）、設定檔雜湊不變 | M4 D |
| Q12 | **libuci 會讀不屬於 root 的 save dir**：把 `/tmp/.uci` 與裡面的 delta 改成 uid 65534、目錄 755 或 777，`uci changes`／`uci get` 照樣讀到那筆暫存；把 delta 檔刪掉就讀不到 | M5 B、C、D |
| Q13 | **`uci commit` 是寫暫存檔再換名**（每次 commit 無線檔的 inode 都換）；**暫存檔 `/etc/config/.wireless.uci-XXXXXX` 與換名後的檔都是 0600，呼叫者 umask 022 時也是** | M6：6 次 commit，輪詢抓到 4 個暫存檔，全是 `-rw-------` |

**對設計的意思**：Q10 → 「設定檔雜湊改變」可以當作那支電台 setup 重跑過的證據（v3 §5.4 第 4 點）。Q12 → 審查 B 的 MAJOR-1 的前提成立：非 root 建的 save dir 會被 root 的 uci 讀進去，所以 helper 必須先確保這個目錄是 root 的。
Q13 → A19 成立（先前的量測都在 umask 077 下，分不出來；這次用 022）。

**沒量到的**：用舊密碼連著的手機有沒有被踢掉（沒有動手機）；`wifi reload` 那次 hostapd 自己的 log 行被其他訊息擠出視窗，只有橋接埠的證據；每項 n=1–6。
先前看到的 `/tmp/.uci/firewall`（0 bytes，root 0644）在這一批開始時已不在，原因沒查。

## 原始輸出

### M5（save dir 的擁有者）
```
12877.18 M5 start: drwx------    2 root     root            files=[mesh11sd:0 wireless:0 ] system sha=d82cd0133c578fd3
12877.18 A. baseline: root stages one option in config system (never committed)
12877.19   rc=0 staged bytes=30 ; uci changes system: [system.cfg01e48a.la5probe='1' ] ; get: [1]
12877.19 B. the save dir and the delta now belong to uid 65534, dir mode 755
12877.20   drwxr-xr-x    2 nobody   nogroup         ; uci changes system: [system.cfg01e48a.la5probe='1' ] ; get: [1] rc=0
12877.20 C. dir mode 777 as well
12877.21   drwxrwxrwx    2 nobody   nogroup         ; get: [1] rc=0
12877.21 D. negative control: the delta file removed -> the option is gone
12877.21   get: [] rc=0
12877.23 RESTORED: drwx------    2 root     root            files=[mesh11sd:0 wireless:0 ] system sha=d82cd0133c578fd3 (was d82cd0133c578fd3) changes=[0]
```

### M4（AP 只改金鑰；節錄，其餘是 dropbear／openmanetd 的無關訊息）
```
12887.43 M4 start sha=bb84272de23d340c inode=161 mode=-rw------- r0: up=true pending=false autostart=true rsf=false if=
12887.46   commit rc=0 inode before=161 after=173 mode=-rw------- staged=0
12888.50   up after 1.02 s
12891.54   r0: up=true pending=false autostart=true rsf=false if=phy1-ap0 essid=[la4-aa8b] conf=[hostapd-phy1.conf:1f69161e8884 wpa_supplicant-wlh0.conf:504bd412a729 ] hostapd pid=2277,2221
12891.56 B. change ONLY the key; variant Y = reseal + wifi reload
12891.58   commit rc=0 inode before=173 after=174 mode=-rw-------
12899.70   r0: up=true pending=false autostart=true rsf=false if=phy1-ap0 essid=[la4-aa8b]
12899.70   conf before=[hostapd-phy1.conf:1f69161e8884 …]
12899.71   conf after =[hostapd-phy1.conf:e8c3b8963c1a …]
12899.72   hostapd pid before=2277,2221 after=2277,2221
            kernel: br-ahwlan: port 3(phy1-ap0) entered blocking state / disabled state / … / forwarding state
12899.77 C. change ONLY the key again; variant X = reseal + wifi up radio0
12899.79   commit rc=0 inode before=174 after=175 mode=-rw-------
12907.89   conf before=[hostapd-phy1.conf:e8c3b8963c1a …] after=[hostapd-phy1.conf:4e4f3bfceba1 …]
12907.90   hostapd pid before=2277,2221 after=2277,2221
            netifd: Wireless device 'radio0' is now up ; hostapd: phy1-ap0: interface state HT_SCAN->ENABLED ; AP-ENABLED
12907.95 D. negative control: commit with NO change of any option (touch nothing), reseal, wifi reload
12913.99   inode before=175 after=175 conf before=[hostapd-phy1.conf:4e4f3bfceba1 …] after=[hostapd-phy1.conf:4e4f3bfceba1 …] hostapd pid=2277,2221
12921.61 RESTORED sha=bb84272de23d340c orig=bb84272de23d340c seal=bb84272de23d340c gate r0=0 r1=0
12921.72   verdict: valid converged=f82b7ad1 boot=f82b7ad1
```

### M6（commit 當中的檔案模式，umask 022）
```
12949.45 M6 start umask=0022 inode=176 -rw-------
12949.47   commit 0 rc=0 umask=0022 inode 176 -> 180 mode=-rw-------
12949.48   commit 1 rc=0 umask=0022 inode 180 -> 181 mode=-rw-------
12949.50   commit 2 rc=0 umask=0022 inode 181 -> 182 mode=-rw-------
12949.51   commit 3 rc=0 umask=0022 inode 182 -> 183 mode=-rw-------
12949.53   commit 4 rc=0 umask=0022 inode 183 -> 184 mode=-rw-------
12949.55   commit 5 rc=0 umask=0022 inode 184 -> 185 mode=-rw-------
12961.86 names and modes seen in /etc/config while committing (count mode name):
      1 -rw------- .wireless.uci-PdKblm
      1 -rw------- .wireless.uci-bJblNo
      1 -rw------- .wireless.uci-mMhLAp
      1 -rw------- .wireless.uci-oElpln
   4000 -rw------- wireless
12966.96 RESTORED sha=bb84272de23d340c orig=bb84272de23d340c seal=bb84272de23d340c gate r0=0 r1=0
12967.08   verdict: valid converged=f82b7ad1 boot=f82b7ad1
```

---

# 負對照（現行映像 `2.0.2-wsl.10+b81fa45`，寫任何產品碼之前；對應 `255-radio-owner-trace.md`）

## NT-k／B2：S11 之後手動 `batman-provhelper --converge`（2026-12-11，6c89，擁有者核准重開）

**今天的行為（＝負對照；設計 v3 §5.3 要它變成「拒絕、什麼都不寫」）**：整個開機交易再跑一次，成為第二個判定寫入者。在服務中的晶片節點上，子行程開不了晶片（常駐行程握著），
判定從 `valid` 被寫成 `f5 identity-lost`、root 欄被上鎖、`RUNDIR/r` 被刪掉，`converged` 仍在（所以讀者照新判定行動：`rpcd` 被拒）。重開後恢復（S11 重新讀晶片）。

```
BEFORE:   boot=f82b7ad1 up=16455 verdict=[valid] converged=[f82b7ad1] seal=[bb84272de23d] wsha=[bb84272de23d] rootfield=[set] akeys=1 rgen=[40]
RUN: batman-provhelper --converge   rc=0 took=9.8 s
AFTER:    boot=f82b7ad1 up=16465 verdict=[f5 identity-lost] converged=[f82b7ad1] seal=[bb84272de23d] wsha=[bb84272de23d] rootfield=[LOCKED] akeys=1 rgen=[]
converge.log: drift: carried keys for f5 rewritten: uci [] files [etc/shadow]
              converge: verdict f5 identity-lost
AFTER 20 s: 同上；gate dropbear rc=0（bench rom）、gate rpcd rc=1
還原：batman-slot reboot committed → 48 s 後回來：boot=98976ceb up=34 verdict=[valid] converged=[98976ceb] rgen=[40] rootfield=[set]，位址不變
```

無線檔與封印沒有變（已認領、非成員、沒有 AP：上鎖計畫對 uci 沒有東西要寫）。這一次也順帶量到：這台節點從下重開指令到 ssh 讀得到、判定 valid，是 48 s（n=1）。

## A1：今天每個「開／改」都重開（2026-12-11，6c89，手機 S20 上的 App 經 adb 操作）

條件：節點映像 `2.0.2-wsl.10+b81fa45`；App 是分支 `feat/174-rtc` 的 dev 建置（#174 的 session 當天裝的；它對沒有時鐘功能的節點不多送東西，這一點靠它的單元測試，沒有另外驗）。
做法：在 App 按下按鈕的同時，從 PC 每幾秒用 ssh 讀節點的 boot id／判定，並讀 App 畫面上的文字。t＝按下之後的秒數；ssh 輪詢的解析度約 3–6 s。每項 n=1。

| 操作（`last_op.kind`） | 節點 | App 畫面 |
|---|---|---|
| 改手機 Wi-Fi 名稱＋密碼（settings） | boot id `98976ceb`→`6964ea87`；t≈8.5 s 起 ssh 連不上；**t≈42 s** 回來：valid、`r/gen` 40→41、AP 以新名稱在空中 | t≈3 s：「已送出。節點會自己重新開機來套用；開機後手機請用新的名稱…和密碼連線。」之後**畫面沒有再變**：「目前的名稱」那一列一直是舊的名稱（看到 t≈150 s） |
| 恢復出廠設定（reset；不是開／改，順帶記錄） | boot id `6964ea87`→`663bb416`；**t≈42 s** 回來：f1、`r/` 不在、AP 不在 | t≈3 s：「正在確認節點已經恢復出廠…（最多約 150 秒…）」；**t≈60 s**：「這台節點已恢復出廠，不再屬於這支手機。」 |
| 認領（claim） | boot id `663bb416`→`5e2d6157`；t≈11 s 起連不上；**t≈45 s** 回來：valid、`r/gen`＝43、AP 不在（認領不寫 AP） | t≈8.6 s：取名頁「已加入這支手機：後四碼 5B63／節點正在重開，約 150 秒後回來…」。**節點回來之後（按下後兩分多鐘）這一句還在**，倒數的 150 秒沒有跟著實情更新 |

```
== NC-ap  02:54:23Z
pre  node: boot=98976ceb up=489 verdict=[valid] conv=y rgen=[40] r0=true ap=[] r1=false
t=0.2 node: boot=98976ceb verdict=[valid] conv=y rgen=[40] r0=true ap=[] r1=false
t=8.5 node: UNREACHABLE
t=42.0 node: boot=6964ea87 verdict=[valid] conv=y rgen=[41] r0=true ap=[nc1-712c] r1=false
== NC-reset  02:58:11Z
pre  node: boot=6964ea87 up=205 verdict=[valid] conv=y rgen=[41] r0=true ap=[nc1-712c] r1=false
t=8.5 node: UNREACHABLE
t=42.1 node: boot=663bb416 verdict=[f1] conv=y rgen=[] r0=true ap=[] r1=false
t=59.7 app : …這台節點已恢復出廠，不再屬於這支手機。…
== NC-claim (2nd try)  03:05:41Z
pre  node: boot=663bb416 up=427 verdict=[f1] conv=y rgen=[] r0=true ap=[] r1=false
t=8.6 app : 幫節點取名｜正常／已加入這支手機：後四碼 5B63／節點正在重開，約 150 秒後回來，之後會自己重新連上。
t=11.4 node: UNREACHABLE
t=44.9 node: boot=5e2d6157 verdict=[valid] conv=y rgen=[43] r0=true ap=[] r1=false
節點 log：sl3: claim generation 43 reported ok
```

**❓ 沒有歸因的一次失敗**：第一次按「認領」時（03:03:08Z，節點開機後 274 s、判定 f1、廣播已註冊），App 顯示「60 秒內沒找到編號後四碼 …5B63 的未認領節點…附近有已認領的節點」，節點端那段時間沒有任何連線紀錄。
兩分半鐘後原樣再按一次就成功。試過的：看節點的 provd／helper log（廣播在、沒有連線）。沒有翻轉測試，不能說是手機、App 還是節點的原因；「附近有已認領的節點」指的可能是同一支手機認領的 47ee。

**沒做到的負對照**：
- 改國碼：App 的國家頁只有一個選項（美國 US，就是目前的值），沒有辦法從 App 送出「改」；要用持有主人金鑰的工具才驅動得了。
- 結束靜默：App 沒有入口（P23）。
- 入網、換 mesh 金鑰：要第二台節點（或至少一個網路）；沒做。這兩個今天會重開是從程式讀的（`node/sl3verbs.go` 的 `reboot`、`node/sl3net.go` 的 `rebootAfter`），不是量的。

**節點現在的狀態**（與今天開始時相同）：由這支手機認領、valid、非成員、沒有 AP；`r/gen`＝43；今天重開了四次（NT-k 之後一次、改 AP、恢復出廠、認領）。

## 第一次真機：認領不重開（T1-claim，晶片節點，2026-12-11）

節點：6c89（晶片映像 `2.0.2-wsl.10`，bench rom）。helper 換成分支 `feat/255-apply-node` 的 arm64 建置（`-tags prov_se -trimpath -ldflags "-s -w"`，sha256 `c1efb516c4ac393e…`），bind-mount 蓋在 `/usr/bin/batman-provhelper` 上、重啟服務；provd 沒換（認領的回覆由 provd 整包轉送）。手機：S20，App 是 #174 分支（`feat/174-rtc`，`d27903cb` 那一版）的 dev build，不是 main 的；**還不認得回覆鍵 8**。節點是「新 helper＋舊 provd／舊腳本」的混合狀態，所以節點頁出現過一次「校正時間沒有成功：節點拒絕了」——#174 那邊的判讀是舊 provd 不認得 `time/set`（推論，沒有抓 helper 紀錄），與本測試無關。每一輪都先從 App 對節點做恢復出廠（節點重開、回到 f1），再換一次 helper。時間以主機時鐘與節點 uptime 為準（節點時鐘慢約 6.5 小時）。n＝1。

### 成功路徑

| 量到的 | 結果 |
|---|---|
| 開機代號 | 認領前後都是 `228267b7`；之後 400 s 內沒有重開（提交在 uptime≈318 s，看到 uptime 715 s） |
| 判定 | 按下後 ≤9 s 由 `f1` 變 `valid`；`converged`、封印都在；`r/gen` 46 |
| 節點可達 | 全程 ssh 可達（每 2–3 s 一次，沒有一次失敗） |
| 受閘服務 | `rpcd` 由拒絕（rc 1）變成在跑（rc 0）；`dropbear`、`openmanetd`、`dockerd` 在跑；`uhttpd`、`ttyd`、`dpp-handler` 被停（閘門在 valid 就是拒絕它們） |
| 新的主機金鑰 | 節點對外提供的 ed25519 指紋＝認領時產生的那一把 |

helper 的紀錄（節點時鐘）：

```
00:28:52 claim committed to R generation 46; applying it in this boot (starts in 3s)
00:28:55 drift: carried keys for valid rewritten: uci [] files [etc/dropbear/dropbear_ed25519_host_key etc/dropbear/dropbear_rsa_host_key etc/shadow]
00:28:55 carried keys for valid applied: wireless from-r; continuity kept for commit []
00:28:56 apply: radio step: reload false, enabled [radio0], AP false, mesh false
00:28:56 apply claim: published without a reboot
00:28:56 apply: start dropbear / stop uhttpd / start rpcd / stop ttyd / stop dpp-handler / start openmanetd
00:28:57 apply: start dockerd
00:28:57 apply claim: reported ok
```

提交到公布 4 s（其中 3 s 是固定的起跑延遲），到回報 5 s。

**與開機套用的結果相同**：之後主動重開一次（新代號 `b341fc25`，原廠 helper）。重開前後 `/etc/config/wireless`、`/etc/shadow`、`authorized_keys`、ed25519 主機金鑰、`/etc/config/dropbear` 五個檔的 sha256 完全相同，那次開機的 `converge.log` 只有 `carried keys for valid applied` 與 `verdict valid`，**沒有任何 `drift: … rewritten`**——開機流程認為沒有東西要改。

**App 看到的**（現行 App，還沒做 §10b）：取名頁仍寫「節點正在重開，約 150 秒後回來」，那是錯的（節點沒有重開）；按儲存、完成後首頁正常讀到節點。這是 App 那一塊要改的，不是節點的問題。

### 負對照：uci 有未提交的暫存 → 退回重開（H2）

同樣的步驟，認領前在節點上放一筆未提交的暫存（`uci set system.@system[0].nc255=1`，暫存目錄裡出現 27 位元組的 `system`）。結果：節點在按下後約 10 s 斷線、約 90 s 回來，新代號 `dfbfcca3`、`valid`。上一開機存下來的紀錄：

```
apply: not at runtime (staged uci changes [system]): this change reboots
claim committed to R generation 49; rebooting in 5s
```

重開後暫存目錄只剩 0 位元組的 `firewall`、`uci changes` 是空的；那次開機的 `converge.log` 有 `drift: … files [主機金鑰兩把、etc/shadow]`——也就是這一輪是由開機流程套用的，與今天的行為相同。

### 第二次（安全審查修正之後的執行檔）

獨立的安全審查（1 個 MAJOR、8 個 MINOR，全部已修或列入清單，見 PR）之後重建的 helper（sha256 `79a81b4eecfebb7e…`：關閉電台改由核心這一側列舉、雜湊讀不到不算「變了」、起服務與判斷的指令都帶期限、firstload 改成同步、每次套用自己的狀態），同樣的步驟再跑一次，n＝1：

```
01:18:00 claim committed to R generation 52; applying it in this boot (starts in 3s)
01:18:03 apply: radio step: reload false, enabled [radio0], AP false, mesh false
01:18:03 apply claim: published without a reboot
01:18:04 apply: start dropbear / stop uhttpd / start rpcd / stop ttyd / stop dpp-handler / start openmanetd / start dockerd
01:18:04 apply: firstload boot (<nil>)
01:18:05 apply claim: reported ok
```

開機代號 `392a313c` 前後不變；按下後約 10 s `f1`→`valid`；提交（uptime≈162 s）之後 398 s（uptime 560 s）仍是同一次開機。測完停 helper、卸掉掛載、再啟動（直接卸載會因為執行中的程式而失敗）：執行中的 helper 與 `/rom` 的同一個雜湊（`65be1bb632091bc8…`），節點仍是同一次開機、`valid`。

### 還沒量的

失敗類 F1／F2 的真機注入（要測試縫）、套用中拔電、套用中 helper 被殺（§5.5）、有 AP／mesh 的電台步驟（認領時 E 只有一支沒有介面的電台）、非 bench rom、檔案映像（47ee）、App 端（§10b）。成功路徑只跑了一次。

## 第二次真機：改手機 Wi-Fi（AP）不重開（T1-ap，晶片節點，2026-12-11）

節點：6c89，helper 換成 main `698bd13e` 的 arm64 建置（sha256 `5ef49f6a0f0eeca3…`），provd 與腳本是映像自己的（所以回覆的鍵 8 被舊 provd 濾掉，App 看不到；節點端的行為不受影響）。從 App 的「手機 Wi-Fi」頁送出，名稱是測試用的 `t255-apN`，密碼每次隨機產生、沒有顯示也沒有記錄。起點：已認領、`valid`、沒有 AP（`radio0` 啟用但沒有介面）、沒有 `hostapd-phy1.conf`。每個情況 n＝1。

| # | 情況 | uci 改到的鍵 | 結果 | 提交→公布 |
|---|---|---|---|---|
| 1 | 第一次設 AP（名稱＋密碼） | `ssid`、`key`、`disabled` | 開機代號不變；`phy1-ap0` 以新名稱上線；`reported ok` | 8 s（電台步驟 4 s） |
| 2 | 只換密碼（名稱不變） | `key` | 開機代號不變；產生的 `hostapd-phy1.conf` 雜湊 `1745a393`→`464b55ab`；`reported ok` | 6 s |
| 3 | 換名稱＋密碼 | `ssid`、`key` | 開機代號不變；AP 改以新名稱上線；雜湊再變；`reported ok` | 6 s |
| 4 | 先在節點上 `wifi down radio0`（`up=false`、`autostart=false`），再換名稱＋密碼 | `ssid`、`key` | 開機代號不變；套用把電台叫起來（之後 `up=true`、`autostart=true`），AP 以新名稱上線；`reported ok` | 8 s（電台步驟 5 s） |
| 5 | **負對照**：把 `/usr/sbin/wpad`（hostapd 的本體）用 bind-mount 換成 `/bin/false` 並殺掉 hostapd，再換名稱＋密碼 | `ssid`、`key` | 視窗開著約 36 s 始終沒有公布 → `runtime apply: f2: radio: radio0: pending (after 30s)` → `apply settings: f2: rebooting` → 重開（新代號）→ 開機流程套用：AP 以新名稱上線、`valid`、`sl3: settings generation 63 reported ok` | 不公布；送出到節點回來約 120 s |

視窗（`converged` 不在）的長度：情況 1–4 每次都在 8 s 以內（每 2–3 s 取樣一次看到的）。四次成功之後節點都還是同一次開機 `392a313c`（從換 helper 到情況 5 的重開，uptime 3177→3626 s）。

情況 1 的 helper 紀錄（節點時鐘）：

```
02:09:32 settings committed to R generation 55; applying it in this boot (starts in 3s)
02:09:36 drift: carried keys for valid rewritten: uci [wireless.@wifi-iface[0].ssid wireless.@wifi-iface[0].key wireless.@wifi-iface[0].disabled] files []
02:09:36 apply: radio step: reload true, enabled [radio0], AP true, mesh false
02:09:40 apply settings: published without a reboot
02:09:41 apply settings: reported ok
```

**這次確認了先前標為推測的兩件事**：(1) 5 GHz 那支電台產生的設定檔就是 `/var/run/hostapd-phy1.conf`，只換金鑰時它的雜湊會變（設計的假設 A21「只改金鑰、不改 SSID」）；(2) `wifi down` 過的電台，逐支 `wifi up` 叫得起來，`autostart` 也回來（設計 §5.4 第 3 點）。

**App 看到的**（#174 分支的舊 dev build）：送出後顯示「已更新；目前的名稱要重新讀取才看得到。」，「目前的名稱」那一列一直是更早一次測試留下的舊名稱（節點恢復出廠又重新認領之後也還在）——畫面不是節點的實情，屬於 App 那一塊（§10b）。另外 App 要求名稱與密碼一起填才送得出去，所以「只改名稱」這個情況不存在。

測完：恢復出廠（清掉測試用的 AP）→ 用映像自己的 helper 重新認領（照舊重開）。節點最後是已認領、`valid`、沒有 AP、映像自己的 helper、沒有殘留的掛載。

### 還沒量的

有手機連在 AP 上時換密碼（舊連線被踢、新密碼連得上）、改國碼（App 只給 US）、mesh 那支電台（入網、換金鑰，要兩台）、結束靜默、F1 的注入、套用中斷電或 helper 被殺、檔案映像、非 bench rom。


## T2：每個失敗類注入一次（2026-12-14，47ee 檔案節點，完整映像 `2.0.2-wsl.20`，手機 S20 上的 App 經 adb 操作）

每次都用 App 的「換一個位址」觸發一次就地套用；注入用 root，不改產品程式。工具在維護者的本機筆記（`fi255.sh`：在節點上追 log、對到那一行就在節點本機動手；節點的 log 先寫到 overlay 上的檔案，重開回來讀完刪掉）。

| 類 | 注入（對準的 log 行） | 節點的紀錄 | 重開後 |
|---|---|---|---|
| F0 | `applying it in this boot`：`uci set system.@system[0].fi255=…`（不 commit） | `runtime apply: f0: before the keys: staged uci changes [system]` → `apply settings: f0: rebooting` | 新的開機、`valid`，S11 寫入 R 的新位址（`drift: … rewritten: uci [network.ahwlan.ipaddr dhcp.ahwlan.start]`），`settings generation 214 reported ok` |
| F1 | 同一行：SIGTERM `batman-provhelper --stage1` 子行程 | `stage 1 failed: signal: terminated` → `runtime apply: f1: stage 1: verdict f5 internal` → `rebooting` | `valid`、root 沒有被鎖、`218 reported ok` |
| F2 | `apply: radio step`：同一個暫存 | `runtime apply: f2: before publishing: (e) staged uci changes [system]` → `rebooting` | `valid`、`224 reported ok`（S11 沒有 drift：位址在 A6／A8 已寫好，§5.2 的 F2 列） |
| helper 被停 | `applying it in this boot`：SIGTERM helper | procd 約 5 s 後重啟 → `rwrite: this boot committed a change that has not rebooted yet: rebooting again` | `valid`、`226 reported ok` |
| 對照 | 不注入（第一次 F1 沒打中：比對寫錯，停到的是自己的 shell） | `apply settings: published without a reboot` | 同一次開機、`reported ok` |

每次重開都清掉了暫存（tmpfs）；套用中斷電在 2026-12-14 做過兩次（#463 追溯表 L5）。

**App 的畫面（真機發現，修在 #255 的同一個 PR）**：修之前，四種失敗都讓換位址頁說「換位址的結果不明（沒有收到節點的回覆）」，節點頁與首頁仍是「正常」，沒有倒數，恢復出廠／移除也沒關——其實回覆收到了（頁面已顯示「節點正在換位址…」）。修之後（F0，2026-12-14 03:50）：換位址頁「節點重新開機後會換到 10.41.51.154」；「更多」裡換位址／恢復出廠／移除都關著（「等節點套用完變更」）；節點頁「重開中，約 137 秒後回來」、首頁那一列「重開中，約 131 秒後回來」；節點回來後讀到新狀態，倒數結束、位址顯示新的、三項重新打開。

**`last_op` 的時序**：pending 與這一代同一次提交，提交完才產生回覆（`rwrite.go:239-269`）。真機上（03:50:19 提交、03:50:22 F0、約 03:50:35 重開）App 在回覆之後每 2 秒讀一次，沒有一次讀到舊的結果（讀到的話 App 會提早結束，顯示「還沒看到新位址」），與原始碼一致；n=1，是從畫面推得的，沒有直接看每一次讀取的內容。

### 還沒量的

- F1 之後到重開前那約 12 秒，存取檔是否真的上鎖（只看到沒有「上鎖失敗」的紀錄）。
- 晶片節點（6c89）沒有注入。
- 「套用中」的 `time/set` 忙碌（換位址頁在套用時鎖住整個畫面，同一支手機送不進去）；App 對 code 7 的靜默重送用 `time.lock` 造成的 code 7 在 6c89 驗過。

## E2／E4、T2、位址重複與 code 21 的真機（2026-12-14，6c89 晶片節點與 47ee，手機 S20 上的 App 經 adb 操作）

**E2（換主機金鑰）**：6c89 離網 → 恢復出廠（82 s，f1）→ 同一次開機認領：`carried keys … files [etc/dropbear/dropbear_ed25519_host…`、`apply claim: published without a reboot`、`apply: start dropbear`、`reported ok`。PC 的 `ssh-keyscan` 指紋換成新的一把，ssh 照常。dropbear 的監聽行程**沒有重啟**（同一個 PID，`start` 對已在跑的服務不重起）：這版 dropbear 每條連線讀一次金鑰檔，新金鑰立刻生效。

**T2（執行中重設電台）**：App「加入網路」（就地套用）後立刻「離開網路」×3，同一次開機；節點每秒取樣：提交後約 5 s 有 mesh 介面與 batman 介面、約 9 s 有鄰居，離網後 1–2 s 內 mesh 介面消失；三次 `reported ok`。（v1.6 的單元 `prov-leave-after-join-254` 會把 1.5 版映像寫進 B 槽、走 `halow-setkey`，在 #255 映像上不適用，沒有跑。）

**E4（熱點運作中套用）**：47ee 熱點上連著手機（BSSID 是 47ee 的 AP），47ee 離網再就地入網：hostapd 行程不變、熱點連著的一台一直在、手機全程連著（BSSID、IP 不變，COMPLETED）。這次的電台步驟是 `reload false`：入網只動 mesh 電台。**沒量到**：radio0（熱點）本身在執行中重設時正好有手機連著——只有改熱點名稱／密碼或國碼會這樣，要改擁有者設的熱點密碼，沒做。

**位址重複的顯示**：6c89 上用一支會自己還原的腳本把 47ee 的位址暫時放在 br-ahwlan 的第一個（120 s，原本的位址留作第二個）。App：6c89 的節點頁「位址 10.41.60.115 / 這台的位址和『節點 A1E1』重複 — 到「更多」按「換一個位址」」，47ee 的節點頁「…和『節點 5B63』重複…」；還原後兩頁讀到新狀態時這一行消失。全隊狀態頁真機沒看到：兩台的讀取都沒有帶回可顯示的全隊資料，首頁沒有那個入口（畫面測試有）。

**code 21 → reason 29**：6c89 恢復出廠後，暫存（不 commit）`wireless.@wifi-iface[1].mode=sta`，讓認領讀不到 HaLow 的 mesh 介面：節點 `verb claim.verify refused: code 21 (ckeys: no mesh interface on a HaLow radio)`。新的 helper＋新的 provd：App「有問題 / 沒有新增節點 …5B63 / 認領沒有完成：這台節點的 HaLow 無線電沒有啟動，再試也不會好 — 請找維修人員」，下面沒有「再試一次」的提示。只換 helper、provd 還是映像裡的舊版時：App 照舊顯示「節點還沒準備好，約一分鐘後再試」（新 App 配舊 provd 的相容路徑）。之後撤銷暫存、真的認領、再入網；helper 與 provd 換回映像裡的版本。

## 第 1 批（2026-12-14，47ee 檔案節點與 6c89 晶片節點，映像 `2.0.2-wsl.20`，手機 S20 上的 App 經 adb 操作）

工具：`probes/app255/fi255.sh`（多了 `f1r`：F1 之後每秒讀一次判定、root 欄的類別、`authorized_keys` 的行數與雜湊前 8 碼，不印雜湊與金鑰）、`dfault.sh`（只放在 `/tmp` 的 `batman-slot` 包裝：`reboot` 回 1、其他照轉；setsid 守衛到時卸掉包裝、用真的 `batman-slot` 重開）、`cutwatch.sh`（看到節點離開就讓 47ee 的插座斷電 N 秒，插座自己 `toggle_after` 復電）。插座 10.0.1.13 先用 CPU 負載再認一次：閒置 3.5 W、四核忙 5.0 W、停了回 3.1 W。

**F1 之後、重開之前的存取檔（47ee）**：

```
07:45:24 batman-provhelper: runtime apply: f1: stage 1: verdict f5 internal
07:45:24 batman-provhelper: apply settings: f1: rebooting (the next boot applies and reports it)
07:45:24 fi255: READ t=0 verdict=[valid] root=locked ak=1/5bda8113     （注入前：root=hash ak=1/5bda8113）
…（每秒一行，到 t=12 都一樣）
07:46:08 batconverge: drift: carried keys for valid rewritten: uci [network.ahwlan.ipaddr dhcp.ahwlan.start] files [etc/shadow]
07:46:21 batman-provhelper: sl3: settings generation 237 reported ok
```

✅ root 欄在失敗的同一秒就鎖上，到重開（13 秒後）都鎖著；下一次開機 S11 把它寫回。⚠️ `authorized_keys` 前後一樣（1 行），因為這台 bench rom 上 F5 允許的就是 lab 公鑰，這次分不出「鎖了」與「沒動」。RUNDIR 的判定檔在視窗內仍是 `valid`（f5 是 stage 1 的結論，沒有公布）。

**晶片節點的注入（6c89，F0）**：`runtime apply: f0: before the keys: staged uci changes [system]` 07:51:49 → 重開 → 07:51:55 `converge: verdict valid` → 07:52:07 `settings generation 133 reported ok`。App 換位址頁「節點重新開機後會換到 10.41.13.166」。✅

**雙重故障 S5′（47ee）**：包裝放好後 F0：

```
07:56:51 runtime apply: f0: before the keys: staged uci changes [system]
07:56:56 fi255: batman-slot reboot REFUSED by the test wrapper (reboot committed sl3 change)
07:56:56 rwrite: reboot: exit status 1; retrying in 10s
07:57:06 fi255: batman-slot reboot REFUSED by the test wrapper (reboot committed sl3 change)
07:57:06 rwrite: the scheduled reboot failed: last_op failed(reboot)
```

App：換位址頁、節點頁、首頁都是「請將節點斷電重開」（07:57:09 起）；節點同一次開機、判定 valid、`converged` 不在。✅ 守衛 08:03:08 卸掉包裝並重開，節點 08:03:52 回來（valid、`converged` 在）。

**真機發現（已修）**：回來之後 App 仍寫「請將節點斷電重開」，而且是新讀到的（讀取於 16:07:47）。原因在節點：`failed(reboot)` 寫進 R 之後，下一次開機的回報只認 `pending`（`rwrite/report.go` 的 `Awaiting`、`Report`），S11 已套用那一代卻沒有人把結果寫回，`last_op` 永遠是 `failed(reboot)`，App 的 `op_state`（`flow.rs:426`）就一直判成 S5′。修正：前一次開機寫的 `failed(reboot)` 跟 `pending` 一樣由下一次開機回報（`owed`）；寫的那一次開機不回報。單元 `TestFailedRebootIsReportedAtTheNextBoot`（修之前失敗：`the boot after failed(reboot) does not owe the report: false`）。真機：47ee 換上修好的 helper（`0f7c5d10…`），一啟動 `sl3: settings generation 239 reported ok`，App 重新整理後 A1E1 由「請將節點斷電重開」變「已連上隊伍網路」；之後換回映像的 helper（`abb8767c…`）。開 PR 前的獨立審查再找到一處：回報寫回之前（S89 最多判 120 秒），狀態鍵 10 仍是 `failed(reboot)`，剛斷電重開的節點會再叫人斷電；改成那段期間說 `pending`，`Facts` 也一併算成等回報（單元 `TestFailedRebootAsSeenAcrossTheReboot`；47ee 那次一判就 ok，真機沒有看到這段，⚠️ 只有單元）。

**「重開後還沒回來」（47ee）**：F0 退回重開時插座斷電。第一次斷 240 秒：倒數 134 → 2 秒，之後到節點回來前是「手機連不到這台節點」，沒有出現「重開後還沒回來」——這是 #556 的既定行為：倒數結束後，節點自己的套用上限（這次 333 秒）還沒到之前不叫人斷電（`reboot_window_test.dart`「still closed, not overdue」），所以那一列要等上限過了才出現；我的斷電太短。第二次斷 420 秒：08:23:47「手機連不到這台節點」→ 08:26:25「重開後還沒回來 / 節點就在旁邊仍然如此：請將節點斷電重開。」→ 08:29:28 節點回來「正常」（新位址 10.41.1.139，`settings generation 244 reported ok`）。✅ 兩次斷電後 p6 的備份雜湊不變（`95d8262c517250ba…`），容器 5 個都在。

**燈號能不能分計畫重開與故障（只查，實體燈號是 #256）**：不能。`meshled` 收到 TERM 一律 `restore`（紅燈 wink、綠燈熄，`meshled:306-310`），不管是 `batman-slot reboot`、恢復出廠、OTA 還是退回重開；開機後一律 lamp test → BOOTING 1 Hz → 依判定。唯一分得出的是「沒有 wink」＝斷電或當機。執行中套用本身不會讓燈變故障：6c89 的認領（06:46:51 → 06:46:55 published）與入網（06:47:48 → 06:47:54）期間 meshled 只記了 `LOCKED DARK` → `OK RF_DEAD` → `OK LINKED`（取樣 5 秒，套用 4–6 秒；取樣剛好落在視窗內會短暫是 2.5 Hz 故障，`sl2_led` 讀到 `wireless-verified` 與檔案雜湊不符）。要分得出就要在下重開之前留一個原因給 meshled，屬於 #256。

**上鎖（f5）時 BLE**：原始碼：provd 不在判定閘門的表上（`gate.sh:8`），廣播的條件是 health 與 helper 回 `info.state`（`provd/server.go:579-596`、`readyLocked` `:564-575`），都不看判定；所以檔案映像上 f5 時照樣廣播。晶片映像在 S-helper-idle（身分沒載入）時 helper 不服務 → 不廣播。⚠️ 只有原始碼：47ee 上找不到安全、會自己回到 valid 的長時間 f5（F1 的視窗只有 13 秒、而且判定檔沒有公布 f5）。

**E14（6c89 晶片）**：登入證明的路徑只用直通 nonce：`SignPurpose` → `SignDigest` = `NoncePassthrough`（模式 0x03）+ `SignExternal(槽 0)`（`se608/cmds.go:178-186`）。真機用 `provclient node prove`（helper 的 `sign.session`，唯讀）：間隔 1 秒 15 次全部 `RESULT prove step=verify code=0 backend=se … ok=1`，79–90 ms（含行程啟動、nonce、`info.cert`、簽章與驗章，所以是上限）。連續不間隔時每第 6 次約 1.08 秒：helper 每秒只收 5 條新連線，provclient 被關掉後等 1 秒再試（`provclient/main.go:473-482`）；翻轉測試（只加 1 秒間隔）→ 15 次都 ≤ 90 ms。✅ 一次證明 ≤ 200 ms。

**crit 退回的原因**：留不下來，依 D6 記成已知限制。`batman-autocommit` 的 `aclog` 只在 p6 掛著時寫（`:69-70`），而 crit 就是 p6 沒掛上（`95-batman-storage:609-613,759`）；`log`（syslog）與 `otalog_k`（kmsg）都在退回那次重開後消失（47ee `/sys/fs/pstore` 是空的）。看得到的是：如果 p6 在已提交的槽上也壞，下一次開機 halow-status 與紅燈照樣報 p6；如果只有試用那次壞，什麼都不留。

**N65 移除開啟者**：`provclient` 有 `owner-add`／`owner-remove`（`tests/tools/provclient/net.go:351-360`），但用它自己的金鑰簽，所以只能用在 provclient 自己認領的節點；手機的金鑰拿不出來、App 沒有加擁有者的畫面。要做就得把 6c89 恢復出廠、改由 provclient 認領、做完再恢復出廠讓手機重新認領與入網——這批沒有做，排到之後。

**`time.set: batclock [rebind]: rc 1`**（6c89，07:49:55，App 開節點頁時自動校時）再出現一次，校時本身成功；❓ 未歸因。
