# 審查 A：`405-card-ots-design-v3.md`（第三輪，停止規則前最後一輪）

審查者 A。重點是節點端與燒卡工具，但整份設計都看了。只讀了原始碼：Batman 工作樹 `5d4d5e33`、firmware `e9a4d15`，沒有碰真機。網路只用來讀 moby v27.3.1 的兩個原始檔（brief 允許的那一處）。擁有者的決定（12-18 結構 ①；12-19 卡最小 32 GB、SBOM 放 Batman-P）不重議，只檢查有沒有套對。

## 0. 先前技術

§3 有這一節，也附了來源；「不採 balena」的理由照 v2-A F1(c) 的要求重寫了（帶 tar 的代價已算進 p6、節點端流程已審過）。沒有遇到專利。**先前技術沒有 MAJOR。**

## 1. 上游事實（本輪自己讀過）

- ✅ moby v27.3.1 `image/tarexport/load.go` `Load`：先 `os.MkdirTemp("", "docker-import-")`，再 `untar(ctx, inTar, tmpDir)` 把整個 tar 解開，**之後**才逐層 `loadLayer` → `lss.Register`；`defer os.RemoveAll(tmpDir)`。所以 v3 的 M 項成立。
- ✅ `daemon/daemon.go` `prepareTempDir`：沒有 `DOCKER_TMPDIR` 時用 `<root>/tmp`。啟動時把舊的 `tmp` 改名成 `tmp-old`，在背景刪掉；接著 `os.Setenv("TMPDIR", realTmp)`。所以 §9 與 §12 的 ⚠️「斷電後留下的暫存在下次 dockerd 啟動時清掉」成立；**但有設 `DOCKER_TMPDIR` 的話，這段清除就整段跳過**（見 m8）。

## 2. 第二輪 A 的發現逐條核對

| v2-A | v3 的處理 | 判定（證據） |
|---|---|---|
| F1 p6 規則少算 load 暫存；16 GB 卡 | 規則改成 `(T+I+M)/0.95×1.02+2048`；最小 32 GB；上限 28672 MiB；T-O6、T-C6 是有負對照的實測 | **已解決**。上游事實見 §1。公式的 ext4 開銷略低估，但 2 GiB 蓋得住（m3）。我算的例子：T≈I≈4.4 GiB、M≈3.1 GiB → P6_MIN≈14.9 GiB，映像≈19 GiB，16 GB 卡在燒錄時就會因為放不下而失敗（fail-safe） |
| A 的更正（`exit 1`） | §9 第二列改了 | 已解決（`95-batman-storage:276-278`）。「永久」一詞要小改：3b 每個槽的第一次開機都會再跑一次（`:342-346`），所以下一次 OTA 會重試 resize（m8） |
| F2 OTA 換 tag 會退版 | §8、§9、§11 照原始碼改寫；R11 預設拒簽，要放行加 `--allow-ots-image-change` | **行為描述已解決**：`batman-autocommit:607-617`，沒有閂就要 drift OK；`payload-guardian-run.sh:163`、`:195` 缺容器 → DRIFT。但 T-A1 照現在寫的方式會是套套邏輯（m6）；R11 的讀取來源見 m7 |
| F3 golden 多兩個檔 | 改裝到 `usr/share/batman/payload-images/` | **已解決**。refresh 只走 `payload-golden/*/`（`95-batman-storage:505-506`）；`chk_golden` 只看 `GD=/usr/share/batman/payload-golden`（`daily-validation.sh`，chk_golden 內）；guardian 的 `GOLD` 只指 payload-golden（`payload-guardian-run.sh:28`）。全 repo grep `payload-golden` 的讀者都沒有 payload-images。`check-payload-manifest.sh:63` 的 regex 抓得到新加的三行 `$(INSTALL_DATA) ../../deploy/ots/images.*`。**節點上沒有任何讀者看到 payload-images** |
| F4 p6 依時序交接 | §5 寫了交接點 | 已解決 |
| F5 `SUDO_USER`=root；gunzip | uid ≠ 0；`cat | gunzip` 以使用者身分跑 | 已解決，剩實作細節（m5） |
| F6 `LOAD_TIMEOUT` | §14 ⚠️、T-C6／T-R1 記秒數、§17 卡速等級 | 已解決（實測排在 T-R1）；它的後果（隔離 → 之後 OTA 全退）見 N2 與 m9 |
| F7 L8 | 畫了 | 部分解決：缺幾種情況（m2） |
| F8 bench T 公開 | 輸出字句與 §15 都改了 | 已解決 |
| F9 雜項 | §0a 六條，各有測試 | 已解決；`$TMP` 那條見 m4 |

---

## 3. 發現

### N1 — MAJOR（design：安全、介面契約）：R11 lint 的是 pin 那個 commit 的 workflow，不是建出這組映像的那個 commit；PR 檢查也不看 workflow 檔

- **情境（X22，GitHub 帳號或權杖被盜）**：
  1. 在 main 上改 `ots-images.yml` 或 `scripts/ci/fetch-pinned.sh`，例如加一個 `run:` 往 OTS 映像裡塞東西，或在 lint 不檢查的地方動手腳。
  2. dispatch，產出一組映像；PR② 把 `images.*` 換成這組。
  3. 再開一個 PR 把 workflow 改回原樣。
  4. 簽章時，R11 lint 的是 R8 pin 的 `ots-images.yml`（§4.5 第一點），也就是已經改回的乾淨版本，所以通過。

  PR 檢查 §4.2a 第 1 步的 `git diff <source commit> HEAD` 只列了 `Dockerfile`、`*.lock`、`profile.yaml`、`ots.manifest`，不含 `.github/workflows/ots-images.yml`、`scripts/ci/`，所以第 3 步不會讓 PR 變紅。§15 把「R11 離線 lint（拿掉檢查的 workflow 過不了）」列為擋 X22 的三關之一；這一關可以用「先改、建、再改回」繞過。
- **證據**：設計 §4.2a 第 1 步、§4.5；現有 `r11_workflows`（`release_sign.py` 的 `def r11_workflows`）讀的是 `c.C` 那一版的檔，`git show "%s:%s" % (c.C, path)`；`images.source` 的 `commit=` 才是真正建出這組映像的 commit（§4.1 第 4 步）。
- **修法（是一個條件，不改結構）**：
  - (a) §4.2a 第 1 步的 diff 清單加上 `.github/workflows/ots-images.yml`、`scripts/ci/`，以及 Dockerfile 建置 context 裡的其他檔。
  - (b) R11 離線重做一次：`images.source` 的 commit 是 pin 的祖先、而且在 Batman origin/main 上；`git diff --quiet <source> <pin> -- <同一份清單>`；lint 跑在 `<source>` 那一版（diff 為空時就等於 pin 那一版）。
  - 測試：T-S1 加一列「source 那一版的 workflow 壞、pin 那一版好 → 拒簽」；負對照＝照 v3 規則（lint pin）→ 簽得過。
  - 補充：lint 本身擋不住 `run:` 裡惡意的建置步驟，這要寫進 §15 的殘餘，由 R1 人工審 commit 清單（prev_feed..pin）承擔。如果 source commit 早於 prev_feed，R1 的清單裡根本沒有那次 workflow 變動，所以 R1 也要把「source..pin 之間 `deploy/ots/`、`ots-images.yml` 的變動」單獨列出。

### N2 — MAJOR（design：會停留的狀態少了依賴元件；依審查規則）：預載卡放進 RAM 不到 7000 MB 的 Pi 4（以及 tar 被隔離的節點），之後每一次 OTA 都會退版，而且沒有自動出口

- **情境**：做卡工具不知道卡會插進哪一塊板子；§8、§17 第 3 點只寫「只給 8 GB；做卡時印提醒」。卡插進 4 GB 的 Pi 4 之後：
  1. 認領 → firstload 照樣把約 4.5 GiB 載進 p6；
  2. guardian → `payload-run` 的 `mem_gate` 拒絕（`payload-run`：`MEMTOTAL_MIN_MB`，`ots.manifest:9` = 7000）→ 容器不存在 → guardian 發 DRIFT（`payload-guardian-run.sh:163`、`:195`）；
  3. 從此沒有 firstload 閂（tar 都在 `loaded/`），`batman-autocommit:611-615` 要求 drift OK → **每一次 OTA 試用都不提交、退版**，節點永遠停在做卡時的韌體，安全更新也進不去。擁有者只看到「OTA 失敗」。

  tar 被隔離的節點（例如慢卡三次超過 600 秒，`batman-ots-firstload:96-104`、`:156-158`）是同一個結果；§11 有列這一列，但 §17 沒告訴擁有者。
- **規則面**：§11 的「Pi 4 < 7000 MB」那一列，依賴元件只寫了 `payload-run`，沒有 guardian 的 drift 與 autocommit。L8 的 alt 只有「tag missing」，沒有「RAM 不夠」那一支（`405-card-ots-flow.mmd:105-109`）。這是這次改動讓節點停留的狀態（p6 上有 manifest 與映像），它的依賴元件沒有列 → MAJOR。
- **修法**：
  - (a) 最小修法：§11 那一列補上 guardian 與 autocommit（行為：每次 OTA 都退版；出口：人工移走 `apps/opentakserver/` 或換 8 GB 板）；L8 加這一支；§17 第 3 點寫明「違反規則的後果是那個節點再也不能 OTA」；隔離的情況也寫進 §17。
  - (b) 建議再加一道：照 `EEPROM` 的做法，由操作員輸入在那塊板子上讀到的 `BOARD_MEM_MB`（例如 `/proc/meminfo` 的 MemTotal），card405 比對 golden `ots.manifest` 的 `MEMTOTAL_MIN_MB`，不夠就拒絕。這只是一個條件，節點不用改。
  - 測試：guardian 測試座（`scripts/test-payload-guardian.sh`、`PAYLOAD_MEMINFO` < 7000）→ drift.json 是 DRIFT → `tests/prov-p1/autocommit-dry.sh` 判定不健康；負對照＝MemTotal 8000 → OK。

### m1 — MINOR（design：介面契約）：同一個 tag 對到不同的位元組，契約沒有寫

CI 建的 OTS 照舊會用 `batman/ots:1.7.13-arm64`（`ots.manifest:38`、`build-arm64.sh` `TAG`），而現場節點上的是 WSL 建的、位元組不同的同名映像。結果有三個：

- R11 的集合比對會通過；
- OTA 後節點照舊跑舊的位元組，`chk_golden`、gateway 版本檢查、halow-status 都分辨不出來；
- §15 的 R39 在 OTA 之後就不成立（v3 已承認「不涵蓋 OTA 後」）。

擁有者要選：(i) tag 帶上 set 編號（例如 `-run<id>`）。這樣每換一組都會觸發 R11，在映像送達機制做好之前就等於「換一組就要重做卡」；或 (ii) 接受「同一個 tag、現場內容不一」，寫進 §16 與 §17。

### m2 — MINOR（design：跨元件對話）：L8 還缺幾種情況

- dockerd 活著但不服務：firstload 等 90×3 秒後 `up=0`，閂留著，下次開機重試（`batman-ots-firstload:108-123`）；
- 載入中 dockerd 重啟；
- 逾時時的 `kill -9` 只殺 CLI（`:97-99`），daemon 端的 untar 或 Register 可能還在跑，下一個 tar 隨即開始 → 短時間內兩份暫存疊在一起。2 GiB 的餘量大於 postgis 或 rabbitmq 的 tar，應該夠，要寫出來；
- §13 表格說 L8 畫了「B8 對面惡意」，但圖上沒有；
- N2 的 RAM 那一支。

### m3 — MINOR（implementation detail）：p6 公式

ext4 的開銷是按整個檔案系統算的，不是按資料：inode 表 256/16384 ≈ 1.56%，加上 journal（約 15 GiB 時是 64 MiB）≈ 2.0–2.1%，比 ×1.02 略多（約 25 MiB 等級），2 GiB 的餘量蓋得住。

另外，95 自己 mkfs p6 時用的是 `-m 0`（`95-batman-storage:332`），card405 沒有（`card405.sh:170`）。建議 card405 也加 `-m 0`，和節點建的 p6 一樣。保留塊會讓 canary 讀的非 root 可用空間（`batman-autocommit` canary_run：`df` `$4` > 16384）比 root 的 dockerd 能用的少。更穩的做法是改成量測：放進 tar 之後，`df` 的可用空間 ≥ I＋M＋2048 MiB 才放行。T-C5／T-O6 照這個改。

### m4 — MINOR（implementation detail）：中斷表

- 少了「p6 以 loop 掛著寫入」這一步（`card405.sh:42-44` 的 `MP`／`LO`、`:157-171`）。TERM 會走 EXIT trap，沒問題；SIGKILL 會留下 loop 裝置，指著一個已刪除、約 19 GiB 的 `$OUT`，WSL 的空間要等 `losetup -d` 才放出來。這一列要寫進表，T-C4 加檢查。
- §0a「開頭檢查可用空間 ≥ T＋I」：T 要解壓完才知道。改成用上限 `3×2×images.size`，或解壓時一邊寫一邊檢查。

### m5 — MINOR（implementation detail）：以使用者身分讀

- 分段檔的路徑要當位置參數傳（`sh -c 'cat -- "$@" | gunzip' sh "$@"`），不要內插進字串。
- 列出 `P6_IMAGES` 裡的檔也要以使用者身分做：root `readdir` 使用者的路徑，和「root 不打開使用者的路徑」不一致。
- 分段順序照數字排。
- `wsl -u root` 的 root shell 沒有 `SUDO_USER` → 會被拒絕（fail-closed，這是對的），寫進說明。
- 測試座 `tests/405/card-405.sh:56` 用 `env -i`，預載的列要明確給一個非 root 帳號（v2 已提醒，T-C3 寫了）。

### m6 — MINOR（implementation detail）：T-A1 照現在寫的會是套套邏輯

`tests/prov-p1/autocommit-dry.sh` 把 `docker` 換成替身，`exit 1`；autocommit 本身不看 IMAGE，只讀 drift.json。「manifest 的 IMAGE 不在本機 → 不健康」這個結果是 guardian＋payload-run 算出來的。T-A1 要接成一條鏈：guardian 測試座（假 docker 沒有那個 image）→ 真的 drift.json → autocommit dry。直接手寫一個 DRIFT 檔餵給 autocommit 不算數。

### m7 — MINOR（implementation detail）：R11 集合比對的讀取來源

- `c.prev["feed"]` 本身就是上一版的 Batman pin（`release_sign.py` r1_start：`m.group(5) != last["feed"][:7]`），不用先經過「firmware commit → pin」這一步。
- 建議和 `r11_eeprom` 一樣：這一版從已驗的 rootfs 讀（`c.rootfs_cat("usr/share/batman/payload-golden/opentakserver/ots.manifest")`）；上一版從 records 讀，`record()` 時把 IMAGE 集合存進 `releases/<ver>/`。兩邊都是「節點真的拿到的東西」。

### m8 — MINOR（design：假設）

- `DOCKER_TMPDIR`：OpenWrt 的 dockerd init 有沒有設它，沒有查到——firmware 本機沒有 feeds，只在 `batman-config.lock:5768` 看到 `CONFIG_PACKAGE_dockerd=y`。如果設成 `/tmp`（tmpfs），M 就會寫進 RAM，而且啟動時的清除不會跑（§1）。§14 要加這條假設；T-R1 載入時看 `/proc/<dockerd>/environ` 與 `<data-root>/tmp`。
- 同理，§14「節點 dockerd 27.3.1」的證據（`feeds/packages/utils/dockerd/Makefile`）在這個 firmware 工作樹裡無法核對，要寫明是從哪一份 feeds 的 commit 讀到的。
- 「永久小 p6」：3b 每個槽的第一次開機都會重試（`95-batman-storage:342-346`），所以是「到下一次 OTA 為止」。

### m9 — MINOR（design）：§17 要讓擁有者知道「OTS 起不來 → 這個節點 OTA 凍結」

把 N2(a) 和隔離的情況合成一句寫進 §17，因為它把 `LOAD_TIMEOUT`、卡速等級（F6）和 OTA 能不能做連在一起了。

## 4. 有查過、成立的部分

- 節點一行不改；refresh、guardian、chk_golden、payload-run 都看不到 `payload-images/`（F3 見 §2）。
- 交接：card405 寫的 `ots.manifest` 就是已簽 golden 的位元組，所以第一次開機 refresh 不會改寫它（`95-batman-storage:515` 的 `cmp -s`）；沒有 `.golden-files` 時不會 prune（`:542`）；`restore_payload_guardians` 產生 guardian，但被閘門拒絕（factory-pending）。
- 認領順序：`applynode.go:451-458`（core → firstload boot → payload；firstload 拿掉了 S 連結，所以 `enabled()` 為假，guardian 不會被提前起來）。
- 閘門：`gate.sh:42`、`:81-95`（payload 類要 valid 且 p6 可用）。
- `c.prev`（`release_sign.py:253`、`:320-336`）可以離線取得上一版的 pin；`--allow-eeprom-drop` 的做法（`r11_eeprom`）可以照搬。
- `ci.yml:429` `runs-on: ubuntu-24.04-arm` ✅。
- build-board 第 9 步的現況（`build-board.sh:252-264`，`env` 沒有 `-i`，`SUDO_USER` 會傳下去）和 §4.4 對得上。

## 5. 停止規則：三輪的共同點

A 的 MAJOR，三輪是：

- 第一輪：F1 p6 大小、F9 OTA 列；
- 第二輪：F1 load 峰值、F2 OTA 換 tag、F3 refresh 讀者；
- 第三輪：N1 R11 看錯 commit、N2 RAM 或隔離 → OTA 凍結。

**共同點：設計宣稱「節點一行不改」，把所有後果都推給既有元件（dockerd 的載入、refresh、autocommit 的 drift 閘、guardian、R11），但每一輪都沒有先把「這些既有元件在新的長期狀態下各自做什麼」逐一列出來。** 新的長期狀態包括：p6 變大、p6 有映像但節點跑不起來、上下兩版的映像集合不同、建出映像的 commit 和簽章的 pin 不同。結果每一輪都由審查者從原始碼找出一個還沒列的讀者或依賴元件。

結構 ①（雜湊在已簽的韌體裡、做卡離線比對、節點不改）本身**三輪都沒有被推翻**。N1、N2 的修法各是一個條件加一列、一個測試，不需要新機制。

## 6. 判定

**REJECT（依規則：還有 design MAJOR N1、N2）。** 這是第三輪，依停止規則不再自己修訂，交給擁有者決定。我的建議：結構不用改。擁有者可以直接要求 v3 把下面幾件寫進去，然後凍結，不再開第四輪：

- N1(a)(b)；
- N2(a)，並決定要不要加 (b)；
- 決定 m1；
- m2、m8、m9 的文字。

m3–m7 是實作細節，各附測試，進實作 PR 的清單。
