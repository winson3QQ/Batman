# #439 追溯表：設計 → 測試

設計：`docs/design/439-web-services.md`（2026-12-03 凍結）。上游：#75 成果一 → #439。每一列是設計裡的一條規則、契約、生命週期路徑或安全主張，對到證明它的測試；沒有測試的列寫明原因。
私有單（winson3QQ/Batman-P#15）那一部分的列在私有 repo。

測試檔：
- G = `tests/prov-p2/gate-255.sh`
- C = `feed/batman-prov/src/ckeys/files_test.go`（`TestOMListenLoopback439` 與既有的 config.yml 測試）
- N = `tests/w439/fw-439.sh`（root；兩個網路命名空間、真的 nft）
- H = `tests/w439/fwcheck-439.sh`
- D = `tests/prov-p1/addr-defer.sh`
- W = 真機（bench 02 / 47ee；每日驗證單元 `scripts/dv/web-doors-439.sh`）
- 到場 = 需要人在場的項目（#439 的清單）

| # | 來源 | 規則 / 主張 | 測試 | 負向對照（改動前） |
|---|---|---|---|---|
| 1 | §4.1、§4.2 | uhttpd、ttyd 在任何判定、任何映像都不啟動 | G（prod / bench × 4 種判定）；W7 | G：main 的 gate.sh 4 項 BAD |
| 2 | §4.2 | rpcd、tailscale 仍是 valid 才起；其他類不變 | G | —（回歸） |
| 3 | §4.2 | 判定缺少、過期、格式錯 → 拒絕（fail-closed 案例仍有鑑別力） | G（改用 rpcd 當樣本，含一條 valid 放行的對照） | — |
| 4 | §4.3 | config.yml 含三個 127.0.0.1 監聽鍵；任何舊值、任何大小寫都只留一份；其他鍵保留；重跑結果相同 | C | C：main FAIL |
| 5 | §4.3、§12 A2 | openmanetd 讀到這三個鍵後只聽本機 | W1（監聽清單）；bench 02 手動試過 | W：改動前 `:::8080` |
| 6 | §4.4 | lo 以外進來的流量：tcp 22、8095 通；80、443、7681、8080、8081、8087 不通（IPv4 與 IPv6 link-local） | N1b、N1c；W2、W2b；到場 D1 | N：main 37 項 19 FAIL；W：改動前 200 / 401 |
| 7 | §4.4 | udp 53、67、5353、16962 進得來；547、6969 進不來 | N1b、N1c | 同上 |
| 8 | §4.4 | 本機迴路不過濾（openmanetd 的網頁連自己的 API） | N1d；W8 | — |
| 9 | §4.4 | 檔案可載入；重載不重複規則 | N1a；W10 | — |
| 10 | §4.4 | 表不在 → halow-status WARN，而且是第一個 WARN；JSON 仍合法 | H | H：main 9 項 7 FAIL |
| 11 | §4.4、§8 | 表不在的映像 autocommit 不提交；檢查函式庫不在也算 | H；W12 | 同上 |
| 12 | §4.4 | 丟棄規則被改成 accept、少了那一條、nft 不能執行 → 都算沒載入 | H | 同上 |
| 13 | §4.6 | 只有 root 送得出 udp 16962；其他 udp 不受影響 | N1e；W（每日驗證） | N：main FAIL |
| 14 | §4.6 | 已拿到位址的節點保持位址保留功能關閉；試用優先；設定檔讀不到 → 關閉並記錄；status 行格式不變；reconcile 不重啟 | D（439 的 15 項） | D：main 的 decider 13 項 FAIL |
| 15 | §8 OTA 試用、退回、降版 | 新映像第一次開機即生效；退回後舊行為 | W5、W6 | — |
| 16 | §8 App 通道不可用 | 沒有測試：是已知代價，處理在 #255 ⑧（BLE 健康檢查改成會擋） | 不在本版 | — |
| 17 | §8 另一槽是舊映像 | 換到舊槽時舊規則回來 | W6 | — |
| 18 | §9 重開、防火牆重載、openmanetd 重啟 | 結果相同 | W4、W10、W8 | — |
| 19 | §9 斷電 | 沒有新的持久狀態；config.yml 的寫入是既有的 tmp → rename | C（既有的寫入測試） | — |
| 20 | §10 F1 未認領 | 網頁不起、openmanetd 只聽本機、允許清單相同 | 到場 D2（新卡） | — |
| 21 | §10 F5、S-bypass | 閘門拒絕；表照常 | G（f5）；S-bypass 沒有真機測試（bench 上要改 cmdline，列入 #255 ⑧） | — |
| 22 | §14 | 兩層各自失效時另一層仍擋住 | W11 | — |
| 23 | §14 | SSH 只收金鑰 | W1（密碼登入被拒） | — |
| 24 | §14 R118、R46、R103 | 從手機 AP、有線、mesh 三側都到不了管理介面 | W2（有線、mesh）；到場 D1（AP） | W：改動前 200 / 401 |
| 25 | §12 A7 | 允許清單不擋產品要用的：mesh、alfred、SSH、DHCP、mDNS、App 的 8095 | W8、W9；到場 D1 | — |
| 26 | §12 A3 | openmanetd 的位置多播仍送出 | W8（先量基準） | — |
| 27 | §4.5 | halow-status 的提示文字指向 App | 沒有測試（文字） | — |
| 28 | §4.1 酬載的 port | 走轉送、不受影響 | 沒有測試：bench 沒有酬載映像（#255 ③「SL-4 留下」同一個缺口） | — |
