# #108 SBOM 設計：第三輪後依停止規則停下（2026-12-14）

依擁有者的全域規則：同一個機制在第三輪審查後仍有 design BLOCKER / MAJOR，就停止修訂，整理各輪發現的共同點，重做既有做法調查，把結構交回擁有者決定。

**第三輪判定**：E、F 都是 APPROVE-WITH-CHANGES，兩人共提出 5 個 design MAJOR：
- E-1 OTS 的讀者；
- E-2 現場映像；
- E-3、F-2 容器映像的來源；
- F-1 簽章端還有一個在主機上的解析點。

審查紀錄：[`108-reviews/`](108-reviews/)（三輪、六份）。

## 觸發停止規則的機制（連三輪都有 MAJOR）

| 機制 | 第一輪 | 第二輪 | 第三輪 |
|---|---|---|---|
| 簽章電腦上解析被簽的映像（R18 與 #405 的 R9、R11、R17） | B-F1、B-F3 | C-M3、D-1 | F-1：boot gate 仍在主機上跑 mtools（`release_sign.py:526` → `check-boot-img-405.sh:60,80`） |
| OTS tar 與節點上的讀者 | A-M4、B-F5 | C-M5 | E-1：設計寫成 `apps/ots/`，實際的 tenant 是 `apps/opentakserver/`（`payload-run:73`、`feed/batman-payload-host/Makefile:161`）；五個讀者都靠這個名字 |
| CVE 報告的輸入 | A-M3、B-F6 | C-M1、D-5 | E-2：現場的更新包是舊格式（`boot/` 資料夾，沒有 `boot.img`；firmware main 的 `build-firmware.yml` 沒有 `boot-img-405`），`--record-field` 記不進去 |

另有一個 v3 才新增的機制，第三輪是它的第一輪：`batman-sbom-env` 這個容器映像沒有來源證明（E-3、F-2）。

## 三輪發現的共同點

1. **我照「假設的介面」設計，沒有從程式碼把每一個既有的呼叫點和讀者都列出來。** v3 的三個 MAJOR 都屬於這一類：
   - 簽章端呼叫 unsquashfs 或 mtools 的地方不只我列的那幾處；
   - tenant 資料夾的名字寫錯；
   - 現場的更新包格式和我假設的不同；
   - 容器映像裡少了 `xxd`。

   規則「不要先加新機制、要先查它碰到的既有程式」我沒有做到。
2. **用新增機制來回應審查。** 每一輪都加了東西：容器、`ots-record` 與 `current`、`--record-field`、`p6-ots.tar`。每個新機制都帶來新的介面，也帶來新的洞。停止規則裡的三個機制裡，有兩個是範圍擴大（D5、O2、O6）帶進來的。
3. **根本的結構選擇：讓簽章電腦重新解析映像（R18 重跑產生器）。**
   - 這把「解析攻擊者可能控制的資料」帶到最敏感的那台電腦上，接著才需要隔離、容器映像、容器的來源證明……一路連鎖下去。
   - R18 能擋的情況是：「CI 交出一份誠實的 rootfs，卻附上一份說謊的 SBOM」。可是能讓 CI 說謊的人，本來就能直接改 rootfs，那是已經被接受的殘餘 R-a。所以 R18 的安全效益很小；它的實際用處是抓我們自己的不可重現，而這件事 CI 跑兩次比對也能做到。

## 重做既有做法調查：其他系統怎麼把 SBOM 綁到產物上

- **in-toto 的 CycloneDX predicate 規格**：`metadata.component.hashes` 至少要有一個值，等於被證明那個產物的 digest。也就是說，綁定的方式是「**SBOM 內記載的雜湊 = 產物的雜湊**」，再加上證明（attestation）；驗證的一方**讀 JSON、比雜湊**，不重新產生 SBOM。https://github.com/in-toto/attestation/blob/main/spec/predicates/cyclonedx.md （prior-art E）
- **SLSA 與 GitHub artifact attestations**：消費端驗的是證明（誰、在哪個 workflow、哪個 commit、產物的 digest），不在本機重建。https://slsa.dev/spec/v1.0/verifying-artifacts ；`gh attestation verify`（#405 §2.7 已實測）
- **可重現建置的驗證**：由**獨立的重建者**做（例如 rebuilderd），而不是由簽章者在簽章那台電腦上做。https://reproducible-builds.org/ ；https://github.com/kpcyrd/rebuilderd
- 結論：業界的模式是「**建置端產生並證明，簽章端與消費端只驗證證明與雜湊**」。v1 到 v3 的 R18 偏離了這個模式，連鎖的問題正是從這裡來的。

## 交給擁有者的結構選項

**一、SBOM 怎麼綁到被簽的映像（取代 R18 的重跑）**
- **A（建議）：照 in-toto 的模式。**
  - SBOM 在 CI 的獨立 job 產生，CI 內跑兩次比對；
  - 第六個檔由同一份證明涵蓋（R2–R6）；
  - 簽章端的 R18 改成**只讀 JSON**：SBOM 的 `metadata.component` 雜湊必須等於 R6 驗過的 `root.squashfs` 與 `boot.img` 的雜湊。

  簽章電腦**不再為了 SBOM 解析映像**，所以 #108 不需要容器，也沒有容器映像的供應鏈問題。SBOM 的忠實程度和 rootfs 一樣，都落在 R-a，到 #73 可重現之後，由獨立重建補上。
- **B：保留重跑。** 照第三輪的修法，補上 boot gate、`rootfs_cat`，並為容器映像做來源證明。結構不變，但會再多一輪審查，而且鏈越來越長。

**二、O5（簽章電腦上的解析要隔離）怎麼落實**
- 選 A 之後，#108 本身在簽章電腦上不再新增任何解析。
- **#405 既有**的 R9、R11（含 boot gate）、R17 仍然在主機上跑 unsquashfs 與 mtools，萬用字元問題也還在。**建議把隔離列進 #405 的實作清單**，和 #405 的 `release-sign` 一起做；不放在 #108。

**三、OTS 容器的範圍**
- **建議：縮小。**
  - CI 建三個映像（digest 與雜湊都釘住，O7），用 syft 產 SBOM，對 tar 與 manifest 做證明；
  - 版面照**既有的** `apps/opentakserver/images/`；
  - 燒卡時「先複製再驗證」，驗 tar 與 manifest；
  - **拿掉** `p6-ots.tar`、`ots-record`、`ots/current`；退回舊的那一組列為殘餘。
  - 讀者測試：bench 的 T2，加上 guardian、drift、OTA 之後 commit 的檢查。

**四、O6（報告涵蓋現場的映像）怎麼做**
- 現場跑的是舊格式的 wsl 版本，`release-sign` 的路走不通。
- **建議**：每一次 firmware CI 建置（含 wsl 與 PR）都跑 `sbom` job，產出 SBOM 產物。擁有者把某個建置部署到現場時，用一個只讀 JSON 的小工具，把**那次 run** 的 SBOM 存進 Batman-P 的 `field/`：
  - 先比對 SBOM 記載的 rootfs 雜湊，等於部署的那一份；
  - 存進去時標為「未證明」；
  - 這個工具不解析任何映像。
- 今天現場的版本，在 #108 合併之前建置，沒有 SBOM：用同一個 commit 重建一次產生（rootfs 不可重現，所以在 SBOM 裡標「近似」），或者等下一版。

## 照實記錄的錯

- v3 §3.0 寫「簽章電腦上不再直接執行任何 unsquashfs 或 mtools」——**不成立**（boot gate、R16、燒卡時的 `card_wbox_check`）。
- v3 §3.7、§3.8 的 `apps/ots/` ——**寫錯了**，實際是 `apps/opentakserver/`。照 v3 做，OTS 會起不來，而且之後的 OTA 會被 autocommit 退回（E-1，是從程式碼推出來的，還沒在節點上確認）。
- v3 的 `--record-field` 對現場的舊格式更新包**做不到**（E-2）。
