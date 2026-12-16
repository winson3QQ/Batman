# #255 協定換成 v2：追溯表（255-proto-v2-trace）

設計：`docs/design/255-608b-impl.md` §2.1、§2.6、§3、§4.3、§4.4（協定部分 2026-12-04 同步，#475）。向量：`tests/vectors/219-protocol/` 的 `v2` 一組（#478）。這一輪把 App 與節點**一次**換成 v2，不做新舊都認的過渡（§3.2、§10 Q7）。

每一列是設計裡的一個契約、轉移或安全宣稱，對到證明它的測試。負向對照寫在各測試的註解裡（拿掉哪一項檢查會讓它失敗），實際跑過的變異列在實作 PR。

層：**Rust** = `app/rust/batman-proto/test-all.sh`（dev 與 field 兩種建置）；**Go** = `go test ./...`（檔案後端）與 `go test -tags prov_se ./...`（假晶片）；**vec** = `tests/vectors/219-protocol/ci-check.sh`；**sh** = shell 單元；**DV** = 每日驗證的真機單元；**真機** = 一次性，要人或要上電。狀態：**有** = 測試在 main 上會跑；**待做** = 還沒有；真機項目另有步驟。

## 實作時定的細節（設計沒有寫死的）

| # | 細節 | 定案與理由 |
|---|---|---|
| D1 | helper 的新動詞 | `sign.session`，參數 `{1: h(32)}`，回 `{1: sig(64)}`。它是**唯讀動詞**（不拿 helper 的大鎖）：登入不可以排在一個要跑幾分鐘的狀態變更後面，而它本身不改任何狀態（用途固定、內容是呼叫端給的交握雜湊）。provd 經 `ro` 通道送。`sign.static` 刪除；`sign.ecdh_proof` 保留（只有檔案後端答得出來）。 |
| D2 | `sign.session` 的額度 | helper 全機每秒 4 次、可累積 8 次，與其他簽章的每秒 2 次分開。provd 每條連線只問一次，新連線受既有的交握上限（每分鐘 20 次）限制，正常用不到；這個額度只限制被攻陷的 provd 能讓晶片簽多快。它**不扣**唯讀動詞共用的額度（那個額度會被所有連線的狀態輪詢用掉，登入不該因此被拒）。 |
| D3 | `id/prove` 的失敗回應 | 同一條連線第二次 → `E_FORBIDDEN`，helper 不會被問第二次。helper 暫時簽不了（晶片沒回）→ `E_BUSY`，超過額度 → `E_RATE`；這兩種都不算掉這條連線的那一次，可以再送。body 不是空的 → `E_BAD_OBJECT`。**App 端**：節點對 `id/prove` 回錯誤不是對身分的判定——claim 與 login 以 `ProveRefused` 結束（畫面：「節點現在忙碌，請再試一次」），replay 以 `Refused{"id/prove"}` 結束（`E_BUSY`、`E_RATE` → 再試）；只有簽章不對、high-s、沒有第 1 項才是「憑證被拒」（安全審查 2026-12-05 第 1 項）。 |
| D4 | App 的 `Verified` | 加 `chip`、`claim_sn`、`proof_pub`；刪 `sn`。`dac_pub` 在晶片樣式是槽 1 公鑰（憑證主體金鑰），與節點端 `DACPub()` 一致。 |
| D5 | App 的錯誤與回應格式 | `nodecert::Error` 加 `Proof`（簽章不對、high-s、節點答錯誤、沒有第 1 項）、`Profile`、`RootSignature`；刪 `SigStatic`。三個流程以既有的 `End::CertRejected` 帶出，畫面沿用「憑證被拒」那一類。回應照 CDDL（`* uint => any`）：只讀第 1 項，多出來的項目不看。 |
| D6 | field 建置 | 沒有開發根公鑰：晶片樣式一律 `Untrusted`，而且晶片憑證的解析程式整段不編進去。檔案樣式在已認領節點登入（釘住的憑證）維持今天的行為；第一次接觸與離線檢查兩種樣式都 `Untrusted`。 |
| D7 | v1 的 7 欄 `node_cert` | 一律拒絕（`Malformed`），不做專門的「請更新節點」畫面（bench 的節點與手機一起換，Q7）。 |
| D8 | provd 對 helper `boot_id` 的輪詢 | 保留；`node_cert` 不再含 `boot_id`，helper 重啟後仍重組一次（重新讀後端與憑證），行為與今天相同。 |
| D9 | 畫面（Q9） | 登入後狀態頁「技術資訊」裡：`安全晶片 有`／`安全晶片 沒有`，來自這次登入驗過的憑證樣式。只加一行文字，不動 Dart 與橋接的產生碼。 |
| D11 | 測試根不可進產品 | `test-vectors` 這個 feature 會讓 App 信任向量的測試根（私鑰是公開的）。它只給 `cargo test` 用：release 建置開了它就編不過（`compile_error!`），`check-field-build.sh` 的對照組也要求 dev 建置裡是 bench 的根、而且沒有測試根。 |
| D12 | provd 讀身分時的一致性 | `buildNodeCert` 開始與結束各讀一次 helper 的 `boot_id`，不同（helper 中途重啟）就整個重讀；`boot_id` 不是 16 位元組、`sig_ecdh` 不是 64 位元組都不組 `node_cert`。 |
| D13 | 簽發者名稱 | `secert.Build` 只接受 ASCII 英數的 1–2 個字元，與 App 的驗證一致（之前 Go 會簽出 App 拒絕的名稱）。 |
| D10 | field 建置檢查的標記 | 以「開發根公鑰的 65 個位元組」當標記（`check-field-build.sh`）；`dev:` 不再是標記（釘住的檔案憑證在每種建置都要過 dev 規則），`se:` 太短、會誤中別的字串，不用。 |

## A. 節點端（§2.1、§2.6）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P1 | §2.1 `SignPurpose` | 檔案後端簽 `Session`：`"batman-node-session-v1" ‖ h`，`h` 剛好 32 位元組，low-s，以憑證金鑰可驗；欄位形狀不對 → 拒絕 | `keystore` `TestGenerateLoad`（Session 一段） | Go | 有 |
| P2 | §2.1 | 檔案後端拒絕 v1 的 static 用途；晶片後端照舊只簽 `Session` | 同上；`TestSESignPurpose`（`prov_se`） | Go | 有 |
| P3 | §2.6；D1 | `sign.session`：只收 `{1: 32 位元組}`，回 64 位元組簽章；`sign.static` 不再有回應；大鎖被佔住時照樣回答 | `node` `TestSignSessionVerb`、`TestReadOnlyListClosed` | Go | 有 |
| P4 | D2 | 一瞬間第 9 次 → `ERate`；一秒後多 4 次；不影響 `sign.ecdh_proof` 的額度；共用的唯讀額度用完時照樣回答 | `node` `TestSignSessionRate`、`TestSignSessionNotBehindTheSharedQuota` | Go | 有 |
| P5 | §2.6 | `info.cert` 回 `{1: cert, 2: sn, 3: backend}`，檔案 = `"file"`，晶片 = `"se"` | `node` `TestInfoCertBackend` | Go | 有 |
| P6 | §2.6；§3.1 | 檔案樣式的 `node_cert` 剛好是欄位 1、2、4、6、7；provd 只要了一次 `sign.ecdh_proof`，沒有 `sign.static` | `provd` `TestBuildNodeCertFile` | Go | 有 |
| P7 | §2.6；§3.1 | 晶片樣式剛好是欄位 1、2、7；provd 沒有向 helper 要任何簽章 | `provd` `TestBuildNodeCertChip` | Go | 有 |
| P8 | §2.6；D12 | 不認得的 `backend`（或 helper 沒給）→ 不組 `node_cert`、不就緒，不猜樣式；`boot_id`／`sig_ecdh` 形狀不對、helper 在讀取中途重啟 → 不組 | `provd` `TestBuildNodeCertUnknownBackend`、`TestBuildNodeCertChecksWhatItRead`、`TestBuildNodeCertRereadsAfterAHelperRestart` | Go | 有 |
| P9 | §2.6 `id/prove` | 匿名、候選、擁有者、會員、重新取得五種角色都可送；簽的是送出請求的那條連線的 `h` | `provd` `TestIDProveEveryRole`（假 helper）；`TestRealHelper*` 的 `proveReal`（真 helper，以憑證金鑰驗） | Go | 有 |
| P10 | §2.6；D3 | 同一條連線第二次 → `E_FORBIDDEN`，helper 只被問一次；另一條連線有自己的一次 | `provd` `TestIDProveOncePerConnection` | Go | 有 |
| P11 | D3 | helper 忙 → `E_BUSY`、超過額度 → `E_RATE`，之後同一條連線再送會成功；helper 端：後端暫時失敗 → `EBusy`，恢復後成功 | `provd` `TestIDProveHelperBusy`；`node` `TestSignSessionTransient` | Go | 有 |
| P12 | §2.6 | body 有內容 → `E_BAD_OBJECT`；帶 idem → `E_UNSUPPORTED`；兩者都沒有問 helper | `provd` `TestIDProveBadRequest` | Go | 有 |
| P13 | §3.4 | 兩種樣式的 msg2 與向量逐位元組相同；第一則 transport 訊息解開是 `id/prove` 請求；假 msg2 的長度等於真的（向量 `fake_msg2_len`） | `provd` `TestRespondNXVectorV2` | Go | 有 |
| P14 | §2.6 | `peers/challenge` 照舊被拒 | `provd` 既有的路由測試 | Go | 有 |
| P15 | §3.1 向量 | helper 後面放向量的身分時，provd 組出的兩種 `node_cert` 與向量逐位元組相同（第 2 欄是 provd 自己的靜態金鑰，換成向量的再比） | `provd` `TestNodeCertMatchesVectorsV2` | Go | 有 |
| P16 | §2.6 末段 | 晶片節點開機後有廣播，且 `provd-stable` 出現時 `node_cert ready` 已在 log。負向對照 = 2026-12-04 的晶片映像（provd 一直在身分退避） | 真機（第三台） | 真機 | 有（真機 2026-12-05：第三台、`2.0.2-wsl.3`，`node_cert ready (443 B, se form)` → `adv registered` → 之後才 `provd-stable`） |

## B. App 的 `nodecert`（§3.1、§3.2、§3.4）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P20 | §3.1 檔案樣式 | 向量 `v2.file.node_cert` 通過；`device_id`、`ecdh_pub`、`claim_sn`（= 節點 id）、`proof_pub`（= 憑證金鑰）、`chip = false` | `v2_file_form_verifies` | Rust | 有 |
| P21 | §3.1 晶片樣式 | 向量 `v2.chip.node_cert` 通過（dev 建置）；`dac_pub` = 槽 1、`ecdh_pub` = 槽 2、`proof_pub` = 槽 0、`claim_sn` = 晶片序號（≠ 節點 id）、`chip = true` | `v2_chip_form_verifies` | Rust | 有 |
| P22 | §3.4 | 向量 `v2.negative` 的 22 張每一張都被拒，原因落在向量標的那一類；六類都至少出現一次 | `v2_every_negative_is_refused_for_its_reason` | Rust | 有 |
| P23 | D7 | v1 的 7 欄 `node_cert` → 拒絕（釘住、第一次接觸、離線三條路） | `v1_node_cert_is_refused`、`m1_vector_join_request_carries_a_v1_node_cert_and_is_refused` | Rust | 有 |
| P24 | §3.2；D6 | field 建置：兩種樣式在第一次接觸與離線檢查都是 `Untrusted`；晶片節點在 claim 與已認領登入都在 `id/prove` 之前被拒 | `first_contact_field_build_refuses_dev_certificates`、`field_build_refuses_a_chip_node_before_writing_anything`、`field_build_refuses_a_pinned_chip_node` | Rust | 有 |
| P25 | §3.2；D10 | field 建置的函式庫裡沒有開發根公鑰；對照組（dev-trust 建置）裡剛好有一把 | `app/tools/check-field-build.sh`（`FIELD_CARGO_ARGS="--features dev-trust"` 會 FAIL） | sh | 有 |
| P26 | §3.2 | 憑證有效但不是釘住的那張 → `NotPinned`（兩種樣式） | `v2_pinned_refuses_another_certificate` | Rust | 有 |
| P27 | §3.2 `verify_offline` | 晶片節點的加入申請（向量 `v2.join_request_chip`）打得開：`ecdh_pub` = 槽 2、`claim_sn` = 晶片序號、密碼包的對象是槽 1 公鑰 | `v2_join_request_of_a_chip_node_opens_with_the_certificate_keys` | Rust | 有 |
| P28 | §3.2 | 匯入核准時不再直接讀 `node_cert` 第 4 欄 | `approve.rs` 改用 `verify_offline` 的結果；既有的匯入測試（`member.rs`）照過 | Rust | 有 |
| P29 | §3.1 憑證解析 | 晶片憑證要與樣板逐位元組相同：多一個位元組、簽發者字串型別不同、有效期不同、主體 CN 不同、版本不同、超過 416 位元組 → `Profile` | `v2_chip_cert_must_be_the_profile_byte_for_byte` | Rust | 有 |

## C. App 的流程（§3.2、§3.3）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P30 | §3.2 `id/prove` | 交握後這條連線的第一個請求是 `id/prove`，位元組等於向量 `first_transport_message`（固定的臨時金鑰下）；三個流程的假節點收到的第一個請求都是它 | `v2_first_transport_message_is_id_prove`；三個流程測試裡對節點收到順序的斷言 | Rust | 有 |
| P31 | §3.2 | 證明通過之前：claim 沒有要求寫入 pending、login 沒有要求擁有者金鑰簽章也沒有留下驗過的憑證、replay 沒有送 `claim/begin` | `a_bad_proof_ends_the_claim_before_anything_is_stored`、`a_bad_proof_ends_the_login_before_the_owner_signs`、`a_bad_proof_ends_the_replay_before_anything_is_asked`，以及各流程 `run` 裡的斷言 | Rust | 有 |
| P32 | §3.4 | 對另一條連線的 `h` 簽的 → 拒絕 | 同上（`Prove::OtherH`）；`v2_id_prove_vectors`（`negative_other_connection`） | Rust | 有 |
| P33 | §3.2 low-s | high-s 的簽章 → 拒絕 | 同上（`Prove::HighS`）；`v2_id_prove_vectors`（`negative_high_s`） | Rust | 有 |
| P34 | §3.2 | 晶片樣式的證明要用槽 0 的金鑰；用槽 1（憑證主體金鑰）或檔案金鑰簽的 → 拒絕 | `a_chip_proof_by_another_key_is_refused`、`a_chip_login_proof_by_another_key_is_refused`、`a_chip_replay_proof_by_the_identity_key_is_refused` | Rust | 有 |
| P35 | D3、D5 | 簽章長度不對、沒有第 1 項 → 憑證被拒；節點回錯誤（忙碌、超過額度）→ `ProveRefused`／`Refused`，不是憑證被拒，而且同樣什麼都沒存、沒問；多出來的項目不影響 | 同 P31（`Prove::Short`）；`a_refused_proof_is_not_a_rejected_certificate`（三個流程各一）；`v2_id_prove_vectors`；`an_extra_key_in_the_proof_answer_is_ignored` | Rust | 有 |
| P36 | §3.2 `claim_sn`；§3.3 | 晶片節點的認領回應以**晶片序號**算（等於向量），以節點 id 算的不相等；claim 與 replay 對會檢查的假晶片節點都成功 | `v2_claim_response_uses_the_claim_serial`、`a_chip_node_is_claimed_with_the_chip_serial`、`replay_recovers_a_chip_node_with_the_chip_serial` | Rust | 有 |
| P37 | §3.3 | 檔案節點的認領回應不變（向量 `v2.file.claim.response`） | `v2_claim_response_uses_the_claim_serial` | Rust | 有 |
| P38 | §10 Q9；D9 | 登入後狀態頁技術資訊第一行說這台有沒有安全晶片；沒有驗過的憑證時不出現 | bridge `the_status_page_says_whether_the_node_has_a_chip`；晶片節點登入後 `Verified.chip` 為真（`login_to_a_chip_node`） | Rust | 有 |
| P39 | §3.2 | 其餘拿 `Verified` 的流程（join2、update、invite、rekey）不讀已刪的欄位 | 既有測試全過（編譯即證明沒有讀 `sn`） | Rust | 有 |

## D. 對端工具與驗證工具（§4.1 欠的兩項、§4.3）

這一段是驗證工具，照「驗證工具的 PR 先進 main」另開 PR，不在換協定的產品 PR 裡。

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P40 | §4.3 | `tests/tools/peer`（`nodecert.py`、`peer_core.py`、`netobj.py`、`gatt.py` 的假節點）依欄位組合認 v2 的兩種樣式、交握後先送 `id/prove` | `tests/tools/peer` 的 `--selftest`：`nodecert.py`（33 項，向量 `v2` 的兩種樣式、22 個負向全拒絕、沒有開發根就不收晶片樣式）、`peer.py`（66 項：假節點是活的交握，回答 `id/prove`；憑證對但證明是別把金鑰 → 不是目標；被拒的 `id/prove` 另報）、`netobj.py`、`gatt.py` | sh | 有 |
| P41 | §4.3 | `provclient` 走 helper 的 socket，不講 provd 的協定：加一個指令直接問 `sign.session` 並以 `info.cert` 的憑證驗（真節點上確認 helper 這一半） | `tests/tools/provclient` `TestVerifySessionVectors`、`TestProveResultLines`（指令 `provclient node prove`）；真節點上跑一次在 P50／P51 | Go | 有（真機 2026-12-05：檔案節點 47ee、02 各 3/3 `ok=1`；晶片節點 14/14 `ok=1 backend=se`） |
| P42 | §4.3 | `app/tools/synth-joinreq` 產生 v2 檔案樣式的加入申請，App 的離線檢查接受 | 它自己的測試（已改；main 上原本少一個參數編不過，一併修） | Rust | 有 |
| P43 | §4.3 | 向量閘門照舊（268 項、v2 68 項）；App 的 `COVERAGE` 把 `v2` 從 pending 改 tested | `ci-check.sh`；`every_vector_group_is_accounted_for` | vec + Rust | 有 |
| P44 | §4.1 | log 洩漏檢查搬到主機端：logread 複製回主機比對，執行紀錄裡不得出現任何秘密 | `scripts/test-mac-canary-255.sh`（8 項：搜不了要回 ERR，不能回 0）；真節點上的 log 比對跟 P50／P51 一起做（原本掛在 `prov-claim-254.sh` 第 8 步與 `node/prov-p1-254.sh` 第 6 步，兩支 2026-12-14 退役，`255-v16-retire.md`） | sh | 有（真機 2026-12-05，47ee：節點 log 14126 行命中 0、含秘密前 16 碼的對照文字命中 1、沒有 macfile 回 ERR；`prov-claim-254.sh` 整支沒跑——bench 沒有未認領的檔案節點） |
| P45 | §4.1 | preflight 讀節點的 `BATMAN_PROV_BACKEND`（沒有 = file），與這次執行預期的不同就拒絕（預期 = `DV_CHIP_NODES` 列出的是晶片節點，其餘是檔案節點；H0 沒有另建節點清單檔） | `scripts/test-dv-preflight.sh` 新增 4 項（`DV_CHIP_NODES`；晶片映像在被當成檔案節點的節點上、反過來、不認得的值、兩種並存） | sh | 有 |
| P46 | §4.2 表 | 檔案節點上等「re-signing node_cert」的單元不受影響（那行 log 還在）；晶片節點上能跑的單元照 §4.2 表調整 | 沒有改動：`helper boot_id changed: re-signing node_cert` 這行 log 仍在（`provd/server.go`）；檔案節點的 DV 在 P50，晶片節點的在 P51 | DV | 部分（檔案節點 47ee、02 在 v2 映像上入網、自己提交；`prov-p2-254` 沒跑） |

## E. 真機（第三台 Pi 4 = 晶片節點；02 或 47ee = 檔案節點）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P50 | §9 ④＋⑤ | 檔案節點（v2 映像）：對端工具認領、登入、`claim/replay`；手機 App（v2）認領與登入 | 手動一次（原本的 DV prov 單元 2026-12-14 退役，`255-v16-retire.md`） | DV + 真機 | 有（真機 2026-12-05：47ee、02 經擁有者更新路徑換成 `2.0.2-wsl.2`；47ee 重設成未認領後由手機 App 認領（約 4 秒），重開後判定 valid、密碼登入關閉，技術資訊「安全晶片 沒有」。對端工具的 `claim/replay` 沒有對檔案節點跑） |
| P51 | §9 ④＋⑤ | 晶片節點：第一次真的認領（QR 來自 `se-sign`）、登入、畫面顯示「安全晶片 有」；認領後重開機仍登得進 | 真機，一次 | 真機 | 有（真機 2026-12-05：手機 App 掃 `se-sign` 的 QR 認領 5B63；節點 `state=claimed owners=1`、`claim generation 1 reported ok`、重開後判定 valid、卡上只有 `node_id`；App 重開後自己連回並登入；技術資訊顯示「安全晶片 有」。對端工具經 BLE 以 bench 開發根驗過晶片憑證與 `id/prove`） |
| P52 | §4.4 爭用 | 兩條會員連線反覆重連並送 `id/prove`，擁有者同時登入，在基準時間內成功 | 對端工具的腳本，晶片節點 | 真機 | 有（真機 2026-12-05：兩個程式不停叫 `sign.session`，230 秒 1076 次、29 次被限流、139 次被連線數上限擋下；同時手機登入 11 次，10 次成功（1977–2331 ms），1 次被以忙碌拒絕（`refusedOther`）、8 秒後自動重試成功。用的是 helper 這一層的爭用，不是會員連線——節點沒有入網） |
| P53 | §4.4；§10 Q5 | 登入時間：同一支手機，檔案節點與晶片節點各 10 次，改動前後各一組；差異交使用者決定 | 真機量測 | 真機 | 有（真機 2026-12-05，同一支 S20、同一輪各 10 次，全部成功：檔案節點全程平均 2007 ms（1829–2315）、連上之後平均 1531 ms；晶片節點全程平均 2114 ms（1781–2427）、連上之後平均 1571 ms。沒有「改動前」那一組：舊 App 連不上新節點） |
| P54 | §10 Q7 | 舊 App 對新節點、新 App 對舊節點：都登不進，且不留下半套狀態（手機沒有多出 pending、節點狀態不變）；手機上換版前留下、還沒核准的 v1 加入申請匯不進來（要重新申請）——確認畫面說得清楚 | 真機，各一次 | 真機 | 有（真機 2026-12-05：新 App 對舊節點（47ee，`1.5.14-wsl.42`，未認領）與舊 App（11 月的 `dev2`）對新節點（47ee，`2.0.2-wsl.2`，未認領）都停在「認領沒有完成：節點的身分證明沒有通過檢查」；節點仍未認領、R 沒有寫入，App 清單沒有多出節點。「手機上還沒核准的 v1 加入申請」那一項沒做——手機上沒有這樣的申請） |
| P55 | 晶片後端欠的 | 第二段欠的真機項目：T36、T54、換卡、`psks`（`255-chip-backend-trace.md`） | 真機 | 真機 | 部分（真機 2026-12-05：換卡 ✅、T36 ✅，見 F 段；`psks` 沒做——節點沒有入網；T54 修憑證是寫入晶片，還沒做） |

## 不在這一輪

| 項目 | 去處 | 理由 |
|---|---|---|
| 三段式加入的當場證明（`verify_offline` 沒有 `h`） | #423 的設計，v2.5 實作 | §10 Q4 已接受 |
| 「沒晶片的節點不能加入有晶片的網路」 | #52（v2.5） | §10 Q9：成果二只做顯示 |
| field APK 的分 flavor 建置 | #256 | #255 不建 field APK（§3.2） |
| 版本下限升到 2.0.2 與 A15 | #256 | 使用者 2026-12-04 |

## F. 真機結果（2026-12-05，bench）

映像：檔案 `2.0.2-wsl.2+6b89e61.fw62beb95.bench`、晶片 `2.0.2-wsl.3+6b89e61.fw58e3b5f.bench`（都由 main `6b89e61b` 的 feed 建置；#481 沒有動 `feed/`）。節點：47ee、02（檔案身分，已由 bench 測試擁有者認領，同一個 mesh）、第三台 Pi 4（第 2 顆 608B，燒成、原本未認領）。手機：S20，App 由 main `3a3b68ea` 建的 `dev` 版。

| 項目 | 結果 |
|---|---|
| root 直接 `sysupgrade` | 被擋：`no OTA now: not in maintenance mode`（成果一的閘門；節點沒有變） |
| 擁有者更新路徑（維護模式 → 檢查 → 上傳 → 套用），47ee、02 | 兩台都到新映像，試用開機後約 125 秒自己提交（`slot … committed (services 3x10s, mesh samples 4)`） |
| 晶片映像裝到檔案節點 02（T59，已認領那一半） | 試用開機沒有網路金鑰、不入網，`AC UNHEALTHY`；開機 102 秒由「60 秒沒入網」的重開回到檔案映像（不是等 600 秒期限）；身分、成員狀態、憑證指紋不變 |
| 晶片節點的技術資訊 | 畫面上「安全晶片 有」排在「後四碼」「版本」兩行之後。bridge 把它放在技術清單的第一項（`chip_line_tests` 驗的是這個）；前兩行不在那份清單裡（推測是頁面另外加的，沒有查程式）。P38 寫的「第一行」指的是清單，不是畫面 |
| `sign.session` 限流 | 真晶片上連打 9 次沒有觸發（晶片每簽一次的時間就讓它打不到每秒 4 次以上）；限流只在 `TestSignSessionRate` 驗 |

沒有做的：P52（爭用）、P54（新舊互不相通）、P55（換卡等）、T60、T59 未認領那一半、P50 的認領與登入、P53 的對照組。原因都寫在各列。

`scripts/node/prov-p1-254.sh`（v1.6 的節點判定）在這些映像上 5 項 FAIL（找 `prov.meta`、`batman-config-save`）；以 #481 之前的版本在同一台跑，同樣 5 項、訊息相同——是判定本身對現在的狀態配置過時，成果二的全套驗證前要處理（#255）。2026-12-14 處理：這支判定退役，v2 的判定由 `chk_sl_verdict_255` 負責，見 `255-v16-retire.md`。

### 第二輪（2026-12-05，同一天）

| 項目 | 結果 |
|---|---|
| T60：檔案映像裝到晶片節點（已由手機認領） | 試用開機時 helper 不服務、provd 每 5 秒重啟一次、卡上與 R 都沒有產生軟體身分（R 的 identity 只有 `node_id`）；`AC UNHEALTHY first_why=batman-provd not stable`，601 秒 `AC REVERT`，回到晶片映像、判定 valid |
| T59 另一半：晶片映像裝到未認領的檔案節點（47ee） | 判定 `f5 identity`，不提交，601 秒 `AC REVERT`；R 仍是 `factory 0`、身分檔不變 |
| T36：白箱映像（`--wbox test --se`）在晶片節點上 | `se-fail seam: the next 999 chip sequences fail` → helper 活著、沒有 socket、`provclient` 連不上；重啟 helper → `identity: chip … (valid)`、`serving`、`prove ok=1`。沒有寫入晶片 |
| 降版保護 | 較舊的 build 交給晶片節點：`update.check: refused, reason 6`，App 顯示「不允許降回這個版本」；清單的降版許可要寫去掉 build 資訊的版本（`2.0.2-wsl.3`） |
| root 更新（bench 映像的 `allow-no-maint`） | 可以更新沒有擁有者金鑰在手邊的節點；這條路的重開在下一次開機記成 `SYSUPGRADE-REBOOT … UNCLEAN`（擁有者路徑記成 `CLEAN … trigger=app update`） |

這一輪發現的問題（都不是協定 v2 造成的）：

1. **App 不會進入維護模式，所以更新不了任何 #255 映像的節點**（`update.check` 回原因 26，App 顯示「更新沒有成功」）。已補：見 G 段。
2. `batman-slot bootinfo` 的輸出被管線中途關掉時（`| head`），它掛載的另一槽開機分割區留在 `/mnt/slotboot.<pid>`，之後每一次更新都被 `precheck` 拒絕，直到重開或手動卸載。
3. 檔案映像在晶片節點上（T60）、以及任何 helper 不服務的時候，provd 每 5 秒被 procd 重啟一次，直到試用結束。
4. `provd-stable` 有兩個寫入者：log 出現兩次「written」，一次 `rename … provd-stable.tmp: no such file or directory`（標記檔仍寫出）。
5. App 改手機 Wi-Fi 後的訊息裡新名稱是空的（「手機請用新的名稱「」和密碼連線」）。
6. 進入維護模式後馬上重送 `update/check` 會碰到頻率限制，畫面多等 10 秒（「太快了，10 秒後再送一次」）。
7. `sl3: prov-state: no well-formed line to keep field 3 of — not written` 每次開機都出現（p6 見證檔的既有問題，在 #255 ⑦）。

### 換卡（P55，2026-12-05）

第三台（第 2 顆晶片，已由手機認領 5B63）的卡整張重燒成同一個晶片映像（卡上的映像、R、p6 全部是新的；晶片沒有動）。

| 觀察 | 結果 |
|---|---|
| 新卡第一次開機 | 判定 `f1`、`info.state … state=unclaimed owners=0`；節點 id 仍是 `d8a528e1fd8ba25b63`、憑證指紋同前（`77c45ac242a4e67a`）、`prove … ok=1`；R 是 `factory 0`，identity 只有 `node_id` |
| 手機 App 原本的 5B63 紀錄 | 登入結果 `undecryptable`，清單顯示「手機連不到這台節點」，節點頁寫「節點可能沒開機、還在開機，或離手機太遠」——**說法不對**：節點開著、就在旁邊，只是不再認得這支手機 |
| 用同一個認領碼再認領 | App 先問「節點 …5B63 已經認領過 … 重新認領／取消」；按重新認領 → `[CLAIMED] 認領成功`，節點 `state=claimed owners=1`、`claim generation 1 reported ok`、判定 valid；App 之後登入成功 |

結論：身分跟著晶片走；認領紀錄跟著卡走；同一個認領碼在重燒後仍有效（#255 驗收條件）。要修的是 App 在這個情況下的說明（列在 #255）。

## G. App 進入維護模式（255-sl3-write-side §10；本 PR）

節點與協定已有 `maint/enter`／`maint/exit`（owner-op、body 空）；App 的更新流程原本不送。

| # | 規格 | 要成立的事 | 測試（`app/rust/batman-proto/tests/swupd.rs`） | 狀態 |
|---|---|---|---|---|
| M1 | §10 進入 | `maint/enter`、`maint/exit` 是 owner-op，body 是空 map | `t8_the_maintenance_verbs_are_owner_ops_with_an_empty_body` | 有 |
| M2 | §10 只在維護模式中 | `update/check` 回原因 26 → 送 `maint/enter` → 再送 `update/check` | `t8_check_26_opens_maintenance_mode_and_checks_again` | 有 |
| M3 | — | 剛進入後的下一個請求又回 26 → 顯示原因，不再送（不會繞圈） | `t8_a_second_26_is_shown_and_never_loops` | 有 |
| M4 | §10 結束：任何重開 | 更新途中節點重開（第一次設手機 Wi-Fi 會重開）→ 後面的 `bulk/open`／`update/prepare`／`update/apply` 回 26 → 再進入一次，更新繼續 | `t8_a_reboot_in_the_middle_ends_maintenance_mode_and_the_flow_opens_it_again`、`t8_26_on_a_later_step_opens_it_again_once` | 有 |
| M5 | — | 同一次選檔最多 3 次 `maint/enter`；重新選檔重新計 | `t8_at_most_three_maintenance_requests_for_one_pick` | 有 |
| M6 | §10 條件 | `maint/enter` 被拒：27（供電）、28（靜默）、26 各有說明；沒有回答、連不上各有畫面 | `t8_a_refused_maint_enter_says_why` | 有 |
| M7 | §10「用完關」 | 這次流程開的維護模式，使用者取消時送 `maint/exit`（上傳視窗開著時先 `bulk/close`）；節點不回答不影響畫面 | `t8_a_cancel_closes_the_maintenance_mode_this_flow_opened` | 有 |
| M8 | — | 節點沒有要求（舊映像，或已在維護模式）→ 不送任何 `maint/*` | `t8_no_maintenance_request_when_the_node_did_not_ask_for_it` | 有 |
| M9 | §10 | 真機：手機 App 更新晶片節點，從選檔到套用重開 | 真機（第三台、S20，2026-12-05）：`update.check: refused, reason 26` → `maintenance mode entered` → `accepted` →（設手機 Wi-Fi、節點重開）→ 再進入 → 上傳 121.5 MB → `written and verified` → 套用 → 新映像試用開機，上次關機 `CLEAN … trigger=app update`；白箱映像不提交，退回後 App 顯示「更新沒有成功，已回到原本的版本」 | 有 |

「維護中」的標示（`status` 第 12 項）：已補，見 H 段 S2。

## H. 真機發現的 7 個問題（F 段第二輪與換卡列出的；本 PR）

每一列：問題在真機上怎麼出現、原因（讀程式確認）、改了什麼、哪個測試證明、拿掉修正時哪個測試 FAIL（負對照）、真機結果。

| # | 問題（真機） | 原因 | 改動 | 測試 | 負對照 | 真機 |
|---|---|---|---|---|---|---|
| S1 | 換卡後 App 對舊紀錄只說「可能沒開機、還在開機，或離手機太遠」；節點其實開著、就在旁邊，只是不再認得這支手機 | 登入結果「解不開」只記成「這個位址不是它」，一輪結束時沒有候選位址 → 「沒找到」；畫面不知道附近有裝置回應過 | `NodeState.strangers`：這一輪結束是「沒找到」而且掃到的裝置裡有對這筆紀錄回過「解不開」的 → 節點頁多一句「附近有節點有回應，但不認得這支手機。如果這台節點被重設過或換過記憶卡，請回首頁按「新增節點」，用它的認領碼重新認領。」手機分不出那是這台還是別人的節點，所以寫成一種可能 | `test/nodelink/strangers_test.dart`（4 項）、`more_pages_test.dart`「連不到, …」2 項 | D1、D2 | ✅ 47ee（檔案映像 wsl.2）把 R 清成新卡狀態後重開（新的身分），手機 A1E1 頁 13:00 顯示這一句；之後還原 R，13:25 A1E1 讀取成功 |
| S2 | 節點頁看不出維護模式開著 | App 沒有讀 `status` 第 12 項 | `statuspage::maint_line` → `StatusView.maint_note`；節點頁在這次讀取還新鮮時顯示「維護模式開著（可以更新韌體）— … 後自動關閉，重新開機也會關閉」 | `settings_tests::the_maintenance_line_follows_status_key_12`、`more_pages_test.dart`「maintNote …」3 項 | M6、D3 | ✅ 第三台（晶片，5B63）：維護模式開著時節點頁「維護模式開著（可以更新韌體）— 23 小時 58 分後自動關閉，重新開機也會關閉」；節點重開後這一行消失 |
| S3 | `batman-slot bootinfo B \| head -1` 之後另一槽的開機分割區留在 `/mnt/slotboot.<pid>`，每個槽位動作都回 rc 14，直到重開 | ash 只在 `exit` 時跑 EXIT trap；被 SIGPIPE（或 ^C、斷線的 HUP）結束時不跑 | PIPE、INT、HUP 都走和 TERM 同一個清理（`exit 141／130／129`） | `scripts/test-slot-traps-255.sh`（ash 與 dash 各 11 項，CI lint） | `SLOT_SRC=<main 的 batman-slot>`：6 項 FAIL | ✅ 第三台：舊腳本 10 次留下掛載 10 次；新腳本（先從 /tmp 跑，再用裝好的 wsl.6 映像）10 次留下 0 次，之後 `active`／`is-trial` 正常 |
| S4 | helper 活著但不服務時（檔案映像裝在晶片節點、晶片開機時故障），provd 每十秒被重啟一次，直到試用結束或有人處理 | helper 不服務時沒有建它的 socket 目錄；provd 的 jail 只掛載啟動當下存在的目錄，沒有就結束、等 procd 用新的 jail 再起 | 不服務的 helper 也建（空的）socket 目錄 → provd 停在它本來就有的「等 helper」狀態（和 helper 被停掉時相同，`prov-p2-254.sh helper-down`）。這個狀態現在可以一直持續，所以「connect failed」只在退避時間還在增加時每次記，到上限後每十分鐘一行 | `provd/helperlog_test.go`、`TestIdleSockDir`（要 root） | 每次都記 → FAIL | ✅ 第三台（晶片）裝檔案映像當試用。新映像 wsl.5：helper「serving nothing」，socket 目錄在（`root:provd 0750`、空的），provd 只在開機時結束 1 次，之後開機後 40–581 秒都是同一個行程，「connect failed」5 行（1、2、4、8、10 秒）之後不再出現；601 秒 `AC REVERT`，節點自己回到晶片映像。對照（同一台、舊檔案映像 wsl.2）：沒有 socket 目錄，「exiting for a respawn」每 10 秒一次（開機後 310 秒 28 次、493 秒 47 次），每次取樣行程號都不同。沒在真機看到的：到上限後「每十分鐘一行」那一行（試用只有 10 分鐘，第一行要等更久），靠單元測試 |
| S5 | 一次開機 log 有兩行「provd stable … written」 | provd 的幾條連線同一秒滿 60 秒，各自的 goroutine 都在第一個寫入前通過了 `done` 檢查 | 拿到鎖之後再看一次 `done` | `TestStableWrittenOnceForSeveralConnections` | 拿掉第二次檢查 → 寫 3 次 | ⚠️ 第三台 wsl.6 開機後只有 1 行；但同一台的舊映像這次開機也只有 1 行（兩行的情況要幾條連線同一秒滿 60 秒），真機上分不出新舊，證明靠單元測試與它的負對照 |
| S6 | 改手機 Wi-Fi 後畫面說「手機請用新的名稱「」和密碼連線」 | #255 的節點把設定寫進紀錄、重開後才套用，`settings/set` 回的是 `{4: op, 5: 幾秒後重開, 6: 預計離線}`，裡面沒有設定；App 把「非空的回答」當成讀到設定，每個值都是空的（還把空值記成目前的設定） | `SettingsView.reboot_s`；沒有任何設定欄位的回答不算讀到；頁面改說「已送出。節點會自己重新開機來套用；開機後手機請用新的名稱「<送出的名稱>」和密碼連線。」國家頁同理；主控台文字同理 | `settings_tests::a_255_node_answers_a_set_with_its_reboot_and_no_setting`、`settings_pages_test.dart` 3 項 | M4、M5、D4–D7 | ✅ 47ee 與第三台各改一次手機 Wi-Fi：畫面「已送出。節點會自己重新開機來套用；開機後手機請用新的名稱「bench-47ee」／「BCM2711-6c89」和密碼連線。」，節點 log `previous shutdown: CLEAN … trigger=sl3 change`、`sl3: settings generation N reported ok` |
| S7 | 進入維護模式後重送的 `update/check` 碰到節點的頻率限制（10 秒一次），畫面多等 10 秒 | 流程先送一次 `update/check` 才知道要進維護模式，第二次檢查落在同一個 10 秒內 | 流程一開始讀的 `status` 第 12 項已經說「不在維護模式」→ 選檔後先送 `maint/enter`，再送第一次 `update/check`；`status` 沒說的節點照舊（回 26 才進） | `t8_a_node_that_says_it_is_not_in_maintenance_mode_is_asked_before_the_first_check` 等 5 項 | M1、M2、M3、M7 | ✅ 第三台 App 更新到 wsl.6：節點 log 同一秒內先 `maintenance mode entered` 再 `update.check: … accepted`，畫面沒有「10 秒後再試」。⚠️ 另一條路沒改：更新流程中途節點重開（新節點第一次更新要先設手機 Wi-Fi，設完節點重開）→ 流程以為維護模式還開著，`bulk.open` 被拒後才進維護模式，畫面「節點忙碌中，10 秒後再試…」一次，之後照常完成 |

**這兩個介面各有誰在讀（REVIEW.md 的讀者規則）**

| 介面 | 讀者 | 測試 |
|---|---|---|
| `status` 第 12 項（owner 才有） | App 更新流程 `swupd.rs on_status` | S7 的 5 項 |
| | App 節點頁 `statuspage::maint_line` | S2 |
| `settings/set` 的回答（`{4, 5, 6}`） | App 設定頁（手機 Wi-Fi、國家）`settings_view` | S6 |
| | App 主控台文字（`owner.rs` 的回答文字） | S6（同一個測試的 `detail`） |
| | 驗證工具 `provclient`／`peer`：只印出回答，不解讀 | — |
| helper 的 socket 目錄（S4：不服務時也存在） | provd（jail 掛載、連線退避） | `prov-p2-254.sh helper-down`（既有）、S4 |
| | `batman-autocommit`（讀 `provd-stable`，不讀目錄） | 真機 S4：試用照樣被退回 |

**S4 讓 helper 的「活著但不服務」多了一個要外力才結束的鄰居狀態，依賴它的元件各一列**

| 元件 | 這段期間做什麼 | 怎麼結束 | 測試 |
|---|---|---|---|
| provd | 活著、不廣播、每 10 秒試連一次（ctl、ro；ops 60 秒），log 每十分鐘一行 | helper 重新啟動並服務 → 10 秒內連上 | `helperlog_test.go`、真機 S4 |
| autocommit（試用中） | 沒有 `provd-stable` → `UNHEALTHY` → 期限到 `REVERT` | 試用期限（600 秒） | 真機 S4 |
| App | 掃不到這台的廣播 → 「手機連不到這台節點」 | 節點恢復服務 | 既有（`core_test.dart`） |
| joinwatch、meshled、batpower | 不讀 helper 的 socket | — | 不適用 |

**測試用假元件與真元件的差別**：`swupd.rs` 的測試照劇本餵回答，不會自己執行節點「`update/check` 10 秒一次」的限制（`node/update.go` `updCheckEvery`）——S7 就是這樣漏掉的。這次的測試以「整段只送了一次 `update/check`、沒有任何等待」來斷言；限制本身在真機 S7 驗。
