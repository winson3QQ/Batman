# #255 電台單一管理 — prior art 重做與它指向的結構（2026-12-11）

停止規則要求：同一個機制第三輪還有 design BLOCKER 就停，寫共通點、**重做 prior art**、把結構帶回擁有者。
這個機制已被駁回五輪（SL-2 r5、r6；live-apply v1、v2；2026-12-08 `feat/255-claim-runtime-open` 的程式審查）。
擁有者 2026-12-11 選了結構 A＝電台單一管理。這份文件回答兩件事：
**成熟的系統怎麼做「只有一個程式管電台」**，以及**照我們映像的實況（`255-radio-owner-inventory.md`），該取哪一種**。

這不是設計文件。設計要先跑 `design-state-model`，再寫 `*-design-vN.md` 送審。

## 1. 五輪的共通點（兩份紀錄合起來）

- `255-live-apply-stop-rule.md`（被否決的那幾輪的分析；不在公開倉庫，保存在私有倉庫的 `design/255-rejected-rounds/`）：每一輪都有一條對「不是我們擁有的介面」（uci、netifd、procd、晶片鎖）的假設，用文字斷言，沒有回到產生它的程式去讀。
- 12-08 兩份程式審查：新增的執行中路徑**繞過**既有的單一寫入者與有界視窗（直接寫判定、不移除 `converged`、不拿 `helper.flock`、
  用快取的身分），而不是**成為**那個寫入者。

合成一句：**今天系統裡「擁有者」只在開機那一刻存在（S11 一次性行程）。前五輪都是在擁有者不在場的執行中，另外加一條旁路。**
結構 A 要改的就是這一點：讓擁有者常駐，執行中的變更走它，而不是繞過它。

## 2. 成熟系統的做法

每一列標明來源的可信度：**讀過原文**＝這次開過原始文件或源碼；**搜尋摘要**＝只看到搜尋結果的摘要，設計引用前要開原文核對。

| # | 做法 | 例子 | 單一管理靠什麼成立 | 來源 | 可信度 |
|---|---|---|---|---|---|
| Q1 | **常駐服務獨佔，其他程式只能當客戶端** | Android：App 經 `android.net.wifi` API → Binder → 系統服務裡的 Wi-Fi Service；wificond 與 Supplicant HAL 只聽它 | 權限與 IPC 邊界：別的程式沒有寫入管道 | [AOSP Wi-Fi overview](https://source.android.com/docs/core/connect/wifi-overview) | 搜尋摘要 |
| Q2 | **偏好設定＋鎖＋「提交」與「套用」分開，常駐程式收通知後套用** | Apple SystemConfiguration：`SCPreferencesLock` 取得獨佔 → `CommitChanges` 寫入持久儲存 → `ApplyChanges` 通知 `configd` 套用 | 一把鎖序列化所有寫入者；套用只由 configd 做 | [SCPreferences.h](https://opensource.apple.com/source/configd/configd-963/SystemConfiguration.fproj/SCPreferences.h.auto.html)、[SCPApply.c](https://opensource.apple.com/source/configd/configd-130/SystemConfiguration.fproj/SCPApply.c.auto.html) | 搜尋摘要 |
| Q3 | **常駐程式＋D-Bus API＋檢查點與逾時自動回滾** | NetworkManager：`CheckpointCreate(devices, rollback_timeout, flags)`；逾時未確認就回到檢查點 | 一個常駐程式擁有裝置；它不管的裝置明確標成 unmanaged | [NetworkManager API](https://networkmanager.dev/docs/api/latest)、[nm-checkpoint.c](https://git.stg.centos.org/source-git/NetworkManager/blob/0d3badac996f4fbad903ab450c7deb4f976db815/f/src/nm-checkpoint.c) | 搜尋摘要 |
| Q4 | **資料庫是唯一真相，資料面常駐程式只照資料庫做事** | Open vSwitch：ovsdb-server（交易具 ACID）＋ ovs-vswitchd | 所有寫入都是資料庫交易；資料面不接受別的輸入 | [RFC 7047](https://datatracker.ietf.org/doc/html/rfc7047)、[ovsdb(7)](https://man7.org/linux/man-pages/man7/ovsdb.7.html) | 搜尋摘要 |
| Q5 | **資料模型交易** | prplOS／Ambiorix：TR-181 資料模型，`amxd_trans` 把多個動作綁成一筆 | 元件只經資料模型互動 | [libamxd transaction](https://klab-ambiorix.github.io/libamxd/group__amxd__transaction.html) | 搜尋摘要；「所有改動都必須經過它」沒有查到明文 |
| Q6 | **平台自己：netifd 擁有執行中的無線狀態** | OpenWrt：`/sbin/wifi` 只是 `ubus call network.wireless up/down/reconf` 的外殼；netifd 的維護者明說「從 netifd 外面改無線會弄亂它的狀態追蹤」 | 資料面只有 netifd 一個擁有者；但**設定檔誰都能寫** | 本機映像 `/rom/sbin/wifi:21,40-55,84-92`（**讀過原文**）；[openwrt-devel 2019-10](https://lists.openwrt.org/pipermail/openwrt-devel/2019-October/025250.html)（搜尋摘要） | 混合 |
| Q7 | **平台自己：非 root 的存取控制** | ubus ACL（`/usr/share/acl.d/`，依使用者限制物件與方法）；rpcd ACL（`/usr/share/rpcd/acl.d/`，只管經 uhttpd 進來的請求） | 只對非 root 有效；root 的腳本擋不住 | [ubusd_acl.c](https://lxr.openwrt.org/source/ubus/ubusd_acl.c)、[論壇說明兩層 ACL](https://forum.openwrt.org/t/rpcd-service-script-call-from-nonpriv-user-with-ubus/70458) | 搜尋摘要 |
| Q8 | **參考監視器（reference monitor）** | 存取控制的通用概念（Anderson 1972）：一個每次都會被問到、不能被繞過、小到可以驗證的檢查點 | 不靠「大家都守規矩」，靠「每次動作都過同一個點」 | 通用技術，早於下面的專利 | 未附原文連結；設計引用前補 |
| P1–P5 | 2026-12-01 的第一次調查（Junos `commit confirmed`、rpcd `uci apply`／rollback、Kubernetes reconcile、Ignition、收斂式設定管理） | 見私有 `Batman-P/design/255-sl2-wireless/sl2-prior-art.md` | — | 該檔 | 當時已核對 |

### 這些做法的共同結構

把 Q1–Q8 疊起來，「單一管理」每一家都有同樣的四個部件：

1. **一份期望狀態**，有一個寫入入口（偏好設定、資料庫、資料模型）。
2. **一個常駐的套用者**，是唯一把期望狀態變成執行狀態的程式。
3. **一個強制點**，讓「不經過套用者」的改動無效（權限邊界、IPC 邊界，或參考監視器）。
4. **提交是交易**：有鎖、有界、失敗回到先前狀態；Q3 與 P1 另外有「未確認就自動回滾」。

## 3. 對照我們的映像

| 部件 | 我們今天有的 | 缺什麼 |
|---|---|---|
| 1 期望狀態 | **有**：R（p5），唯一寫入者是 helper 的 `rwrite`，入口是擁有者簽章的 owner-op | — |
| 2 常駐套用者 | **只有開機那一刻**：S11 的 `batman-provhelper converge` 是一次性行程（盤點 A1） | **執行中沒有套用者**——這就是缺口 |
| 3 強制點 | **有**：`batman_wireless_gate` 接在 rom 的 `netifd-wireless.sh:438-446`，每次 `setup` 都問；讀 `RUNDIR/wireless-verified`（整檔 sha256）。真機量過：改了檔或有暫存未 commit，閘門就拒（`255-live-apply-probes.md` §9–§10） | 強制點只會「拒絕」，沒有人能在執行中合法地重新封印；所以外來改動的結果是電台死到重開，而不是被吸收 |
| 4 交易 | **開機那一筆有**：讀回四個述詞（暫存為空、hook 與 rom 相符、乾跑再計畫為空、期間 sha 不變）。執行中有 `SetVerdict` 的有界視窗（移除 `converged` → 改 → 寫回） | 執行中沒有「改無線」的交易；視窗後沒有人收 netifd 的 latch（P16） |

**關鍵觀察**：我們和 Android／iOS 的差別不在強制點——我們的閘門就是 Q8 的參考監視器，而且已經量過它擋得住。
差別在**套用者不常駐**。root 的腳本擋不住（Q7），但不必擋：只要它們改出來的東西過不了閘門，它們就不是「第二個管理者」，
只是會被擁有者看見並處理的事件。

## 4. 這指向的結構（給 `design-state-model` 的起點，不是定案）

**一句話**：把 S11 的那個一次性套用者，變成同一份程式在 helper 常駐行程裡繼續當擁有者；開機是它的第一次套用，
執行中的每一次變更是它的下一次套用，走同一個交易；閘門維持是唯一的強制點。

### 4.1 誰擁有什麼（每個資源恰好一個）

| 資源 | 擁有者 | 其他人 |
|---|---|---|
| R（期望狀態） | helper 的 `rwrite` | 唯讀 |
| `/etc/config/wireless` 的承載鍵、封印 `wireless-verified`、`RUNDIR/r`、`converged` | **套用者**（同一份程式：S11 行程，之後是 helper 常駐行程；用既有的 `helper.flock` 保證同一時間只有一個在跑） | 閘門、joinwatch、meshled、provd 唯讀 |
| 判定 `RUNDIR/verdict` | S89 判定迴圈（同一個常駐行程）。**套用者不自己寫判定**，它把「第 N 代套用完成、讀回通過」交給 S89，由 S89 公布 | 唯讀 |
| 電台執行狀態（起來／放下／latch） | netifd | 套用者只用三件事：逐支 `wifi up <radio>`、`wifi down <radio>`、讀 `network.wireless status` |
| 「這支電台現在准不准起來」 | 套用者寫、閘門讀。今天只有封印；靜默要多一個「不准」的表達（`RUNDIR/closed` 今天有兩個讀者、**沒有寫入者**） | — |

### 4.2 執行中變更＝開機那一筆交易的再跑一次

擁有者簽的 op → `rwrite` 提交 R 的新一代 → 套用者：

0. 前置：拿 `helper.flock`；`/tmp/.uci/wireless` 必須是空的（P17）；overlay 剩餘空間足夠（P19）；等 netifd 安定（`wireless-settle.sh`，既有）。
1. 移除 `converged`（對所有讀者宣告「正在改承載鍵」；P18 量過它會讓受閘服務與 OTA 都拒絕，所以這一段必須有界）。
2. 用既有的 `ApplyUCI` 寫承載鍵並 commit；用新 sha 重新封印。
3. **原封不動**跑既有的讀回四述詞。
4. 對每一支該開的電台逐支 `wifi up`（收 latch，P16），讀 status 確認。
5. 把結果交給 S89 公布判定；寫回 `converged`；寫 `last_op`。

失敗：把套用前的檔案複本蓋回、用舊 sha 封印、逐支 `wifi up`、寫回 `converged`＝回到先前狀態，op 回報失敗。
連恢復都失敗：上鎖（既有的 `lockDown`），判定只會變嚴；最後保險是 joinwatch 既有的一次有界重開。
**開機走的是同一段程式，只是起點是「什麼都還沒套用」。**

### 4.3 外來寫入者的處置（盤點表 A9–A17、B2）

- **自己會發生的（hotplug A9–A11）**：不擋。它們改了檔 → 閘門拒絕 → 套用者被通知 → 重新計畫、重寫、重新封印、逐支 `wifi up`。
  節點照常，不必重開。（G2 要先量它們在這塊硬體上到底會不會發生。）
- **要有人操作的門（A12–A16）**：每一扇門二選一——改成向 helper 提出請求（變成 Q1 的客戶端），或關掉。初步分類在盤點表。
- **不帶電台名的 `wifi up`（B2 mesh11sd）**：它過得了閘門但會把擁有者要關著的電台拉起來。靜默必須是閘門看得見的「不准」，
  不能只是「剛才有人下過 `wifi down`」。這同時補上 `RUNDIR/closed` 缺的寫入者。

### 4.4 這個結構怎麼回答 12-08 的 12 個 BLOCKER

| BLOCKER（A＝正確性審查，B＝安全審查） | 回答 |
|---|---|
| A-B2、B-1：第二個判定寫入者、繞過 `SetVerdict` 與 `converged` 視窗 | 套用者不寫判定；公布只由 S89 做；每次套用都走 `converged` 視窗 |
| A-B1、B-3：讀回失敗後仍公布 `valid`；失敗沒有上鎖 | 讀回的回傳值就是交給 S89 的值；交易的失敗路徑只有「回到先前狀態」或「上鎖」兩種 |
| B-4（A-M4）：掛 p5 沒拿 `helper.flock` | 套用者就在握著那把鎖的行程裡 |
| B-5：暫存夾帶（P17）沒修 | 前置條件 0 |
| A-B5、B-6：會寫無線的節點也走那條路，沒有東西擋 | 沒有「不寫無線才能走」的捷徑；所有變更都是完整交易 |
| B-2：身分用快取值，檢查變成恆真 | **還沒有答案**，見 §5 D2 |
| A-B3、A-B4、A-B6：提交與套用之間當機、失敗時刪 `RUNDIR/r`、退路的重開也失敗 | 要在狀態模型的中斷表逐步列出；方向是「R 已提交但尚未套用」在下次開機由 S11 補完（今天就是這樣），而且 App 要能分辨 |

## 5. 設計前要擁有者決定的事

| # | 決定 | 為什麼是你的 |
|---|---|---|
| D1 | **判定的規則要改寫**：今天是「一次開機內判定只會變嚴；要放寬＝寫 R＋重開」。結構 A 需要改成「判定跟著 R 的世代走：只有套用者套完新一代、讀回通過，才由 S89 公布新判定；同一代之內仍然只會變嚴」 | 這是整個上鎖模型的門閂（`converge/converge.go:529-532`；節點狀態圖 `v20/state-layout/lifecycle-states.md`），安全審查者點名要擁有者決定 |
| D2 | **執行中的身分檢查**：開機時 stage 1 重新打開晶片讀身分；執行中晶片被常駐行程握著。要嘛接受「信任啟動時載入的身分」（安全審查判為 BLOCKER：開機後被換掉的晶片不會被發現），要嘛每次套用都經由已握住的晶片做一次新的簽章證明 | 威脅模型 R101 的保證範圍；後者要讀 `se608` 的介面才知道做不做得到 |
| D3 | **專利重評**：凍結基準 `255-state-layout.md:72` 的差異論證是「套用是開機一次性的步驟」。常駐套用者會在外來改動後重新套用，比較接近 US 11,184,404 B1 與 US 11,310,283 描述的「掃描並修正設定」。我沒有讀 claims 全文。可以設計成「只在閘門拒絕或擁有者 op 時才動，不做週期掃描」來拉開距離，但 freedom-to-operate 是你（與法律）的判斷 | 專案規則 |
| D4 | **範圍**：五個「打開」類動詞（認領、入網／切換、國碼、結束靜默）一次全做，還是先做一個走通整條路再擴 | 時間預算；結構相同，差在測試量與 App 端 |

## 6. 記錄下來、這次不取的做法

- **整檔由套用者產生（不經 `uci set`）**：無線設定檔只有 4 個區段、25 個選項名稱（盤點 D4），做得到，而且能讓封印的 sha 有獨立可算的期望值、
  讓暫存夾帶在結構上消失。不取的理由：開機那條已審過、真機驗過的路（`ApplyUCI`＋讀回）要整個換掉，成果一要重驗；
  而 P17 的夾帶只有 root 做得到，前置條件已經夠。列為日後的收緊方向。
- **讓 netifd 讀私有設定目錄**（候選／執行中分離，stop-rule 的 S2）：morse 的腳本、`wifi config`、hotplug 都從預設目錄讀寫，
  會出現兩份真相；`uci commit -P` 在這個 build 上靜默不做事（P20）。
- **不重開機而重跑整段開機收斂**（上一輪的選項 B）：擁有者已選 A。
- **NetworkManager／Junos 式的「未確認自動回滾」**：對「打開」方向可以考慮，對「上鎖」方向是錯的（回滾會把撤銷的秘密放回去；
  `sl2-prior-art.md` §3 已論證）。本結構用「讀回不過就回到先前狀態」，不等人確認。

## 7. 沒查到／沒做

- §2 標「搜尋摘要」的每一列都還沒開原文；netifd 的 DESIGN 文件與現行 ucode 無線腳本沒讀。
- prplOS、RDK-B 是否強制所有改動經資料模型；商用 OpenWrt 衍生版怎麼處理多個寫入者。
- 專利：沒有為「常駐套用者」做新的檢索，也沒讀上述兩件的 claims。
- 盤點的缺口 G1–G5（`255-radio-owner-inventory.md` §E）。
