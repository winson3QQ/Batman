# #255 協定換成 v2：追溯表（255-proto-v2-trace）

設計：`docs/design/255-608b-impl.md` §2.1、§2.6、§3、§4.3、§4.4（協定部分 2026-12-04 同步，#475）。向量：`tests/vectors/219-protocol/` 的 `v2` 一組（#478）。這一輪把 App 與節點**一次**換成 v2，不做新舊都認的過渡（§3.2、§10 Q7）。

每一列是設計裡的一個契約、轉移或安全宣稱，對到證明它的測試。**測試先於產品程式**：標「待寫」的測試先寫好，並在沒有這項改動的 main（`868d9627`）上錄一次失敗當負向對照。

層：**Rust** = `app/rust/batman-proto/test-all.sh`（兩種建置）；**Go** = `go test`（檔案後端）與 `go test -tags prov_se`（假晶片）；**vec** = `tests/vectors/219-protocol/ci-check.sh`；**sh** = shell 單元；**DV** = 每日驗證的真機單元；**真機** = 一次性，要人或要上電。

## 實作時定的細節（設計沒有寫死的）

| # | 細節 | 定案與理由 |
|---|---|---|
| D1 | helper 的新動詞 | `sign.session`，參數 `{1: h(32)}`，回 `{1: sig(64)}`。`sign.static` 刪除。`sign.ecdh_proof` 保留（檔案後端才答得出來）。 |
| D2 | helper 端的簽章速率 | `sign.session` 不佔既有的「全域每秒 2 次」（那是給 `buildNodeCert` 的）；自己一個額度，每秒 4 次。provd 端每條連線一次，新連線受既有的交握上限（每分鐘 20 次）限制，所以正常用不到這個額度；它只限制被攻陷的 provd 能讓晶片簽多快。 |
| D3 | `id/prove` 的失敗回應 | 同一條連線第二次 → `E_FORBIDDEN`；helper 暫時失敗（晶片沒回）→ `E_BUSY`，不算這條連線的那一次，App 可以重連。 |
| D4 | App 的 `Verified` | 加 `chip: bool`、`claim_sn`、`proof_pub`；刪 `sn`。`dac_pub` 在晶片樣式是槽 1 公鑰（憑證主體金鑰），與節點端 `DACPub()` 一致。 |
| D5 | App 的錯誤 | `nodecert::Error` 加 `Proof`（`id/prove` 的簽章不對、high-s、節點答錯誤）。三個流程以既有的 `End::CertRejected` 帶出，畫面文字沿用「憑證被拒」那一類，不加新畫面。 |
| D6 | 已認領節點登入時（`verify_pinned`） | 樣式與欄位照樣全驗，再比對釘住的 DER。field 建置沒有開發根公鑰：晶片樣式一律 `Untrusted`；檔案樣式維持今天的行為（釘住即可）。 |
| D7 | v1 的 7 欄 `node_cert` | 一律拒絕（`Malformed`），不做專門的「請更新節點」畫面（bench 三台一起換，Q7）。 |
| D8 | provd 對 helper `boot_id` 的輪詢 | 保留；`node_cert` 不再含 `boot_id`，helper 重啟後仍重組一次（重新讀後端與憑證），行為與今天相同。 |

## A. 節點端（§2.1、§2.6）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P1 | §2.1 `SignPurpose` | 檔案後端簽 `Session`：`"batman-node-session-v1" ‖ h`，`h` 剛好 32 位元組，low-s，以憑證金鑰可驗；`h` 長度不對 → 拒絕 | `TestFileSignSession` | Go | 待寫 |
| P2 | §2.1 | 檔案後端拒絕 `Static`（已刪）；晶片後端照舊只簽 `Session`（既有 `TestSESignPurpose`） | `TestFileRefusesStatic` | Go | 待寫 |
| P3 | §2.6；D1 | helper `sign.session`：參數只能有第 1 項、32 位元組；回 64 位元組簽章；`sign.static` → 未知動詞 | `TestSignSessionVerb` | Go | 待寫 |
| P4 | D2 | `sign.session` 每秒超過 4 次 → `ERate`；不影響 `sign.ecdh_proof` 的額度 | `TestSignSessionRate` | Go | 待寫 |
| P5 | §2.6 | `info.cert` 回 `{1: cert, 2: sn, 3: backend}`，檔案 = `"file"`，晶片 = `"se"` | `TestInfoCertBackend`（兩個 build tag） | Go | 待寫 |
| P6 | §2.6；§3.1 | 檔案樣式的 `node_cert` 剛好是欄位 1、2、4、6、7；provd 沒有呼叫 `sign.static` | `TestBuildNodeCertFile`（假 helper 記錄收到的動詞） | Go | 待寫 |
| P7 | §2.6；§3.1 | 晶片樣式（`backend = "se"`）的 `node_cert` 剛好是欄位 1、2、7；沒有呼叫 `sign.static`、`sign.ecdh_proof`。負向對照 = main：對一個拒絕 `sign.static` 的假 helper，`buildNodeCert` 失敗 | `TestBuildNodeCertChip` | Go | 待寫 |
| P8 | §2.6 | 未知的 `backend` 值 → `buildNodeCert` 失敗（不猜樣式） | `TestBuildNodeCertUnknownBackend` | Go | 待寫 |
| P9 | §2.6 `id/prove` | 匿名、候選、擁有者、會員、重新取得五種角色都可送；回 `{1: sig}`，簽的是這條連線的 `h` | `TestIDProveEveryRole` | Go | 待寫 |
| P10 | §2.6；D3 | 同一條連線第二次 → `E_FORBIDDEN`，helper 沒有被叫第二次 | `TestIDProveOncePerConnection` | Go | 待寫 |
| P11 | §2.6；D3 | helper 回暫時失敗 → `E_BUSY`，同一條連線可以再送一次 | `TestIDProveHelperBusy` | Go | 待寫 |
| P12 | §2.6 | `id/prove` 帶 body 內容或 idem → 拒絕；假交握（`fake`）的連線收不到任何回應（沒有 transport） | `TestIDProveBadRequest`；既有的假交握測試 | Go | 待寫 |
| P13 | §3.4 | `fakeMsg2` 的長度等於真實 msg2（兩種樣式各一：向量 `fake_msg2_len`） | `TestFakeMsg2LenV2` | Go | 待寫 |
| P14 | §2.6 | `peers/challenge` 照舊被拒 | 既有 `TestP3TypesUnsupported` 類 | Go | 已有 |
| P15 | §3.1 向量 | provd 組出的兩種 `node_cert` 與向量 `v2.file.node_cert`、`v2.chip.node_cert` 逐位元組相同（同一組金鑰） | `TestNodeCertMatchesVectorsV2` | Go | 待寫 |
| P16 | §2.6 末段 | 晶片節點開機後有廣播，且 `provd-stable` 出現時 `node_cert ready` 已在 log。負向對照 = 今天的晶片映像（provd 一直在身分退避） | 真機（第三台） | 真機 | 待寫（步驟） |

## B. App 的 `nodecert`（§3.1、§3.2、§3.4）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P20 | §3.1 檔案樣式 | 向量 `v2.file.node_cert` 通過；`Verified` 的 `device_id`、`ecdh_pub`、`claim_sn`（= 第 7 欄）、`proof_pub`（= 憑證金鑰）、`chip = false` 等於向量 | `v2_file_form_verifies` | Rust | 待寫 |
| P21 | §3.1 晶片樣式 | 向量 `v2.chip.node_cert` 通過（dev 建置）；`device_id = hex(SHA-256(槽 1 公鑰)[:9])`、`ecdh_pub` = 槽 2、`claim_sn` = 晶片序號（≠ 節點 id）、`proof_pub` = 槽 0、`chip = true` | `v2_chip_form_verifies` | Rust | 待寫 |
| P22 | §3.4 | 向量 `v2.negative` 的 22 張每一張都被拒，且拒絕原因落在向量標的那一類（`fields`／`sn`／`profile`／`root-signature`／`sig-ecdh`／`static`） | `v2_every_negative_is_refused_for_its_reason` | Rust | 待寫 |
| P23 | D7 | v1 的 7 欄 `node_cert`（向量 `node_cert.cbor`）→ 拒絕 | `v1_node_cert_is_refused` | Rust | 待寫 |
| P24 | §3.2 `trust_gate` | field 建置：兩種樣式在 `verify_first_contact` 與 `verify_offline` 都是 `Untrusted` | `first_contact_field_build_refuses_dev_certificates`（改）、`v2_field_build_refuses_both_forms` | Rust | 待寫 |
| P25 | §3.2 | 開發根公鑰只在 `dev-trust` 下編譯：field 建置的函式庫裡找不到那 65 位元組，也找不到 `se:` 標記 | `app/tools/check-field-build.sh`（加兩個標記，各附 dev 建置的對照） | sh | 待寫 |
| P26 | §3.2；D6 | `verify_pinned`：DER 與釘住的不同 → `NotPinned`（兩種樣式） | `v2_pinned_refuses_another_certificate` | Rust | 待寫 |
| P27 | §3.2 `verify_offline` | 晶片樣式的加入申請（向量 `v2.join_request_chip`）：匯入後的 `ecdh_pub` = 槽 2 公鑰、`claim_sn` = 晶片序號 | `v2_join_request_chip_imports`（`approve::import`） | Rust | 待寫 |
| P28 | §3.2 | `approve.rs` 不再直接讀 `node_cert` 第 4 欄（晶片樣式沒有） | P27；另以 grep 列在 PR | Rust | 待寫 |
| P29 | §3.1 憑證解析 | 晶片憑證要與「同樣內容重編」逐位元組相同；外層與 TBS 的演算法相同；只有一個非關鍵擴充欄位 | P22 的 `profile` 類 + `v2_chip_cert_trailing_bytes_refused` | Rust | 待寫 |

## C. App 的流程（§3.2、§3.3）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P30 | §3.2 `id/prove` | 三個流程收到 msg2 後送出的第一個請求是 `id/prove`，位元組等於向量 `first_transport_message`（固定的臨時金鑰下） | `v2_first_transport_message_is_id_prove`（claim／login／replay 各一） | Rust | 待寫 |
| P31 | §3.2 | 證明通過之前，claim 流程沒有發出 `PersistPending`，login 流程沒有要求簽 `auth/owner`，replay 流程沒有送 `op/nonce` | `claim_persists_only_after_the_proof`、`login_signs_only_after_the_proof`、`replay_asks_nothing_before_the_proof` | Rust | 待寫 |
| P32 | §3.4 | 簽章換成另一條連線的（向量 `negative_other_connection`）→ 結束、沒有保存任何東西 | `proof_of_another_connection_is_refused`（三個流程） | Rust | 待寫 |
| P33 | §3.2 low-s | high-s 的簽章（向量 `negative_high_s`）→ 拒絕 | `proof_with_high_s_is_refused` | Rust | 待寫 |
| P34 | §3.2 | 晶片樣式的證明用槽 0 公鑰驗；用槽 1（憑證主體金鑰）簽的 → 拒絕 | `chip_proof_by_the_identity_key_is_refused` | Rust | 待寫 |
| P35 | D3、D5 | 節點對 `id/prove` 回錯誤或回應格式不對 → 結束（`CertRejected(Proof)`） | `proof_error_answer_ends_the_attempt` | Rust | 待寫 |
| P36 | §3.2 `claim_sn`；§3.3 | 晶片樣式的認領回應以**晶片序號**算，等於向量 `v2.chip.claim.response`；以節點 id 算的（`negative_response_over_node_id`）不相等 | `v2_chip_claim_response_uses_the_chip_serial`（claimflow、replayflow 各一） | Rust | 待寫 |
| P37 | §3.3 | 檔案樣式的認領回應不變（向量 `v2.file.claim.response`） | `v2_file_claim_response` | Rust | 待寫 |
| P38 | §10 Q9 | 登入後 `Verified.chip` 經 bridge 到畫面：節點資訊顯示「有安全晶片／沒有安全晶片」 | bridge 單元 + Flutter widget 測試 | Rust + Flutter | 待寫 |
| P39 | §3.2 | 其餘拿 `Verified` 的流程（join2、update、invite、rekey）不讀已刪的欄位；晶片樣式的節點在加入與改密鑰時，密碼包的對象是槽 1 公鑰的雜湊 | 既有測試改用 v2 的假節點後全過；`v2_chip_secrets_go_to_slot1_hash` | Rust | 待寫 |

## D. 對端工具與驗證工具（§4.1 欠的兩項、§4.3）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P40 | §4.3 | `tests/tools/peer/nodecert.py`、`netobj.py` 依欄位組合認 v2 的兩種樣式，拒絕 v1 | `tests/tools/peer` 的自我測試（向量 `v2` 正負各跑一次） | sh | 待寫 |
| P41 | §4.3 | `provclient`：交握後先送 `id/prove` 並驗證；認領回應用 `claim_sn`（晶片節點由主機端的紀錄給晶片序號，H0） | `provclient` 的 Go 測試 + P50 | Go | 待寫 |
| P42 | §4.3 | `app/tools/synth-joinreq` 產生 v2 檔案樣式的加入申請，App 的 `verify_offline` 接受 | 既有的 synth-joinreq 測試改 v2 | Rust | 待寫 |
| P43 | §4.3 | 向量閘門：v2 檢查數照舊分開計（已有，#478）；App 的 `COVERAGE` 把 `v2` 從 pending 改 tested | `every_vector_group_is_accounted_for` | Rust | 待寫 |
| P44 | §4.1 | log 洩漏檢查搬到主機端：logread 複製回主機比對，執行紀錄裡不得出現任何秘密 | `scripts/dv/prov-claim-254.sh`、`scripts/node/prov-p1-254.sh` 的自我測試（放一個假秘密進紀錄 → FAIL） | sh | 待寫 |
| P45 | §4.1 | preflight 讀節點的 `BATMAN_PROV_BACKEND`，與節點清單不同就拒絕 | preflight 的離線自我測試（兩個方向各一） | sh | 待寫 |
| P46 | §4.2 表 | `prov-p2-254` 不再等「re-signing node_cert」以外已不存在的 log；晶片節點上能跑的單元照 §4.2 表調整（`prov_files` 數、`node.key`） | 檔案節點的 DV 照常 PASS；晶片節點的在 P51 | DV | 待寫 |

## E. 真機（第三台 Pi 4 = 晶片節點；02 或 47ee = 檔案節點）

| # | 設計 | 要證明的 | 測試 | 層 | 狀態 |
|---|---|---|---|---|---|
| P50 | §9 ④＋⑤ | 檔案節點（v2 映像）：`provclient` 認領、登入、`claim/replay`；手機 App（v2）認領與登入 | DV 的 prov 單元 + 手動一次 | DV + 真機 | 待寫 |
| P51 | §9 ④＋⑤ | 晶片節點：第一次真的認領（QR 來自 `se-sign`）、登入、畫面顯示「有安全晶片」；認領後重開機仍登得進 | 真機，一次 | 真機 | 待寫 |
| P52 | §4.4 爭用 | 兩條會員連線反覆重連並送 `id/prove`，擁有者同時登入，在基準時間內成功 | `provclient` 腳本，晶片節點 | 真機 | 待寫 |
| P53 | §4.4；§10 Q5 | 登入時間：同一支手機，檔案節點與晶片節點各 10 次，改動前後各一組；差異交使用者決定 | 真機量測 | 真機 | 待寫 |
| P54 | §10 Q7 | 舊 App 對新節點、新 App 對舊節點：都登不進，且不留下半套狀態（手機沒有多出 pending、節點狀態不變） | 真機，各一次 | 真機 | 待寫 |
| P55 | 晶片後端欠的 | 第二段欠的真機項目：T36、T54、換卡、`psks`（`255-chip-backend-trace.md`） | 真機 | 真機 | 待寫 |

## 不在這一輪

| 項目 | 去處 | 理由 |
|---|---|---|
| 三段式加入的當場證明（`verify_offline` 沒有 `h`） | #423 的設計，v2.5 實作 | §10 Q4 已接受 |
| 「沒晶片的節點不能加入有晶片的網路」 | #52（v2.5） | §10 Q9：成果二只做顯示 |
| field APK 的分 flavor 建置 | #256 | #255 不建 field APK（§3.2） |
| 版本下限升到 2.0.2 與 A15 | #256 | 使用者 2026-12-04 |
