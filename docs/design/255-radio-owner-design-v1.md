# #255 執行中套用（電台單一管理）— 設計 v1

2026-12-11。狀態：**第一輪審查未通過，不得據以實作。**

> **審查結果（2026-12-11，兩位獨立審查者）**：A（正確性／介面）**REJECT** — 1 BLOCKER、5 MAJOR、12 MINOR；B（安全）**APPROVE-WITH-CHANGES** — 0 BLOCKER、8 MAJOR、9 MINOR。
> 兩位都判斷**結構是對的、錯在陳述**，也都沒有找到「檢查失敗卻公布 valid」的路徑。我已回程式確認成立的：
> (1) 晶片映像上 helper 在視窗內重啟不會走到 `rwrite.Open` 的重新排定重開——`ensureIdentitySE` 在判定讀成 f5（`converged` 不在）時拒絕載入身分，`main.go` 停在 `stayUp()`（`identity_se.go:92-94`、`main.go:293-299`）；本文 A6、L3、NT8 的退路在晶片節點上不成立。
> (2) 認領不寫 AP（`node/sl3.go:173-199`：`Auth` 沒有 AP，`cfg` 只有 `Seed` 的國碼與頻道），所以 §0「認領會走到無線那一段」是錯的，步驟 7 在這個切片裡沒有東西可驗。
> (3) 視窗內狀態變更動詞是被 `EState` 拒（`node/node.go:247-253`），不是 `EBusy`，「關」類也被拒。
> (4) A13 不成立：`Report` 會再提交一代、`Awaiting` 排除本次開機（`rwrite/report.go:43-44,72-74`）。
> 完整報告在本機 `v20/radio-owner/reviews/`（含未修的弱點，不放公開 repo）。下一版是 v2，也是這個結構的最後一輪。

前置文件（同一個分支）：`255-radio-owner-inventory.md`（盤點）、`255-radio-owner-prior-art.md`（prior art）、
`255-radio-owner-state-model.md`（狀態模型，本文 §7–§10 的來源）、`255-radio-owner-states.svg`、`255-radio-owner-ladders.mmd`。
歷史（都被駁回，不是本設計的依據）：SL-2 r5／r6、`255-live-apply-design-v1/v2.md`、分支 `feat/255-claim-runtime-open` 的程式
（兩份審查報告的 12 個 BLOCKER 在 §16 逐條對照）。

## 0. 要解決什麼、範圍

**需求**（擁有者 2026-12-07、12-11）：用 App 改設定之後節點不要重開機。今天每一個「開／改」類的變更（認領、入網、切換網路、
改設定、結束靜默）都是「提交 R → 重開 → 開機時套用 → 回報」，App 端量到約 54 s 才讀得到節點。

**做法一句話**：R 的提交完全照今天；提交之後、在同一把 `helper.flock` 之內，用開機那一組函式**當場試一次套用**。
全部通過才公布新判定、不重開；任何一步不過，什麼都不還原、不放寬，走今天已凍結的「重開 → S11 套用 → 回報」。

**這一版的範圍**：
- 動詞：只做 `claim.verify`（垂直切片；它在非成員節點上會寫 AP，所以無線那一段也走到）。`net.apply`、`network.switch`、
  `settings.set`、`silence.exit` 共用同一段程序，之後各自補測試再打開；在那之前它們照今天重開。
- **不做**：吸收外來寫入者（hotplug 改檔後自動修復）、整檔產生無線設定、候選／執行中資料庫分離。理由在 `255-radio-owner-prior-art.md` §6
  與 `255-radio-owner-state-model.md` §0。
- 「關」類（撤銷、進入靜默、離開網路）本來就立即生效，不變。

## 1. 現成平台對照（Prior art）

完整調查：`255-radio-owner-prior-art.md`（2026-12-11 重做）與私有 `Batman-P/design/255-sl2-wireless/sl2-prior-art.md`（2026-12-01，P1–P5）。

| 平台／標準 | 它提供什麼 | 它涵蓋而我們沒有的 | 來源 |
|---|---|---|---|
| Android Wi-Fi 架構 | 一個常駐系統服務獨佔 Wi-Fi；App 只能經 API | 核心強制的權限邊界（別的程式沒有寫入管道） | <https://source.android.com/docs/core/connect/wifi-overview> |
| Apple SystemConfiguration | 偏好設定＋鎖（`SCPreferencesLock`）；「提交」與「套用」分開，configd 收通知後套用 | 同上（沙盒） | <https://opensource.apple.com/source/configd/configd-963/SystemConfiguration.fproj/SCPreferences.h.auto.html> |
| NetworkManager | 常駐程式＋D-Bus；檢查點與逾時自動回滾 | 未確認自動回滾 | <https://networkmanager.dev/docs/api/latest> |
| OpenWrt netifd＋rpcd | netifd 擁有執行中的無線狀態，`/sbin/wifi` 只是 ubus 外殼；rpcd `uci apply`／`confirm`／`rollback` | 候選設定與未確認回滾（走 rpcd session） | 本機映像 `/rom/sbin/wifi:21,40-55`；<https://openwrt.org/docs/guide-developer/ubus/uci> |
| NETCONF（RFC 6241）confirmed-commit | 候選／執行中資料庫、確認式提交 | 標準化的候選資料庫 | <https://datatracker.ietf.org/doc/html/rfc6241#section-8.4> |

**結論：照這些平台共同的模型（一份期望狀態、一個套用者、一個強制點、交易式提交），用我們已有的部件組成，不採用其中任何一個的實作。**
- 需求擋掉直接採用的理由：(1) R 是擁有者簽章的期望狀態、存在 p5、綁晶片身分（需求來自 #423 安全架構 I-1、I-4），rpcd／NETCONF 的資料庫沒有這個授權模型；
  (2) 上鎖方向不能回滾（撤銷的秘密不能被放回去，`sl2-prior-art.md` §3），所以 NetworkManager／Junos 的「未確認自動回滾」不能整套拿；
  (3) OpenWrt 沒有核心強制的寫入隔離，root 腳本擋不住，所以強制點用我們已有的無線閘門（參考監視器模型）。
- 平台提供而且我們**照用**的：netifd 當資料面唯一擁有者（只呼叫逐支 `wifi up`、讀 `network.wireless status`）；uci 的 commit；procd 的服務啟停。
- **使用者決定 2026-12-11：結構 A（電台單一管理），照上述平台的模型、用既有部件自建**（#255 comment 7602385949）；判定規則改為跟著 R 的世代走（comment 7603543075）。

**專利**：調查時碰到 US 11,184,404 B1、US 11,310,283（持續掃描並修正設定）。凍結基準（`255-state-layout.md` §6.1）的差異論證是
「套用是開機一次性的步驟、閘門只比對不修正」。本設計之後：套用仍是**離散的、由擁有者的 op 觸發的一次步驟**，不掃描、不偵測漂移、不自動修正；
但「只在開機」不再成立。我沒有讀這兩件的 claims 全文，也沒有做新的檢索。**freedom-to-operate 由擁有者判斷**（待決，§17 D3）。沒有碰到其他專利。

## 2. 擁有權（Ownership）

| 資源 | 唯一擁有者 | 其他人 |
|---|---|---|
| R（HEAD、世代、`last_op`） | helper 的 `rwrite.Store`，`helper.flock` 內 | S11 與套用程序唯讀 |
| 承載鍵：`/etc/config/wireless` 的承載選項、shadow root 行、authorized_keys、主機金鑰、openmanetd 存取鍵 | **套用程序**（`converge` 套件的同一組函式）。開機：S11 行程。執行中：helper 常駐行程，`helper.flock` 內。兩者不會同時存在（S11 結束後 S89 才啟動）；手動執行 `batman-provhelper converge` 必須先拿 `helper.flock`，拿不到就退出 | 唯讀 |
| `RUNDIR/converged`、`RUNDIR/wireless-verified`、`RUNDIR/r/` | 同上 | 閘門、joinwatch、meshled、provd、autocommit、batman-slot 唯讀 |
| `RUNDIR/verdict` | 開機：S11。執行中：**S89 的判定擁有者**（一個函式、一把鎖）。套用程序不直接寫，交出「套用結果」由它公布 | 唯讀 |
| 電台執行狀態 | netifd | 套用程序只下逐支 `wifi up <radio>` 並讀 status |
| `RUNDIR/apply-tried`（新；這次開機已試過執行中套用而失敗） | 套用程序 | — |

兩個寫入者的檢查：沒有任何資源有兩個擁有者。12-08 分支的問題（`Reconverge` 直接呼叫 `writeVerdict`、掛 p5 不拿鎖）在這張表裡不存在。

## 3. 契約（Contracts）

| 介面 | 寫 | 讀（跨元件的讀者，逐一列名） | 何時有效／格式 | 缺、舊、壞 | 誰寫得到 | 讀者的測試 |
|---|---|---|---|---|---|---|
| `RUNDIR/verdict` `v1 <boot_id> <code> [reason]` | S11；S89 判定擁有者 | `gate.sh`、joinwatch、meshled、batman-slot、autocommit、halow-status、provd（經 helper） | 格式不變。**語意改**：code 可以在同一次開機內由 f1 變 valid，但只在 `converged` 不在的視窗結束時、只針對新一代 | 缺／別次開機／格式錯 → 讀者當 f5（fail closed，不變） | root | 既有各讀者的測試不變；新增 T7（每個讀者在「同一次開機內判定放寬」之後的行為，真機） |
| `RUNDIR/converged` `<boot_id>` | 套用程序 | `gate.sh`（`_bg_code`）、provd 的 `ReadSettled`、S89、OTA 閘門 | 不在＝「承載鍵正在改」（`converge.go:10` 既有契約）。**視窗有界 T_APPLY＝120 s**，之後不是寫回就是重開 | 不在 → 受閘服務拒、狀態變更動詞拒（fail closed） | root | T3、T4（真機，P18 已量過一次） |
| `RUNDIR/wireless-verified` `<boot_id> <sha256>` | `readBack` | 無線閘門、joinwatch `jw_unverified`、autocommit | 不變 | 不變（拒絕） | root | 既有＋T5 |
| 回覆鍵 8 `apply`（新；值 `"now"`） | helper | provd（白名單 `provd/session.go:732` 要放行）、App（`flow.rs`） | 只在執行中套用模式的提交回覆裡；此時**不帶**鍵 5／6 | App 沒看到鍵 8 也沒看到鍵 5／6 → 今天的行為（鍵 6 預設 150 s，`flow.rs:338`）：畫面說重開、之後讀到節點。舊 App 配新節點＝句子不對、結果對 | helper | **缺**：T9（Rust `flow` 測試＋Dart 畫面測試，field／dev／team-write 三個建置）、T10（provd 白名單），都在實作 PR |
| `status.get` 的 `last_op.result` | helper | App | pending → ok／failed；格式不變。**新**：可以在同一次開機內由 pending 變 ok | App 讀不到（斷線）→ 既有的重連流程 | helper | T9 |
| stage-1 子行程的 `--live-id <hex>` 參數（新） | helper 常駐行程（當下從晶片重讀） | `batman-provhelper` 的 stage-1 子行程 | 只在執行中；開機時不帶，子行程自己開晶片（今天的行為） | 帶了但格式錯 → 子行程回 f5 identity-lost | 能執行 helper 執行檔的本機 root | T6（負對照：給錯的 id → f5、走重開） |

改到既有介面的格式或語意的只有第一列（verdict 的語意）。它的每個既有讀者與「同一次開機內放寬」後的行為：

| 讀者 | 今天的假設 | 放寬後它做什麼 | 要改嗎 |
|---|---|---|---|
| `gate.sh` `_bg_code` | 每次被問都重讀檔案 | 服務的下一次啟動照新判定 | 否 |
| S89 `nodeServices` | 判定變了就照閘門 start／stop | 同（由公布者呼叫） | 否 |
| joinwatch | 每個 tick 重讀；一次開機只做一次重開決定（`decided=1`） | 之前若已因「上鎖」決定不重開，之後變 valid 也不會在這次開機自動重開 | 否（記為既有限制，§7 死路） |
| meshled、halow-status | 每次重讀 | 顯示新狀態 | 否 |
| batman-slot、autocommit | 每次重讀；試用槽不進執行中套用 | 同 | 否 |
| provd | 經 helper 的 `ReadSettled` | 同 | 否 |
| helper 自己的 `sl3Report` | 一次開機只跑一次（`sl3.go:418`） | 執行中套用後要能再跑一次同一個判斷 | **是**（§5 步驟 9） |

## 4. 指令 × 欄位（每個儲存欄位的每個寫入者）

| 欄位 | 秘密 | 寫入者（今天） | 寫入者（之後） | 可退回 |
|---|---|---|---|---|
| R `auth.record`、`cfg` | 含秘密 | `claim.verify` 等（`rwrite.Apply`） | 不變 | 否（SL-3：沒有退回機制） |
| R `auth.last_op` | 否 | `rwrite.Apply`（pending）、`sl3Report`（結果，下一次開機） | 加：執行中套用結束時用同一個回報入口寫結果 | 否 |
| `/etc/config/wireless` 承載選項 | 是（AP／mesh 金鑰） | S11 `ApplyUCI` | 加：執行中的同一個 `ApplyUCI` | 否 |
| shadow root、authorized_keys | 是 | S11；「關」類的 `ApplyAccess`（`ckeys/files.go:205-207`） | 加：執行中的 `Keys` | 否 |
| 主機金鑰、openmanetd 存取鍵、hostname | 主機金鑰是 | S11 | 加：執行中的 `Keys` | 否 |
| `RUNDIR/verdict` | 否 | S11、S89（只變嚴） | S89 判定擁有者，加「套用結果」這一種放寬 | — |
| `RUNDIR/converged`、封印、`r/` | 否 | S11、`SetVerdict` 視窗 | 加：套用程序 | — |
| `RUNDIR/apply-tried` | 否 | — | 套用程序 | 重開就沒了 |

## 4b. 功能 × 功能

| 組合 | 規則 |
|---|---|
| 執行中套用 × OTA 試用槽／OTA 已 arm | 不進（前置）；照今天（C7：`EBusy`） |
| 執行中套用 × 維護模式（MM） | MM 的進入條件要求沒有 pending 的 `last_op`（`maint.go:134-156`）；視窗內 `maint.enter` 被拒；MM 中的開／改照今天的規則 |
| 執行中套用 × 另一個開／改 | C7：`last_op` pending → `EBusy{retry_after}` |
| 執行中套用 × 「關」類 op | 「關」永遠允許：在 `helper.flock` 之後排隊，視窗結束（成功或排定重開）後執行；pending 期間的關 → 回報 `superseded`（既有） |
| 執行中套用 × S89 變嚴（identity 旗標、stage 2） | 同一把判定鎖。視窗開始時記下當時的判定；公布前再比一次，不同或 identity 旗標已立 → 不公布、排定重開 |
| 執行中套用 × 擁有者恢復出廠（T8） | T8 拒絕「變更等重開」（既有）；視窗內被拒 |
| 執行中套用 × joinwatch 的重開決定 | 若決定的那個 tick 剛好落在視窗內而舊判定是 valid、封印不在 → 可能自動重開＝等同視窗中斷電（§9 中斷表），S11 套用新一代。不加機制 |
| 執行中套用 × hotplug／mesh11sd 的 `wifi up` | 視窗內被閘門拒並留 latch；步驟 7 逐支 `wifi up` 收掉（P16） |
| 執行中套用 × bypass 開機（`batman_bypass=1`） | 不進（判定是 f5 bypass，認領本來就被拒） |

## 5. 程序（S2 → S3 → S2）

`claim.verify` 授權通過、C7／C9 通過之後，全程在 `helper.flock` 內：

| 步 | 做什麼 | 用的是既有的什麼 | 失敗 |
|---|---|---|---|
| 0 | **前置**（提交之前決定模式）：不在試用槽、OTA 未 arm；`RUNDIR/apply-tried` 不在；`/tmp/.uci/wireless` 不在或 0 bytes；overlay 剩餘空間 ≥ 既有 commit 前檢查的門檻；`wl_wait_settled` 30 s 內每支電台安定 | `uciStagedIn`（`status.go:53`）、`wireless-settle.sh`、SL-2 的 overlay 檢查 | 模式＝reboot：照今天提交並排定重開。**結束** |
| 1 | C4 試算 → 提交 R（HEAD rename）；`last_op` pending（**一定寫 pending**）；記下此刻的判定 V0 | `rwrite.Apply`，`Reboot:true` 的記帳、但延後排程 | 提交失敗＝今天的錯誤回覆，R 不變 |
| 2 | 回覆 `{op, 8:"now"}` | — | — |
| 3 | 移除 `converged` → 移除 `wireless-verified`；啟動 T_APPLY 計時 | `SetVerdict`／`boot` 的既有順序 | → F |
| 4 | 當下從晶片重讀身分（`PubKey` → `nodeIDOfPub`，經常駐行程已握住的 `se608.Dev`；檔案節點重讀卡上的身分檔）；stage 1 **仍在子行程**（一次、帶時間限制），身分用 `--live-id` 傳入；唯讀掛 p5 用 helper 自己的 `p5Mount` | `ChildStage1`、`readInto`、`chipid.go:50-53`、`sl3.go:230` | 回的不是 valid、逾時、當機 → F |
| 5 | `Keys(valid)`：`ApplyUCI`＋檔案類 | S11 的同一個 `Env.Keys` | → F |
| 6 | `readBack`：四個述詞，通過才寫新的封印 | `converge.readBack` 原封不動；**回傳的判定就是下一步用的判定**（12-08 的 fail-open 是丟掉了這個回傳值） | 回傳不是 valid 或 ok=false → F |
| 7 | 對**新一代計畫裡**每一支該開的電台逐支 `wifi up <radio>`；在 READBACK_WAIT（60 s）內 `up=true、pending=false、retry_setup_failed=false`。計畫裡沒有任何該開的電台 → 這一步不做也不算失敗，但回報寫明 | `/sbin/wifi`、`network.wireless status`；「該開」取自 `ckeys.Compute` 的結果，不取 netifd 套用前的狀態 | → F |
| 8 | 交給 S89 判定擁有者：確認目前判定仍是 V0、identity 旗標未立、`converged` 不在、`r/gen`＝新一代 → 寫 verdict valid → 寫回 `converged` → 服務照閘門 start／stop | `SetVerdict`（規則擴充）、`nodeServices` | 條件不符 → F |
| 9 | 用既有的回報入口判斷並寫 `last_op` 結果（`sl3Judge` 同一個函式）；取消第 1 步延後的重開 | `sl3Report`／`sl3Judge` | 判為非 ok → 照 `sl3Report` 今天的規則記 failed（不重開；變更已生效） |
| **F** | 寫 `RUNDIR/apply-tried`；**不還原、不公布、不寫回 `converged`**；立刻照 C6 排定重開（5 s；失敗 10 s 後再試一次；再失敗 `last_op = failed(reboot)`） | `rwrite.schedule`、`RebootOrFail` | — |

T_APPLY 到時仍未到步驟 9 → 視為 F。

## 6. 生命週期（Lifecycle）

| 路徑 | 今天 | 之後 | 測試 |
|---|---|---|---|
| 新卡第一次開機／install | S11 套用出廠狀態 → F1 | 不變（執行中套用只由 op 觸發） | 既有 |
| 一般開機（start） | S11 套用 HEAD | 不變。`apply-tried` 在 tmpfs，開機即無 | 既有 |
| 認領（首次使用） | 提交 → 重開 → S11 → 回報 | 提交 → 執行中套用 → 回報；失敗退回今天 | T1（真機，手機 App）、T2（負對照：注入失敗 → 重開 → 仍然認領成功） |
| 乾淨關機／停止（clean stop，helper 收到 TERM） | 等重開中被停 → 下次開機 S11 套用 | 視窗中被停 → 同（§9）；helper 被重新啟動 → `rwrite.Open` 重新排定重開（`rwrite.go:120-122`） | T11（視窗中殺 helper） |
| 重開（restart／reboot） | S11 | 不變 | 既有 |
| 升級與退回（upgrade／OTA） | 試用槽不接受開／改 | 不變（前置）；升級到有本設計的版本：無資料格式變更，R 不改 | T12（試用槽內認領被拒，既有測試） |
| 降版（downgrade）到沒有本設計的版本 | — | R 格式沒變、RUNDIR 檔案沒新增持久內容 → 舊版照常讀；舊版的認領照舊重開 | 讀 R 的既有相容測試；說明即可 |
| 當機／crash loop | helper 當在提交後 → 重啟後重新排定重開 | 同，並涵蓋視窗內。helper 每次活不到 5 s → 排不成 → `converged` 不在 → fail closed，要人拔電（§7 死路；今天從 S4 當掉也排不成，差別是今天 `converged` 還在） | T11、T13（單元：`rebootFailed`） |
| 斷電（power loss） | S11 套用已提交的 HEAD（R110） | 視窗內任何一步斷電 → 同 | T14（真機斷電一次：47ee 的 Shelly；6c89 不在可切換的插座上，要另外安排） |
| 網路斷線（手機走開） | App 重連後讀回報 | 同；`last_op` 在 R | T9 |
| 每個依賴（dependency）重啟：provd | provd 重連後重抓（`server.go:175`） | 不變；視窗內 provd 重啟不影響套用 | T15 |
| 依賴重啟：netifd／network reload、procd respawn | — | 視窗內 netifd 重啟 → 步驟 7 的 status 讀不到或電台沒起來 → F | T16（真機：視窗內 `/etc/init.d/network restart` → 走重開） |
| 依賴在跑但不服務：晶片不回應 | 開機：`f5 identity-lost` | 步驟 4 讀不到 → F → 重開 → S11 的既有判定 | T6 |
| 依賴在跑但不服務：p5 掛不上（EBUSY／唯讀） | 提交失敗 | 提交失敗（步驟 1）＝不進視窗；步驟 4 掛不上 → F | 單元 |
| 平台（platform） | Pi 4 晶片映像、Pi 4 檔案映像 | 兩者都支援，差在步驟 4 的身分來源。Pi 3 不支援（既有決定）；CM4 屬 v2.3 | T1 兩種節點各一次（檔案節點等 47ee 可用） |

## 7. 節點狀態圖對照（Node state diagram）

基準：`v20/state-layout/lifecycle-states.md`（只有這一份）。

| 節點狀態 | 這次變更在這個狀態做什麼 | 擁有者看到／能做什麼 |
|---|---|---|
| F1 未認領 | T3 認領可以走執行中套用：F1 →（視窗）→ F3，不經重開 | App：「正在套用」數秒後「已新增」；失敗時顯示既有的「正在重開」 |
| F3 已認領 | 這一版不變（`settings.set`、`net.apply`、`silence.exit` 仍重開）；之後同一段程序 | 同今天 |
| F3-li 上鎖未完成 | 不變（`claim.replay` 是「關」類的補完） | 同今天 |
| F4 網路成員 | 這一版不變 | 同今天 |
| F5 無效 | 不進（認領與開／改本來就被拒）。視窗內被 S89 判成 f5 → 不公布、重開 | 同今天 |
| F6 恢復原廠中 | 不進（T8 進行中拒絕開／改；T8 也拒絕視窗內的請求） | 同今天 |
| MM 維護模式 | 視窗內 `maint.enter` 被拒（pending） | App：稍後再試（既有訊息） |
| 試用槽（S-slot，OTA 試用） | 不進（前置），照今天 `EBusy` | 同今天 |
| S-helper-idle（晶片映像而晶片不能用） | helper 不服務 → 沒有認領 → 不進 | 同今天 |

## 8. 機制狀態機與閉環檢查

圖：`255-radio-owner-states.svg`（黑＝今天，藍＝這次）。初始狀態 S0＝沒電（未上電）。狀態定義統一為
（HEAD 世代、已套用世代、verdict、`converged`、封印），全部可由儲存值讀出；儲存值清單在 `255-radio-owner-state-model.md` §1。

| 從 | [條件]／動作 | 到 |
|---|---|---|
| S0 沒電 | [上電] | S1 開機中 |
| S1 | [S11 完成]／寫 verdict、套用、讀回、寫 `converged` | S2 已定案（世代 N） |
| S2 | [開／改的 op，前置不過]／提交、排定重開 | S4 等重開 |
| S2 | [`claim.verify`，前置全過]／提交、回覆鍵 8、移除 `converged` | **S3 執行中套用** |
| S3 | [步驟 4–8 全過且 ≤ T_APPLY]／S89 公布、寫回 `converged`、回報 | S2（世代 N+1） |
| S3 | [任何一步失敗、逾時、helper 重啟]／排定重開 | S4 |
| S4 | [5 s]／重開 | S1 |
| S4 | [重開指令失敗兩次]／`last_op = failed(reboot)` | S5 重開排不成 |
| S5 | [任何原因的開機] | S1 |
| 任何 | [斷電] | S0 |

**循環**（每一圈靠什麼停）：

| 循環 | 靠什麼停 | 上限 |
|---|---|---|
| S2→S3→S4→S1→S2 | `RUNDIR/apply-tried`：一次開機最多試一次；一個 op 最多一次重開 | 同今天 |
| …S1（S11 也失敗）→ f5 internal → joinwatch 重開 → S1 | 既有：joinwatch 帳本每 5 次開機最多一次自動重開（`joinwatch:20`） | 既有 |
| S3 ↔ helper 重啟 | 新的 helper 不重試套用，只重新排定重開（`rwrite.go:120-122`） | 一次重開；helper 活不到 5 s 則落到 S5 類的死路 |
| S2→S3→S2→…（連續的 op） | 每一圈要擁有者簽章 | 人 |

**死路**：S5（從 S3 來，`converged` 不在）：服務 fail closed；舊判定 f1 時 joinwatch 視為上鎖不重開，舊判定 valid 時若這次開機已做過決定也不重開
→ **要人拔電重開**，重開後 S11 套用已提交的一代，節點是已認領的。App 顯示 `last_op = failed(reboot)`。這是既有的 S5 加上「服務這段時間是關的」。

## 9. 依賴元件在每個狀態做什麼、中斷表

### 依賴元件在每個狀態做什麼

| 狀態 | 依賴元件 | 這段期間做什麼 | 擁有者看到 | 怎麼結束 | 測試 |
|---|---|---|---|---|---|
| S3（≤ 120 s，量到的套用約 1 s） | 服務閘門 | 新的啟動被拒；已在跑的不動 | 已連上的 ssh 不斷 | S3 結束 | T3 |
| S3 | 無線閘門 | 封印不在 → `setup` 被拒、留 latch；空中的電台不動 | — | 步驟 7 | T5 |
| S3 | provd | 狀態變更動詞被拒；唯讀照答 | App「正在套用」 | S3 結束 | T4 |
| S3 | App | 每 2 s 讀 `status.get`；認領後的下一步等 `last_op = ok` 才送；連線斷了 → 既有的「正在重開」流程 | 「正在套用」 | `last_op` 定案或斷線 | T9 |
| S3 | OTA／batman-slot | commit／try `die`（`batman-slot:1038,1058`） | 更新稍後 | S3 結束 | T3 |
| S3 | joinwatch | 讀 verdict（舊）；見 §4 功能 × 功能 | — | — | T8（讀程式已確認 `decided` 與 `jw_settled`；真機量一次視窗內的 `joinwatch.state`） |
| S3 | meshled | 可能短暫顯示「無線被拒」樣式 | 燈號閃一下 | S3 結束 | T8（量視窗長度；記錄，不改） |
| S3 | hotplug、mesh11sd | 它們的 `wifi up` 被拒 | — | 步驟 7 收 latch | T5 |
| S4（從 S3 來，≤ 15 s） | 全部 | 同 S3 | 「正在重開」 | 重開 | T2 |
| S5 | 全部 | 服務關著 | `last_op = failed(reboot)`；要拔電 | 人 | T13 |
| S2（N+1，由執行中進入） | 被閘門 start 的服務（非 bench：dropbear、rpcd、openmanetd、dockerd 在 f1 是關的） | 全新啟動，讀到新設定 | 已生效 | — | T1 |
| S2（N+1） | f1 時就在跑的服務（bench rom 的 dropbear；network、wpad、mesh11sd、provd 不受閘） | dropbear 每條連線重讀主機金鑰與 authorized_keys（P24 真機）；無線由 netifd 重載；**dropbear 的密碼登入選項要重啟才生效**，但 f1 與 valid 的值相同（`PasswordAuth` 兩邊都是 false，`ckeys/desired.go:52-96`） | — | — | T17（逐個承載鍵：寫入後由誰、何時讀；11 個有差異的欄位各一列） |

### 中斷表

中斷包括：斷電；結束行程的訊號（TERM：procd 停服務或關機；INT、HUP：手動執行時；PIPE：helper 沒有管線輸出，不適用）；當機；T_APPLY 逾時；
第二個實例。留下的東西除了儲存值，還有 p5 掛載、`helper.flock`、`r.new.*` 暫存目錄、stage-1 子行程、uci 的暫存檔。

| 在這一步之後 | 留下 | 斷電後的開機 | 行程結束後新的 helper |
|---|---|---|---|
| 0 | 無 | 無事 | 無事；App 重送（C9） |
| 1–2 | R＝N+1、pending | S11 套用 N+1；`sl3Report` 回報 | `rwrite.Open` 見 `waitingReboot` → 排定重開（既有） |
| 3 | ＋`converged`、封印不在 | 同 | 同 |
| 4 | ＋`r.new.*` 或 `r` 不在；唯讀掛載；可能有子行程 | tmpfs 清空 | 清 `r.new.*`、卸殘留掛載（`p5Mount.release`）；子行程因父行程結束而被收（`CommandContext`；⚠️ 要確認 TERM 時子行程不會留下握著掛載）；排定重開 |
| 5 | ＋承載鍵寫了一部分；uci 暫存可能非空 | S11 重新計畫、補寫（冪等） | 排定重開；`/tmp/.uci` 重開即清 |
| 6 | ＋封印＝新 sha | 同 | 同 |
| 7 | ＋電台可能已在新設定上空中、判定仍舊 | 同 | 同。這一格最多維持 15 s，方向保守（服務仍鎖） |
| 8 | 判定新、`last_op` 仍 pending | S11；回報 | **仍排定重開**（不推斷「其實做完了」）。多一次重開，不會錯 |
| 9 | 定案 | 一般開機 | 一般啟動 |

`helper.flock` 隨行程結束釋放；鎖檔留著無妨。第二個實例（手動 `converge`）拿不到鎖 → 退出。

## 10. 跨元件對話（階梯圖）

檔案：`255-radio-owner-ladders.mmd`。線：App ─**B5**─ provd ─**B6**─ helper（root）─ netifd／閘門；本機其他程式對 RUNDIR／`/tmp/.uci` 是 **B15**。

每條線的限制與來源：App 的等待視窗鍵 6 夾在 [30,600] s、缺鍵預設 150 s（`app/rust` 的 `flow.rs:326-331`、`flow.rs:338`）；
provd 等 helper 的上限 330 s（`provd/server.go:24`）、回覆鍵白名單到 7（`provd/session.go:732`）；helper 排定重開 5 s（`sl3.go:361`）、
stage 1 時間限制 60 s（`converge.go:48`）；netifd 安定 30 s、讀回 60 s（`halow-setkey:44-45`）；joinwatch poll 15 s（`joinwatch:20`）。

| 階梯 | 情況 | 結束時各方以為的 vs 實際 |
|---|---|---|
| L1 | 認領，執行中套用成功 | App 以為「已認領、已生效」；實際 F3、valid、封印新。一致 |
| L2 | 套用失敗 → 重開（含 helper **拒絕**視窗內的第二個請求、回 `EBusy`） | App 以為「正在重開」；實際 S4 → 重開。一致 |
| L3 | helper **中途重啟**；以及 helper **不回**（逾時）：provd 等到 330 s 上限回錯誤，App 改走重連 | App 以為「正在重開」；實際：helper 起得來 → 重開（一致）；起不來 → S5 類死路，App 只會看到一直連不上或 pending（**不一致的一格**：App 沒有「請拔電」的說法 → T9 要補一句逾時後的指引） |
| L4 | 另一邊是**惡意**的：被攻破的 provd（B6）送格式正確的假認領、在視窗內連發請求 | helper 驗認領證明（晶片比對）與 owner-op；視窗沒有給 provd 新能力。殘餘：provd 可偽造給 App 的回覆（R60，既有、未解） |

## 11. 假設與證據

| # | 假設 | 證據 |
|---|---|---|
| A1 | 每次電台 `setup` 都問閘門，teardown 不問 | `/rom/lib/netifd/netifd-wireless.sh:438-446`（6c89 上讀的）；`gate.sh:117-140` |
| A2 | 視窗內被拒的電台會留 latch，重新封印不解除，逐支 `wifi up` 會解除 | 真機 P16，`255-live-apply-probes.md` §9（分支 `feat/255-claim-runtime-open`） |
| A3 | `converged` 不在時受閘服務、OTA、provd 的狀態變更動詞都拒 | 真機 P18，probes §11；`gate.sh` `_bg_code`；`batman-slot:1038,1058` |
| A4 | 第三方暫存的 delta 會被我們的 commit 帶進檔案；只有 root 能暫存 | 真機 P17，probes §10；`status.go:49-53` |
| A5 | overlay 滿時 `uci commit` 回 0 而把檔截成 0 bytes | 真機 P19，probes §12 |
| A6 | helper 重啟時若 `last_op` pending 且是這次開機提交的，會重新排定重開 | `rwrite/rwrite.go:120-122,176-179` |
| A7 | dropbear 每條連線重讀主機金鑰 | 真機 P24，probes §18 |
| A8 | 執行中握著晶片的行程可以重讀公鑰 | `se608/cmds.go:36`（`PubKey`）、`chipid.go:50-53`（`nodeIDOfPub`）；⚠️ **沒有在真機上從常駐行程裡做過**，T6 是它的測試 |
| A9 | stage-1 子行程重新開晶片會撞常駐行程的鎖 | 真機 P26，probes §22；`liveid_se.go:19` |
| A10 | 認領在 6c89 上可以整條在執行中完成 | 真機 P27，probes §23（12-07 的分支程式；那份程式被駁回，但量測成立） |
| A11 | joinwatch 一次開機只做一次重開決定，讀 verdict 不讀 `converged` | `joinwatch` `run()` 的 `decided`、`jw_settled`（2026-12-11 讀的） |
| A12 | SL-2 已把要人操作的無線寫入門在源頭關掉 | `255-state-layout.md:83`、追溯表 `:142-143`；openmanetd 執行檔裡的拒絕字串（6c89 的 `/rom/usr/bin/openmanetd`）。⚠️ firmware fork 的 patch 與按鍵測試我沒讀 |
| A13 | `sl3Report` 的判斷可以在同一次開機內再跑一次 | ⚠️ **未證**：`sl3.go:139,418` 顯示它今天只被呼叫一次；它寫回報時世代號怎麼變、`r/gen` 與 HEAD 的關係沒讀完（12-08 審查 A-M1 指的地方）。實作前先讀 `rwrite` 的回報寫入，寫 T18 |
| A14 | 舊 App 配新節點（沒有鍵 5／6／8 的理解）只是句子不對 | ⚠️ **未證**：`flow.rs` 的等待邏輯是否要求先看到節點消失，沒讀。T9 涵蓋 |

測試替身：App 測試用的假節點要帶這三條真節點的拒絕——視窗內狀態變更動詞被拒（A3）、C7 的 `EBusy`、330 s 上限；來源如上。

## 12. DFD／信任邊界

碰到的邊界：**B5**（App↔provd：回覆多一個鍵 8；`status.get` 的 `last_op` 可在同一次開機內變 ok）、**B6**（provd↔helper：同一個新鍵；沒有新動詞）、
**B7**（root↔晶片：常駐行程在套用時多讀一次公鑰）、**B15**（本機其他程式↔RUNDIR、`/tmp/.uci`、helper 執行檔的 `--live-id` 參數）、
**B8**（SD 卡：不變，R 格式不變）。碰到的流程：**F1**（把節點納入組織＝認領）；之後擴到 **F6**（換 mesh 密碼）、**F12**（成員看狀態）時再各自檢查。
DFD 新增的元素：沒有新行程、沒有新 socket、沒有新的持久儲存；新增一個 RUNDIR 檔（`apply-tried`）與一個子行程參數。

## 13. STRIDE

| 邊界／流程／元素 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| B5 回覆鍵 8 | provd 可偽造回覆（R60，既有）→ App 以為已套用；App 之後讀 `status.get` 也來自 provd，同一個殘餘 | 同左 | `last_op` 在 R，有 signer_hash | 鍵 8 不含秘密 | 偽造「now」讓 App 不等重開 → App 逾時後走重連，無持久影響 | — 鍵 8 不授權任何事 |
| B6 helper 的套用程序 | 被攻破的 provd 冒充擁有者 → 認領證明由晶片比對、owner-op 由 helper 驗（R44） | 改 body → 簽章／雜湊不符 | 同上 | 視窗內 `status.get` 不多給欄位 | 連發請求佔住 `helper.flock` → 既有的連線速率限制；視窗有界 | provd 不能觸發套用以外的任何寫入；套用內容只來自已提交的 R |
| B7 晶片（步驟 4） | 開機後被換掉的晶片 → 當下重讀公鑰，id 不符 → F → 重開 → `f5 identity`（R101） | — 只讀 | — | 公鑰不是秘密 | 晶片不回 → F → 重開（不停在視窗） | — |
| B15 本機非 root 程式 | — RUNDIR 是 root 0700、`/tmp/.uci` 必須 root 0700（`status.go:49-53`） | 寫不到封印、verdict、`apply-tried` | — | 讀不到 | 不能讓前置失敗（暫存檔寫不進） | — |
| B15 本機 root 程式（我們自己的錯、其他 root 腳本） | — root 已是全部 | 視窗前暫存 delta → 前置擋下 → 走重開（S11 的讀回再擋一次）；視窗內改檔 → `h1≠h2` 讀回不過 → F | — | — | 反覆暫存 → 永遠走重開＝今天的行為 | — |
| F1 認領流程 | 拍到 QR 的人先認領（既有殘餘，R 既有條目，不變） | 視窗內斷電 → R110：下次開機不是舊的就是完整的新狀態 | `last_op` | 回覆裡的 root 密碼經 B5（R43：provd 看得到，既有殘餘） | 讓認領永遠退回重開（上面那一列） | 判定在執行中放寬：只在「新一代＋讀回通過＋判定擁有者確認 V0 未變」時，且新一代只有擁有者簽的 op 寫得出來 |
| 新元素：視窗 S3 | — | 視窗內 verdict 仍是舊的、`converged` 不在 → 沒有讀者會照新判定行動 | — | 步驟 7–8 之間新 AP 可能已在空中而服務仍鎖（保守） | 視窗 ≤ 120 s；失敗 → 重開 | 見上 |

## 14. 安全

- **資產**：節點的控制權（誰是擁有者、root 存取）、無線秘密（AP／mesh 金鑰）、可用性（節點留在網上）、判定的完整性。
- **攻擊者逐一**：
  - 遠端攻擊者（RF 範圍內）：沒有新的對外介面；視窗內新 AP 可能比服務早幾秒上線，AP 金鑰是 R 裡的新值，不是預設值。
  - 本機無特權程序：碰不到 RUNDIR、`/tmp/.uci`、helper socket 以外的東西；helper socket 的對端檢查不變（B15）。
  - 被攻破的元件（provd、openmanetd、租戶容器）：provd 見 §13；openmanetd 寫無線的路徑在 #255 映像回 `FailedPrecondition`（A12）；容器碰不到 RUNDIR。
  - 被移除的成員／管理員：認領只在 F1；不相關。
  - 實體取得（拿走節點或 SD 卡）：R 格式與卡上內容不變；晶片被換 → 步驟 4。
  - 供應鏈：沒有新的相依套件。
  - 我們自己的錯誤（操作錯誤、其他腳本）：見 §13 B15 root 那一列；手動執行 `converge` 要拿鎖。
- **攻擊面變化**：新的輸入只有兩個——stage-1 子行程的 `--live-id`（只有能執行 helper 的本機 root 給得出來；格式錯 → f5）與回覆鍵 8（輸出，不是輸入）。沒有新的埠、動詞、設定鍵、環境變數。
- **特權**：套用程序以 root 跑在 helper 常駐行程裡（本來就是 root，因為要寫 shadow、uci、掛 p5）。它不對較低權限者可寫的路徑做事：
  RUNDIR 與 `/tmp/.uci` 的擁有者與權限在使用前檢查（既有的 `checkRunDir`、`status.go:49-53`）；無線檔的 sha 取檔前後兩次（TOCTOU：`h1==h2`）。
  被攻破的 provd 能讓它做的事：只有「把已經由擁有者簽章提交的那一代套用」。
- **秘密**：沒有新的秘密、沒有新的存放位置。套用時秘密經過的路徑與 S11 相同（R → `uci batch` → 無線檔 0600）。⚠️ 12-08 安全審查 MAJOR-7：
  `uci commit` 重建無線檔的那一刻權限由 uci 決定，之後才被 `secure` 改回 0600——開機時沒有別人在跑，執行中有。T19：量 commit 後、`secure` 前檔案的模式；
  若不是 0600，改成先設 umask 077 再呼叫 uci（實作細節，有測試）。不進 log、不進 URL。
- **失敗模式**：fail-secure。任何失敗 → 判定不放寬、`converged` 不寫回（服務 fail-closed）、重開由 S11 重新判定。沒有 fail-open 的分支。
- **驗證（負向測試，每一條都要在沒有對應控制時失敗）**：
  - NT1：讀回失敗（測試縫讓 `Verify` 回錯）→ 判定**沒有**變成 valid、服務沒起來、節點重開。負對照＝12-08 分支的程式在同一個縫下公布了 valid。
  - NT2：視窗前由 root 暫存一筆 `mode=sta` 的 iface → 前置擋下 → 走重開；重開後該 iface 不在空中。
  - NT3：視窗內 identity 旗標被立 → 不公布 valid。
  - NT4：`--live-id` 給另一顆晶片的 id → stage 1 回 f5 → 不公布、重開。
  - NT5：非 root 程序嘗試建立 `/tmp/.uci/wireless`、寫 `RUNDIR/apply-tried`、連 helper socket 送 `claim.verify` → 全部失敗。
  - NT6：試用槽內認領 → `EBusy`，不進視窗。
  - NT7：視窗內第二個開／改 → `EBusy`。
  - NT8：視窗內殺掉 helper → 重開，重開後是已認領；判定在重開前沒有放寬。
- PR 前另外跑 `/security-review`；它不取代這一節。

## 15. 基準文件更新

設計**凍結時**一起改（公開複本隨合併設計的 PR）：

| 基準 | 改什麼 |
|---|---|
| 節點狀態圖 `lifecycle-states.md` | 改成：`:148`「判定在一次開機裡只會變嚴」→「判定跟著 R 的世代走：只有套用完新一代、讀回通過，才由 S89 公布新判定；同一代之內只會變嚴」；§5 T3 的提交點／斷電欄加上「執行中套用；失敗退回重開」；修改紀錄加一筆 |
| 威脅模型 `255-threat-model.md` | 新增：R101 的執行中情況（步驟 4）、R110 的視窗內斷電、B15 的 `--live-id`；R60 不變；§10 殘餘風險加上「S5 類死路要人拔電」 |
| 安全架構 `security-architecture.md` | 改成：I-4 的 #255 那一列加上「套用可以發生在執行中，交易性質不變（R 的提交是唯一提交點）」；不變量本身不改 |
| 元件階梯圖 | 新增 L1–L4；既有的認領階梯標成「reboot 模式」 |
| `255-state-layout.md` §6／§6.1（`:62,:71,:80,:83`）、`gate.sh:27-31` 的註解、`node/node.go:239-241`、`converge/converge.go:529-532`、`255-sl3-write-side.md` §4／§5（回覆鍵 8、同開機回報）、`255-state-layout-trace.md:135`（`TestSetVerdictOnlyStricter`、`TestS89NoRuntimeRetry` 的斷言） | 明文改寫；追溯表先改、測試跟著改 |
| openmanetd 的拒絕訊息（firmware fork 的 patch） | 「they apply after a reboot」改掉 |

## 16. 12-08 兩份審查的 12 個 BLOCKER 對照

| BLOCKER | 本設計 |
|---|---|
| A-B1、B-3 讀回失敗後公布 valid／失敗沒有上鎖 | 步驟 6 的回傳值就是步驟 8 的輸入；F 不公布、不寫回 `converged`；NT1 |
| A-B2、B-1 第二個判定寫入者、繞過 `converged` 視窗 | §2：只有 S89 判定擁有者寫；步驟 3 一定移除 `converged` |
| A-B3 提交與套用之間當機 | 一定寫 pending；`rwrite.go:120-122` 重新排定；NT8 |
| A-B4 失敗時刪掉 `RUNDIR/r` 而判定仍 valid | 這一版只從 f1 進入（`r` 本來就不在）；F 之後 `converged` 不在，沒有讀者照判定行動；擴到 valid 起點的動詞時這一列要重新檢查（§17） |
| A-B5、B-6 「不寫無線」是從一台節點讀來的、沒有東西擋 | 不存在這個前提：每次都是完整交易 |
| A-B6 退路的重開也失敗 | S5，fail closed；§8 死路 |
| B-2 身分用快取 | 步驟 4；NT4 |
| B-4 掛 p5 沒拿鎖 | 全程 `helper.flock`、用 helper 的 `p5Mount` |
| B-5 暫存夾帶 | 步驟 0；NT2 |

## 17. 待決與已知不足

- **D3 專利**（擁有者）：§1。
- **這一版只證明 f1 → valid**。從 valid 起點的動詞（改 AP、入網）會多出三件事要設計：舊設定的電台要先放下再起（P11：等 netifd 安定後才 down）、
  `RUNDIR/r` 在視窗內短暫不在、手機若是連在被改的那個 AP 上會斷線。這些不在 v1。
- A8、A13、A14 與 §9 的一處 ⚠️ 還沒有證據；它們各有測試（T6、T18、T9、T11），其中 A13 要在寫程式前先讀完。
- 追溯表（每個狀態、轉移、契約、擁有權規則、安全主張各一列，對到 T1–T19、NT1–NT8）在設計凍結後、寫產品碼之前建立。
