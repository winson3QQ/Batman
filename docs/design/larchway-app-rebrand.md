# Android app 去品牌與換 applicationId(Larchway)

Status: **APPROVED v1.0**(reviewer A r7、reviewer B r2 皆無 BLOCKER/MAJOR)(2026-12-18)。Issue:#587(搬遷:#588)。Review 等級:**L3**(碰到簽章金鑰、CI 與 applicationId)。分支 `app/larchway-rebrand`,base **`fa73a8f6`(origin/main)**。

- v0.2:併入換 applicationId、簽章分工、bench 搬遷;處理 r1。
- v0.3:改基底到 origin/main(v0.1–v0.2 誤用落後 357 commit 的本機 main),行號全部重取;處理 r2(§13)。
- v0.4:處理 r3;L3。
- v0.5:處理 r4(T1 改只掃使用者可見面、T6 改產物檢查、步驟 0 來源 commit、NetRun name 規則、§10 行為者補齊、02/04 對應待確認)。
- v0.6:處理 r5(§4 join 呼叫點、T1 掃每個字串常值、T6 純 Kotlin、§8-7 admin 帳號、D4 merge 後)。
- v1.1(實作):T4 產生器放在 `app/test/support/launcher_vector.dart`(不放 `app/tool/`:需要 Flutter 才能讀頂點表),另產生 monochrome 層;§4 lease 防禦改在 initState 的 catch(見 §4);T6 分兩半:`app_id_test.dart` 靜態檢查 gradle、`UnsignedGate` 建置期檢查產物。設計語意不變,不需重審。
- v1.0:處理 reviewer B r2 MINOR(禁止清單加 `flutter test -d`/`flutter drive`、T7 擴充;拆單後殘留的 §8/§9/§10 移到交接清單;§5 既有網路列)。設計定案。
- v0.9:bench 搬遷拆到另一張單(擁有者 12-18);處理 reviewer B r1(S20 app 擁有權與禁止的安裝指令、T7、簽章掛載與未簽章檢查、admin 已降級、VPN/權限列)。
- v0.8:處理 r7 MINOR(`_makes` 快照與 dispose 防禦、T3 清空方式、Rust 掃描改 cargo test、豁免邊界、實測數字、第一層檔案集合)。設計定案。
- v0.7:處理 r6(§4 名稱快照與 lease、NetRunPage assert、`:330`;T1 豁免逐條列出、tokenizer fail-closed 與錯位負對照;§6 範圍三台;§8 編號)。

## 0. 目的、決定與範圍

公司化/產品化前,把 Android app 裡使用者看得到的品牌換成中性的 Larchway,移除不屬於本專案的名稱與圖像,並把 applicationId 換成不含舊名的永久 id。

**決定(擁有者):**

| 日期 | 決定 | 來源 |
|---|---|---|
| 12-16/17 | 顯示名 Larchway;不得出現含 batman 的名稱、原團體名稱、臂章;著作權主體「The Larchway Authors」;batman-adv 協定名與內部識別留到下一個 major | Batman-P#39 §4、§5(經 `[larchway] strategy`) |
| 12-18 | 圖示:幾何落葉松(低多邊形圓錐網格、黃綠),app 內圓角方形 | 本 session |
| 12-18 | 新網路名稱欄空白必填 | 本 session |
| 12-18 | applicationId → `app.larchway.mesh`(dev `.dev`、dev2 `.dev2`),本輪做 | 本 session |
| 12-18 | field release 簽章:Windows 產出未簽章 APK,擁有者在 iMac 簽章帳號以 `apksigner` 簽;簽章帳號只裝 JDK + Android build-tools;AI 不接觸 release keystore 與密碼;暫不加入 Play App Signing | strategy 建議,擁有者採用 |
| 12-18 | Android release keystore 是簽章帳號內的檔案,不放 YubiKey(要能備份;遺失不可匯出的 key 會逼所有使用者重裝並重新認領);#405 與根 CA 留在 YubiKey。備份份數與地點未定(本設計建議 ≥ 2 份,§1) | strategy 轉述 |
| 12-18 | `LICENSE` 改「Copyright (c) 2026 The Larchway Authors」,新增 `AUTHORS` | 本 session |

**做:**

| # | 項目 | 內容 |
|---|---|---|
| R1 | 顯示名稱 | `app_name`(`build.gradle.kts:61,69,74`):「Larchway dev」「Larchway dev2」「Larchway」。`main.dart:57` `title`、`main.dart:276` 歡迎頁、`home_page.dart:350`、`settings_page.dart:144,155` 改「Larchway」;`main.dart:339`「Batman 節點管理」→「Larchway 節點管理」。`intro_pages.dart:146,165` 改「設定 → 應用程式 → 本 App」。`swupd.rs:71` `T_VPN` 改「把本 App 加進排除的 App」。`main.dart:116` 技術資訊 `batman_bridge` → 「核心元件」。`statuspage.rs:533`「batman 鄰居數」→「batman-adv 鄰居數」(協定名,P#39 保留) |
| R2 | 臂章 | 刪 `assets/brand/badge.webp`、`res/drawable-nodpi/ic_badge.webp`、pubspec 條目;`Semantics` 標籤(`main.dart:273`、`settings_page.dart:142`、`widgets.dart:63`、`intro_pages.dart:31`)改「Larchway 標誌」;`main.dart:278` 原團體名稱副標刪除 |
| R3 | 新圖示 | §3。adaptive vector(含 `<monochrome>`);app 內 `LarchMark`。刪除 `mipmap-*dpi/ic_launcher.png`(minSdk 31 只用 adaptive) |
| R4 | 著作權 | `LICENSE:3` 改「Copyright (c) 2026 The Larchway Authors」;新增 `AUTHORS`(「The Larchway Authors are: winson3QQ」)。這兩檔涵蓋**整個 repo**(feed/、deploy/ 等),不只 app。關於頁:「Copyright (c) 2026 The Larchway Authors」「以 MIT 授權釋出」,刪除「保留所有權利」與臂章歸屬句(`settings_page.dart:160`)。授權頁 `LicenseRegistry.addLicense` 加「Larchway」,內容 = `LICENSE` 全文 |
| R5 | 網路名稱 | §4 |
| R6 | applicationId | `build.gradle.kts:38` → `app.larchway.mesh`;suffix 不變。namespace、Kotlin package 不變。androidTest 註解(`KeyHandlersDeviceTest.kt:26` 等)、`device_check/t_u2_main.dart:13` 註解改新 id。`SwCleartextTest.kt:24`、`SwNetDeviceTest.kt:25` 的執行說明由 `./gradlew :app:connectedDevDebugAndroidTest`(會解除安裝被測 app)改為與 `KeyHandlersDeviceTest.kt:22-26` 相同的寫法:只在 emulator,或 `adb -s <裝置> install -r` + `am instrument`,並註明「不要對持有擁有者金鑰的手機用 gradle connected*」。CI 與 app/tools 走 harness PR(§7) |
| R7 | release 簽章 | `buildTypes.release` 移除共用的 `signingConfig = debug`(`build.gradle.kts:82`);在 **dev、dev2 flavor** 上設 `signingConfig = signingConfigs.getByName("debug")`;**field flavor 不設** → 只有 `fieldRelease` 產出 `-unsigned.apk`。repo 不含任何 keystore 路徑或密碼 |
| R8 | 文件 | `329-app-uiux.md`(U4、U6、臂章列、10.6)與 `329-reviews/p1p2-check.md` 的原團體名稱改「原團體名稱(已由 larchway-app-rebrand 取代)」;本文件也只用代稱 |

**不做:**
- 內部識別(協議、儲存鍵、建置名),P#39 留到下一個 major,使用者看不到;T1 allowlist 逐條列出(§11)。
- 主題色(卡其)。
- field APK 能用:今天 `app/rust/bridge/cargokit.yaml:2-11` 讓**所有** flavor 帶 `dev-trust`(分 flavor 接線與量產根都隨第一個 field APK,即 #256 那一線:`cargokit.yaml:4`、`255-608b-impl.md:9`;沒有單獨的 issue),field APK 啟動時交叉檢查不一致 → 停用(設計 v8.5.1 §4.1)。所以本輪的 field release 只用來驗證「未簽章 → 擁有者簽章」流程,**簽出來的 APK 不得散布**。
- git 歷史清理(§8-3)。

## 1. 擁有權

| 資源 | 唯一寫者 | 讀者 |
|---|---|---|
| `app_name`、applicationId、signingConfig | `build.gradle.kts` | launcher、系統、建置 |
| `LICENSE`、`AUTHORS` | repo(擁有者決定內容) | 全 repo、授權頁 |
| 標誌幾何 | `lib/ui/brand.dart` 頂點表(唯一來源);`ic_launcher_foreground.xml` (與 `ic_launcher_monochrome.xml`)由 `app/test/support/launcher_vector.dart` 產生(`UPDATE_LAUNCHER_ICON=1 flutter test test/brand_icon_test.dart`)並提交 | 頁面、launcher |
| field release 金鑰 | 擁有者,iMac 簽章帳號(加密磁碟區);密碼在擁有者密碼管理器;建議 ≥ 2 份加密離線備份(份數與地點由擁有者定) | 簽章帳號內的 `apksigner` |
| dev / dev2 簽章金鑰,以及所有 debug、profile build type(Flutter `profile` = `initWith(debug)`) | Windows 建置機使用者目錄下的 `.android/debug.keystore`(**keystore 檔案**的 sha256 前 16 hex `f75b4b97d52309cb`,不是簽章憑證的摘要;簽章憑證 SHA-256 = `be005d5ac5872c1c2b393d3833d916e88af9199161cebce2f66259f2bbba2871`(2026-12-18 Windows `apksigner verify --print-certs` 實測,dev / dev2 release)) | Windows 上的 dev 建置 |
| app 內的 `LICENSE` 複本 `assets/legal/LICENSE` | 複本,來源 = repo 根 `LICENSE`(Flutter asset 不能引用 `../`) | 授權頁;T2 比對兩份逐字相同 |
| 手機上的擁有者金鑰 | 各 app(依 applicationId 隔離的 Keystore) | 只有該 app |
| S20 上已安裝的 app(舊 `dev.batman.app.*` 握有三台 bench 的擁有者金鑰;搬遷後是新 `app.larchway.mesh.dev`) | 唯一允許的寫入:`adb -s <S20> install -r`,安裝前比對 digest。**禁止對 S20**:gradle `connected*`(跑完會解除安裝被測 APK)、`flutter run`、`flutter install`(簽章不符時會自動「Uninstalling old version」)、`flutter test -d <手機>`、`flutter drive`(會在裝置上解除安裝 app,`device_check/t_u2_main.dart:2`)、`adb uninstall`、`pm clear` | 擁有者;其他 session 只讀(`dumpsys package`、`pm list`) |
| 網路名稱 | 擁有者手機 → `net_config` key 4(簽章) | app;節點不讀(§9) |

**dev 金鑰是 bench 的承重件**:新 dev app 能否升級取決於它。遺失 → 只能移除 → 擁有者金鑰遺失 → bench 要再走一次 §6。擁有者要備份它(§8-1)。**已接受的風險**:它的密碼是公開預設值 `android`,Windows 上任何能讀該檔的行程都能用它簽(§10)。

## 2. 契約

- **網路名稱**(key 4,`tstr`):格式不變(`maxLength: 24`),只改 UI 規則(§4)。
- **applicationId**:新 id 是另一個 app,與舊 app 並存;舊 app 的 Keystore、紀錄不動,新 app 讀不到。
- **未簽章 APK 交接**(field):
  1. Windows 只從**已 merge 的 commit** 建置,`git status --porcelain` 為空;紀錄 commit、`./gradlew :app:assembleFieldRelease` 的輸出、APK sha256。
  2. commit 與 sha256 **走 APK 以外的管道**(PR 留言)交給擁有者。
  交接檔固定為 `app/build/app/outputs/apk/field/release/app-field-release-unsigned.apk`(不是 `flutter-apk/` 下的複本)。
  APK 經擁有者自選的實體媒介(或擁有者自己下載)進入簽章帳號,不經 AI 所在帳號轉手。
  3. 擁有者在簽章帳號(簽章期間 `3qq` 完全登出;加密磁碟區以 `hdiutil attach -owners on -nobrowse -mountpoint <簽章帳號家目錄下 0700 目錄>` 掛載;`apksigner` 密碼用互動輸入或 `--ks-pass stdin`,不用 `pass:`):先 `apksigner verify` 必須回報**未簽章**,否則不簽 → 核對 sha256(不符就不簽,fail-closed)→ `zipalign -c -P 16 -v 4`(apksigner 不重新對齊;**`-c` 失敗就不簽、退回重建**,不在簽章帳號內自行 align)→ `apksigner sign` → `apksigner verify --print-certs --min-sdk-version 31`。
  4. 簽好的 APK 與憑證 sha256 交回。
  - 殘餘風險:建置機本身被攻破時,上述只能證明「簽的是建置機產出的東西」。可重現建置(CI 從同 commit 重建並比對)列為 #256 前的後續(§8-5)。

## 3. 圖示規格

108×108 座標。頂點(`brand.dart` 唯一來源):

```
A(54,20)
L1(42,38) C1(55,41) R1(66,38)
L2(35,56) C2(54,59) R2(74,56)
L3(28,74) C3(55,77) R3(81,74)
樹幹 x51.5 y74 w5 h14 rx1  #9A7650
```

切面:`A L1 C1` #C3E08A、`A C1 R1` #6FA044、`L1 L2 C2` #9CC762、`L1 C2 C1` #B0D474、`C1 C2 R2` #4E7D31、`C1 R2 R1` #5E8F3A、`L2 L3 C3` #88B852、`L2 C3 C2` #9CC762、`C2 C3 R3` #416B2A、`C2 R3 R2` #4E7D31。網格線 #3D6B2C 寬 1.3、`stroke-linejoin=round`;節點 L1 R1 L2 R2 L3 R3 C2 C1 半徑 3.2 #3D6B2C;頂點 A 半徑 5 #F0B83A(無描邊);底色 #F3F7EA。

- **啟動圖示**:foreground 以 (54,54) 為中心縮放 **0.80**。距中心(含半徑與半線寬):A 圓點頂 39.00 → 31.20;R3 外緣 √(27²+20²)+3.2 = 36.80 → 29.44;L3 36.00 → 28.80;樹幹底角 34.09 → 27.27;網格線外緣最大 34 + 0.65 = 34.65 → 27.72(A 端點,被 A 圓點覆蓋)。全部 ≤ 33,最小餘裕 1.8。T4 以程式重算。background `@color/ic_launcher_background` 改 #F3F7EA。`<monochrome>` = 同幾何單色。
- **app 內**:`LarchMark(size)`,圓角方形(圓角 = size × 0.26),不縮放,自帶底色。四處:`main.dart:274`(160)、`widgets.dart:64`(34)、`intro_pages.dart:31`(140)、`settings_page.dart:142`(132)。
- 不像蝙蝠/DC、臂章、OpenMANET/OpenVLM;公司成立時換。

## 4. 網路名稱(R5)

- `net_pages.dart:204` `_name` 初始為空,`hintText: '例如:第一小隊'`;`initState` 加 `_name.addListener` 觸發 `setState`。
- 「開始」條件加 `_makes && _name.text.trim().isEmpty → null`;加入模式不受影響。送出 `_name.text.trim()`。
- `net_pages.dart:614`(`NetRunPage`)、`net_run.dart:110`(`NetRun`)的 `name` 改為 `String? name`(無預設);沿用 `net_run.dart:115-116` 的 `ArgumentError` 寫法:`makes` 時 `name` trim 後必須非空,非 `makes` 時必須是 null。
- NetRun 以 `ArgumentError` 檢查;`NetRunPage` 是 const constructor(`net_pages.dart:606`),改用 initializer 的 `assert`(同一條規則)。`net_run.dart:276` 用 `name!`。
- **名稱快照**:`_start` 一開始取 `final makes = _makes; final name = makes ? _name.text.trim() : null`,`makes && name!.isEmpty` 就 return;push 時用這兩個快照(不在 await 之後才讀 `_makes`、`_name.text`)。`NetRunPage.dispose` 改為「`run` 已賦值才呼叫 `run.pageGone()`」,並且無論如何都呼叫 `widget.lease.pageGone()`。**實作時更正(v1.1)**:initState 丟例外的 State 不會被 dispose,所以建構 NetRun 失敗時,initState 在 catch 裡先 `widget.lease.pageGone()` 再 rethrow;dispose 的 null 檢查保留作防禦。T3「run 建不出來仍釋放 lease」驗證這條(突變:拿掉 catch 裡的釋放 → FAIL)。名稱欄在 `_busy` 時設 `enabled: !_busy`。理由(r6):`_start` 在 acquire/compute 的 await 期間欄位可被清空,若此時才讀,NetRun 在 initState 丟例外,`dispose` 的 `run.pageGone()` 讀到未賦值的 `late final` 而跳過 `lease.pageGone()`,lease 漏掉。
- 呼叫點:`net_pages.dart:330` 改 `name: name`(上面的快照);`runFor`(`net_pages.dart:644-645`)原樣傳 `p.name`(已是 null 或非空)。會改到的測試:直接以 make 模式建構 NetRun 而不帶 name 者(`retest_p_pr3_test.dart:245`、`app_link_console_test.dart:115`、`net_pages_test.dart:85`、`retest_s_boards_test.dart:155`、`net_run_test.dart:140` 的 helper 等),以及帶了 name 的 join 呼叫點(實作時由 ArgumentError 列出)。
- 新測試(T3):(a) 走真正的 `_appFlow`/`runFor`,以 `makes: false` 開表單 → 選網路 → 開始 → 不丟例外;負對照:舊的 `:330` 傳 `''` → FAIL。(b) make 模式按開始後擋住 compute,期間以 `tester.widget<TextField>(…).controller!.clear()` 清空名稱(欄位已停用,`enterText` 清不掉)→ 不丟例外、lease 有釋放;負對照:不做快照 → FAIL。(c) `_busy` 時名稱欄 `enabled == false`;負對照:拿掉 `enabled` → FAIL。(d) `dispose` 在 `run` 未賦值時仍釋放 lease。`owner_console.dart:502` 空白時改為**拒絕**(`ReplyKind.notSent`「請先輸入網路名稱」),放在金鑰檢查之前,不再補值。
- 網路名稱的讀者(trace):`net_config` key 4 → app 列表、team_hub、dev2 成員加入流程的邀請顯示(`invite::display_name`)、節點不讀。只改寫入端的 UI 規則,讀者不變。
- `goMake` 回表單時保留已輸入的名稱(同一個 State,controller 不重建)。
- 要改的既有測試:實作時以 `flutter test` 找出所有「make 模式沒有輸入名稱就按開始」的測試,改為先 `enterText`,清單寫進 PR body;以及 `rust/batman-proto/tests/statuspage.rs` 與 `tests/swupd.rs` 中斷言舊字串者。這些是產品測試(`app/test`、crate tests),不屬 CLAUDE.md 的驗證資產。

## 5. 生命週期矩陣

app-only 變更(另含根目錄 `LICENSE`/`AUTHORS` 文字);節點各列(boot、OTA、autocommit、power loss、dockerd/procd、bcm2711/bcm2710)**不適用**:不改節點檔案,也不改送到節點的格式。

| 情境 | 現在 | 之後 | 測試 |
|---|---|---|---|
| 新安裝新 id | — | 「Larchway」、落葉松;與舊 app 並存 | D1 |
| 舊 app | 照舊 | 本單不動它(不升級、不移除、不清資料);搬遷單另定 | §6 契約 2、4 |
| 新 dev app 首次安裝 | — | 必須是 Windows debug key 簽的(安裝前 `apksigner verify --print-certs` 的憑證 SHA-256 = `be005d5ac5872c1c2b393d3833d916e88af9199161cebce2f66259f2bbba2871`) | D1 |
| 新 dev app 後續升級 | — | 同一把 key 才能升級;不符 → 停下來問擁有者,**禁止為安裝而移除**;禁止 `connected*`/`flutter run`/`flutter install` 對 S20 | §1、T7 |
| devRelease / dev2Release | debug key 簽 | 照舊 debug key 簽(R7) | T6 |
| 所有 debug / profile(含 fieldProfile) | debug key 簽 | 照舊(Flutter `profile` = `initWith(debug)`);只供開發,不交接 | T6(1) 只鎖 fieldRelease |
| fieldRelease | debug key 簽 | 未簽章;擁有者簽(不得散布,§0) | T6、D4 |
| 建立網路 | 預填「Batman」 | 空白、必填、trim | T3 |
| 既有網路 | 照舊 | 舊 app 的既有網路不受影響;新 app 讀不到舊網路(§6 契約 1) | 既有 `flutter test` 照舊通過;不另設實機測試(本單不認領) |
| 授權頁 | 第三方 | 加 Larchway MIT | T2 |
| 深色模式 | 臂章 | 標誌自帶底色 | D1 |
| 降級 | — | 新 id 沒有舊版;舊 id 不受影響 | 不適用 |
| 手機上依套件名綁定的設定(VPN 排除的 App、執行期權限、電池最佳化豁免) | 綁舊 id | 新 id 不繼承;首次執行重新要權限;若手機設了 VPN 排除,新 app 的軟體更新會失敗直到重新設定(`T_VPN` 提示) | D1 記錄 S20 是否使用 VPN;有則重新設定並記錄 |

## 6. bench 搬遷:拆到另一張單

擁有者決定(12-18,reviewer B 的 MAJOR-1 之後):bench 搬遷(舊 app 重設 → 新 app 認領)**拆成另一張單**,自己的設計與審查,由擁有節點的 session(v2.0-3、v2.1 vlm)參與。理由:搬遷會改變節點的 SSH host key、root 密碼、app 加的 SSH key、mesh 成員身分,影響 DV harness 與其他 session,是節點側的生命週期問題,不是 app 改名的範圍。

**本單對搬遷單的契約(本單保證):**
1. 新舊 app 可並存:新 id 是另一個 app,不覆蓋、不讀取舊 app 的 Keystore 與紀錄。
2. 本單**不**重設、不認領、不移除任何節點或舊 app;D1 只在 S20 上**安裝**新 dev app,不用它認領任何節點。
3. 本單在 S20 上的唯一安裝方式:`adb -s <S20> install -r`,安裝前 `apksigner verify --print-certs` 比對 digest(§1)。
4. 舊 app 照舊保留,繼續管理 47ee、6c89、s8t-45d7,直到搬遷單完成。

**交給搬遷單的已知事項**(另含原 §9 假設與 §10 行為者:owner reset 只有原擁有者 app 能做;舊映像回 `E_UNSUPPORTED` 且紀錄不動 | `255-owner-reset.md:12,59,146`;v2.0-2 回覆;重設後 R1 可能要拔電;認領收 `E_REJECTED` | `255-owner-reset.md:102,153`;重設到認領之間,持有機身 QR 者可認領 | `255-owner-reset.md:12`(同一張 QR 可再認領);節點或 SD 卡被實體取得:取得者看得到機身 QR,可在重設到認領的空窗搶先認領;另見下一條。;重設到認領的空窗:持有機身 QR 的人可搶先認領。bench 上風險低;緩解:重設後立刻認領,QR 不外流。。以及 reviewer B r1 的 MAJOR-1、MINOR-3,以及本文件 v0.8 §6 的內容):節點現況表(47ee、6c89、s8t-45d7,全部 bench)、#255 reset 的前提與錯誤碼、步驟 0(舊 app 就地升級只從 `fa73a8f6`、升級前以 `run-as` 備份紀錄)、SSH key / known_hosts / mesh 成員的恢復、`dv-preflight.sh` 作為完成條件、認領失敗時以舊 app 重新認領、s8t-45d7 需 v2.0-3 同意、47ee p6 備份映像、47ee/6c89 若照 v2.1 重燒可直接以新 app 認領。v0.8 §6 全文保留在本文件的 git 歷史中。

## 7. harness PR(先進 main)

CLAUDE.md:CI 與驗證工具只能經先進 main 的 harness PR 修改。範圍:
- `.github/workflows/app-tests.yml:328,345`:runner 名改由建出的 androidTest APK 推導(`aapt2 dump badging <androidTest apk>` 取 `package:` 名 + `/androidx.test.runner.AndroidJUnitRunner`),不寫死 id。
- `app/tools/swupd-logcat-check.sh:17` 預設 `app=${2:-dev.batman.app.dev}` → 改為必填參數或同樣推導。
- `app/tools/judge-test-output.sh:75`:fixture 字串,與 id 無關(判斷的是 `INSTRUMENTATION_FAILED` 格式),不改,寫明原因。
- `docs/design/329-reviews/a2lib-v2.sh:53,58`、`254-app-replay.md` 的程序:歷史紀錄,不改,在 harness PR body 寫明。

證明:在 harness PR 分支的 CI 上跑,PR body 附原始輸出。負對照 = 只改 gradle 的 suffix(例如 `.devx`),寫死版 FAIL(找不到 runner);推導版 PASS。產品 PR 在它 merge 之後。

## 8. 待擁有者處理

1. 備份 Windows `debug.keystore`(§1)。
2. 建 field release keystore(有效期 ≥ 25 年、APK Signature Scheme v3)、≥ 2 份加密離線備份;簽章帳號只裝 JDK + build-tools。field APK 要到 #256 才能用,所以**不急**;我提供步驟說明,指令由擁有者執行。
3. Batman repo 目前公開,git 歷史含臂章檔與原團體名稱。Larchway 快照若是全新 repo 則不受影響;否則需另訂歷史清理(交 strategy)。
4. 現役節點與角色已交給搬遷單(§6)。擁有者確認(12-18):**目前沒有模擬已部署角色的節點,全部是 bench**。Pi 3(manet03)已不再使用(擁有者 12-18,經 v2.1 vlm 轉述)。`boards-and-builds.md` §1 與 `CLAUDE.md`「板子與角色」的 manet02/03/04 角色描述已過時,另開文件 PR 更新(本設計只碰 app,不依賴該表)。
5. 可重現建置/CI 比對(§2)在 #256 前完成。
6. ~~寫 `AUTHORS` 前確認作者身分~~:擁有者確認(2026-12-18)git 歷史中的所有作者身分都是本人,沒有雇主或第三方的權利主張。
7. ~~AI 所在的 iMac 帳號在 admin 群組~~ **已完成(12-18)**:`id -Gn` 無 admin;`dseditgroup -o checkmember -m 3qq admin` → NOT a member(reviewer B 查證)。D4 前再查一次。原文:AI 所在的 iMac 帳號曾在 admin 群組(r5 以 `id -Gn` 查證):簽章帳號的加密磁碟區掛載期間,這個帳號可經 sudo 讀取。D4(第一次真正簽章)之前處理。擁有者決定(12-18):**把 `3qq` 降為非 admin**(擁有者自行操作;需另有一個 admin 帳號,否則會失去管理權限)。並且不簽章時卸載磁碟區。

## 9. 對其他程式的假設

| 假設 | 證據 |
|---|---|
| 節點不讀網路名稱 | `feed/batman-prov/src/node/node.go` net_config 解析只取 key 1/2/6/8(r1 查證);`cose.rs:72-97` |
| Keystore 依 applicationId 隔離 | Android Keystore 以 app UID 隔離;`AndroidManifest.xml:29` `allowBackup="false"` |
| 只有 dev flavor 能管 bench | `254-app-s1.md:249` |
| field APK 今天不能啟動 | `app/rust/bridge/cargokit.yaml:2-11` |
| namespace ≠ applicationId 可行 | AGP;dev/dev2 本來就是 |
| manifest gate 不看 label/icon/id 值;`exportedComponents` 以類別全名比對 | `build.gradle.kts:196-240` |
| 無 signingConfig 時 AGP 產出 `-unsigned.apk`;**Flutter plugin 會另複製成 `flutter-apk/app-field-release.apk`(去掉 -unsigned,名稱像已簽)** | r3 依本機 SDK `FlutterPlugin.kt:391-418`;§2 交接路徑寫死 AGP 的 `outputs/apk/field/release/app-field-release-unsigned.apk`,實作時在 Windows 貼兩處 `apksigner verify` 輸出 |
| buildType 的 signingConfig 優先於 flavor;移除 release 的那行後用 flavor 的 | AGP 合併規則;T6 以產物驗證 |

## 10. 安全

- **資產**:手機上的擁有者金鑰(控制節點)、field release 金鑰、dev debug key。
- **行為者**
  - **建置機(Windows)被攻破**:能產出惡意 APK 讓擁有者簽。緩解:只建已 merge 的乾淨 commit、sha256 走另一管道(§2);殘餘風險見 §8-5。field APK 今天不能用,實際影響要到 #256。
  - **拿到 dev debug key 者**:能簽出覆蓋新 dev app 的更新,使用其擁有者金鑰 → 控制 bench 節點。既有風險(舊 dev app 相同)、只限 dev 憑證的 bench;**已接受**,記錄在此。
  - **拿到 release key 者**:能簽 field 更新。緩解:只在簽章帳號、密碼分離、AI 不接觸。
  - **iMac 上 AI 所在帳號的本機行程**:`3qq` 已非 admin(§8-7)。簽章期間 `3qq` 完全登出、加密磁碟區以 `-owners on -nobrowse` 掛在簽章帳號家目錄下 0700 目錄、不簽章時卸載;密碼不經程序參數(§2 第 3 步)。
  - **手機遺失或被實體取得**:擁有者金鑰在硬體 Keystore,不可匯出;取得者可在解鎖狀態下操作 app。既有風險,不因本變更改變;緩解為裝置鎖與 #255 從另一支手機無法代為重設(需重燒,依角色)。
  - **release key 輪替與撤銷**:用 APK Signature Scheme v3 lineage,輪替時需要舊 key 簽 lineage,所以舊 key 也要保留;撤銷(外洩)時只能發新 id 的 app,等同再做一次搬遷(搬遷單),記錄於此。
  - **AI 同時掌握 APK 與 sha256 的傳遞**:PR 留言與建置都可能經 AI 之手,「另一管道」不獨立於 AI。殘餘風險;以 §8-5 可重現建置收斂。
  - **mesh/WiFi 遠端攻擊者、compromised tenant/container**:本變更不改節點、不新增 app 的網路輸入,攻擊面不變(不適用)。
  - **我們自己的錯**:誤移除舊 app 或被工具自動解除安裝 → §1 禁止指令、§6 契約、T7;誤改 Keystore 前綴/namespace → T5;field 意外被 debug key 簽 → T6。
- **攻擊面**:不新增輸入、權限、埠。
- **供應鏈**:不新增套件。
- **對外宣稱**:技術資訊的「上游映像:OpenMANET …」是節點回報的版本字串,只在技術資訊摺疊區(D1 截圖);無認證宣稱、不提未出貨功能、不含 V1–V6。
- **快照衛生**:不含 bench 位址、使用者網路名稱、臂章;本文件不含原團體名稱。

## 11. 測試

| 編號 | 內容 | 負對照 |
|---|---|---|
| T1 | `test/brand_scan_test.dart`,兩層:(1) **原團體名稱(中文與羅馬拼音)、`badge.webp`、`ic_badge`**:對 `git ls-files app/` 列出的文字檔(含註解、`pubspec.yaml`、res、kotlin、rust、dart;不含 `build/`、`.dart_tool/`、`rust/target/`)全文逐行掃描,**無 allowlist**;要找的字串(原團體中文名、`git log` 中出現過的羅馬拼音拼法)以 codepoint 陣列存放;(2) **`batman`(不分大小寫),掃每個字串常值**:`lib/**/*.dart`(排除 `frb_generated*`)、`rust/*/src/**/*.rs`、`android/app/src/main/kotlin/**` 的所有字串常值(含跨行、raw string;以簡單 tokenizer 取常值,不判斷語法位置),加上 `res/values*/**`、`AndroidManifest.xml`、`build.gradle.kts` 的 `resValue`。每個常值先**刪掉**豁免 token(有邊界:token 後一字元不得是 `[A-Za-z0-9_]`,所以 `batman-app`、`batman-advanced` 不會被遮掉),剩下的再比對 `/batman/i`(不是整行放行:`'Batman,使用 batman-adv'` 仍 FAIL)。`import`/`package`/`#[path]` 等語句不是畫面文字,整句略過。

豁免 token(精確字串,存在 `test/brand_scan_exempt.txt`,一行一個;r6 在 HEAD 掃 137 檔得出):
- 包名/通道:`package:batman_app/`、`dev.batman.batman_app`、`dev.batman/platform`、`dev.batman/swupdate`、`dev.batman/secure`、`batman-proto`、`batman_proto`
- 簽章/KDF 標籤:`batman-owner-op-v1`、`batman-owner-enc-v1`、`batman-owner-auth-v1`、`batman-netcfg-v1`、`batman-members-v1`、`batman-secrets-v1`、`batman-msecrets-v1`、`batman-invite-v1`、`batman-joinreq-v1`、`batman-network-switch-v1`、`batman-claim-v1`、`batman-sas-v1`、`batman-psk-owner-v1`、`batman-psk-replay-v1`、`batman-psk-member-v1`、`batman-node-ecdh-v1`、`batman-node-session-v1`、`batman-record-v1`、`batman-adv-id-v1`、`batman-adv-owner-v1`、`batman-adv-member-v1`
- COSE content type:`batman/netcfg`、`batman/members`、`batman/secrets`、`batman/msecrets`、`batman/invite`、`batman/joinreq`、`batman/network-switch`
- 協議:`batman-prov/1`、`/batman/v1/`、`X-Batman-Upload`、`batman-ap`、`batman-adv`
- 整串等於 `batman`:只限 `android/.../keystore/Keys.kt`(Keystore 別名前綴)

HEAD 實測(r7,138 檔):不套豁免 81 個常值命中;套上述豁免後 16(= R1/R5 要改的 15 + `Keys.kt` 的 `'batman'`,依檔案豁免)→ 改完後為 0。檔數下限 ≥ 130。豁免表只能收窄,放寬屬 L3。

**掃描的正確性(避免 fail-open)**:分兩個測試、共用 `app/test/brand_scan_exempt.txt`:Rust 部分是 cargo test(`rust/batman-proto/tests/brand_scan.rs`),以 `say_scan.rs:54` 的 `literals()` 取常值,wrapper 另判未結束常值為 FAIL(`literals()` 本身遇 EOF 會收下);Dart/Kotlin 部分是 `brand_scan_test.dart`,tokenizer 處理 `${…}` 巢狀與 `$x`、`'''`/`"""`、raw `r'…'`。單行常值遇到換行或 EOF 仍未結束 → **FAIL**(不是略過)。檔案集合須包含 `lib/main.dart`、`rust/batman-proto/src/swupd.rs`、`android/.../MainActivity.kt`,且檔數 ≥ 下限(先例 `say_src_test.dart:64`「empty scan is a FAIL」)。另以 widget test 渲染歡迎、首頁、關於、初次使用、節點管理頁,含「Larchway」。**自我排除**:測試檔本身的搜尋字串以 codepoint 陣列存放,不以字面出現 | (a) 舊碼 FAIL;(b) 植入:`Text('BATMAN')`、跨行 `Text(\n'Batman')`、經變數流到畫面的 `'Batman'`、Rust 一般錯誤句含 Batman、Kotlin 字串含 Batman、註解中的原團體名稱、`'Batman,使用 batman-adv'`、不在表上的 `batman-x-v1` → 各自 FAIL;(c) 錯位植入:Dart `${x ?? ''}` 後接 `'Batman'`、Rust `find('"')` 與 `<'a>` 後接 `"Batman"` → FAIL;植入 `'batman-app'` → FAIL(邊界);未結束的常值 → FAIL;拿掉 `lib/main.dart` 的檔案集合 → FAIL;(d) 植入 `import 'package:batman_app/x.dart'`、`MethodChannel('dev.batman/platform')` → PASS(不誤報) |
| T2 | 授權頁「Larchway」entry 與 repo `LICENSE` 逐字相同;關於頁著作權行 = `LICENSE` 第 3 行 | 舊碼 FAIL |
| T3 | 建立網路:初始空白不可按;只空格不可按;輸入後可按、送出 trim 值;加入模式不受影響;`goMake` 後保留;`makeNetwork('')` 回 notSent | 舊碼 FAIL |
| T4 | `test/brand_icon_test.dart`:`launcher_vector.dart` 由頂點表產生的輸出與提交的兩個 XML 逐字相同;含半徑與半線寬的最大距離 ≤ 33 | 改頂點或縮放 → FAIL |
| T5 | applicationId、suffix、`Keys` 前綴 `batman`、namespace 為預期值 | 改任一 → FAIL |
| T6 | (1) 建置期產物檢查:`onVariants` 對 fieldRelease 以 `artifacts.get(SingleArtifact.APK)` + `BuiltArtifactsLoader` 讀 APK,用純 Kotlin 檢查 APK Signing Block magic(`APK Sig Block 42`)與 `META-INF/*.SF|.RSA|.EC|.DSA`,**有簽章就 FAIL**(不呼叫外部工具,沒有「工具不存在 → 當未簽」的 fail-open);task 以 `finalizedBy` 掛在 `assembleFieldRelease`(CI 不建 release,這是建置者本機的守衛);(2) 一次性產物檢查(Windows):三個 release APK,`apksigner verify --print-certs` 對 dev/dev2 PASS 且憑證 SHA-256 = `be005d5a…2871`、field(AGP 路徑與 `flutter-apk/` 複本兩處)FAIL | (1) 把 debug signingConfig 加回 field → 建置 FAIL;(2) 舊碼 field 有簽章 → FAIL |
| T7 | `test/no_connected_on_phone_test.dart`:`app/android/app/src/androidTest/**`、`app/device_check/**`、`app/tools/**`、`app/**/*.md` 中不得出現禁止清單:`connected[A-Za-z]*AndroidTest`、`flutter (run|install|drive)`、`flutter test .*-d`、`adb .*uninstall`、`pm clear`(既有明確寫「不要」的說明列入逐條豁免) | 舊碼(`SwCleartextTest.kt:24`、`SwNetDeviceTest.kt:25`)FAIL |
| 既有 | `flutter test`、`cargo test`、gradle manifest gate | — |
| D1 | S20 以 `adb install -r` 安裝新 dev app(安裝前比對簽章 digest;不認領任何節點);截圖:桌面圖示、歡迎、首頁、關於、授權頁、技術資訊、深色模式;`pm list packages` 新舊並存 | — |
| D3 | 新 app 的建立網路表單:名稱必填行為(截圖);不實際對 bench 節點建網(那需要認領,屬搬遷單) | — |
| D4 | **merge 後**做(§2 只從已 merge 的 commit 建置):Windows `assembleFieldRelease` 產出 unsigned;擁有者簽後 `apksigner verify --print-certs --min-sdk-version 31` 輸出(APK 不散布)。PR 中列為「未測,merge 後做」;PR 期間可做不算交接的演練 | — |

T6 需要 Android SDK,在 Windows 跑;T1–T5 在任一有 Flutter/Rust 的機器跑。PR body 寫明哪台機器、手機、節點、原始輸出;沒測到的寫出來。

## 12. 實作分工

- iMac(本 session):程式、設計、PR。此機沒有 Rust 與 Android SDK,`flutter test`/`cargo test`/gradle 由 Windows 跑。
- Windows:建置、測試、adb 安裝。
- 擁有者:簽章、§6 每一步的同意與實體操作。

## 13. review 紀錄

- r1(v0.1):REJECT。M1 簽章/升級、M2 必填、M3 著作權、m1–m6 → v0.2。
- r2(v0.2):REJECT。MAJOR-1 基底落後 → 改 base `fa73a8f6`、重取行號;MAJOR-2 舊 app 無 reset/卡死 → §6 步驟 0、`E_UNSUPPORTED`/`E_REJECTED`/R1 路徑、完成定義、`.tu2`/`.dev3`/dev2;MAJOR-3 dev release 也變未簽 → R7 改 flavor 層、T6 查產物;MAJOR-4 交接 → §2、§10 建置機;MINOR-5 → §7;MINOR-6 → T1;MINOR-7 → §3 縮放 0.80;MINOR-8 → §1、§5、D1;MINOR-9 → R4、§6 規則 4;MINOR-10 → §10。另:field APK 今天不能啟動 → §0、D4。
- r3(v0.3):APPROVE-WITH-CHANGES。M1 步驟 0 用改名後 main 會裝錯 app、`.tu2`/`.dev3` 無路徑 → §6 步驟 0 固定 `fa73a8f6`、`aapt2`/`versionCode`/digest 檢查;m1 flutter-apk 複本去掉 -unsigned → §2 交接路徑、zipalign、§9;m2 profile/debug、signingReport → §1、§5、T6 建置期斷言;m3 T1 → 兩層全文掃描、更多負對照;m4 → §3;m5 → §4 name 必填參數;m6 → §7;m7 → §10;m8 → §6 證據取回、force-stop、probe;m9 → §1 LICENSE 複本、§8-6;m10 → §1 去個人路徑;m11 → L3、§4 trace。manet02/04 = 6c89/47ee(擁有者 12-18)→ §6。
- r4(v0.4):APPROVE-WITH-CHANGES。MAJOR-1 T1 allowlist 不可維護 → 第二層只掃使用者可見面、pattern 豁免只能收窄、加「不誤報」負對照;m2 §9 矛盾 → 刪除;m3 T6 → 產物 verify task;m4 versionCode 無效 → 改確認來源 commit;m5 → `String? name` + ArgumentError;m6 → §10 補齊、AI 兼管兩管道列殘餘風險;m7 → zipalign 失敗退回、APK 不經 AI 帳號;m8 → 02/04 對應待確認。附記:授權頁的 `LICENSE` 全文含 GPL patch 說明(`LICENSE:24-27`),照實顯示。依 REVIEW.md,MAJOR-1 修正後 T1 需再審。
- r5(v0.5):APPROVE-WITH-CHANGES。MAJOR-1 join 流程會丟 ArgumentError → §4 `:329` 改法、走真實 `runFor` 的測試;MAJOR-2 T1 漏掃 Rust 一般字串與經變數的字串 → 改掃每個字串常值、刪 token 後比對;m3 語意 → 刪 token、`batman_bridge` 不再特例(R1 已改字串)、測試自我排除;m4 T6 fail-open → 純 Kotlin 簽章檢查、`finalizedBy`;m5 AI 帳號是 admin → §8-7;m6 D4 → merge 後;m7 矛盾 → §0/§1;m8 來源 commit → `pm path` + sha256。依 REVIEW.md,§4 與 T1 修正後再審。
- r6(v0.6):APPROVE-WITH-CHANGES。MAJOR-1 名稱在 await 期間被清空 → 例外漏 lease → §4 快照、`enabled: !_busy`、T3(b);MAJOR-2 tokenizer/檔案集合 fail-open → T1 未結束常值 FAIL、檔案集合斷言、錯位負對照、Rust 重用 say_scan;m3 豁免逐條 → T1 清單;m4 `:330`、T3(a) 路徑;m5 const → assert;m6 §8 編號、§10 指向;m7 §6 範圍。依 REVIEW.md,§4 與 T1 修正後再審。
- r7(v0.7):APPROVE-WITH-CHANGES,無 BLOCKER/MAJOR;r6 兩個 MAJOR 關閉。MINOR 1–6 已於 v0.8 處理(依 REVIEW.md,第 3 輪起 MINOR 不觸發整份重審)。
- **流程更正(2026-12-18)**:L3 每輪應有兩位獨立 reviewer;r1–r7 都只有一位(reviewer A),且 r5 結束仍有 MAJOR 時未依停止規則回報。已向擁有者回報。**擁有者決定(12-18):接受 r5 的狀況,r1–r7 視為 reviewer A;另補一位獨立 reviewer B 審整份 v0.8**。B 無 BLOCKER/MAJOR 即定案。追溯表:[`larchway-app-rebrand-trace.md`](larchway-app-rebrand-trace.md)。
- reviewer B r1(v0.8):APPROVE-WITH-CHANGES。MAJOR-1 搬遷影響 DV/其他 session/SSH/mesh → **擁有者決定拆單**,本單 §6 改為契約與交接清單;MAJOR-2 S20 上 app 被工具自動解除安裝 → §1 新資源與禁止指令、R6 改 androidTest 說明、T7;m3 升級前備份 → 交給搬遷單;m4 簽章掛載 → §2;m5 admin 已降級 → §8-7;m6 未簽章檢查 → §2 第 3 步;m7 VPN/權限 → §5、D1。依 REVIEW.md,B 重審整份。
- reviewer B r2(v0.9):APPROVE-WITH-CHANGES,無 BLOCKER/MAJOR;拆單乾淨、MAJOR-2 修正完整。MINOR 1–3 於 v1.0 處理(第 3 輪起 MINOR 不觸發重審)。**L3 設計審查完成。**
