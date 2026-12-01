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
| F3-li 上鎖未完成 | 既有 claim.replay 測項 | 現 |
| F5 凍結 | N9 + §2 | 新 |
| F6 恢復原廠中 | N7 | 新 |
| F7 v1.6 轉換中 | N8 | —（v2.0 不做：使用者 2026-12-01 拿掉 v1.6 轉換） |
| F8 格式升級 | N17（提高 n、舊映像判太新） | 新（轉換程序等第一次改版） |
| F2、FM、F9 | — | v2.3 / #13 |
| 報廢 | app 流程 | — |

## 2. F5 的原因
| 原因 | 測項 | 狀態 |
|---|---|---|
| 讀不到、不存在、壞掉、太新 | N3（離線映像）、N17 | 新 |
| 身分不符 | N3；真機 **N34**（兩台交換卡片；只對晶片節點有意義：檔案節點的身分就是卡上的 node_id，換卡永遠相等） | 新、缺 |
| 身分讀不到 | N3 補案例 | 缺 |
| 內部錯誤 | N9 | 新 |
| 晶片沒回應、永久壞掉 | **N35**（I2C 故障注入） | 缺 |
| v1.6 legacy | N8 | —（v2.0 不做：使用者 2026-12-01 拿掉 v1.6 轉換） |
| bypass | **N4b** | 缺 |
| 出廠不可信 | N21 | 新 |
| p6 壞 | N27、**N36** | 新、缺 |
| 轉換殘缺 | **N25b**（TF 在 mkfs 與 HEAD 之間斷電） | 缺 |

## 3. 旁支狀態
| 規格 | 測項 | 狀態 |
|---|---|---|
| S-slot | N9、N23、N26 | 新 |
| S-ota | N24、N26、N33 | 新 |
| S-stage | N6、N13、N19 | 新 |
| S-p6 | N20 | 新 |
| S-chip | N35 | 缺 |
| S-pwr | N6、N7、N13 | 新 |
| S-bench | N17、N4 | 新 |
| S-bypass | N4b | 缺 |
| S-joinwatch（F1、F5 不重開） | **N37** | 缺 |
| S-root（不防） | 不測；文件照實寫 | — |

## 4. 轉移
| 轉移 | 測項 | 狀態 |
|---|---|---|
| T1 燒錄 | #255 晶片 PR | — |
| T2 第一次開機 | N18 | 新 |
| T3 認領 | 既有 claim 系列、N21、N31 | 現、新 |
| T4 加入 / 離開 | 既有 join / leave 系列、N13 | 現、新 |
| T5 加減主人 | — | #95 |
| T6 改設定、關電台 | 既有 settings 系列、N11 | 現、新 |
| T6n 網路更新 | 既有 net-update 系列、N32 | 現、新 |
| T7 自動重置 | — | #402 |
| T8 恢復原廠 / 轉讓 | N7、N16、N30 | 新 |
| TF 重做 p5 | N25、N25b | 新、缺 |
| TP、TA、TL、TS | app / #13 / #95 | — |
| T9 有效 → F5 | N3、N9 | 新 |
| T11 重燒、換卡 | N18（晶片 QR 部分屬 #255 晶片 PR） | 新 |
| TM0 維修 | 文件照實寫 | — |
| TR 離線後回來 | 既有 net-update 系列 | 現 |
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
| `reset-progress`、`lkg` | N7、N11、N14 | 新、H（N14） |
| p6 `prov-state` 寫入規則 | N21 | 新 |
| `batman-storage.crit` | N36 | 缺 |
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
| 只有 helper 掛 p5、寫 R | **N39** | 缺 |
| converge 是承載鍵最終寫入者 | N5、N22 | H、新 |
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
沒有測項的列先寫測項並記負向對照（修訂前的 build 42 或目前的程式），再寫產品程式。

| 規格 | 測項 | 負向對照 | 狀態 |
|---|---|---|---|
| uci 讀取：不存在＝rc 1 且 stderr 以 `": Entry not found"` 結尾（含 `/sbin/uci:` 前綴），其他是錯誤 | **N43** 真 uci 契約：WSL 用映像內 uci（qemu）錄 golden、CI 用 golden、節點 dv 再跑 | build 42 的比對方式在真 uci 下判成錯誤 | 新 |
| 暫存 > 0 byte 才算有暫存；ReadDir / Lstat 錯誤 fail-closed | `uciStagedIn` 單元（0 byte、非 0、讀不到） | 舊條件把 0 byte 當有暫存、把錯誤當沒有 | 新 |
| `uci batch` 回傳碼不當成功依據；commit 前檢查 overlay 空間；commit 後無暫存 | 單元＋真機故障注入（overlay 滿 / 唯讀） | build 42：秘密上線 | 新、M |
| 讀回確認＝再計畫一次為空，才寫 `wireless-verified` | 單元（注入讀回不符） | 移除確認 → 測項 FAIL | 新 |
| 上鎖計畫是白名單（非 sta 一律關、刪所有秘密）；valid 的 mesh `encryption=sae`；R 沒指名的非 sta 介面關 | 單元（多出來的介面、morse.sh 附帶的 AP） | 舊黑名單漏掉多出來的介面 | 新 |
| 依最終判定套用：其他 config 失敗 → f5 internal → 無線改套上鎖計畫 | 單元＋真機 | 修訂前 valid 無線留著 | 新 |
| S11 暫時性失敗重來最多 2 次；持續性不重來 | 單元（注入逾時 / crash） | — | 新 |
| 無線閘門：`/rom` 或 `/etc` 有 batconverge 才閘；verified 是這次開機、暫存 ≤ 0 byte、雜湊相符才放行；teardown 放行 | **N40**：真機改 wireless 後 `wifi up` → 拒絕；暫存 > 0 → 拒絕；拿掉 `/rom` 的 batconverge 檢查 → 測項 FAIL | build 42：照 uci 起 | 新 |
| 閘門碼只在 `_wdev_handler` 內執行（smart_manager 會 source 同一檔）；handler 都是 `.sh` | firmware lint | — | 新 |
| 「關」：closed → 刪 verified → down → 讀回 → 寫 R；之後 netifd respawn 不起 | N40 延伸（SL-3 動詞落地時）：kill netifd → radio 不起 | r7 設計下會起 | 新（SL-3） |
| 源頭拒絕：openmanetd 寫入 wireless 的 RPC 與自動寫入回 FailedPrecondition；rpcd ACL 頂層 uci write 不含 wireless；v1 無線動詞回 EState、開機不回放 | **N41**：呼叫 `UpdateRadioSettings` → 拒絕且雜湊不變；ACL lint；v1 動詞單元 | build 42：寫入並上線 | 新 |
| dpp 短按、`rc.button/rfkill`、`rc.button/wps` 移除；rootfs lint：所有寫 wireless 的檔都有處置 | rootfs lint（新增未登記寫入者 → FAIL） | 拿掉一個處置 → lint FAIL | 新 |
| `99_morse_radio_defaults` 只在值不存在時寫；chanfix 停用 | **N42**：p5 頻道 ≠ 42 的 bench 節點做新 overlay 第一次開機，`iw` 頻道＝p5 值且加入 mesh | 修補前＝42 | 新 |
| 執行期沒有其他 wireless 寫入（morse 真的起來時） | build 43：連續開機 N 次，閘門拒絕次數 = 0 | — | 新 |
| joinwatch：valid 沒有 verified 或雜湊不符且沒有 `closed` → 自動重開（`RDIS=0`）；f5 internal → 重開，條款在 `verdict_locked` 之前 | joinwatch 單元＋真機 | 修訂前 f5 NOREBOOT | 新 |
| autocommit：#255 映像沒有 verified 或判定 f5 → 不健康 → 退回 | 真機試用 | — | 新 |
| p5 只有 v1.6 紀錄、沒有 HEAD → factory-pending；v1.6 紀錄不讀不搬 | rstore 單元；bench 遠端升級（47ee） | 現在的程式判 F7 | 新 |
| 開 / 改＝試用、健康才確認、未確認回舊的一份；撤銷不回 | SL-3 設計時定測項 | — | —（SL-3） |
| meshled 的「無線被拒 / f5 internal」樣式 | 真機目視（遠端：meshled.state） | — | 新 |
| 重開到 up、到加入 mesh、到 app 看得到的時間（47ee、Pi4 RTO） | build 43 量測 | — | 新 |
| 程序參數與 `/proc` 的金鑰外洩處理 | M | — | M |

既有 v1.6 測項（認領、入網、離網、改設定、網路更新、claim.replay）在 v2.0 映像上全部重跑：寫入路徑換成了新的提交方式。
