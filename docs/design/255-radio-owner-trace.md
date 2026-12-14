# #255 執行中套用（電台單一管理）— 追溯表

2026-12-11。上一層：`255-radio-owner-design-v3.md`（已凍結）。再上一層：#255（v2.0-2）、#75。
規則：設計的每個狀態、轉移、失敗類、契約、擁有權規則、安全主張各一列，對到證明它的測試；沒有測試的列是缺口，**先寫測試（並在現行系統上記下負對照）再寫產品碼**。
設計改了，先改這張表。

**種類**：單元＝Go／Rust／Dart 的單元測試（進每日驗證）；節點＝真機（6c89 晶片映像；檔案映像與兩台的項目要 47ee）；手機＝S20 上的 App。
**狀態**：除標「**單元已有**」的列以外都是「缺」。「單元已有」＝單元測試已寫、已通過，負對照（拿掉對應的那一行程式）已跑過會失敗；同一列的節點部分仍缺。「負對照」欄是這個測試在沒有對應控制時必須失敗的樣子；標「今天」的可以現在就在現行映像上記下來。

## A. 需求與驗收

| # | 設計的陳述（出處） | 測試 | 種類 | 負對照 |
|---|---|---|---|---|
| A1 | 六個開／改動詞不重開就生效（§0） | T1-claim、T1-join、T1-switch、T1-ap、T1-country、T1-silence-exit：boot id 前後相同、`last_op=ok`（或 isolated／ok(silent)）、那一列顯示讀回的值 — **節點已有（認領，晶片節點，n＝1，2026-12-11，probes「第一次真機」）**：boot id 不變、f1→valid、reported ok、400 s 內不重開、重開後開機流程無改寫；其餘五個動詞與手機端缺 — **節點已有（改 AP，晶片節點，2026-12-11，probes「第二次真機」）**：四種情況各一次不重開；手機端缺 | 節點＋手機；join／switch 兩台 | **已記（2026-12-11，`255-radio-owner-probes.md`「A1」）**：改 AP、認領各一次，節點重開、約 42–45 s 回來；改國碼、結束靜默從 App 送不出來，入網、換金鑰缺第二台——這四個還沒有實機的負對照 |
| A2 | 驗收上限：認領、結束靜默 ≤ 10 s；改 AP、改國碼 ≤ 20 s；`converged` 不在 p95 ≤ 10 s；join ≤ 20 s 到 mesh 介面起來（§16） | T1 每個動詞 n ≥ 5 的計時，原始輸出附 PR | 節點＋手機 | 超過即不通過 |
| A3 | 任何失敗退回「重開 → S11 → 回報」，結果與今天相同（§0、§5.2） | T2-F0、T2-F1、T2-F2：各注入一次 → 重開 → 新的一代生效、`last_op` 正確 — **節點已有（F2，改 AP，n＝1）**：hostapd 起不來 → 30 s 後不公布 → 重開 → 開機流程套用、回報 ok | 節點（測試縫） | 拿掉 `RebootNow` → 節點停在 `converged` 不在 |

## B. 擁有權（§2）

| # | 規則 | 測試 | 種類 | 負對照 |
|---|---|---|---|---|
| B1 | verdict／`converged` 在執行中只由握 `verdictMu` 的兩個入口寫 | NT-c；`TestSetVerdictOnlyStricter` 加斷言 — **單元已有**：`TestSetVerdictRefusedWhileNotConverged`、`TestSetVerdictWaitsForTheTransaction`、`TestBootRefusedWhenThisBootHasAVerdict`（`converge/runtime_test.go`） | 單元 | 今天的 `SetVerdict` 在 `converged` 不在時會寫回（今天可記） |
| B2 | 手動 `--converge` 在這次開機已有 verdict 時拒絕 | NT-k — **單元已有**：`TestBootRefusedWhenThisBootHasAVerdict`；節點部分缺 | 節點（6c89：先做單元） | **已記（2026-12-11，probes「NT-k／B2」）**：valid 的晶片節點被寫成 `f5 identity-lost`、root 欄上鎖、`r/` 被刪 |
| B3 | 上膛計時只由 `rwrite.Store` 擁有：`Apply` 上膛、`Extend` 一次、`RebootNow`、`Report` 成功即解除；擊發後 `Extend`／`Report` 拒絕 | T13 — **單元已有**：`rwrite/deadman_test.go` 全部 13 個 | 單元 | 不解除 → 成功後仍重開；不上膛 → NT-m。**已跑**：12 個改壞的版本各自讓對應測試失敗 |
| B4 | `helper.flock` 只包碰 p5 的步驟；唯讀動詞最多被擋約 9 s；`status.get` 不被擋 | T4 | 節點 | 全程握鎖 → `info.state` 逾時、provd ctl 重連 |
| B5 | `applying` 為真時其他狀態變更動詞 `EBusy`；同一個請求重送由 C9 回同一個答案（含鍵 8） | NT-g、T-dup；**單元已有**：`TestRuntimeApplyingRefusesStateChanges`（2026-12-14 補上 `time.set`，帶合法的鍵 1：負對照＝把 `time.set` 從 `stateChanging` 拿掉 → `time.set while applying: 6 (want EBusy 7)`） | 單元＋節點 | 沒有旗標 → 回 `EState` |
| B6 | `RUNDIR/r` 的讀者只有 helper | grep 測試（腳本裡不得出現 `RUNDIR/r`） | 單元 | — |

## C. 契約與讀者（§3）

| # | 介面／讀者 | 測試 | 種類 | 負對照 |
|---|---|---|---|---|
| C1 | 回覆鍵 8：helper 寫；provd 兩條路徑都轉送（`claim/finish` 整包、其他經 `withSL3`） | T10a、T10b | 單元（provd） | `withSL3` 不加 8 → 非認領動詞收不到 |
| C2 | App 讀鍵 8：轉圈而不是「重開中」；夾 [30,600]；過後再等鍵 6 才「請斷電重開」 | T9-key8（Rust `flow`＋Dart，三個建置） | 單元 | 今天：App 不認得鍵 8 |
| C3 | App 讀 `status.get` 鍵 10 `last_op`（新的讀者）；`E_RATE` → 下一個 tick | T9-lastop；假節點帶 provd 1/s、helper 配額 | 單元 | 假節點不限流 → 測不到 |
| C4 | `last_op` 離開 pending 之後 `settings.get`／`status.get` 是套用後的值 | T17-cache | 節點 | 不重讀快取 → 讀到舊名稱 |
| C5 | 視窗內的拒絕碼：`EBusy`；helper 重啟後 `EState` | NT-g | 單元＋節點 | — |
| C6 | `--stage1 <root> <work> --live-id <hex>`；S11 不帶 | NT-j、T6 | 單元＋節點 | 給錯的 id → 必須 f5 |
| C7 | verdict 同開機放寬後每個讀者的行為（gate、joinwatch、meshled、batman-slot、autocommit、halow-status、`ccRound`、`qr`） | T7、T17 | 節點 | — |
| C8 | 認領後 firstload、guardian、tailscale、rpcd、dockerd 的啟動順序與結果；openmanetd 設定檔不變 | NT-n | 節點（要有 baked tar 的卡） | 不呼叫 firstload → payload 到下次重開才載入 |

## D. 程序的每一步（§5）

| # | 步驟／規則 | 測試 | 種類 | 負對照 |
|---|---|---|---|---|
| D1 | H2：`/tmp/.uci` 由 helper 確保是 root 0700 且無暫存；degraded 開機 → 重開模式 | NT-d（H2 前）、NT-e、T-degraded — **節點已有（H2 前的暫存，認領，n＝1）**：有暫存 → 重開模式，紀錄寫明原因；單元：`TestUCISaveDirIsMadeBeforeItIsTrusted`、`TestUCISaveDirRefusals` | 節點＋單元 | 不先建目錄 → 非 root 建得出（Q12 已量：libuci 會讀） |
| D2 | H3：提交＋pending＋上膛（起跑延遲＋T_WIN） | T13、NT-m — **單元已有**：`TestDeadManFiresWhenNobodyReports`；節點部分缺 | 單元＋節點 | 不上膛 → 卡住時停在 `converged` 不在（單元：不上膛 → 測試失敗，已跑） |
| D3 | H4：起跑延遲 0（計畫不動無線檔）／3 s／switch 20 s | T-delay；T1-ap 手機連在節點 AP 上 | 單元＋手機 | 0 s 改 AP → 回覆被切斷 |
| D4 | A1–A4：V0∈{f1,valid}、等安定、重讀晶片、移除 `converged` 與封印 | T2-F0、T6、T16 — **單元已有**（順序與拒絕的起點）：`TestRuntimeRefusedStarts`、`TestRuntimeFailsBeforeTheWindow`、`TestRuntimePublishes`；節點部分缺 | 節點 | 單元：接受任何起點／不移除 `converged`／不移除封印，各自讓測試失敗（已跑） |
| D5 | A5：stage 1 在子行程、8 s、握 `helper.flock`、卸載重試、`Pdeathsig` | T11、NT-j；單元（逾時、輸出不是一行） — **單元已有**（只試一次、握鎖、只換成「內含這個 op 的 valid」）：`TestRuntimeStage1Failures`；8 s、卸載重試、`Pdeathsig` 屬 helper 那一塊，缺 | 單元＋節點 | 單元：不查 op／接受非 valid／不握鎖，各自失敗（已跑） |
| D6 | A6：第二次暫存檢查不過 → F0（不上鎖、不 commit） | NT-d（H2 後、A6 前） — **單元已有**：`TestRuntimeStagedBeforeKeysIsF0`；節點部分缺 | 節點（valid 成員；測試縫） | 改回 `lockDown` → 重開後 delta 在檔案裡 |
| D7 | A7：只用讀回的第一段；不過 → F1 | NT-a、NT-d（batch 後、A7 前） — **單元已有**：`TestRuntimeKeysAndReadBackFailures`（沒有任何 f5 的 keys／verify 呼叫）；節點部分缺 | 單元＋節點 | 12-08 分支的程式在同一個縫下公布了 valid |
| D8 | F1：只鎖存取檔、不下 `uci commit`、封印不在 | NT-h、NT-d — **單元已有**：`TestLockAccessFiles`；節點部分缺 | 節點 | — |
| D9 | A8：不同才 reload；E 裡沒起來的逐支 `wifi up`；AP SSID／mesh id／batman-adv hardif；金鑰改到的電台要有設定檔雜湊改變；不在 E 的以核心為準放下 | T5、NT-q、NT-r、NT-s、T16 — **單元已有**：`radiostep_test.go` 9 個測試（18 個負對照）；真機只驗過認領的形狀（E＝一支沒有介面的電台、不 reload） — **節點已有（AP 那支電台，n＝1）**：reload、SSID、金鑰改了設定檔雜湊會變、`wifi down` 過的電台被叫起來；mesh 與「不在 E 的電台」真機缺 | 節點＋手機 | NT-s：讓 reload 不重跑 setup → 必須 F2 |
| D10 | A9：重驗 (a)–(f) → `Extend` → 寫 verdict 與 `converged`；只允許 f1→valid、valid→valid | NT-b、NT-c、T13 — **單元已有**：`TestRuntimeTailVerifiesStoredValues`（(a)–(f) 與第二次雜湊共 10 例）、`TestRuntimeFiredPublishesNothing`、`TestRuntimePanicIsAFailure`、`TestRuntimeRadioFailureIsF2` | 單元 | 上鎖設定被封印的狀態 → (f) 必須擋下。**已跑**：(a)–(f) 與第二次雜湊各關掉一次，各自讓對應的例子失敗 |
| D11 | A10：非 payload 服務 → firstload → guardian；每個 exec 20 s、整步 60 s | NT-n、NT-m | 節點 | 讓一個 init 腳本卡住 → 20 s 後其餘照起 |
| D12 | A11：`sl3Judge` 同一個函式、每 1 s、牆上時間 120 s；`joined` 的時戳晚於 A8；work==head 由「內含這個 op」決定 | T18（單元：`Audit` 插一代仍 ok；舊的 JOINED 不算）；T1-join — **單元已有**（每 1 s、牆上時間 120 s、ok 即停）：`TestApplierJudgeIsBoundedByWallTime`（`helper/applier_test.go`）；`joined` 時戳與 work==head 的部分缺 | 單元＋兩台 | 用舊的 JOINED → 假的 ok |
| D13 | A12：`Report` 成功解除上膛；寫不進 → 計時到重開 → 下一次開機回報 | NT-l — **單元已有**：`TestReportDisarms`、`TestReportNotWrittenStaysArmed`；節點部分缺 — 另有 applier 端：`TestApplierReportNotWritten`、`TestApplierPublishesAndReports` | 單元＋節點 | 不解除 → `TestReportDisarms` 失敗（已跑） |
| D14 | §5.5：身分載不起來的分支補排重開；與 `Open` 的補排互斥 | NT-p；單元（`ensureIdentitySE` 回錯、HEAD pending 本次開機 → 重開已排） — **單元已有**：`TestPendingStartupOrdersTheReboot`、`TestPendingStartupOnlyForThisBootsPendingChange`；節點部分缺 | 單元→節點（晶片映像） | 沒有 §5.5 → 停在 S-helper-idle |

## E. 狀態、轉移、循環、死路（§8）

| # | 狀態／轉移 | 測試 | 種類 |
|---|---|---|---|
| E1 | S2→S3a→S3→S3j→S2（成功） | T1 全部 | 節點 |
| E2 | S2→S4（H2 不過：重開模式） | NT-d、NT-e | 節點 |
| E3 | S3a／S3／S3j→S4（失敗、計時到、helper 重啟） | T2、NT-m、T11、NT-p — **單元已有**（失敗與 panic → 重開）：`TestApplierFailureOrdersTheReboot`、`TestApplierPanicOrdersTheReboot`；節點部分缺 | 節點 |
| E4 | 重開後不再嘗試執行中套用（`commit_boot_id` 不是這次開機） | T2 的每一項確認只重開一次 | 節點 |
| E5 | S4→S5／S5′（重開失敗兩次；Store 不在的分支只記 log） | T13 — **單元已有**：`TestRebootNowFailsTwice`（Store 在的分支）；Store 不在的分支：`TestPendingStartupGivesUp` | 單元（`RebootOrFail` 的假重開） |
| E6 | S5′ 的出路：拔電；reset 長按（A17） | T13-真機 — **真機 47ee 2026-12-14**（`batman-slot reboot` 暫時換成回 1 的包裝 → `failed(reboot)`、App 三處「請將節點斷電重開」→ 包裝移除後重開；另一次插座斷電 420 秒 → 節點頁「重開後還沒回來」→ 回來後「正常」；`255-radio-owner-probes.md` 第 1 批） | 節點 |
| E6b | S5／S5′ 之後的那一次開機回報結果：`failed(reboot)` 是前一次開機寫的 → 跟 `pending` 一樣由 S89 判定、寫回（ok／isolated／failed(…)）；寫的那一次開機不回報（2026-12-14 真機發現：之前一直留著 `failed(reboot)`，App 在節點已重開後仍寫「請將節點斷電重開」） | **單元已有**：`TestFailedRebootIsReportedAtTheNextBoot`（負對照：`report.go` 的 `owed` 只認 pending → 失敗；同一次開機 helper 重啟後也不回報）；`TestFailedRebootAsSeenAcrossTheReboot`：回報寫回之前（S89 最多判 120 秒）狀態鍵 10 說 `pending`、`Facts` 算成等回報（不進維護模式／OTA），寫的那一次開機仍是 `failed(reboot)`（負對照：鍵 10 照存的值 → `key 10 "failed(reboot)" (want pending)`；`Facts` 只認 pending → 失敗；審查發現 1、2）；真機 47ee 2026-12-14：修好的 helper 一啟動就 `settings generation 239 reported ok`，App 由「請將節點斷電重開」變「已連上隊伍網路」 | 單元＋節點＋手機 |
| E7 | 每一步斷電 → S11 套用已提交的一代 | T14 | 節點（47ee 的 Shelly） |

## F. 生命週期（§6）與依賴元件（§9）

| # | 路徑／依賴 | 測試 | 種類 |
|---|---|---|---|
| F1 | 試用槽、OTA 已 arm：不進 | T12（既有）＋新斷言 | 單元 |
| F2 | 降版到沒有本設計的版本：R 照常讀 | 既有的 R 相容測試 | 單元 |
| F3 | provd 重啟 | T15 | 節點 |
| F4 | netifd 重啟／不回 | T16、L9 | 節點 |
| F5 | 晶片不回應 | T6 | 節點（測試縫） |
| F6 | p5 唯讀／掛不上 | NT-l；單元 | 單元 |
| F7 | 檔案映像與晶片映像各一次 | T1、T11 在兩種映像 | 節點（檔案映像等 47ee） |
| F8 | 視窗內：服務閘門、無線閘門、OTA commit、joinwatch、meshled、hotplug／mesh11sd | T3、T5、T8 | 節點 |
| F9 | joinwatch 的兩個時機（最壞多一次重開） | T8、T8-join | 節點；兩台 |
| F10 | 手機連在被改的 AP 上 | T1-ap（經節點 AP 連線） | 手機 |

## G. 安全主張（§13、§14）

| # | 主張 | 測試 | 負對照 |
|---|---|---|---|
| G1 | 讀回不過不公布 | NT-a | 12-08 分支 |
| G2 | 公布的尾端自己重驗，不靠上一步的回傳值 | NT-b — **單元已有**（同 D10） | 每一項各拿掉一次（已跑） |
| G3 | 只變嚴的入口不會在視窗內把 `converged` 寫回 | NT-c — **單元已有**（同 B1） | 今天的 `SetVerdict`（已跑：拿掉拒絕 → 測試失敗） |
| G4 | 暫存的 delta 不落地（H2 前、H2–A6、batch–A7 三個時點） | NT-d | F1 用完整 `lockDown` |
| G5 | 非 root 放不進 delta | NT-e | helper 不先建目錄 |
| G6 | 無線檔在 commit 當中不對 group／other 可讀 | NT-f（Q13 已量：暫存檔與結果都是 0600） | — |
| G7 | 執行中的身分是當下重讀的 | NT-i（測試縫）、NT-j | 用快取的 id |
| G8 | 非 root 碰不到 RUNDIR、helper socket | NT-o | — |
| G9 | 靜默中沒有電台上空中 | NT-q | 先留一支在空中 |
| G10 | 新的秘密真的在用 | NT-s（Q10 已量前半；手機那一半未量） | reload 不重跑 setup |
| G11 | 秘密不進 log、argv、URL | 既有的 log 掃描測試加執行中路徑 | — |

## H. App 顯示（§10b）

| # | 規則 | 測試 | 種類 |
|---|---|---|---|
| H1 | 原地顯示：套用中那一列轉圈、舊值留著；完成換成讀回的值；沒有成功視窗 | T9-wifi、T9-country、T9-claim、T9-join、T9-rekey（Dart 畫面，三個建置；每個畫面最多一個實心按鈕、字從 `Btn` 表） | 單元 |
| H2 | 顯示的值來自套用後的節點讀取，不是送出的值 | T9（假節點回不同於送出的值 → 畫面顯示假節點的值） | 單元 |
| H3 | isolated 顯示「已設定，附近還沒有其他節點」，不是失敗 | T9-join | 單元 |
| H4 | 斷線 →「重新連線中」並自己重連；`EBusy` → 按鈕暫時不能按 | T9、T1-ap | 單元＋手機 |
| H5 | 鍵 8＋鍵 6 過後 →「請將節點斷電重開」 | T9-key8 | 單元 |
| H6 | 整條在手機上走一次（每個動詞） | T1 | 手機 |

## 還不能做、原因

| 項目 | 等什麼 |
|---|---|
| T1-join、T1-switch、T8-join、A18 | 第二台節點（47ee，現在由 #174 使用） |
| 檔案映像的 T1、T11、T14 | 47ee |
| NT-n | 有 baked tar 的卡 |
| NT-s 的手機那一半、T1-ap、T9 的真機部分 | S20（今天由 #174 使用） |
| `silence.exit` 的手機測試 | App 還沒有入口（P23） |
