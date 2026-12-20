# Larchway app 去品牌與換 applicationId 追溯表

設計:[`larchway-app-rebrand.md`](larchway-app-rebrand.md) v1.0(L3,已審)。上一層:#587 → #75。

**每一列**:設計的一條規則、契約或安全主張 → 證明它的測試 → 負對照(拿掉這個改動,或在今天的 main 上,這個測試要 FAIL)。
**順序**:先有這張表;沒有測試的列是缺口,先寫測試並記下負對照,再寫產品程式。
**狀態**:`待寫` = 測試還沒寫;`已做` = 有結果(附出處);`不在本版` = 附原因。目前全部 `待寫`,負對照欄寫的是預期。

**PR**:H = harness PR(先進 main);P = 產品 PR;M = merge 後的實機步驟。

## 1. 跨元件介面(REVIEW.md 第 2 項:另一側的每個讀者)

| 列 | 介面 | 寫者 → 讀者 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|---|
| I1 | `net_config` key 4(網路名稱,`tstr`)格式與語意不變;只改寫入端 UI 規則 | 擁有者 app → app 列表、team_hub、dev2 邀請顯示(`invite::display_name`);節點不讀(`node.go` 只取 key 1/2/6/8) | 既有 `member.rs` 名稱顯示測試、`joinflow.rs` 測試照舊通過;T3 | 不適用(格式未變,既有測試即證明) | P | 待寫 |
| I2 | androidTest runner 名稱(`<applicationId>.dev.test/…AndroidJUnitRunner`) | gradle → CI `app-tests.yml:328,345` | CI 以 `aapt2 dump badging` 推導 runner | 只改 suffix 為 `.devx`:寫死版 FAIL、推導版 PASS | H | 待寫 |
| I3 | `swupd-logcat-check.sh` 的 app id 參數 | 呼叫者 → 腳本 | 腳本自測:不給 id → 錯誤退出;給推導值 → PASS | 舊版預設 `dev.batman.app.dev` 對新 id FAIL | H | 待寫 |
| I4 | 未簽章 field APK 交接(路徑、sha256、commit) | Windows 建置 → 擁有者簽章帳號 | D4 | sha256 不符 → 不簽(擁有者流程) | M | 待寫 |
| I5 | 授權頁 `LICENSE` 複本 | repo 根 `LICENSE` → `assets/legal/LICENSE` → 授權頁 | T2 | 改一個字 → FAIL | P | 待寫 |

## 2. 規則與安全主張

| 列 | 主張 | 測試 | 負對照 | PR | 狀態 |
|---|---|---|---|---|---|
| R-1 | 使用者可見處無 batman、原團體名稱、臂章 | T1(Dart + cargo 兩支) | 舊碼 FAIL;植入各案例 FAIL;`import package:batman_app` PASS | P | 待寫 |
| R-2 | 建立網路名稱必填、trim;加入模式不受影響;名稱與模式快照;lease 不漏 | T3(a)–(d) | 舊碼 / 拿掉快照 / 拿掉 `enabled` → FAIL | P | 待寫 |
| R-3 | 啟動圖示在 66 dp 安全圓內;XML 由頂點表產生 | T4 | 改頂點或縮放 → FAIL | P | 待寫 |
| R-4 | applicationId、suffix、namespace、Keystore 前綴為預期值 | T5 | 改任一 → FAIL | P | 待寫 |
| R-5 | fieldRelease 不得有簽章;dev/dev2 release 用 debug key | T6(1) 建置期純 Kotlin 檢查;T6(2) 一次性 `apksigner` | 把 debug signingConfig 加回 field → 建置 FAIL | P | 待寫 |
| R-6 | 新 dev app 首次安裝用 Windows debug key(憑證 SHA-256 = `be005d5a…2871`,2026-12-18 實測;`f75b4b97…` 是 keystore 檔案的雜湊,不是憑證摘要) | D1 安裝前 `apksigner verify --print-certs` | digest 不符 → 不安裝(流程) | M | 待寫 |
| R-7 | 本單不動舊 app;S20 只用 `adb install -r` | T7(禁止清單:`connected*AndroidTest`、`flutter run/install/drive`、`flutter test -d`、`adb uninstall`、`pm clear`) | 舊碼 `SwCleartextTest.kt:24`、`SwNetDeviceTest.kt:25` → FAIL | P | 待寫 |
| R-8 | bench 搬遷 | 不在本版:拆到另一張單(擁有者 12-18) | — | — | 不在本版 |
| R-9 | AI 帳號 `3qq` 非 admin | D4 前 `dseditgroup -o checkmember -m 3qq admin` | 若是 member → 不簽 | M | 已做(12-18 NOT a member) |

## 3. 沒有自動測試的部分(列出,不留空)

- R-6 的首次安裝檢查是流程,靠 PR body 的原始輸出。搬遷(R-8)在另一張單。
- 簽章帳號的保管(§1、§8-2、§8-7)是擁有者流程,不在 repo 內。
- field APK 今天不能啟動(`cargokit.yaml:2-11`),所以沒有 field 版的實機功能驗證;要等 #256。
