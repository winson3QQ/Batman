# #255 state layout：規格 → 測項 追溯表

依據：`docs/design/255-state-layout.md`（凍結 2026-11-30；SL-2 部分修訂後再凍結 2026-12-01，§6.1）與生命週期狀態圖 v4.5。
規則（使用者 2026-11-30）：設計凍結 → 拆成這張表 → 沒有測項的列先寫測項並記負向對照 → 才寫產品程式。對不到表上任何一列的測項不算涵蓋；設計一改，先改這張表。

狀態：**H** 已在 harness（#450）；**M** 維護者保管的測項，修正出貨後公開；**現** 既有測項，v2.0 映像上要重跑；**新** 要新增；**缺** 這張表找到的缺口（N34 起）；**—** 不在 v2.0。

## 1. 狀態
| 規格 | 測項 | 狀態 |
|---|---|---|
| 出廠（HEAD=factory）、第一次開機 | N18 | 新 |
| F1 未認領：上鎖、不寫 R | N4、N12、N18、sl-verdict | 新、M、新、H |
| F3 / F4 有效 | sl-verdict、N12 | H、M |
| F3-li 上鎖未完成 | `TestRealHelperClaimAuthReplay`；PV2 P31／P34／P36（2026-12-14 起取代 v1.6 的 claim.replay 單元，見 `255-v16-retire.md`） | 現 |
| F5 凍結 | N9 + §2 | 新 |
| F6 恢復原廠中 | N7 | 新 |
| F7 v1.6 轉換中 | N8 | —（v2.0 不做：使用者 2026-12-01 拿掉 v1.6 轉換） |
| F8 格式升級 | N17（提高 n、舊映像判太新） | 新（轉換程序等第一次改版） |
| F2、FM、F9 | — | v2.3 / #13 |
| 報廢 | app 流程 | — |

## 2. F5 的原因
| 原因 | 測項 | 狀態 |
|---|---|---|
| 讀不到、不存在、壞掉、太新 | N3（離線映像）、N17；真機 build 46（47ee，2026-12-01）故障注入：p5 掛不起來 → `f5 unreadable`；R 的世代目錄不見 → `f5 broken`；世代檔換成 FIFO → `f5 unreadable`、開機沒卡住；三案 p5 都沒被改寫（md5 相同、寫入 0） | 新；真機 ✅ |
| 身分不符 | N3；真機 **N34**（兩台交換卡片；只對晶片節點有意義：檔案節點的身分就是卡上的 node_id，換卡永遠相等） | 新、缺 |
| 身分讀不到 | N3 `TestFileNodeIDUnreadableIsIdentityLost` | ✅（負向對照紀錄由維護者保管） |
| 內部錯誤 | N9 | 新 |
| 晶片沒回應、永久壞掉 | **N35**（I2C 故障注入） | 缺 |
| v1.6 legacy | N8 | —（v2.0 不做：使用者 2026-12-01 拿掉 v1.6 轉換） |
| bypass | **N4b** `TestBootBypass`；真機 build 46（47ee，2026-12-01）：`batman_bypass=1` → `f5 bypass`、converge 不讀 R、helper 不寫、p5 寫入 0 | ✅ |
| 出廠不可信 | N21；真機 build 46（47ee，2026-12-01）：p5 只有 v1.6 紀錄、p6 見證 claimed → `f5 factory-untrusted`，p5 沒被改寫、見證第 3 欄不變 | 新；真機 ✅ |
| p6 壞 | N27、**N36**：§12（T4、T5、T6、T6b、T11；節點 D4、D5） | 新；離線 ✅，節點見 §12 |
| 轉換殘缺 | **N25b**（TF 在 mkfs 與 HEAD 之間斷電） | 缺 |

## 3. 旁支狀態
| 規格 | 測項 | 狀態 |
|---|---|---|
| S-slot | N9、N23、N26 | 新 |
| S-ota | N24、N26、N33 | 新 |
| S-stage | N6、N13、N19 | 新 |
| S-p6 | N20；SL-4 §12（T1、T8、T16：掛載選項、目錄權限、形狀不對就拒絕） | 新 |
| S-chip | N35 | 缺 |
| S-pwr | N6、N7、N13；P2' 真機 build 46（47ee，2026-12-01）：Shelly 真斷電 16/16，每次斷電時 R 正連續提交，開機一律 valid、世代不倒退、`e2fsck -n` 乾淨 | 新；P2' ✅ |
| S-bench | N17、N4 | 新 |
| S-bypass | N4b | ✅（見 §2） |
| S-joinwatch（F1、F5 不重開） | **N37** | 缺 |
| S-root（不防） | 不測；文件照實寫 | — |

## 4. 轉移
| 轉移 | 測項 | 狀態 |
|---|---|---|
| T1 燒錄 | #255 晶片 PR | — |
| T2 第一次開機 | N18 | 新 |
| T3 認領 | ROT A1 T1-claim（真機）、PV2 P50／P51、N21、N31（v1.6 的 claim 系列已退役，`255-v16-retire.md`） | 現、新 |
| T4 加入 / 離開 | N70 `TestS4LeaveKeepsCfgN70`（真機）、13R I-1、ROT T1-join（缺）、N13（v1.6 的 join／leave 系列已退役） | 現、新 |
| T5 加減主人 | — | #95 |
| T6 改設定、關電台 | 既有 settings 系列、N11 | 現、新 |
| T6n 網路更新 | N54 `TestS5UpdateStoresPendingN54`、N59、N71、13R I-2、V1 `TestCountryKeptWhileMember`、N32（v1.6 的 net-update 系列已退役） | 現、新 |
| T7 自動重置 | — | #402 |
| T8 恢復原廠 / 轉讓 | N7、N16、N30 | 新 |
| TF 重做 p5 | N25、N25b | 新、缺 |
| TP、TA、TL、TS | app / #13 / #95 | — |
| T9 有效 → F5 | N3、N9 | 新 |
| T11 重燒、換卡 | N18（晶片 QR 部分屬 #255 晶片 PR） | 新 |
| TM0 維修 | 文件照實寫 | — |
| TR 離線後回來 | N71 `TestS5ChainThroughPendingN71`、N57（v1.6 的 net-update 系列已退役） | 現 |
| T15 OTA | N17、N23、N24、N29、N33 | 新 |
| T16 v1.6 轉換 | N8 | —（v2.0 不做：使用者 2026-12-01 拿掉 v1.6 轉換） |
| T23 擋舊槽 | N23 | 新 |
| T18、T19 換晶片板、插別台卡 | N34 | 缺 |
| T21、T22 報廢 | app 流程 | — |

## 5. 介面契約
| 契約 | 測項 | 狀態 |
|---|---|---|
| RUNDIR `verdict`、`converged`、`wireless-verified`、`closed` | sl-verdict、N28、N40 | H、新 |
| root 通道（權限、固定訊息集合） | N15（權限）、**N38**（未知訊息拒絕） | M、缺 |
| `reset-progress`、`lkg` | N7、N11、N14 | 新、H（N14）：真機 build 46（47ee，2026-12-01） `bchk_sl_boot_nowrite_255` PASS（穩定 608 s，p5 寫入 0）；負向對照 v1.6 FAIL（440）。⚠️ PR 2 的 v1 開機協調在 p5 缺 v1.6 紀錄時仍寫 p5（真機重現 440），PR 3 移除 v1 開機協調時修，這次的重現當負向對照 |
| p6 `prov-state` 寫入規則 | N21 | 新 |
| `batman-storage.crit` | N36：§12（寫入 T4–T6b、T17；讀者 T11、T14、T20、T21） | 離線 ✅ |
| `release-min-version`（缺或變小 → build 失敗） | N23；建置檢查 | 新、缺 |
| R 格式版本 n | N17 | 新 |
| p1 標記 | N9 | 新 |
| RUNDIR 在 S11 由 converge 建立（/tmp 每次開機是空的） | `TestBootCreatesMissingRunDir`；真機：已提交槽第二次開機（47ee build 40） | 新 |
| 依判定行動的讀者讀「已定案」：verdict → 這次開機的 converged → 再讀 verdict 一致，否則 f5 not-converged（node、S89） | `TestReadSettled`、`TestReadSettledRace`、`TestNodeWiringReadsSettled`、`TestS89RetriesWhenNotConverged` | 新 |
| p5 每個檔：一般檔、≤ 1 MiB、不跟隨 symlink、不阻塞；掛載 nosymfollow | `TestHostileFilesAreUnreadable`（symlink、FIFO、大檔）；nosymfollow 在真機掛載驗 | 新 |
| 驗得過雜湊但解不開的世代 = f5 broken（不重試） | `TestStage1ChildUndecodableGenIsBroken` | 新 |

## 6. 擁有權
| 規格 | 測項 | 狀態 |
|---|---|---|
| 只有 helper 掛 p5、寫 R | **N39** | 離線 ✅ `tests/sl3/rootfs-lint-255.sh`（只有 helper 以讀寫掛 p5；唯讀掛 p5 只限 95 / chanfix 的 v1.6 分支；沒有 batman-config-save；Go 的 Mount 只在 helper 的 R 掛載與 converge 的唯讀掛載；寫 shadow 的程式清單），負向對照 0469e4f FAIL；真機見 §9 S7 列 ；✅ 真機 S7（02 真新卡 + 47ee，最終映像 a9f883c / firmware d51b150，2026-12-02）：最終映像的真 rootfs 3580 檔 lint PASS（OpenWrt 的 preinit / 10_migrate-shadow 列入 shadow 白名單，S11 之前） |
| converge 是承載鍵最終寫入者 | N5、N22 | H、新；真機 build 46（47ee，2026-12-01） `bchk_sl_drift_255` 6/6；root 欄位被清空後重開寫回 `!` |
| 上鎖節點的無線秘密只有 converge 寫 | 同上兩列；`TestUCILockedRemovesEverySecret` | 新 |
| `prov-state` 第 3 欄只有 helper 在認領 / 提交後寫；99zz 的對帳照抄、沒有行不建立（f7 拿掉，2026-12-01） | `TestProvStateWitnessKeptByV1Writers`、`TestWriteProvStateFieldThreeOwner`、`tests/prov-p2/99zz-witness-255.sh`（#456）；真機 N21 | 新 |
| v1 無線交易回放在每次回放前重讀已定案判定，上鎖時不回放（動詞、開機、開機重試） | `TestFinishRefusedOnLockedVerdict`、`TestBootRetryRereadsVerdict` | 新 |

## 7. 安全宣稱
| 宣稱 | 測項 | 狀態 |
|---|---|---|
| F1 / F5 時網路上的人拿不到存取 | N12、N4 | M、新 |
| 本機非特權程式讀不到秘密、進不了 root 通道 | N15 | M |
| 秘密不進 argv、日誌 | N15（含日誌） | M、缺（日誌） |
| p6 特權刪除不跟隨 symlink | N30 | 新 |
| 一律 fail-closed | N9、N20、N21、N28 | 新 |
| 防降版 | N23 | 新 |
| 攻擊重現類 | N1、N2 | M |
| 佔位金鑰永遠不上線：F7 沿用無線但套 keyguard 規則；depersonalise 在沒有守門的節點拒絕燒佔位金鑰 | `TestUCIF7PlaceholderKeyguard`；`tests/prov-p2/depersonalise-guard-255.sh`（#456）；真機 47ee build 40 | —（SL-2 修訂 2026-12-01 取代，見 §8） |
| 上鎖逐項盡力：root 欄位先寫；一個 uci 設定檔或一個檔失敗不擋其他項，錯誤仍回報（→ f5 internal） | `TestUCILockBestEffortPerConfig`、`TestUCILockedSkipsBadSection`、`TestApplyFilesLockBestEffort` | 新 |
| rpcd login 一律跟 root 的 shadow 欄位（`$p$root`） | `TestUCIRpcdLoginFollowsRoot` | 新 |
| 閘門在 rc.common 的 `rc_procd`：init 自己寫 `boot()` 也繞不過；出貨 rootfs 的受閘 init 不自己開 procd service | firmware `test-rc-gate-255.sh`（含 witness-root lint）；真機：F5 開機 dockerd 不在跑 | 新 |
| re-converge / 重試後無線先 reload（上鎖失敗時 down），服務再依閘門 start / stop | `TestServicesFollowReconverge`、`TestApplyServices`、`TestServicesToldWhenLockDownFails`、`TestWifiActionAfterLockDown`、`TestGateAllowsAsksTheGate` | —（SL-2 修訂 2026-12-01 取代，見 §8） |
| 上鎖移除 mesh / AP 所有秘密選項；radio 解析不出來的介面本身關掉；uci 解析錯誤不當成不存在 | `TestUCILockedRemovesEverySecret`、`TestRealUCIParseErrorIsNotMissing` | 新 |
| ttyd、tailscale、dpp-handler 只在 valid 起；tailscale 狀態檔 0600 | `tests/prov-p2/gate-255.sh`（類別表）、`TestTailscaleStateIsSecret`；firmware witness-root lint | 新 |
| 閘門在 procd 拿到服務後再問一次，拒絕就 kill | firmware `test-rc-gate-255.sh`（先允許後拒絕案例）；真機 `chk_sl_verdict_255` 檢查映像的 rc.common（#456） | 新 |
| 同一原因持續失敗的重試退避到 1 小時；前一次 p5 卸載不掉不再掛 | `TestS89BacksOffAPersistentFailure`、`TestNoSecondMountWhileOneIsLeft` | —（SL-2 修訂 2026-12-01 取代，見 §8） |
| CopyGen 依 HEAD 的 MANIFEST sha 複製；檔案節點身分走 p5 安全讀取 | `TestCopyGenChecksManifestAgainstHead`、`TestFileNodeIDSafeRead` | 新 |

## 8. SL-2 無線與 uci（設計 §6.1，2026-12-01）
每一列的測項都先在實作前的程式上跑紅（負向對照紀錄由維護者保管），再寫產品程式。Go 測項在 `feed/batman-prov/src`；
`tests/sl2/*` 在本 repo 的 CI；firmware 測項在 winson3QQ/firmware `feat/255-rom-lock` 的 `scripts/`，跑在原始碼與建好的
rootfs 上。「真機」一欄要 build 43 上機。

| 規格 | 測項 | 狀態 |
|---|---|---|
| uci 讀取：不存在＝rc 1 且 stderr 以 `": Entry not found"` 結尾（任何 argv[0] 前綴），其他是錯誤 | **N43** `TestRealUCIGetMatchesGolden`、`TestGoldenCoversNodeInvocation`（golden 由映像的 `/sbin/uci` 在 qemu 下錄：`tests/sl2/uci-contract-golden.sh`） | ✅ |
| 暫存 > 0 byte 才算有暫存；讀不到 fail-closed | `TestUCIStagedInFailsClosedOnLookupError`、`TestUCIStagedInZeroByteIsNotStaged`、`TestUciStagedIn` | ✅ |
| commit 後無暫存；`uci batch` 回傳碼不當成功依據 | 讀回前先查暫存（`verifyWithLog`）；讀回確認本身 | ✅ |
| commit 前檢查 overlay 剩餘空間（不足或讀不到 → 不跑 batch） | `TestRealUCIBatchRefusesFullOverlay`、`TestNodeUCIChecksSpace` | ✅ |
| 讀回確認＝同一計畫乾跑為空，才寫 `wireless-verified`；檔案在讀回期間變動 → 不寫 | `TestBootWritesWirelessVerifiedBeforeConverged`、`TestBootNoWirelessVerifiedWhenReadBackFails`、`TestBootHashChangedDuringReadBackNotVerified`、`TestVerifyPassesOnlyWhenNothingLeft`、`TestNodeVerifyIsDry`、`TestFilesDryReportsWithoutWriting` | ✅ |
| 上鎖計畫是白名單；valid 的 mesh `encryption=sae`；R 沒指名的非 sta 介面關 | `TestUCILockedAllowlistNonStaOff`、`TestUCIValidMeshIsSAE`、`TestUCIValidUnnamedNonStaOff` | ✅ |
| 依最終判定套用：非無線失敗 → f5 internal → 驗證上鎖計畫 | `TestBootFinalVerdictPlanIsVerified` | ✅ |
| S11 暫時性失敗重來最多 2 次；持續性不重來 | `TestBootRetriesTransientStage1`、`TestBootTransientStage1Bounded`、`TestBootPersistentStage1NotRetried` | ✅ |
| 運作中不 re-converge、不重試；判定只會變嚴、不寫承載鍵、不動 `wireless-verified` | `TestSetVerdictNoKeysKeepsWireless`、`TestSetVerdictOnlyStricter`、`TestS89NoRuntimeRetry`、`TestS89LoopFixedInterval`、`TestApplyServices` | ✅ **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** `TestSetVerdictOnlyStricter` 加：`converged` 不在時拒絕且不寫回；放寬只在執行中交易的尾端（新測試，見 `255-radio-owner-trace.md`） |
| 無線閘門：`/rom` 或 `/etc` 有 batconverge 才閘；verified 這次開機、暫存 ≤ 0 byte、雜湊相符才放行；不讀 converged / verdict | **N40** `tests/sl2/wireless-gate-255.sh`；firmware `test-wireless-gate-255.sh`（netifd setup 分派：拒絕、gate.sh 缺或沒函式都拒、teardown 不問）、`test-rc-gate-255.sh`（`/rom`）；真機 | ✅（腳本）＋✅ 真機 build 44：改檔後 `wifi up` → radio0 拒絕（retry_setup_failed）；改回 → 放行；重開後 S11 依 R 寫回、radio 恢復 |
| netifd handler 都是 shell、source netifd-wireless.sh、走 `init_wireless_driver "$@"`（閘門接在 shell 分派） | firmware `test-wireless-handlers-255.sh`（建好的 rootfs；負向對照：ucode handler、自己分派的 handler） | ✅（build 44：mac80211.sh、morse.sh） |
| root 為 `!` 時 LuCI、rpcd、openmanetd、ssh 都登不進去（A5，#439） | **`chk_sl_login_255`**（daily-validation tier A `sl-login-255`，root＋空密碼）；負向對照：v1.6 映像 `passwd -d root` 後 4 個 FAIL、還原後 5/5 PASS。真機 build 46（同一套探測）：F1 → openmanetd 401、LuCI / rpcd 沒在聽、ssh 只收公鑰；valid → 五個入口全拒（LuCI 403、rpcd `[6]`、openmanetd 401）；負向對照：`passwd -d root` 後 LuCI / rpcd / openmanetd 登入成功；重開後 converge 寫回 `!`、又全拒 | ✅ 真機 build 46（47ee，2026-12-01） |
| 各狀態的對外埠（#439） | 真機 `netstat`：F1 = 22、openmanetd 8080/8081/8087；valid 加 80/443；F5 只量了程序（dropbear、hostapd、wpa_supplicant、meshled，沒有 uhttpd / rpcd / openmanetd），埠沒逐一記錄 | ✅ F1 / valid；⚠️ F5 只有程序清單；真機 build 46（47ee，2026-12-01） |
| `/etc/batman-dev-open` 在 #255 映像上不開任何門 | `TestDevOpenIgnoredOn255`；真機：放了標記 `halow-status` 也沒有 DEV 行 | ✅ |
| 「關」：closed → 刪 verified → down → 讀回 → 寫 R；respawn 不起 | SL-3 動詞落地時 | —（SL-3） |
| 源頭拒絕：v1 無線動詞 EState、不回放 v1 交易；openmanetd 寫入回 FailedPrecondition；ACL 不給 wireless 寫入、不開放 `switch_wifi_driver` | **N41** `TestSL2WirelessVerbsRefused`、`TestFinishRefusedOnLockedVerdict`；openmanetd 套件 patch 的 `internal/batman255` 測項（handler 行為真機）；firmware `test-acl-wireless-255.sh` | ✅（單元／lint）；build 44 映像含 openmanetd 套件 patch（witness）；handler 的實際回應與 v1 動詞在真機上要簽章 / 登入，這次沒在節點上呼叫 |
| dpp 不啟動、reset 短按不觸發；rfkill / wps 在 #255 不動作 | `tests/sl2/dpp-off-255.sh`；firmware `test-wireless-buttons-255.sh`、`test-rc-button.sh` | ✅ |
| 映像內每個 wireless 寫入者都有處置（新寫入者 → build 失敗） | firmware `test-wireless-writers-255.sh` + `wireless-writers-255.txt`（第一次跑就抓到 `switch_wifi_driver`） | ✅ |
| `99_morse_radio_defaults` 只在沒值時寫；chanfix 在 #255 不動作 | firmware `test-morse-defaults-255.sh`；`tests/sl2/chanfix-255.sh` | ✅ |
| 新 overlay 第一次開機的頻道＝p5 / R 的值 | **N42** 真機 | ✅ 真機 build 44：p5 overrides 頻道設 40、新 overlay 第一次開機 uci 頻道 = 40（修補前會是 42） |
| 執行期沒有其他 wireless 寫入（morse 真的起來時） | build 43：連續開機 N 次，閘門拒絕次數 = 0 | ⚠️ 部分：build 44 三次開機閘門沒有拒絕過任何未被改動的 radio；morse radio 在這幾次都依規則關著（f1 / 非成員 valid），起 morse 之後的情況要等成員紀錄（SL-3） |
| joinwatch：closed → 不重開；f5 internal → 第一次判斷就重開；valid 被拒 → 重開（RDIS=0）；`/rom` 或 `/etc` | `tests/sl2/joinwatch-sl2-255.sh`、`tests/prov-p2/joinwatch-verdict-255.sh` | ✅ |
| autocommit：#255 映像沒有 verified 或判定 f5 → 不健康 | `tests/sl2/autocommit-sl2-255.sh` | ✅ |
| p5 只有 v1.6 紀錄、沒有 HEAD → factory-pending；全空 → F5 missing；殘留 `.t16-progress` 不讀 | `TestV16LayoutIsFactoryPending`、`TestNoHeadNoV16StaysMissing`、`TestStrayT16ProgressIsIgnored` | ✅ |
| f7 / `Keep` 拿掉：寫著 f7 的 verdict 檔讀成 f5 malformed | `TestReadVerdict`、`gate-255.sh`（f7 malformed） | ✅ |
| 開 / 改＝試用、健康才確認、未確認回舊的一份；撤銷不回 | SL-3 設計時定測項 | —（SL-3） |
| meshled 的「無線被拒 / f5 internal」樣式 | `tests/sl2/meshled-sl2-255.sh`；真機 build 44 | ✅ 真機：f1 → LOCKED；valid 改檔被拒 → FAULT wireless-refused；valid 而 mesh radio 依設計關著（非成員、R 的關電台）→ LOCKED（真機上發現原本顯示 FAULT radio-disabled，已修，`meshled-sl2-255.sh` 加案例） |
| 重開到 up、到加入 mesh、到 app 看得到的時間 | build 44 量測 | ⚠️ 部分：47ee 下 reboot 到 ssh 39 秒、converge 在 15.1 秒；加入 mesh 與 Pi4 RTO（含 OTS）未量 |
| `/proc` 只給非 root 看自己的程序；halow-setkey 的金鑰經 stdin | `tests/sl2/hidepid-255.sh`、`tests/sl2/setkey-argv-255.sh`；真機 build 44 | ✅ 真機：nobody 看得到 4 個程序、pid 1 讀不到（v1.6 上 166 個、讀得到）；logd、ubusd、logread、ubus 正常 |

既有 v1.6 測項（認領、入網、離網、改設定、網路更新、claim.replay）原本打算在 v2.0 映像上全部重跑；它們的前置條件要讀 v2 不再寫的 `prov.meta`，跑不起來。2026-12-14 改成逐支對照到現行測試並退役，缺的補成 V1–V9（`255-v16-retire.md`）。

## 9. SL-3 寫入端（`255-sl3-write-side.md`，凍結 2026-12-01）
規則同上：每列的測項先寫、記負向對照，再寫產品程式。I1–I13 是凍結時留給實作的 implementation detail，各自附測試（實作 PR 的 checklist）。

| 規格（設計 §13 的路徑） | 測項 / 負向對照 | 狀態 |
|---|---|---|
| 第一次開機、認領：C4 試算、提交、重開、S89 回報 | N46 / 拿掉 S89 回報 → 永遠 pending | 新 |
| 一般開機：沒有待回報 → 開機不寫 p5 | N14 | 新 |
| 開 / 改 → 回報：§5（ok 需 converge 對 HEAD 世代成功） | N47 / AP 設成起不來 → `failed`、BLE 改回成功；AP 密碼輪替但 converge 失敗 → 不得報 ok | 新 |
| 提交前試算：C4 | N66 / 成員但沒有 mesh 介面的 auth → `EState{plan}`、R 不變；拿掉試算 → 開機上鎖 | 新 |
| 提交中斷電：提交點前 = 沒做；後 = §5 | N48 | 新 |
| 套用後的開機斷電、當機、操作員 reboot：下次開機仍 pending → 重新監看 | N49（Shelly） | 新 |
| 套用後開機上鎖：殘餘：重新佈建 | N67 / C4 試算擋下的 auth 不會被提交（見 N66） | 新 |
| 套用後當機迴圈：殘餘：重新佈建 | 文件化（N28 已涵蓋 S11 失敗上鎖） | 新 |
| 提交後、重開前 helper 掛掉：`commit_boot_id` → 補排定重開 | N50 / 拿掉 → 提交那次開機就回報 | 新 **〔#255 執行中套用：`255-radio-owner-design-v3.md`，2026-12-11 凍結、程式未寫〕** 見 `255-radio-owner-trace.md` NT-p |
| 排定重開失敗：`failed(reboot)`、不擋 | N68 / stub `batman-slot reboot` 失敗 → 之後的開 / 改不是 `EBusy` | 新 |
| p5 唯讀 × 關、helper respawn：C3 `unpersisted.cbor` | N52 / 唯讀 p5 移除公鑰 → kill helper → 該公鑰仍登不進；拿掉 unpersisted → 登得進 | 離線 ✅ `TestCloseReadOnlyP5SurvivesRespawn`、`TestS4SSHKeys`；✅ 真機 47ee build 53：p5 設唯讀（BLKROSET）移除公鑰 → persisted=false、連線被結束、登不進、R 不變；kill helper → 仍登不進；p5 可寫後加另一把 → R 兩件事都在 |
| p5 唯讀 × 開 / 改：`EStorage`、不留 pending | N69 / 拿掉先檢查 → pending 卡住 | 新 |
| OTA 試用 × 關：`EBusy` | N53 / 試用中送 `silence.enter` → `EBusy`、電台不變；拿掉 → 試用退回後電台在靜默中發射 | 離線 ✅ `TestTrialRefusesEverything`、`TestS4SilenceEnter`；✅ 真機 47ee build 53：試用中 `silence.enter` → code 7，電台與 R 不變 |
| 入網 → 離網 → cfg：cfg 一直有非成員用的 country / channel | N70 / 認領 → 入網 → 離網 → 開機 valid；v4 規則下 `errCfg` | 離線 ✅ `TestS4LeaveKeepsCfgN70`；✅ 真機 47ee build 53：入網（測試網路、無鄰居）→ 重開 → valid、mesh 介面在 s4test 上、回報 isolated → 離網（mesh 電台即刻關）→ 重開 → valid、非成員、HaLow 電台關、cfg 頻道 42 / US 不變 |
| 兩段式換金鑰：§6；一次到場 | N54 / 一段式在 #116 下會讓遠端錯過（協定測試） | 離線 ✅ `TestS5UpdateStoresPendingN54`（存 pending、現用網路與 last_op 不變、不重開、同物件冪等）；✅ 真機 47ee（S5 映像 89e7967）：update v2 → R gen +1、mesh 仍是 v1、uptime 不斷；switch → 20 s 後重開、新 mesh、回報 isolated（無鄰居）；靜默中 switch → 電台保持關閉、回報 ok(silent)。⚠️ 經 mesh 分發（#116）不在 v2.0 |
| pending 被分叉取代：拒絕 | N59 / 以現用版本簽 v+1′ 送到已有合法 pending 的節點 → `EStaleVersion` | 離線 ✅ `TestS5ForkRefusedN59`（v2′、v2′→v3′、v3′ 單獨）；✅ 真機 47ee：pending v2 時另一個從 v1 簽的 v2 → code 5，HEAD 不變 |
| 經過 pending 的鏈：接受 | N71 / pending v+1，送 v+1→v+2 鏈 → 接受；只送 v+2 → 拒絕 | 離線 ✅ `TestS5ChainThroughPendingN71`；✅ 真機 47ee：pending v2 時送接在它後面的 v3 → code 0。⚠️ 實作細節：§6 第 1 點收「接在 pending 後」的物件，本列寫「只送 v+2 → 拒絕」，兩者衝突；實作照 §6（v+2 接在 pending v+1 後 → 接受），沒有 pending 時只送 v+2（跳號）→ `EStaleVersion` |
| switch 驗章與順序：先驗章再比雜湊 | N61 / 未簽章的 switch 不得收到 `pending_hash` | 離線 ✅ `TestS5SwitchVerifiesFirstN61`（現用管理員、陌生人、陌生人＋錯雜湊、錯 content type → `EBadObject` 且無內容；簽對但錯雜湊 / 版本 / net_id → `EState`）；✅ 真機 47ee：錯雜湊、錯版本 → code 22，HEAD 不變。⚠️ 簽錯人的 switch 在真機上測不到（測試工具只有 owner 金鑰）。⚠️ 實作細節：不符時回 `EState`，不帶 `pending_hash`；pending 的版本與簽署者由 owner 從 status 鍵 11 讀 |
| 舊鏈重放：C1 + C2 | N57 | 離線 ✅ `TestS5SwitchResendAndReplayN57`（等重開時同一 switch → C9 回原答、其他 update → `EBusy`；重開後舊鏈 → `EStaleVersion`、舊 switch → `EState`）；✅ 真機 47ee：切到 v3 後舊鏈 v1→v2 → code 5、舊 switch → code 22，HEAD 不變 |
| 重送（pending 中）：C9 | N62 / 未授權的重送不得拿到狀態；授權的只排一次重開 | 離線 ✅ `TestS4JoinResendC9`、`TestC9DedupePendingChange`；⚠️ 真機做不到：測試工具每次重新加密 net_secrets，同一請求的 body 不同 |
| 重設密碼兩次：不去重 | N60 | 離線 ✅ `TestS4RootResetTwice`；✅ 真機 47ee build 53：兩次 → R gen +2，shadow 都等於最新密碼的雜湊 |
| SSH 連線：全部 root 連線結束 | N63 / 非 root `logger` 偽造 → 該 pid 不被 kill | 離線 ✅ `TestEndRootSessions`；✅ 真機 47ee build 53：重設密碼 / 移除公鑰結束開著的 root 連線，dropbear 主程序不動；uid 471 寫的假登入日誌不結束任何連線 |
| openmanetd 改密碼：拒絕 | N64 | 離線 ✅ rootfs lint L4（`/usr/sbin/chpasswd` 存在且拒絕），負向對照 0469e4f FAIL（沒有 chpasswd → openmanetd 改用 `passwd`）；⚠️ 回的是 HTTP 500，不是設計寫的 FailedPrecondition（`255-sl3-write-side.md` §11 S7）；真機需要 openmanetd 登入，見 S9 ；✅ 真機 S7（02 真新卡 + 47ee，最終映像 a9f883c / firmware d51b150，2026-12-02）：02 上 openmanetd 登入後改密碼 → 畫面「failed to change password」，紀錄 `chpasswd: refused`，root shadow 前後相同。順帶抓到並修：firmware#38 rom shadow 的 root 行少一欄（8 欄）→ 所有 PAM root 登入失敗（3920409，test-rom-lock 負向對照 9 ok / 1 bad） |
| 維護模式：§10 | N65 / 非維護模式 prepare → 拒絕；只有 provd 上傳、沒有擁有者請求 25 h → 結束；`power-ok` 不過 → 拒絕；移除開啟者 → 結束 | 離線 ✅ `TestS6Enter`、`TestS6EnterRefused`、`TestS6OTAVerbsOnlyInMaintenance`、`TestS6Timer`、`TestS6OpenerRemoved`、`TestS6EndStopsTheUpdate`、`TestS6RundirFile`、`TestS6Status`、`TestSL3MaintForwarded`（突變 29 個全抓到）；✅ 真機 47ee（S6 映像 7924c44）：非維護模式 prepare / apply / bulk.open → 24/26、update.check → 理由 26；`/tmp/batman-fault.undervolt` → enter 24/27；enter → left 86400、RUNDIR maint 0600、helper 重啟仍在；靜默中 → enter 24/28、ota-gate 拒；寫槽 50% 時 exit → worker 取消（rc 125）、B 標 bad、未 arm、slot lock 釋放；120 s 測試版 helper（換檔）：bulk.open 不重設、prepare 重設、到期 → last_maint exit/timeout、precheck-node rc 19。移除開啟者：✅ 真機 6c89 2026-12-14（#255 第 2 批，`probes/app255/n65.sh`；手機先離網、恢復出廠，provclient 以金鑰 A 認領，同一次開機）：A 加 B（owners=2）→ B 開維護模式（left=86400、RUNDIR maint 在）→ A 移除 B → `maintenance mode ended (owner-removed)`、maint 檔不在、owners=1；對照：A 開、加 B 再移除 B → 維護模式仍在，A 關閉 → `ended (request)`。之後 A 恢復出廠、手機重新認領並入網（同一次開機、2 個 mesh 鄰居）。⚠️ 移除擁有者會結束所有 root ssh 工作階段（`owner-remove: ended 1 root ssh session(s)`，設計如此），所以跑 provclient 的那條 ssh 也被切、印不出 RESULT；成功與否以 owners 數與 log 判斷 |
| `ota-gate` / helper 不在：fail-closed | N72 / 停 helper → batman-slot arm 拒絕 | 離線 ✅ `TestRootChannelClient`（rc 2）、`tests/sl3/ota-gate-255.sh`；✅ 真機（換檔）：停 helper → precheck-node rc 19「the helper is not reachable」；root socket 0600、uid 471 讀不到 RUNDIR |
| T8：刪 lkg、gen-*、v1 `.txn` | N7 擴充 | 移到 SL-6（T8 尚未實作；S7 決定 D2） |
| 升級 / 回滾：只在維護模式；試用中不寫 R | N26 | 離線 ✅ `TestS6ApplyAuditsTheOTAReboot`、`TestS6SlotRefusals`；✅ 真機 47ee（S6 映像 7924c44）：維護模式中 check → bulk.open → provd 上傳 → prepare（35 s 寫完）→ apply → last_maint exit/ota-reboot → B 試用：維護模式已關、enter / silence.enter → 7、prepare → 26、precheck-node rc 10、R 不變；A 試用同（root sysupgrade 安裝） |
| 降版：舊映像遇到較新的 R → 拒絕、不改寫（使用者 2026-12-03：用 v2.0 的映像測，不測 v1.6）；`tryboot-other` 屬 SL-7 | N17 | 真機 ✅ §11.2（S8 → S7：`f5 broken`、逾時退回） |
| 依賴重啟（helper、provd、joinwatch、batpower）：helper respawn：磁碟 HEAD ＋ `unpersisted.cbor` ＋ `last_op`；provd 只轉送；joinwatch 掛 → 不回報 isolated；batpower 依 `power-ok` | N19、N50、N52 | 新 |
| 平台：Pi 4 / CM4；Pi 3 不支援 | — | 新 |
| S7 真機 N14：普通開機 p5 寫入 0（p5 上沒有 v1.6 紀錄） | N14 | ✅ 真機 S7：02 真新卡 637 s 內 0、47ee 0；負向對照 build 46 = 440 |
| S7 真機回歸：兩台 mesh（R 金鑰）、ok(joined)、E12、靜默、S5 兩台換鑰、N26 | N26、N53 系、E12 | ✅ 真機 S7：兩台開機 38 s JOINED、入網回報 ok；47ee 重開到 JOINED 87 s（開機 ~68 s）；靜默先回覆 ~3 s 後電台關、BLE 仍廣播；v2 兩台換鑰重開 38 s 重組；兩台各一次 app 路徑 OTA（維護模式 + 本機 AP 上傳窗口） |
| SL-2 移來：mesh radio 被閘門拒絕 → joinwatch 一次有界重開 → S11 從 R 寫回 | N40 / SL-2 §6.1 | ✅ 真機 S7（47ee 最終映像，t_reboot 暫設 300 s）：手改 txpower → wireless-verified 不符、radio 被拒（meshled wireless-refused、NOT_JOINED）→ joinwatch 309 s 後重開 → txpower 回 R 的值、開機 37 s JOINED；t_reboot 改回 3600 |
| SL-2 移來：morse 起來後的執行期設定檔權限 | SL-2 §9 | ✅ 真機 S7（兩台 meshing）：`/var/run/wpa_supplicant-wlh0.conf` root 0600；⚠️ AP 的 hostapd 設定檔這次未檢查 |
| S7 沒有 R 時不改狀態（v1 路徑拿掉） | N73 | 離線 ✅ `TestS7NoRNoStateChange`；負向對照 0469e4f：v1 dispatch 把節點認領掉（code 0） |
| S7 halow-setkey 要求持久化的寫入拒絕；`--no-persist` 只即時 | N74 | 離線 ✅ `tests/prov-p1/setkey-checkonly-txn.sh`、`setkey-forget-lock.sh`；負向對照 0469e4f FAIL（persist: saved） |
| S7 新卡（p5 只有 R、沒有 `.seeded`）的 OTA 不被 v1 檢查擋 | N75 | 離線 ✅ `tests/sl3/slot-no-seeded-255.sh`（root）、`batman-slot-stage-root.sh` 真卡 24 例；負向對照 0469e4f rc 16 ；✅ 真機 S7（02 真新卡 + 47ee，最終映像 a9f883c / firmware d51b150，2026-12-02）：02（新卡 p5 只有 R）維護模式 OTA 進 B 成功 |
| S7 autocommit 等這次開機的 helper prov-state（99zz 不再先寫） | I11 / S7 | 離線 ✅ `autocommit-mesh-arm.sh` S7 兩例；負向對照 0469e4f 不等（sleeps=0） |
| S7 檔案節點身分在 R：新卡寫一次、overlay 每次由 R 蓋回、OTA 新槽同一身分、試用槽不寫 R、R 只有 node_id 時只收相同身分 | N78 | 離線 ✅ `TestS7Identity*`（9 例）、`TestFileIdentity*`（6 例） ；✅ 真機 S7（02 真新卡 + 47ee，最終映像 a9f883c / firmware d51b150，2026-12-02）：02 新卡第一次開機寫入 R（776 sector，一次），之後兩台各一次維護模式 OTA，新槽 overlay 從 R 複製、身分不變（02 c66c074f…、47ee 406b4f…）；試用槽不產生（47ee 從 v1.6 升級時試用被退回，照 I-4）。真機抓到並修：新 overlay 沒有 /etc/batman-prov（a9f883c） |
| S7 唯讀動詞讀 R（不讀 v1 overlay 紀錄） | N79 | 離線 ✅ `TestInfoOwnersAndHealthGet`、`TestReadOnlyQuota*`、provd 對真 helper 的端到端（`TestRealHelperClaimAuthReplay`：認領 → 重開 → psk_owner → auth/owner → 重新取得） |
| S7 219 協定向量在 R 上 | — | 離線 ✅ `TestUpdateProtocolVector`（join 進 R、stale body 拒絕、body_v2 成為 pending，sae / net_root 等於向量） |
| 實作細節 I1 疊加順序 | 實作 PR 內的測試 | 離線 ✅ `TestOverlayOrderI1`、`TestS4SSHKeys`；✅ 真機（見 N52 列；`silence.enter` 的提交也帶進了未持久的移除） |
| 實作細節 I2 ok 的世代依據（RUNDIR r/gen） | 實作 PR 內的測試 | 新 |
| 實作細節 I3 試算加 DryUCI | 實作 PR 內的測試 | 新 |
| 實作細節 I4 提交點後回錯的接續 | 實作 PR 內的測試 | 新 |
| 實作細節 I5 第一段的冪等 | 實作 PR 內的測試 | 新 |
| 實作細節 I6 降版 = F5 broken | 實作 PR 內的測試 | 新 |
| 實作細節 I7 ota-gate 的鎖與順序 | 實作 PR 內的測試 | 離線 ✅ `TestS6OTAGateNeverWaitsOnTheNodeMutex`；✅ 真機：N26 的 apply（arm 回呼 ota-gate）不逾時。另抓到：procd 驗映像時 node_checks 的 power_ok 經 ubus 問 procd → 互等、看門狗重開（三次安裝失敗；翻轉：拿掉該行 → 17 s rc 0）→ power_ok 移到 cmd_arm（7924c44），測試斷言 node_checks 不呼叫 power_ok |
| 實作細節 I8 bench root sysupgrade | 實作 PR 內的測試 | 離線 ✅ `tests/sl3/ota-gate-255.sh`（stage 2 讀 stage 1 的 ok / override，≤ 600 s）；✅ 真機：無維護模式、無 override → sysupgrade rc 1「REFUSING … not in maintenance mode」；bench override → stage 1 寫 override、stage 2 照過（f1d121c 修：ramfs 沒有 /rom）。⚠️ 正式 rom 只離線（47ee 是 bench rom） |
| 實作細節 I9 unpersisted 格式 | 實作 PR 內的測試 | 新 |
| 實作細節 I10 重開失敗的偵測 | 實作 PR 內的測試 | 新 |
| 實作細節 I11 prov-state 第 3 欄 | 實作 PR 內的測試 | 離線 ✅ `TestProvStateWitnessKeptByTheBootWriter`（S7：開機寫入者只剩 helper 依 R 寫第 4、6 欄，第 3 欄保留、不新建）、`TestProvStateFromR` |
| 實作細節 I12 經 AP 的關先回覆 | 實作 PR 內的測試 | 離線 ✅ `TestS4SilenceEnter`；✅ 真機 helper socket 路徑：回覆先到、約 3 s 後電台關、60 s 後仍關、重開後 S11 維持關、`silence.exit` → 重開 → 電台回來、回報 ok；❌ 手機經本機 AP 送出未測（需手機） |
| 實作細節 I13 上機：openmanetd、BLE、mesh 重新加入時間、診斷包存取 | 實作 PR 內的測試 | 新 |

## 10. SL-3 S8 延續類進 R（`255-s8-carried.md`，凍結 2026-12-02）
狀態欄：離線 ✅ = 測試在 repo 裡、`go test ./...` 通過（2026-12-03，WSL）；真機 ✅ = 2026-12-03 在兩台 bench 節點上跑過，映像 `1.5.14-wsl.42+3f2d8f8.fw7d5c9c6.bench`（47ee：S7 映像認領後 OTA 上來；02：新卡，用這顆映像認領）。原始紀錄在私有 repo。負向對照寫在括號裡；「突變」= 把那條規則拿掉或改錯後測試會 FAIL（2026-12-03 跑過，23 個突變全部被抓到）。
| 設計的列 | 測試 | 狀態 |
|---|---|---|
| §2 cont 的形狀（兩組、可為 null）、結構檢查、hostname 字元集 | `TestS8ContShape`、`TestDecodeValidatesRawCBOR`、`TestAuthRejectsInjection` 的 cont 列（rstore） | 離線 ✅（main 的測試檔對新型別編譯不過：main 是 5 鍵形狀） |
| §2 schema 3：讀 2 和 3、寫 3；auth 與 cfg 一起；schema 2 帶 cont 是壞的 | `TestS8Schema`（rstore）、`TestS8Stage1ReadsSchema2`（converge） | 離線 ✅（突變：schema 2 帶 cont 照讀 → FAIL） |
| §2 S7 的 stage 1 讀 S8 的世代 → `f5 broken`、R 不變 | 用 main 17bf538 建的 helper 執行 `--stage1` | ✅ 2026-12-02 WSL root：輸出 `f5 broken 0 0 0 0`、複製 0 個檔、auth.cbor 的 sha256 前後相同；同一份世代用本分支的 helper → `valid - 3 0 0 0`。一次性的對照，不在 CI（CI 沒有 main 的二進位檔） |
| §2 S8 讀更新的 schema → `f5 too-new`（auth、cfg 各一） | `TestS8Stage1NewerSchemaIsTooNew`（converge） | 離線 ✅（突變：對應拿掉 → `f5 broken`，FAIL） |
| §3 認領提交含兩把主機金鑰，與 last_op 同一個世代；不帶 cont | `TestS8ClaimMakesHostKeys`（node） | 離線 ✅（main：認領的世代沒有 hostkeys） |
| §3 金鑰產生失敗 / 沒有金鑰 / 沒接產生器 → 認領失敗、不提交、可重試 | `TestS8ClaimWithoutKeysCommitsNothing`（node）、`TestS8HostKeysAllOrNone`（cmd） | 離線 ✅ |
| §3 驗證不過、p5 唯讀、seed 失敗、OTA 試用的請求不執行產生器 | `TestS8GeneratorOnlyAfterTheChecks`（node） | 離線 ✅（C4 試算失敗的請求已經跑過產生器：試算要用新世代） |
| §3 產生在 RUNDIR 的 0700 目錄、`-y -f` 驗過、全有全無、不留檔；啟動清殘留 | `TestS8HostKeysGenerated`、`TestS8HostKeysAllOrNone`、`TestS8HostKeysRefusesOddKeyFile`、`TestS8HostKeysCleanLeftOver`（cmd；stub 用真機 `dropbearkey` 的輸出格式） | 離線 ✅；真機 ✅（02 認領：helper 紀錄兩行 `host key made at the claim: <型別> <公開指紋>`、與認領同一個世代；RUNDIR 沒有殘留目錄） |
| §3 `claim.replay` 沿用金鑰、不執行產生器 | `TestS8ReplayKeepsHostKeys`（node） | 離線 ✅ |
| §3 私鑰不進紀錄、不回給手機 | `TestS8ClaimMakesHostKeys`（回覆與 helper 紀錄）、`TestS8HostKeysGenerated`（產生器紀錄） | 離線 ✅；真機 ✅ 部分：02 上以兩把私鑰各自最後 32 位元組為目標，搜 logread、dmesg、`/opt/batdata/log` 全部檔案、`/tmp` 下群組或其他人可讀的檔案共 308 處，0 筆（對照：同一方法在金鑰檔本身找得到）。診斷包內容與 uid 471 的黑箱讀取 這一版沒做 |
| §3 rom 有可執行的 `dropbearkey`（相對連結） | `tests/sl3/rootfs-lint-255.sh` L5、它自己的測試 `tests/sl3/rootfs-lint-dropbearkey.sh`（6 例） | 離線 ✅；最終 S7 映像的 rootfs（3557 檔）PASS |
| §3 這個 dropbear 沒有 ecdsa 型別 | 真機 `dropbearkey -t ecdsa` 應失敗 | 真機 ✅（02：rc=1，`Unknown key type 'ecdsa'`，沒有產生檔案） |
| §3 恢復原廠後再認領是新金鑰 | 這一版不做（要 T8，⑦） | — |
| §4 CC 的計時器：600 秒前不做、600 秒時確實做一次 | `TestS8CCNotBefore600s`、`TestS8CCCarriesOnceAfter600s`（cmd） | 離線 ✅（突變：門檻拿掉 → FAIL） |
| §4-1 每一個「這輪不做」的條件 | `TestS8CCSkipsARound`（判定、試用、維護模式、store 忙）、`TestS8CarryRefusals`（rwrite：試用、OTA arm、未持久的關、last_op pending 當次與前次開機、factory HEAD、p5 唯讀） | 離線 ✅（突變各一，全部 FAIL） |
| §4-2 兩次讀不同 → 跳過；間隔 5 秒 | `TestS8CCTwoReads`、`TestS8CCCarriesOnceAfter600s`（間隔） | 離線 ✅（突變：不比較 → 收下半套值） |
| §4-3 收下條件逐條；兩組獨立 | `TestS8AcceptAddressRules`（22 例）、`TestS8AcceptHostname`、`TestS8AcceptReserved`（ckeys） | 離線 ✅（突變 7 個，全部 FAIL） |
| §4-3 openmanetd 自己產生的值都被收下（3–30 台依序加入） | `TestS8AcceptWhatOpenmanetdProduces` | 離線 ✅。⚠️ 表是照 openmanetd 1.3.10 原始碼的規則算的，不是執行它算的 |
| §4-4 相同不寫（不掛 p5）；不同只換 cont；不重開；鎖內判斷；不留呼叫者的指標 | `TestS8CarryChangesOnlyCont`、`TestS8CarryJudgesUnderTheLock`（rwrite） | 離線 ✅ |
| §4-4 某一組不合 → R 的那一組變 null；換回舊槽 → R 變成舊槽的值 | `TestS8CCRFollowsTheOverlay`（cmd） | 離線 ✅ |
| §4-5 `cc-done` 綁 boot_id、0600、不跟 symlink；失敗紀錄每次開機一行；被拒的值不進紀錄 | `TestS8CCDoneFile`、`TestS8CCFailureLogsOnce`（cmd） | 離線 ✅ |
| §4-7 R 每次開機最多被 CC 寫一次、要滿 600 秒 | N82 真機（對照：600 秒改成 0 的建置） | 真機 ✅（47ee）：(a) 連續被迫重開 3 輪，每次開機 p5 寫入 0 sector、R 世代不變；(b) 活過 600 秒 2 輪，每次開機 p5 寫入一次提交的量（752 / 720 sector）、「收進 R」1 行、R 世代 +1，之後同一次開機不再寫。對照 ✅：只把等待改成 0 秒的建置（分支已刪），同樣活不到 600 秒的開機每次都寫（3 次開機：752 / 728 / 752 sector，R 世代每次 +1）。量測缺口：(a) 的第 2、3 輪最後一次取樣在重開前約 30 秒 |
| §4 普通開機不寫 p5 | N14 重跑 | 真機 ✅（47ee：OTA 後的開機到 885 秒，p5 寫入 0 sector、沒有掛載；`cc-done` 已寫，表示滿 600 秒時比對過、相同所以沒寫） |
| §5 位址組兩步套用，內容等於 openmanetd 保留後的結果；標記獨立一個批次、在最後 | `TestS8ApplyWholeReservation`（ckeys；golden = 02 保留後的鍵值，P4） | 離線 ✅（main 的 `continuity()`：5 鍵加標記在同一批次）。⚠️ golden 是逐鍵的值，不是 `uci export` 的區段文字；bootstrap overlay 的內容依原始碼。真機逐鍵比對在 N80 |
| §5 中途失敗：標記沒寫、下次重套；標記讀回；錯誤訊息不帶值 | `TestS8MarkerOnlyAfterReadBack`（4 種沒寫成的行）、`TestS8ApplyFailures`（批次失敗、標記寫入失敗、標記沒寫成、斷電後讀回） | 離線 ✅（突變：讀回拿掉 → FAIL）。判定 `f5 internal` 由既有的 valid 全有全無路徑給（ApplyUCI 回錯誤），真機併入 N28 |
| §5 R 的位址組不合條件 → 當作沒有、不上鎖；hostname 照套 | `TestS8BadAddressInRIsAbsent` | 離線 ✅；真機 ✅（02：用只供測試、收下不檢查的 helper 把 `10.41.253.5` 與新名稱寫進 R，再 OTA 這顆映像 → 新槽判定 valid、位址是 bootstrap 的臨時位址、標記 0、名稱照套（uci 與核心）、主機金鑰不變。位址組被當作沒有時紀錄裡沒有一行說明，排查不直觀，沒改） |
| §5 名稱組：bootstrap 標記成立才寫；兩組各自獨立；同時要求寫核心 hostname | `TestS8ApplyGroups`、`TestS8ApplyWholeReservation`（`UCIResult.Hostname`） | 離線 ✅；真機 ✅（47ee、02：OTA 後新槽的 uci 與 `/proc/sys/kernel/hostname` 都是改過的名稱） |
| §5 已保留的 overlay 不寫（位址、DHCP 起點、名稱），差異回報 | `TestS8ReservedOverlayIsKept`、`TestUCIContinuity` | 離線 ✅（突變：照寫 → FAIL） |
| §5 `ip6class` 是 list | `TestS8IP6ClassIsAList` | 離線 ✅ |
| §5 C4 試算（`ckeys.Plan`）不做第 2 步的讀回 | `TestSL3PlanRefusesWhatS11Would`（既有） | 離線 ✅ |
| §5、§3 OTA 前後位址、DHCP 起點、hostname（uci 與核心）、主機金鑰指紋與檔名集合不變；沒有保留重開；新舊槽設定逐鍵相同（`network.ahwlan.dns` 除外） | N80 真機（前提：節點用 S8 映像認領；對照：現在的映像） | 真機 ✅。02（用這顆映像認領）：OTA 前後兩把主機金鑰的指紋與檔案雜湊、檔名集合、位址、DHCP 起點與數量、名稱（uci 與核心）相同；新槽 124 秒自動提交。47ee：位址、DHCP 起點、名稱相同，`network.ahwlan`、`dhcp.ahwlan` 逐鍵相同、`lan` 不存在、標記 1；提交後到 885 秒沒有重開（對照：R 還沒有位址的那次 OTA，新槽是臨時位址、出廠 DHCP 值、標記 0，提交後 244 秒因位址保留重開）。47ee 的主機金鑰每次 OTA 都換：它是 S7 映像認領的，R 裡沒有金鑰，設計不補 |
| §6 來源檔、`/tmp/.uci`、金鑰檔只有 root 能寫；本機介面塞不進鄰居資料 | N81 真機 | 真機 ✅（47ee，以 `nobody` 嘗試 26 項全部被拒：四個 uci 檔與 overlay 上的副本、在設定目錄建檔與改名取代、`uci set`、`/tmp/.uci` 建檔與列目錄、主機金鑰讀寫、p5、helper 的工作目錄、alfred 本機 socket、對本機三個位址送完整的 alfred 交易；自己的 alfred 與 openmanetd 資料庫都沒有那筆。對照：同一身分寫 `/tmp` 成功；封包本身有效的對照在私有 repo） |
| §2 S7 寫的 R（schema 2）由這顆映像讀進來、第一次提交寫成 3 | 47ee：S7 映像 → 這顆映像的 OTA | 真機 ✅（試用開機判定 valid、身分沿用；滿 600 秒後 `carried: R now holds hostname …, address … (was nothing)`，R 世代 15 → 16） |
| §5 D10：bootstrap overlay 的 `uci export network` / `dhcp` | 02 新卡第一次開機擷取（openmanetd 1.3.10-r2） | 真機 ✅ 已擷取（私有 repo）；還沒拿它換掉 N78 的逐鍵 golden |
| 基準 N31（延續類，量產 rom） | 對到 N79 + N80；量產 rom 上的 N80 這一版不做（量產 rom 的建置還不存在） | — |
| gateway 節點 | 這一版不做（不收，行為同以前）；`TestS8AcceptAddressRules` 確認第三段 0 不收 | — |
| 真機斷電：CC 提交中、認領提交中、S11 兩步之間 | §11 | CC ✅；認領 ❌ 未做；S11 兩步之間 ⚠️ 沒有對準（見 §11.2） |

## 11. SL-3 S9 斷電與降版的驗證（2026-12-03）

S9 沒有新機制，是 §9、§10 已凍結設計的驗證，所以沒有另寫設計檔；這一節就是它的測試計畫與結果。狀態欄：離線 ✅ = 測試在 repo 裡、`go test ./...` 通過（2026-12-03，WSL；root 的那幾支以 root 跑）；真機 ✅ = 2026-12-03 在兩台 bench 節點上跑過，映像 `1.5.14-wsl.42+3f2d8f8.fw7d5c9c6.bench`（47ee：Pi 4，由 Shelly 插座供電；02：Pi 4，不斷電）。真機腳本與原始紀錄在私有 repo（`evidence/v20/state-layout/probes/s9-*`）。

使用者 2026-12-03 的決定：v1.6 不會佈署，降版測試用 v2.0 的映像；真斷電做 50 次；「未同步的寫入遺失」的測試要做。

### 11.1 現成平台對照

功能：斷電與降版時節點的狀態（R）不壞，而且有可重跑的測試證明。來源於 2026-12-03 抓取；內容經摘要轉述，下表只寫做法的名稱，不引原句。

| 成熟做法 | 誰這樣做 | S9 之前 | S9 |
|---|---|---|---|
| 每個寫入步驟各切一次 | SQLite TH3（https://www.sqlite.org/testing.html）、littlefs 的 linear / exhaustive（https://github.com/littlefs-project/littlefs/blob/master/scripts/test.py） | 有：`TestCommitCutAtEveryStep`（7 步） | 沿用 |
| 復原途中再斷電 | littlefs exhaustive、SQLite 的複合故障、Mender 的 state script 斷電規則（https://docs.mender.io/artifact-creation/state-scripts） | 只有「斷一次，下次提交成功」 | 補：`TestCommitCutTwice` |
| 回覆之後的資料必須還在；結果是完整舊值或完整新值 | SQLite、CrashMonkey（https://www.usenix.org/conference/osdi18/presentation/mohan）、xfstests generic/455 | 離線有；真機沒有 | 補：真機斷電的判定規則 |
| 模擬還沒同步的寫入遺失 | SQLite 的 crash VFS、dm-log-writes（https://docs.kernel.org/admin-guide/device-mapper/log-writes.html）、dm-flakey（https://docs.kernel.org/admin-guide/device-mapper/dm-flakey.html） | 沒有 | 補：`TestCommitLostWrites`（dm-flakey） |
| 軟體注入求覆蓋，真斷電求媒體行為 | SQLite（只做模擬並列出硬體假設，https://www.sqlite.org/atomiccommit.html）、FAST'13 的 SSD 斷電研究（https://www.usenix.org/conference/fast13/technical-sessions/presentation/zheng） | 計畫是幾個點各切一次 | 補：隨機時間點的真斷電，50 次 |
| 失敗可重現 | littlefs 的測試 ID、dm-log-writes 的 mark | — | 補：每次記下切點時間與節點狀態 |
| 舊版遇到較新的格式：拒絕，不猜 | SQLite 的 read version（https://www.sqlite.org/fileformat2.html）、SWUpdate 的禁止降版（https://sbabic.github.io/swupdate/swupdate.html）、Android Verified Boot 的回滾保護（https://source.android.com/docs/security/features/verifiedboot/verified-boot） | 設計如此，只有離線測試 | 補：真機 S8 → S7 |
| 試用期的狀態和回滾綁在一起 | RAUC 的資料分割區對照（https://rauc.readthedocs.io/en/latest/advanced.html）、Android 的 userdata checkpoint（https://source.android.com/docs/core/ota/user-data-checkpoint） | 試用中不准寫 R；沒有真機證明 | 補：真機試用後退回 |

結論：沿用我們已經做好的機制，照上表補測試；不採用外部元件（這一單沒有要新做的功能，需求只是補齊驗證）。
使用者決定 2026-12-03：照建議做。

專利：搜尋時出現一筆美國文件 12517774（儲存裝置突然斷電的處理），沒有開啟、沒有讀請求項。我們用的是暫存檔、同步、改名，以及測試時切電，都是長期公開的通用技術。

### 11.2 測試

| 設計的列 | 測試 | 狀態 |
|---|---|---|
| N6 / N48 提交在任一步被切：R 是舊世代或新世代，不會壞 | `TestCommitCutAtEveryStep`（既有） | 離線 ✅ |
| 復原途中再被切一次 | `TestCommitCutTwice`（rstore；7×7 組步驟） | 離線 ✅ 49 組：R 恰好是最後一個通過提交點的世代；之後的提交成功、不留殘檔 |
| 某一步之後的寫入全部遺失（還沒同步的資料不見） | `TestCommitLostWrites`（rstore；真的 ext4 架在 dm-flakey 上，掛載選項與 helper 相同）；`tests/sl3/commit-lost-writes-255.sh`；CI 的 root 步驟 | 離線 ✅ 8 個切點（7 步加「提交回傳之後」）：提交點之前是舊世代，之後是新世代。負向對照：拿掉 HEAD 改名之後的目錄同步 → 最後兩個切點 FAIL（停在舊世代）；拿掉檔案同步 → 同兩個切點 FAIL（`f5 broken`）；兩種突變下 `TestCommitCutAtEveryStep` 都照過 |
| N48 真機：提交前後斷電（`settings.set` 改 AP 密碼） | 47ee，Shelly 真斷電；關電指令對準請求送出的前後 | 真機 ✅ 33 次：落在提交之前 22 次（R 是舊世代、AP 金鑰是舊的、判定 valid）；落在提交之後 11 次（R 是新世代、AP 金鑰是新的、回報 ok）。對準提交瞬間的 23 次裡，關電指令比簽章送出早 79 毫秒以上的 19 次都是舊值；早 23–60 毫秒的 4 次是 3 次新值、1 次舊值（翻轉點在這個範圍內，主機計時的誤差是數十毫秒）。22 次舊值裡有 2 次沒有記到切點時間（腳本中斷） |
| 回覆已送出之後斷電，提交必須還在 | 47ee：回覆後 0–7 秒斷電（排定重開之前與之中） | 真機 ✅ 6 次：全部是新世代、新金鑰、回報 ok |
| N49 套用後的開機被切：下次開機仍待回報 → 重新監看 → 回報 | 47ee：提交後節點自己重開，重開後 5–45 秒斷電 | 真機 ✅ 8 次：全部回報 ok。其中 1 次斷電落在回報已寫進 R 之後（R 的 `last_op` 是 ok，那次開機沒有回報紀錄行） |
| N49 正常關機與斷電同一條路 | 47ee：回覆後立刻由操作員 `reboot`；回覆後立刻 `poweroff` 再關電開電 | 真機 ✅ 2 次：新世代、新金鑰、回報 ok |
| 延續類提交（§10 的 CC，開機 600 秒）被切 | 47ee：600 秒前改 DHCP 起點，對準 604–606 秒斷電 | 真機 ✅ 2 次：1 次落在提交之前（R 沒寫；開機時留下改過的值，紀錄 `continuity kept for commit [dhcp.ahwlan.start]`）；1 次落在提交之後（R 多一個世代，節點跑新的起點） |
| 認領提交被切 | 真機這一版沒做：要一張新卡與人在場重新認領。認領走同一個 `Commit`，離線的三支測試涵蓋 | ❌ 真機未做 |
| S11 兩步套用之間被切 | 上面「套用後的開機被切」的斷電落在開機 5–45 秒，S11 在開機約 15–22 秒；沒有對準兩步之間。**2026-12-14（#255 第 2 批，47ee，`probes/app255/s11cut.sh`）**：#463 之後每次開機都照 R 寫位址，所以要驗的是「中斷留下的狀態，下次開機收斂」。先手動把標記設成 0（＝兩步之間被切留下的狀態：位址已寫、標記沒寫），運作中斷電 5 秒，復電後 T＝19／20／21 秒再斷 10 秒（S11 在核心約 16 秒），第三次開機：三次都約 95 秒回來、`batconverge: drift: carried keys for valid rewritten: uci [openmanetd.config.dhcpconfigured]`、標記 1、位址仍是 R 的 10.41.1.139、判定 valid、`uci changes` 0、p6 備份雜湊不變 | ✅ 中斷留下的狀態會收斂（3／3）；⚠️ 插座做不到毫秒對準：第三次開機都還要補寫標記，表示第二次斷電都落在標記寫入之前（或兩步之間），沒有一次落在之後 |
| 斷電後的儲存：p5 以外的分割區 | 每次斷電後：核心紀錄裡的檔案系統錯誤、p6 是否掛上、`*.crit` | 真機 ✅ 50 次（含量測撐電時間的 1 次）：錯誤 0、p6 都掛上、沒有 crit 檔 |
| N17 舊映像遇到較新的 R：拒絕、不改寫 R、不被提交 | 47ee：S8（R 的檔內 schema 3）→ 用擁有者 OTA 路徑裝 S7 最終映像（只認 schema 2）並試用 | 真機 ✅：S7 開機判定 `f5 broken`、無線上鎖；試用的 556 秒內 p5 寫入 0 sector；HEAD 與 `/v2` 的檔案雜湊在試用中與退回後相同；autocommit 在 602 秒退回 S8；退回後判定 valid |
| N17「遇到太新 → 開回另一槽」（`tryboot-other`） | 還沒實作，屬 ⑤ SL-7 | — 這次觀察到的是：靠 autocommit 的試用逾時退回。已提交的槽若開到舊映像，不會自己開回來 |
| 試用開機不寫 R（基準 §13「升級 / 回滾」） | 02：S8 → S8 的 OTA，以 hold-commit 讓試用不被提交，等逾時退回 | 真機 ✅：試用的 586 秒內 p5 寫入 0 sector、HEAD 不變；試用中的 `settings.set` 回 code 7；601 秒退回；退回後同一個世代、valid。⚠️ HEAD 在升級前後差兩個世代，發生在進入試用之前（舊槽上的維護模式與套用紀錄；依流程推論，沒有逐行對紀錄） |
| N24 `/v2/.stage` 留著不擋 OTA | 47ee：每次斷電後 `/v2` 都留著 `.stage`，之後的 OTA（降版那一次）照常通過檢查、準備、套用 | 真機 ✅（留下的是 `.stage` 目錄；裡面有沒有殘檔沒有逐次列出） |
| N31 延續類在量產 rom | `TestS9CarriedOnProductionRom`（ckeys） | 離線 ✅（突變：量產 rom 丟掉延續類 → 只有這支 FAIL）。量產 rom 的真機仍不存在 |
| N38 root 通道收到未知訊息就斷線 | 既有 `TestRootChannelUnknownCloses`（真的 SEQPACKET socket）、`TestS6RootHandler` | 離線 ✅（CI 的 `go test ./...`） |
| N39 只有 helper 以讀寫掛 p5 | 既有 `tests/sl3/rootfs-lint-255.sh`（CI） | 離線 ✅ |
| 基準 N13（wtxn 斷電） | wtxn 已在 SL-3 拿掉；由 N48 / N49 取代（`255-sl3-write-side.md` §14） | — |
| E10 openmanetd 寫 shadow | 要登入 openmanetd，這次沒做 | ❌ |
| E11 provd / BLE 在上鎖時可用 | 47ee 的 S7 試用開機（`f5 broken`）：provd、helper、dropbear 在跑 | ⚠️ 部分；❓ 那次開機的紀錄裡沒有 BLE 廣播註冊的那一行（正常開機有），沒有歸因（S7 映像或上鎖狀態都可能），`f5 internal` 與靜默沒有重測 |
| E12 有鄰居時重開到加入 mesh 的時間 | 兩台組成同一個 mesh 後重開 47ee | 真機 ✅（47ee + 02，同一個 mesh，頻道 40）：兩台入網後都回報 ok(joined)；重開 47ee 兩次，從下重開指令到 mesh 連線與 batman 鄰居回來是 97 秒與 62 秒（每 3 秒取樣一次），joinwatch 判定入網在開機後第 68 秒與第 38 秒 |
| E13 診斷包的內容與存取 | 02：在診斷包裡搜 7 個秘密值（無線金鑰、root 密碼欄、測試密碼、主機金鑰與節點金鑰的尾段） | 真機 ✅ 0 個命中（金鑰以十六進位文字搜，只抓得到被印成文字的情況）。存取控制屬 #439，紀錄在私有 repo |

### 11.3 測試效度與沒做的

- 真斷電 50 次加 1 次關機後關電，是一台節點、一張 SD 卡的結果。文獻裡的斷電研究是數千次的量級；這裡的次數只夠說明「沒有觀察到違反」，不是統計上的保證。
- Shelly 切的是插座端。量到的是：下關電指令之後節點還會執行約 0.24 秒（一次量測）。切點時間以主機的時鐘記錄，誤差是數十毫秒。
- 真斷電的 50 次沒有任何一次留下檔案系統錯誤，所以這次沒有碰到「已同步的資料被媒體弄丟」的情況，也就沒有驗到它。
- 判定規則寫錯兩次，都停下來查證後才繼續，紀錄檔裡有註記：一次是斷電落在回報寫進 R 之後（R 的 `last_op` 是 ok）；一次是延續類的值在 R 還沒寫時留在節點上（設計如此，開機紀錄有對應的一行）。
- 沒做：認領提交的真機斷電、E10、E11 的其餘狀態、量產 rom 的真機。S11 兩步之間：2026-12-14 用「先造出中斷後的狀態，再在 S11 附近斷電」做了 3 次，都收斂（上表）；毫秒級對準做不到。

### 11.4 驗證工具裡還綁著 v1.6 機制的單元（給 SL-8）

S9 沒有刪或改這些單元：它們測的行為有一部分仍然要測，重整屬於 SL-8。清查（2026-12-03，main 943e72e）：

| 綁著的已拿掉機制 | 單元 |
|---|---|
| 斷點 `txn-1..5`、`claim-after-persist`、`claim-before-shadow`（`seam` 套件的 7 個點；產品碼已沒有任何 `seam.At` 呼叫） | `scripts/dv/prov-dv-254.sh` 的清單、`prov-powerloss*`、`prov-netupdate`、`prov-claim-kp`、`prov-lock-failsecure`、`scripts/node/prov-wbox-254.sh`、`prov-undo-lib-254.sh`、`prov-p9-254.sh` |
| `-wbox` 變體 | `scripts/dv/prov-254.sh`、`prov-ac-flap`、`prov-ac-fleetchan`、`prov-ac-radio1off`、`prov-legacy-upgrade`、`prov-ota`、`prov-overlay-corrupt`、`prov-overlay-wipe`、`prov-provd-wbox`、`prov-wbox-nocommit`、`eh12-push-provd`、`prov-trial-busy`、`prov-leave-ota`、`prov-netjoin`、`prov-misc`、`scripts/node/prov-rbarm-254.sh`、`prov-rbarm-launch-254.sh`、`prov-lease-254.sh` |
| `batman-config-save`、v1 的 `.txn` | `scripts/dv/prov-bench-s0`、`prov-chain0`、`prov-chain1`、`prov-claim`、`prov-leave-after-join`、`prov-status-diag`、`prov-sshkeys-cut`、`prov-bootfinish-retry`、`prov-country-join`、`prov-update`、`scripts/node/prov-base-254.sh`、`prov-p1-254.sh`、`setkey-persists-202.sh`、`p5-follows-202.sh`、`p5-onjoin-263.sh`、`prov-sampler-254.sh`、`scripts/fault-injection.sh`，以及 6 支離線自我測試 |

`seam` 套件留著（2026-12-03 當時）：helper 仍在啟動時呼叫 `seam.Arm`，上表的單元仍以名稱使用那 7 個點；它和這些單元一起在 SL-8 處理。`rstore/commit_test.go` 仍有一段檢查提交不動 `lkg` 與 `wtxn` 的測試，同樣留給 SL-8。

**2026-12-14（#255 第 2 批）處理完**：逐支對照與新加的追溯列 V1–V9 在 [`255-v16-retire.md`](255-v16-retire.md)。對照過的單元、7 個斷點與 `seam.Arm` 已拿掉；`seam` 套件的其他部分與 `-wbox` 留作 H1 晶片 DV 的測試基礎設施（擁有者 2026-12-14 選 A）；`prov-sock-254`、`prov-sec-254`、`prov-provd-254` 仍有效、留下。

## 12. SL-4 p6 的存取限制與 crit 契約（`255-sl4-p6-crit.md`，凍結 2026-12-03）

設計的測項編號（§15）對到測試。離線測試在 CI 的 prov-p1 job；`p6-255.sh` 要 root（loop 裝置上的真 ext4），沒有 root、缺工具或零個案例都 FAIL。

| 設計 | 內容 | 測試 | 負向對照（SL-4 之前的樹，main 7fdbef7） |
|---|---|---|---|
| §4.1 T1、T12、T13 | 掛載帶 `nodev,nosuid`；三個目錄 root `0700`；已掛著時補選項；stop / start | `tests/sl4/p6-255.sh` | FAIL |
| §14 N-a N-c N-d N-f（T10） | 非 root：讀不到日誌、列不出 `state/`、setuid 檔不提權、裝置節點開不了、建不了 crit | 同上 | N-a N-c N-f FAIL（N-d 本來就擋） |
| §4.2 T2、T2b、T3、T3a、T19 | 主 superblock 壞 → 修好、資料還在、留下修復紀錄與燈號；別的裝置的 I/O 錯誤不擋修復；掛不上 → `e2fsck -p` 一次 | 同上 | FAIL |
| §4.2 T4、T5、T18（N-b） | 全毀：不掛、crit 一行、裝置內容不變（不格式化）、第二次開機再寫、沒有 `batdata.dev` | 同上 | crit 兩項 FAIL |
| §4.2 T6、T6b、T17（N-g、R-a、R-b） | 沒有分割區 / 認不出資料分割區：每次開機都有 crit、hook 留著、卡不被寫；95 結尾沒掛就補 crit、init 沒 enable 就非 0 | 同上 | FAIL |
| §4.1 T8、T16（N-e） | `state` 是連結、`log` 擁有者不是 root、根目錄 `0777` → crit（帶補救方法）、卸載、不 chmod 不 chown | 同上 | FAIL |
| §4.2 T9 | 同一次開機稍早的 crit 在掛好後刪掉 | 同上 | FAIL |
| §4.3 T7 | Pi 3 卡「設定過沒」改讀 R 的 HEAD（factory → 可擴充；gen / 壞掉 → 不重寫 MBR）；`p6.sh` 沒有 mkfs | `tests/sl4/p6-255.sh`；`tests/ab-card-invariants.sh`（`SOC=bcm2710`，+5 項） | FAIL |
| §4.2 T14 | autocommit：有 crit 就不健康（不論掛載狀態） | `tests/sl4/p6-status-255.sh` | FAIL |
| §4.1 T15 | provd 的 jail 沒有 p6 與 RUNDIR | 同上 | 已 PASS（釘住） |
| §4.4 T20、T21 | halow-status 的 storage 檢查（不可用 / 沒掛 / 修復過）；meshled 系統層 `storage` | 同上 | FAIL |
| §4.4 T22 | `status.get` 完整回答的 `health`、`storage` 欄；成員沒有 | `node` `TestStatusHealthLine` | 編譯失敗（欄位不存在） |
| §5 T11 | helper 第二段讀到 crit → F5 p6-broken | `stage2` `TestDecide`（既有） | 已 PASS |
| 既有 | 95 經 seam 的識別 / 擴充 / 修復測試改用載入 repo 函式庫的副本 | `tests/ab-card-invariants.sh` | — |

| §4.5 | 資料區不可用時 payload 類（dockerd、firstload、guardian）不啟動；ssh / web / openmanetd 不受影響 | `tests/prov-p2/gate-255.sh`（+19 項） | main 的 `gate.sh`：13 項 BAD |

節點（bench 02，Pi 4，32 GB 卡；映像 `1.5.14-wsl.42+4634cdc.fw5e59c1b.bench`，2026-12-03；原始紀錄在私有 repo `evidence/v20/state-layout/probes/sl4f-*`）：

| 設計 | 內容 | 結果 |
|---|---|---|
| D2（升級） | 從 S8 映像經擁有者的更新流程裝到另一槽、試用、autocommit 提交 | ✅ 新槽：`nosuid,nodev`、三個目錄 root `0700`、沒有 crit、uid 65534 讀不到 `log/join.log`、列不出 `state/` |
| D2（舊映像遇到 `0700` 的目錄） | 目錄已是 `0700` 的 p6 上跑未改的 S8 映像 | ✅ 判定 valid、mesh、dockerd 正常。⚠️ 是把檔案換回 rom 版本做的，不是真的槽退回 |
| D1 | 連續重開 20 次 | ✅ 20 / 20：選項在、沒有 crit、判定 valid |
| D3 | 主 superblock 清掉 | ✅ 開機自己修好，42 秒；健康回報 WARN「repaired at this boot (42 s)」；`log/storage.log` 一行 |
| D4（N36、N-b） | 主與第一個備份 superblock 清掉，連開兩次 | ✅ 兩次都有 crit、p6 前 16 MiB 雜湊三次相同（沒格式化）、判定 valid、健康回報 WARN、紅燈 2.5 Hz（`FAULT DARK storage`）、dockerd 沒啟動（gate 兩筆拒絕）、overlay 上沒有 docker 的東西；擁有者的 `status.get`：verdict 1，key 15 有 `health`、`storage`；寫回兩個區塊後資料都在 |
| D6（N-e） | `log` 擁有者改成 65534 | ✅ crit 帶補救方法、p6 卸載、健康回報 WARN、紅燈 FAULT、dockerd 沒啟動；改回擁有者並重開後恢復 |
| D5 | factory-pending 的節點 + p6 全毀 → `F5 p6-broken` | ❌ 沒做（要一張未認領的新卡、要人在場）；離線有 `stage2` 的判定測試與 T4–T6b |
| A6 / A7 | 容器在 `nodev,nosuid` 的 p6 上實際跑一個映像 | ⚠️ 只確認 dockerd（overlay2）在新選項下啟動與運作；02 上沒有映像 |
| 第 2 輪 B-5 | 試用槽因 crit 退回後原因留不留得下來 | ❌ 沒做 |
| §4.4 | 修復進行中的紅燈 1 Hz | ⚠️ 只有離線 T19；節點上沒有觀察 |

