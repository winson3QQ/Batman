# #255 ⑥ 晶片後端：追溯表（255-chip-backend-trace）

設計：`docs/design/255-chip-backend.md`（凍結 v3）。每一列是設計裡的一個狀態、轉移、契約、擁有權規則或安全宣稱，對到證明它的測試。**測試先於產品程式**：表裡標「待寫」的測試在對應的產品程式之前寫好，並先在沒有這項改動的 main 上錄一次失敗（負向對照）。

層：**Go** = `go test -tags prov_se`（假晶片 `se608/fakechip`）；**sh** = shell 單元；**DV** = 每日驗證的真機單元；**真機** = 一次性、要人或要換卡。狀態：待寫／已有／不在本版。

分批：**切片 1**（S11 與 joinwatch：晶片決定判定）→ **切片 2**（helper 載入身分、服務中的晶片故障）→ **切片 3**（`se-burn`、版號與下限、協定 PR 3 另列）。切片 1 可以用第 1 顆晶片在 47ee 上做真機（它的槽 1 有金鑰，§8.5 E10），不用等第 2 顆。

## 切片 1：S11 判定與自動重開（§3.2、§4、§5）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| T1 | §3.2 表第 1 列 | 晶片的 id = `node_id` → `valid` | `TestChipNodeIDMatches` | Go | 待寫 |
| T2 | §3.2 表第 2 列；S3 | id 不同 → `f5 identity`，R 沒有被寫 | `TestChipNodeIDDiffers` | Go | 待寫 |
| T3 | §3.2 表第 3 列；S4 | 讀不到 → 重試，第 10 次仍失敗才 `f5 identity-lost`；第 3 次成功 → `valid` | `TestChipNodeIDRetries`（假晶片的 `DropWakes`） | Go | 待寫 |
| T4 | §3.2 步驟 3 | 單次嘗試有 2 秒上限；10 次總時間在 stage 1 的 60 秒內，原因不會變成 `internal` | `TestChipNodeIDBudget`（假時鐘） | Go | 待寫 |
| T5 | §3.2；A11 | 未認領（`factory`）的 R：S11 不呼叫 `liveID` | `rstore` 既有測試 + `TestStage1FactoryDoesNotReadChip` | Go | 待寫（一條） |
| T6 | §3.5 第 2 點 | `--stage1` 取不到晶片鎖（不阻塞）= 當作讀不到並重試 | `TestChipNodeIDLockBusy` | Go | 待寫 |
| T7 | §3.2 joinwatch (1) | `f5 identity-lost` → `reboot_helps` 回 0；`f5 identity`、其他 `f5`、`f1` 仍回 1 | joinwatch 單元（既有測試檔加案例；把 `identity-lost` 當「不重開」的既有案例一起改） | sh | 待寫 |
| T8 | §3.2 joinwatch (2) | `f5 identity-lost` → `jw_reboot_after` 回 `T_SHORT`；其他 `f5` 回 `T_REBOOT` | 同上 | sh | 待寫 |
| T9 | §4 迴圈 1 | 自動重開仍受 `GAP_BOOTS`、`UNJOINED_MAX`、p6 未掛上限制 | 同上（三個 NOREBOOT 案例） | sh | ✅ `tests/sl2/jw-identity-lost-255.sh`（真的 joinwatch run 迴圈：十次 `f5 identity-lost` 開機只自動重開一次；GAP_BOOTS、UNJOINED_MAX 各擋下一次；p6 沒掛上不重開，由「batdata not mounted — cannot record the reboot」那條決定；負對照：`reboot_helps` 對 identity-lost 回 1 → 3 FAIL），進 CI（2026-12-17，H1） |
| T10 | §3.7 第 4 列；負向 12 | 白箱映像：`se-fail-s11` 存在 → 這次開機 `identity-lost`、檔案被刪；下一次開機 `valid`。正式建置：同一個檔 → `valid`、檔案不動 | Go：兩個 build tag 各一條；DV：`chip-s11-lost` | Go + DV | Go **部分**：`chipid_test.go` 的 `TestChipNodeIDSeam`（注入的 `d.fail`）與 `TestConsumeOneShot`（一次性檔案的條件），都在 `prov_se` 標籤下；「白箱版 `seFailS11` 接到 `/etc/batman-prov-test/se-fail-s11`」與「正式版同一個檔 → `valid`、檔案不動」各一條的接線測試沒有（審查 2026-12-17 m6）。**真機：不做（擁有者 2026-12-17）**——要連續兩次開進白箱映像，而白箱映像只能是試用槽：`batman-slot` 永遠不提交 -wbox 映像（#254 F1，`batman-slot:1300-1316`，6c89 實測 `never committed`），試用一重開就回到已提交的槽，`tryboot-other` 在 valid 判定下拒絕，重新 OTA 會換掉 overlay（注入檔隨之消失）。由 Go（S11 注入點一次性、只在測試建置）、T9（joinwatch 對 identity-lost 的有界重開）與 T36（真機 S89 讀不到晶片）分別涵蓋；缺的是三者在真機上串成一次 |
| T11 | §3.7 第 5 列；負向 3 | 晶片節點的卡插到 02（沒有晶片）→ `f5 identity-lost`，`join.log` 有一次 `AUTOREBOOT`、之後 `NOREBOOT`；放回 → `valid`，p5 逐位元組相同 | 真機，一次 | 真機 | 待寫（步驟） |
| T12 | A4 | I2C 在 S11 判定前可用：冷開機 5 次，每次 `chipNodeID` 第一次就成功 | 真機量測（log 行數）；Go：`converge/stage1log_test.go` `TestChildStage1LogsStderr`、`se608/dev_test.go` `TestChipWokenByOtherTraffic` | 真機 + Go | ✅ 2026-12-17，6c89，Shelly 斷電冷開機。**量法先修**：S11 時 syslog 還沒起（logd 是 S12），子程序那行「identity read at try N」只寫到 stderr，而 exec 沒人讀，原本的量法看不到重試 → `ChildStage1` 把子程序 stderr 寫進 converge.log 與 kmsg（負對照：拿掉 → `logged []`）。**修正前**：5/5 次都是 try 2，第 1 次 `GenKey returned status 0xee (watchdog about to expire)`；翻轉測試：停掉 batclock → try 1、再開 → try 2——batclock 在 S11 探 RTC（0x68）時把同一條匯流排上的 608B 叫醒，叫醒脈衝不重設醒著的晶片的看門狗。A4（I2C 可用）成立：第 1 次晶片就有回應。**修正**：`se608` 的 `wake()` 先送 idle 再送脈衝（資料手冊 [608B-TNG] §7.1.1；負對照：舊 `wake()` → `no response`）。**修正後**：batclock 照跑（`rtc: absent`），5/5 次 try 1，判定 valid |
| T13 | 負向 11 | `f5 identity` 不自動重開 | T7 的一個案例 + T11 的變體（改 `node_id`） | sh + 真機 | 待寫 |

## 切片 2：helper 的身分與服務中的晶片故障（§3.3、§3.4）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| T20 | §3.3 第 1 列 | 新卡 + 已燒錄 + 非試用 → 寫 `node_id` 一次、服務 | `TestEnsureIdentitySE/new-card` | Go | ✅ 已寫、通過（切片 2） |
| T21 | §3.3 第 2 列；負向 7 | 新卡 + 試用槽 → 不寫、不服務 | `…/new-card-trial` | Go | ✅ 已寫、通過（切片 2） |
| T22 | §3.3 第 3 列；負向 5 | 新卡 + 未燒錄或 6 次讀不到 → 不寫、不服務 | `…/new-card-blank`、`…/new-card-silent` | Go | ✅ 已寫、通過（切片 2） |
| T23 | §3.3 第 4 列 | 未認領、`node_id` 相同 → 服務 | `…/unclaimed-same` | Go | ✅ 已寫、通過（切片 2） |
| T24 | §3.3 第 5 列；負向 2 | 未認領、id 不同 → 旗標 → `s89Step` 把 `f1` 改成 `f5 identity`；不服務；R 沒有被寫 | `…/unclaimed-differs` + `TestS89AppliesIdentityFlag` | Go | ✅ 已寫、通過（切片 2） |
| T25 | §3.3 第 7 列；負向 4 | R 有檔案金鑰組 → `f5 identity`、不服務、不產生任何身分、`node_id` 不變 | `…/file-node-R` | Go | ✅ 已寫、通過（切片 2） |
| T26 | §3.3 第 8 列 | 已認領、相同、已燒錄 → 載入、服務、持晶片鎖 | `…/claimed-ok` | Go | ✅ 已寫、通過（切片 2） |
| T27 | §3.3 第 9 列；S5 | 已認領、S89 6 次讀不到 → 不服務、判定不動 | `…/claimed-silent` | Go | ✅ 已寫、通過（切片 2） |
| T28 | §3.3 第 10 列；S5 | 已認領、憑證不合 → 不服務、log 指向 `se-burn cert` | `…/claimed-bad-cert` | Go | ✅ 已寫、通過（切片 2） |
| T29 | §3.3 末列 | R 讀不到 → 不服務（不像檔案映像用副本） | `…/R-unreadable` | Go | ✅ 已寫、通過（切片 2） |
| T30 | §3.3「一個寫者」 | helper 不直接呼叫 `SetVerdict`；旗標由 `s89Step` 套用，套用後迴圈結束、不會改回 `f1` | `TestS89AppliesIdentityFlag` | Go | ✅ 已寫、通過（切片 2） |
| T31 | §3.1；A7 | 晶片映像不建立 `/etc/batman-prov/identity/` | `…/claimed-ok` 的斷言 | Go | ✅ 已寫、通過（切片 2） |
| T32 | §3.4 錯誤分類；負向 10 | `CheckMac` `0x01` 計入失敗次數；暫時失敗不計數、不放行、不把計數歸零 | `TestCheckMacClassification`（`keystore`）、`TestClaimReplayTransient`、`TestClaimVerifyTransient`（`node`） | Go | ✅ 已寫、通過（切片 2） |
| T33 | §3.4 `decryptSecrets` | `netRoot`、`openSecrets` 分得出「晶片暫時失敗」與「資料錯誤」 | `TestSecretsTransient`、`TestPsksReplayKeyTransient` | Go | ✅ 已寫、通過（切片 2） |
| T34 | §3.4 試用中 | 開始服務後晶片失敗、重試也失敗 → 刪 `provd-stable`、這次開機不再寫 | `TestStableDroppedOnChipFault`；「立刻重試一次」在 `TestCheckMacClassification` | Go | ✅ 已寫、通過（切片 2） |
| T35 | §3.4 R101 | 已提交的槽、開機後晶片死掉 → 不碰晶片的請求照常、碰晶片的回暫時失敗、判定不變 | `TestServeWithDeadChip` | Go | ✅ 已寫、通過（切片 2） |
| T36 | §3.7 第 3 列 | 真節點上 `se-fail` 讓 S89 讀不到 → 不服務；恢復後重啟 helper → 服務 | DV `chip-s89-fail` | DV | ✅ DV `scripts/dv/chip-s89-fail-255.sh`：6c89 白箱晶片映像 `2.0.2-wsl.21+221b9cb.fw33ccb76.bench.dirty.wbox-test`（B 槽試用、按住）8/8 PASS——注入 999 次 → helper 活著、沒有 socket、`chip not read after 6 tries … serving nothing`、注入檔被用掉；重啟 → serving、`chip … is R's node_id (valid)`（2026-12-17，H1） |
| T37 | 負向 1 | uid 471 開 `/dev/i2c-1` → EACCES；承租容器裡沒有這個裝置 | DV `chip-i2c-perms` | DV | ✅ DV `scripts/dv/chip-i2c-perms-255.sh`：6c89 `/dev/i2c-1` crw------- root、uid 471 開 → Permission denied、root 開得了（正向對照）；承租容器（47ee 上 OTS 的 5 個）都沒有 i2c 裝置。負對照：暫改 0666 → 2 FAIL（`uid=471 OPENED`），已改回。晶片判定的另一個負對照：檔案節點綁一份 `BATMAN_PROV_BACKEND=se` 的戳記 → prov-sec 判定 FAIL `chip image has a private-key file`（47ee，prov-sec-254 PASS 14/14）（2026-12-17，H1） |
| T38 | 負向 6 | 假晶片回原本的公鑰但簽不出來 → `id/prove` 失敗 | 協定 PR 3 | Go | 不在這一批（PR 3） |
| T39 | A6 | `batpower` 不對 0x60 發任何傳輸 | 真機 E0b：`i2c` 追蹤 10 分鐘 | 真機 | 追蹤做不了（bench 核心沒有 i2c 的 trace 事件）；改用原始碼與行程狀態當證據（見「進度」） |

## 切片 3：燒錄、版號與下限（§3.5、§3.6）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| T50 | §3.5 表第 1 列；負向 9 | helper 服務中 → `se-burn`（任何模式）拒絕 | `TestSeBurnRefusesWhileServing` | Go | ✅ 已寫、通過（切片 3） |
| T51 | §3.5 表第 2 列 | 試用槽 → 拒絕 | `TestSeBurnRefusesOnTrial` | Go | ✅ 已寫、通過（切片 3） |
| T52 | §3.5 表第 3 列 | S0–S3 只在新卡（沒有 `node_id`）動作；已認領、或帶別的 `node_id` → 拒絕 | `TestSeBurnNeedsNewCard` | Go | ✅ 已寫、通過（切片 3） |
| T53 | §3.5 表第 4 列；負向 9 | `se-burn cert`：槽 8 沒有合格憑證 → 寫；已認領且憑證合格 → 拒絕；未認領 → 可換 | `TestSeBurnCertGate` | Go | ✅ 已寫、通過（切片 3） |
| T54 | §3.5；A16 | 已認領修憑證寫回原 DER 後 helper 服務、App 釘的 DER 相同 | `TestBurnFlow`（修復那一段：同一張 DER 逐位元組寫回）、`TestSeBurnCertGate`（已認領、槽 8 沒有合格憑證 → 可寫）；真機（第 2 顆） | Go + 真機 | Go ✅（切片 3）；A16 ✅。**真機 ✅（2026-12-17，6c89 第 2 顆，擁有者同意）**：`se-lab data-write 8`（破例對第 2 顆，擁有者同意）把槽 8 第 0 塊寫成 A5 → helper `the certificate in slot 8 does not match the chip (repair: se-burn cert) … serving nothing`、判定仍 valid；停 helper、`se-sign cert`（燒錄紀錄裡的原 DER，經 `se-burn cert`）→ 槽 8 與寫壞前讀出的內容逐位元組相同、`S4`；重啟 → `chip … is R's node_id (valid)`、`serving`。紀錄的 `host` 依工具提示改成目前位址。App 端沒有實際登入（槽 8 逐位元組相同 → 釘的 DER 相同，推論） |
| T55 | §3.6 版號 | 版號 `2.0.2-wsl.N` 的映像在下限 `1.5.0`（不升，2026-12-04 修訂）之下建得出更新檔；下限等於 `2.0.2` 也建得出、高於它（`2.0.3`）被拒；`ParseVersion` 接受晶片映像的完整版號字串 | `tests/sl7/min-version-build-255.sh` 的 B1 加 3 個案例；`release/floor_test.go` 加案例 | sh + Go | 已寫（3b） |
| T56 | §3.6；負向 8 (a) | `2.0.2` 節點上 App 推 `1.5.14-wsl.42` → helper 拒絕，另一槽沒有被寫。對照：main（下限 1.5.0）不拒絕 | Go（`node/update` 既有測試加案例）+ 真機一次 | Go + 真機 | 不在成果二：下限不升（使用者 2026-12-04），連同真機驗證移到 v3.0 的 #256 |
| T57 | §3.6；負向 8 (b) | 另一槽是 `1.5.14-wsl.42` 時 `batman-slot rollback` → 拒絕 | sh（SL-7 既有測試加案例）+ 真機一次 | sh + 真機 | 不在成果二：下限不升（使用者 2026-12-04），連同真機驗證移到 v3.0 的 #256 |
| T58 | A15 | `2.0.2` 的試用映像故意失敗 → 期限到退回 `1.5.14` 的舊槽，節點回得來 | 真機，**在升下限的 commit 合併之前做** | 真機 | 不在成果二：下限不升（使用者 2026-12-04），連同真機驗證移到 v3.0 的 #256 |
| T59 | §3.6 表第 1、2 列 | 晶片映像裝到檔案節點（已認領、未認領各一）→ 不提交、退回 | 真機（02） | 真機 | 真機 ✅（2026-12-05：已認領的 02 與未認領的 47ee 各一次，都不提交、自己退回；紀錄在 `255-proto-v2-trace.md` F 段） |
| T61 | 晶片設定 §5.2 每一列 | S0→S4 一次一步；每個中斷點重跑同一個指令就接下去；結果是 helper 的後端認得的晶片 | `seburn`：`TestBurnS0ToS4`、`TestInterruptions` | Go | ✅（切片 3） |
| T62 | 晶片設定 §5.2「非本設定的晶片」 | 變體影像、鎖了別的槽 → `foreign`，任何步驟與憑證都拒絕；晶片沒回應是錯誤、不是狀態 | `TestForeignChipsRefused`；真機：第 1 顆晶片 `se-burn status` → `foreign` | Go + 真機 | ✅（切片 3；真機唯讀 2026-12-04） |
| T63 | 晶片設定 §5.2（鎖定是不可逆的） | 晶片回「成功」但其實沒鎖：以讀回的鎖定位元組為準，步驟回報失敗 | `TestLockThatDoesNotLock` | Go | ✅（切片 3） |
| T64 | 晶片設定 §5.1（stdin、秘密） | 序號不符 → 什麼都不做；S1 要秘密、S1 / S3 要輸入、S0 / S2 不讀；秘密不出現在輸出與錯誤訊息 | `TestInputRules`、`TestNoSecretInOutput`、`TestSeBurnUsageAndInput` | Go | ✅（切片 3） |
| T65 | 晶片設定 §5.1、§5.4（紀錄） | 秘密只產生一次；S1 的回覆遺失後紀錄仍是「待寫入」、沿用同一個秘密、S3 再確認；沒有 `-lock` 什麼都不做、不建紀錄 | `se-sign`：`TestBurnFlow`、`TestBurnFlowLostAnswerAtS1` | Go | ✅（切片 3） |
| T66 | 晶片設定 §4「燒錄後讀回時的比對規則」、「獨立重算」 | 開發者電腦自己的設定表與燒錄程式的影像逐位元組一致；讀回的資料包每一條規則都擋得住（18 種改動） | `TestExpectedConfigAgreesWithTheBurnImage`、`TestCheckBundle` | Go | ✅（切片 3） |
| T67 | 晶片設定 §5.4（`se-sign sign` 的拒絕） | 秘密還沒被晶片確認不簽；身分金鑰已屬於另一筆紀錄不簽；被改過的資料包不簽；沒有紀錄的已鎖晶片不碰 | `TestBurnFlowSignNeedsConfirmedSecret`、`TestBurnFlowRefusals` | Go | ✅（切片 3） |
| T68 | 晶片設定 §5.4（保管） | 紀錄與開發根的目錄必須是 0700、檔案 0600；開發根不被取代；密碼錯就不簽 | `TestStoreModes`、`TestBurnFlow`、`TestBurnFlowRefusals` | Go | ✅（切片 3） |
| T69 | §3.6 build tag | `BATMAN_PROV_SE=1` → `-tags prov_se`（與 `prov_test` 併用時是 `prov_test,prov_se`）；晶片映像的 helper 帶晶片驅動、其他映像不帶 | Makefile 片段的四種組合（PR 內）；firmware `build-board.sh --se` 的 rootfs 檢查；`cmd/deps_test.go` | 建置 | 見「進度」 |
| T60 | §3.6 表第 3 列 | 檔案映像裝到晶片節點 → helper 不服務、不產生軟體身分、退回 | Go（`ensureIdentity` 既有路徑的斷言）+ 真機 | Go + 真機 | Go ✅；真機 ✅（2026-12-05，第三台：helper 不服務、沒有軟體身分、601 秒退回；紀錄在 `255-proto-v2-trace.md` F 段第二輪） |

## 不在這份表

- 協定（`node_cert` v2、`id/prove`、App 的驗證與顯示）：晶片 PR 3 的追溯表。
- `se-burn` 的步驟在真晶片上（F1）：用第 2 顆晶片，要使用者同意（不可逆）；Go 的部分是 T61–T68。
- 恢復出廠對 `node_id`：⑦ 的設計。

## 沒有測試、只靠文件的

| 設計 | 為什麼 |
|---|---|
| §13 B7：匯流排上接線的人可以對晶片下任何指令 | 威脅模型已接受；晶片端擋得住什麼在 §8.5 的 E8 |
| §3.6：root 直接 `sysupgrade` | 等於重燒；是否比下限沒有核對（設計 §3.6 ⚠️） |

## 進度

- **切片 1（2026-12-04，PR #472）**：T1–T6、T10 的 Go 部分（`cmd/batman-provhelper/chipid_test.go`，`-tags prov_se`；T5 在 `rstore/rstore_test.go`）、T7、T8、T13（`tests/sl2/joinwatch-sl2-255.sh`、`tests/prov-p2/joinwatch-verdict-255.sh`）已寫並通過。真機（47ee、第 1 顆晶片）：晶片版的 `--stage1` 判出 `f5 identity`、`f5 identity-lost`（鎖被佔住）、`valid`（R 的副本、`node_id` 改成晶片的 id）；節點上實際走了一次「讀不到 → 約 1 分鐘後自動重開 → 下一次開機讀到晶片、判 `f5 identity`、不再重開」（T11 的自動重開部分、T13 的真機部分）。安全審查加出兩個測試：重開前要讀得回紀錄（`jw_recorded`）、單次嘗試 2 秒上限（`TestChipNodeIDHungBus`）。**還沒做**：T9 的新增案例、T10 的每日驗證單元（要白箱晶片映像）、T11 的換卡（要晶片映像）、T12（冷開機 5 次）。
- **切片 2（2026-12-04）**：T20–T35 的 Go 測試已寫並通過，分三處：`keystore/se_test.go`（晶片後端對假晶片：載入、拒絕的每一種、認領比對的分類與重試、連線簽章、ECDH）、`cmd/batman-provhelper/identity_se_test.go`（§3.3 每一列，R 是磁碟上真的 R）與 `s89_test.go`、`stable_test.go`（旗標、等待、`provd-stable`），`node/chipfault_test.go`（暫時失敗時節點回什麼；不需要晶片建置）。變異對照 23 個（含安全審查加出的 3 個：空的 `node_id` 檔、S11 已判 `f5` 的開機、helper 重啟後仍不寫 `provd-stable`），結果在 PR。**T37 主機那一半**：47ee（`1.5.14-wsl.42`）上 `/dev/i2c-1` 是 `crw------- root root`；以 uid 471 開它 → `Permission denied`；對照：root 開得了、uid 471 開得了 `/etc/passwd`。容器那一半沒有驗（47ee 當時沒有容器在跑）。**T39 / A6**：`batpower` 唯一的 I2C 存取是 `i2cget -y $I2C_BUS $I2C_ADDR 0x02 w`，位址來自設定、預設 `0x40`（`feed/batman-provision/files/usr/bin/batpower:44-45, 61`）；47ee 上它以 `source=none` 在跑、沒有開著任何 `/dev/i2c-*`。bench 核心沒有 i2c 的 trace 事件，所以「追蹤 10 分鐘」沒有做。**還沒做**：T36、T37 的 DV 單元、T38（PR 3）；真晶片上的切片 2（要一顆已燒錄的晶片 = 切片 3 的 `se-burn` 之後）。
- **切片 3 前半（2026-12-04，PR #474，已合併）— 下面這一段是合併前寫的，其中「還沒做 F1」已過時：F1 在 2026-12-04 做完**。第 2 顆晶片在第三台 Pi 4 上由 `se-burn` 一步一步燒完：S0 → S1 → S2 → S3（11:04:48–11:05:05Z），開發者電腦 `se-sign` 簽出憑證寫入後 → S4；節點 id `d8a528e1fd8ba25b63`。晶片映像 `2.0.2-wsl.1` 開機後 helper 寫出 R 的 `node_id` 並以晶片服務（切片 2 的服務那一半）。仍未做：T54 的真機、T55–T60、T36、已認領晶片節點的項目（等協定 ④、⑤）。
- **切片 3（合併前的紀錄）**：`seburn` 套件、helper 的 `se-burn [status|cert]` 與把關、開發者電腦的 `se-sign`，T50–T53、T61–T68 的 Go 測試已寫並通過；變異對照 25 個全部被抓到。真晶片（唯讀，只有 `se-burn status`）：第 1 顆 → `foreign`（變體影像，位元組 26–29、32–33、102、104、108 不同），第 2 顆 → `S0`。**還沒做**：F1（真的燒第 2 顆）、T54 的真機、T55–T60（版號與下限；A15 先在節點上試）。
