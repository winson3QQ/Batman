# #108 SBOM 設計 v2：審查 C（第二輪，獨立、對抗式）

2026-12-14。審查對象：`C:\src\v203\Batman-108\docs\design\108-sbom-design-v2.md`（整份，不只改動處）。
依據：brief-v2、擁有者全域規則「Design review」、`REVIEW.md`、`255-threat-model.md`（B1–B16、F1–F18、§9、§10）、`lifecycle-states.md`。
我先讀設計、程式碼與真機產物，形成自己的看法之後，才讀第一輪的 A、B 審查（§5 比對）。全程只讀，除本檔外什麼都沒寫。

**結論：APPROVE-WITH-CHANGES。** 結構可以接受：映像產生器自己寫、R18 在簽章端重跑比對、容器用 syft、O2 燒卡驗出處。但還有 **7 個 design MAJOR**，依規則要改出 v3、整份再審。注意停止規則：M1（CVE 報告）、M3（R18 拆檔）、M5（OTS 讀者）、M6（跨環境）都是第一輪 MAJOR 的**同一個機制**第二次出 MAJOR。第三輪如果這幾個機制還有 design MAJOR，就要停下來，回到 prior art，把結構拿回去給擁有者決定。

---

## 1. 我查證過的事實（原始輸出）

| # | 主張 / 假設 | 查證 | 結果 |
|---|---|---|---|
| E1 | 發版產物保留 5 天 | `firmware/.github/workflows/release-build.yml:77` `retention-days: 5`；`build-firmware.yml:359` 也是 5 | ✅ |
| E2 | runner 與 `ubuntu:24.04` 的工具 | `build-firmware.yml:53` `runs-on: ubuntu-24.04`；`:131` `sudo apt-get install -y -qq dosfstools mtools`；`tools/squashfs4/Makefile:11` `PKG_VERSION:=4.6.1` | ✅ runner 本來就是 24.04，mtools 也是 apt 裝的；staging 的 unsquashfs 也是 4.6.1 |
| E3 | 擁有者的 WSL | `Ubuntu 24.04.4 LTS`、`unsquashfs version 4.6.1 (2023/03/25)`、`Python 3.12.3`、`mdir (GNU mtools) 4.0.43` | ✅ |
| E4 | unsquashfs 的 extract file 預設用萬用字元 | `unsquashfs -help`：`-no-wild[cards]	do not use wildcard matching in extract and` …（預設是 shell wildcard） | ✅ 設計 §3.1 沒有加 `-no-wildcards` |
| E5 | 真 rootfs 的壓縮方式 | `head -c 32 root.squashfs \| od -tu2` → magic `29544 29553`，block size `0,4`（256 KiB），**compression id `4`（xz）**；`include/image.mk:95` `SQUASHFSCOMP := xz …` | ✅ 真映像是 xz；`rs_fixture.py:221` 的 `mksquashfs` 沒給 `-comp`，是預設 gzip |
| E6 | 節點上的 docker | `/tmp/rf108/usr/lib/opkg/info/dockerd.control` → `Version: 27.3.1-r3`；`containerd` 1.7.22 | ✅ 節點的讀者是 dockerd 27.3.1 |
| E7 | 不屬於任何套件的一般檔 | `comm -23 <(find . -type f) <(cat usr/lib/opkg/info/*.list)` 去掉 `usr/lib/opkg/` → 只有 `/etc/batman-build`、`/etc/batman-patch-witness`；`ls usr/lib/opkg` → `info lists status`；一般檔 4554 | ✅ 與設計 §2 相同 |
| E8 | boot.img 內容 | `mdir -b -/ -i boot.img ::`：`COPYING.linux LICENCE.broadcom` 三個 dtb、`cmdline-a.txt cmdline-b.txt config.txt distroconfig.txt`、三份 `fixup4*.dat`、`kernel8.img`、三份 `start4*.elf`，再加上 overlays；共 367 行 | ✅ 和 §3.2 的分類相符 |
| E9 | 戳記欄位 | `batman-build.txt` 有 `BATMAN_VERSION BATMAN_BOARD BATMAN_BUILD_DATE` … | ✅ |
| E10 | R11 現在就在簽章電腦上用 unsquashfs | `release_sign.py:260`（`rootfs_cat`，`-cat`），`:543`（`-d` 拆兩個路徑） | ✅ O5 的背景屬實 |
| E11 | `--records` 就是 Batman-P 的 clone | `release_sign.py:7` `--records <Batman-P clone>`；`record()` 寫進 `releases/<version>/`（`:735-741`） | ✅ |
| E12 | 燒卡時 root 照抄 `P6_PAYLOAD` | `build-ab-image.sh:220` `cp -a "$P6_PAYLOAD"/. "$MP6"/`；`:25` 寫明 Run as root | ✅ |
| E13 | firstload 的 manifest 檢查 | `batman-ots-firstload:129-142`：有 manifest 才檢查；`awk -v f="$base" '$2==f'`；找不到那一列 → `loading UNVERIFIED` | ✅ |
| E14 | firmware CI 的 lint 從 pin 取 | `build-firmware.yml:171` `python3 feeds/batman/scripts/lib/release_sign.py --lint-workflows .` | ✅ 所以 §4 的 ②→④ 中間，firmware CI 的 lint 不會紅 |

---

## 2. 發現

### M1 — MAJOR（design：介面、生命週期、擁有權）Batman-P 的 CVE 報告掃錯了東西：掃的是「最新一次 run 的產物」，不是「已簽、已出貨的 SBOM」

**情境**
1. 第一次 `rel` 簽完，第 6 天起，firmware 的 `release-build` 產物已經被刪掉（E1）。§3.6 每天去抓「main 上最新一次成功 run 的 `sbom.cdx.json`」，抓不到。依 §3.6「讀到 0 個元件 → 紅」，報告從此**每天紅**，直到下一次發版。§8 P3 那一列寫的「每天重掃最新的那一份 → 新的 CVE 出現在報告裡」，過了 5 天就做不到。D3 想要的「發版後陸續公布的 CVE 也看得到」也就落空。
2. 「最新一次成功的 run」不一定是被簽的那一份。R18 拒簽的 run、擁有者沒簽的重建，在 API 看來都是成功的 run。報告描述的可能是一個沒出貨的映像。
3. 現場同時有好幾個版本在跑，報告只掃最新的一個。
4. 第一次 `rel` 之前（§4 說目前沒有排定），沒有任何 release-build run，報告每天紅。這樣的告警擁有者會學會忽略，違反 R80 的精神。
5. 容器也一樣：掃的是 `ots-images` 最新一次 run，不是燒進卡裡的那一組。

**證據**：E1、E11。§3.5 已經規定「Batman-P 只存紀錄裡有雜湊的那份 SBOM」。可是 §3.6 的報告不讀這一份，反而另外開一條跨 repo 的路（F-108c，可能還要多一把新的 token）。另外，§6 擁有權寫的寫入者是「擁有者」（人工存放），S-a 能關掉，靠的就是這條人工規則；RS-R18e 測不了「人會不會照做」。

**修法**
- `record()` 在 R18 通過之後，自己把那份 SBOM 寫進 `records/releases/<version>/sbom.cdx.json`。它的雜湊本來就在 `record.json` 裡（E11）。這樣 O1 的存放、S-a 的關閉都由程式保證，寫入者只有 `release_sign.py`。RS-R18e 改成：舊版不寫這個檔，新版寫，而且寫進去的檔的雜湊等於紀錄裡的雜湊。
- `cve-report.yml` 掃**自己 repo 裡**所有的 `releases/*/sbom.cdx.json`：每個已簽的版本各一份報告。這樣 firmware 那一半就不需要跨 repo 的 token，F-108c 的「公開 repo 產物 → 私有 workflow」也只剩容器那一半。
- 容器：燒卡時（O2 驗過之後）由 `build-ab-image.sh` 或擁有者的工具，把這一組的三份 SBOM 與 run id 存進 Batman-P（例如 `ots-sets/<run>/`）。報告掃這些。不然就把容器那一半照實寫成「只掃最新一次的 run，不代表現場」。
- 「還沒有任何已簽版本」要明寫成一個狀態：報告寫「尚無已簽版本」，顯示為不明，不是綠也不是紅。
- 測試：T-CVE4，產物過期之後報告仍然掃得到已簽的那一份。負對照：照 v2 的寫法，第 6 天報告是空的或紅的。

### M2 — MAJOR（design：prior art／現成平台）§1a 沒有比較「持續 CVE 監看」的現成平台

**情境**：§3.6 自己做了一個每天排程的 grype job，加上 job summary。這類需求本來就有成熟的平台，例如 OWASP Dependency-Track（吃 CycloneDX、每天重新分析、會通知）、GitHub 的 dependency submission API 加 Dependabot alerts（私有 repo 也能用）、OSV-Scanner。§1a 只比較了**產生器**，報告這一半沒有比較。依 brief，「蓋了一個現成平台已經有的東西，卻沒寫平台缺哪一項需求」就是 design MAJOR。

**證據**：`108-sbom-design-v2.md:72-94` 只有產生器；`108-prior-art.md` 只在 :193 順帶提到 Dependency-Track。

**修法**：§1a 加上這幾列，各寫出它缺的需求。我推測（⚠️ 未查證）可能的理由：
- Dependency-Track 要一台常駐的伺服器，漏洞清單會放到另一台主機上（O4）；
- GitHub 的 advisory 比對靠 purl 生態系，對 `pkg:generic/openwrt` 與 CPE 對不到（prior-art F1）。

結論多半不會變，但要寫出來。

### M3 — MAJOR（design：security）R18「只抽一般檔」這條不變量並不成立：`-ef` 預設用萬用字元；「先改權限再刪」會跟著符號連結走

**情境**：被竄改的 run（R-a 的 actor）在 rootfs 裡放：
- 一個一般檔，檔名是 `[l]`（或 `*`）；
- 同一層放一個符號連結 `l -> /home/<owner>/.batman-release`。

§3.1 第 2 步只擋控制字元、`..`、絕對路徑、重複名，`[`、`*` 都會通過。第 3 步把 `<dir>/[l]` 寫進 `-ef` 清單，unsquashfs 預設把它當成 glob（E4），於是連 `l` 這個**符號連結**也抽出來了。第 4 步只核對「清單上的都抽出來了」，不核對「沒有抽出清單以外的東西」。第 5 步「先把整棵樹的權限改成可寫，再 `rmtree`」：Python 的 `os.chmod` 預設**會跟著符號連結走**，結果改到的是暫存資料夾外面、擁有者自己的檔（簽章紀錄的資料夾、`~/.ssh` 等）。另外，glob 也可能抽到字元裝置，unsquashfs 就 rc≠0（這只是阻斷服務）。

S-b 的論證（「只抽一般檔，所以不建連結、不建裝置」，`:134`）正是建立在這條不變量上。

**證據**：E4；設計 `:130-136`。

**修法**
- `-ef` 加上 `-no-wildcards`；
- 抽完之後，用 `lstat` 走整棵樹，必須**剛好**是清單上的一般檔加上它們的上層資料夾，有任何符號連結或其他類型 → rc 1；
- 清理時只對資料夾改權限，用 `os.walk(followlinks=False)`，`os.chmod(..., follow_symlinks=False)`，或者在 `dir_fd` 底下做；
- 新增負向測試 T-SEC2(f)：glob 字元的檔名加符號連結 → rc 1，暫存資料夾外面每個檔的 mode 與 mtime 都不變。負對照：不加 `-no-wildcards` 時，連結會被抽出來。

### M4 — MAJOR（design：security，TOCTOU）O2 以使用者身分驗證，再由 root 從同一個使用者可寫的資料夾抄進 p6

**情境**：§3.8 用 `sudo -u "$SUDO_USER" gh attestation verify` 驗 `P6_PAYLOAD` 裡的 tar，接著 `build-ab-image.sh` 以 root 執行 `cp -a "$P6_PAYLOAD"/. "$MP6"/`（E12）。`P6_PAYLOAD` 是燒卡的人自己的資料夾，同一個使用者底下的任何程序（§11 的「本機無特權程序」）都能在「驗完」和「抄完」之間把 tar 或 `manifest.sha256` 換掉。§11 寫的「他可以改 P6_PAYLOAD，但會被 O2 擋」只在沒有這段時間差時才成立。`cp -a` 還會照抄符號連結、特殊檔，以及 `images/` 以外的東西。

**證據**：`build-ab-image.sh:210-222`；設計 `:291-306`、`:634`。

**修法**
- root 先把 `P6_PAYLOAD` 抄到一個 root 擁有、0755 的暫存資料夾（只收一般檔與資料夾，遇到符號連結或特殊檔就拒絕）；
- 在這份抄本上驗證（`gh` 以使用者身分讀得到），並由 root 計算雜湊，和驗過的 manifest 比對；
- 最後從這份抄本寫進 p6。
- 測試 T-O2d：用一個假的 `gh`，回傳成功之後立刻把 tar 換掉 → 卡上的是驗過的那一份，或者拒絕燒卡。負對照：v2 的流程會把換過的 tar 燒進去。

### M5 — MAJOR（design：介面讀者）tar 的真正讀者是節點上的 dockerd 27.3.1，T-OTS2 測的卻是 runner 上的 docker

**情境**：
- 今天的 tar 是在 WSL 上用 `docker save` 產生的。改由 CI 的 `ubuntu-24.04-arm` 產生之後，`docker save` 的版本、image store（classic 或 containerd）、tar 的版面（`manifest.json` 加 OCI `index.json`）都可能不同。
- 節點用 dockerd 27.3.1（E6）在 T2 `docker load`，失敗會一路累計到 FAILCAP，然後隔離，結果 OTS 起不來。
- T-OTS2 用 runner 自己的 docker 做 `docker load` 與 inspect。測到的讀者不是另一邊真正的那個讀者。
- 規則：「讀者沒有測試，也沒有寫明哪個測試、哪個 PR 補上的 missing 列」= MAJOR。

**證據**：E6；設計 `:282-285`、`:711`；L10 在節點那一側只畫了 sha256。

**修法**
- 追溯表加一列「bench：用 CI 這一組燒卡，T2 的 `firstload.log` 對三個 tar 都要出現 `loaded+archived`，沒有 `UNVERIFIED`；在節點上 `docker image inspect` 每個 IMAGE；OTS 的健康檢查通過」，並寫明在哪個 PR 做；
- CI 印出 `docker version` 與 `docker info` 的 image store，記錄下來；
- 可以的話，在 CI 裡用和節點同一版的 dockerd 27.3.1 再 load 一次。

### M6 — MAJOR（design：契約／測試替身）預檢 fixture 是「建 fixture 的腳本」，期望檔裡又有 fixture 的雜湊；而且 fixture 沒有走到 xz 這條路

**情境**
1. §3.2 規定 SBOM 的 `metadata` 要帶 `root.squashfs` 與 `boot.img` 的 SHA-256。§13 的 fixture 是一支腳本，用 `mksquashfs` 與 mtools 現場產生。只要 `mksquashfs` 或 `mkfs.fat` 的版本、預設值不同，fixture 的位元組就不同，期望檔也就對不上。結果「預檢不過」的原因變成產 fixture 的工具，而不是產生器的環境。這正好跟 §3.5 給擁有者的那一行訊息（「這台電腦的環境產生的結果和 CI 不同」）相反。
2. 簽章電腦的依賴清單沒有 `mksquashfs` 與 `mkfs.fat`（`release_sign.py:4`）。
3. 真映像是 xz（E5），RS 的 fixture 用預設的 gzip（`rs_fixture.py:221`）。預檢過了，不代表擁有者那台的 unsquashfs 能解 xz。真的不行時，要到 R18 才發現。

**證據**：E5；設計 `:683-691`、`:150`、`:229`。

**修法**
- fixture 的 `root.squashfs`（用 `-comp xz`，選項和 `include/image.mk:90-95` 相同）、`boot.img` 與期望檔，**以位元組 commit 進 repo**。腳本只用來重新產生，不在預檢時執行；
- 預檢與 T-CI3 都讀 commit 進去的位元組；
- RS 也可以共用這些位元組。若 RS 仍要現場產生，就把 `rs_fixture.py` 的 `mksquashfs` 改成 `-comp xz`。

### M7 — MAJOR（design：security，攻擊面變化）發版路徑多了一個沒釘住的 `ubuntu:24.04` 容器，§11 沒有列

**情境**：§3.4 第 2 步是在 `build-firmware.yml` 的 build job 裡，也就是 `release-build` 會呼叫的那個 job（`release-build.yml` 的 build 呼叫 `build-firmware.yml`，`release: true`），拉 Docker Hub 上的 `ubuntu:24.04`（可變動的標籤），並且用 apt 安裝套件。這一步發生在上傳產物之前。
- 如果工作目錄是用可寫的方式掛進容器，一個被換掉的映像就能在上傳之前改 `root.squashfs` 或 `sbom.cdx.json`，之後 attest job 照樣幫它做證明。
- R11 的 lint 只管 `uses:` 有沒有釘 40 hex，以及有沒有用 curl 或 wget（`release_sign.py:581-582`），`docker run <tag>` 不在它的檢查範圍內。
- §4 生命週期裡，「Docker Hub 拒絕或限流」只出現在 `ots-images`；firmware 的 PR 建置與 `release-build` 多了這個依賴，卻沒有列。

**證據**：`release-build.yml:26-34`；設計 `:213-214`、`:609-613`、`:339`。

**修法**
- 用 digest 釘住映像；
- 工作目錄以 `:ro` 掛進容器，SBOM 只從 stdout 出來；
- R11 的 lint 加一條：release 路徑上的 `docker run`、`container:` 一律要用 `@sha256:`；
- §4 加一列：Docker Hub 或 apt 不回應時，firmware PR 與 release 都紅（fail-closed，可以接受）；
- §11 的攻擊面列進去。

### m1 — MINOR（design：契約 C2）「unsquashfs rc≠0 → rc 1」把環境問題當成可疑的內容；簽章電腦磁碟滿沒有對應的列

`:135` 把 unsquashfs 的失敗一律對到 rc 1，R18 就變成 Refuse。可是 ENOSPC、`/tmp` 掛成 noexec、記憶體不足，都會讓 unsquashfs 失敗。這一次要抽出大約 451 MB。依 §7，擁有者看到 R18 的拒絕會「判定 CI 產物不可信」，可能丟掉一個好的 build。

**修法**：先檢查剩餘空間至少是上限值，不夠 → rc 2；I/O 類的錯誤 → rc 2；只有內容方面的錯誤才給 rc 1。§4 加「依賴：簽章電腦磁碟滿」一列（第一輪 B 也提過，v2 沒有收）。

### m2 — MINOR（design：擁有權）`profile.yaml` 的 `ref` 和 `digest` 兩個欄位之間的一致性沒有人檢查

有人升級時改了 `ref`（例如為了修 CVE，改成 `rabbitmq:4.3.7`），卻忘了改 `digest`。CI 會照舊的 digest 拉，再 `docker tag` 成新的標籤。標籤說的是 4.3.7，實際跑的是 4.3.6。

**修法**：PR 改到這兩個欄位的任一個時，用 `docker buildx imagetools inspect <ref>` 確認 arm64 的 manifest 就是這個 `digest`。T-OTS1 加一個負對照：只改 `ref` → 紅。

### m3 — MINOR（design）O2 收任何一次 main dispatch 的舊 run；`ots-images.yml` 的觸發條件沒有 lint

- `gh attestation verify` 的那三個參數，不檢查 run 是什麼事件觸發的，也不排除舊的 run。所以可以退回一組比較舊的（可能有已知 CVE 的）容器。
- `release-build.yml` 有 R11 的 lint 守著，`ots-images.yml` 沒有。以後如果有人加上 `on: push` 並且做證明，O2 不會發現。

**修法**：用 `--format json` 讀 predicate，檢查 `event_name == workflow_dispatch`（照 R3 的做法）；燒卡時印出並記錄 run id。退回舊的一組，就照實列為殘餘。

### m4 — MINOR（implementation detail）`go version <dir>` 的集合定義

⚠️ 推論，沒有讀 Go 原始碼查證：`go version <dir>` 只看有執行權限的一般檔。產生器的寫法是「每個 ELF」。如果哪天有一個沒有執行權限的 Go ELF（例如 plugin `.so`），T-CI2 就會無故變紅。

**修法**：兩邊的集合都定義成「有執行權限的一般檔」，並在實作時用 Go 原始碼確認這個推論。

### m5 — MINOR（implementation detail）允許清單把 `usr/lib/opkg/` 整個放行

真實內容只有 `info lists status`（E7）。把整個資料夾放行，等於讓那底下多出來的任何檔都逃過 §3.3 第 4 條。

**修法**：限定為 `status`、`info/*.{control,list,conffiles,preinst,postinst,prerm,postrm,prerm-pkg}`、`lists/*`。

### m6 — MINOR（implementation detail）`-lls` 的解析與項目數上限

- 檔名可能含空白或 ` -> `，解析要有固定的欄位規則；
- 現在只對大小設了上限，沒有對項目數設上限。今天的映像有 5746 個 inode（E5 的 superblock），可以設成它的幾倍。

### m7 — MINOR（design）「跨環境」比對的兩邊，其實幾乎是同一個環境

runner 本身就是 `ubuntu-24.04`，mtools 用 apt 裝，Python 是系統的 3.12；staging 的 unsquashfs 也是 4.6.1（E2）。所以 runner 那一次和 `ubuntu:24.04` 容器那一次，只差在 unsquashfs 是哪裡編出來的。§7 寫「跨環境的差異，最早在 CI 的 ubuntu 容器那一步就會發現」，說得太滿。真正能抓到「擁有者電腦以後變了」的只有預檢（前提是 M6 修好）。

**修法**：照實改寫。如果想提早發現可攜性的問題，第二次改用另一個發行版或版本（例如 `debian:trixie` 或 Python 3.13）來跑。

---

## 3. STRIDE（每個邊界 / 流）

| 邊界 / 流 | S | T | R | I | D | E |
|---|---|---|---|---|---|---|
| **B14 上游 F-108a**（CI → GitHub → 簽章電腦，第六個檔） | R2–R6 ✅（`release_sign.py:362`） | 下載後被改：R6 ✅；只改 SBOM：R18 ✅；rootfs 與 SBOM 一起改：R-a（已命名） | 雜湊進 `record()` ✅ | 產物 5 天內可讀（O1 照實寫）✅ | 產生器失敗就出不了版（刻意的）；**發版路徑多了 Docker Hub 這個依賴（M7）** | **沒釘住、可寫入工作目錄的容器在發版 job 裡執行（M7）** |
| **F-108a′**（簽章電腦上，R18 解析被簽的資料） | — | **glob 抽出符號連結，chmod 跟著連結改到外面的檔（M3）** | 拒簽訊息用 `repr` ✅ | 不印檔案內容 ✅ | 稀疏檔：有大小上限 ✅；磁碟滿被判成 Refuse（m1）；項目數沒有上限（m6） | C 寫的解析器：殘餘 S-b（O5）✅ 已命名 |
| **F-108b**（簽章 → Batman-P 存放） | 只存紀錄裡有雜湊的那份 ✅ | 由人存放，規則沒有工具強制（M1） | 雜湊在 `record.json` | 私有 repo ✅ | — | — |
| **F-108c**（公開 repo 的產物 → Batman-P 的報告 → grype 資料庫） | 逐欄比對 run ✅ | 假的資料庫只影響報告（已命名） | workflow 紀錄 | 私有 ✅；token 是唯讀的（M1 修好之後，firmware 那一半不需要 token） | **5 天後掃不到；第一次發版前每天紅（M1）** | 權限只有 read ✅ |
| **F-108d**（上游 → `ots-images`） | digest 擋得住換內容 ✅ | `ref` 與 `digest` 不一致，標籤說謊（m2）；pip 的傳遞依賴：SBOM 照實記 | 來源證明 ✅ | 無秘密 | Docker Hub 限流 → 紅 ✅ | build job 沒有 `id-token` ✅ |
| **B9**（燒卡，O2） | 假的 tar：verify 擋 ✅；**舊的、已證明過的一組：沒擋（m3）** | **驗完到抄完之間被換（M4）** | 印出驗了什麼；建議記 run id（m3） | — | 驗不過就不燒 ✅ | **root 照抄使用者可寫的資料夾（M4）**；旁路只在非 `rel` ✅ |
| **p6 → 節點 T2**（firstload，節點不改） | — | 燒好之後再放進去的 tar：S-c（已命名） | firstload.log | — | **dockerd 27.3.1 讀不了 CI 產的 tar → 隔離 → OTS 起不來（M5）** | — |

## 4. R-n 對照

| R-n / §10 | 本單的影響 |
|---|---|
| R39（客戶能驗證自己跑的是什麼） | **加強**：`tools` 帶產生器的 commit，加上更新包裡的兩個檔，客戶就能重跑。但要在 R39 的文字裡寫明工具的版本（4.6.1 / mtools / py3.12），並由預檢的 fixture 證明 |
| R80（沒有資料要顯示成「不明」，不能顯示成 OK） | 「掃不到的數量」有列出來 ✅。**但 M1 讓「沒有資料」變成天天紅，或是掃到錯的版本，違反它的精神**；「尚無已簽版本」要顯示成不明 |
| R13（節點的回報只是聲稱） | 不適用：報告不由節點產生 |
| R77、R115、F14 | 不變：SBOM 不進更新包，R7 的 `MEMBERS` 不變（`release_sign.py:61`）✅ |
| §10-7（發版簽章者是被信任的） | 範圍變大：簽章電腦現在要解析被簽的整個 rootfs（S-b，O5）。M3 修好之前，S-b 的論證不完整 |
| §10-20（#405 R-a / R-d） | **變得更嚴重**：R-a → R-d 多了一條路（S-b）；M7 又在發版的 job 裡多了一個供應鏈的輸入 |
| #405 的 B9 要求（燒卡工具驗 `rel`） | 延伸到 p6 的容器（O2）✅，但有 M4 的時間差 |
| 殘餘 S-c、S-d | 已命名，由 #151、#73 處理 ✅ |

## 5. 生命週期與節點狀態走查（補充）

- 設計的 §4 沒有的列：**firmware CI／release 的依賴 Docker Hub（M7）**、**簽章電腦磁碟滿（m1）**、**Batman-P 報告在第一次 `rel` 之前、以及產物過期之後（M1）**、**節點的 dockerd 版本和 CI 不同（M5）**。
- 節點狀態：T2 與 S-p6 和 `lifecycle-states.md` §4 一致（S-p6 的時候容器服務不啟動，firstload 不會走到載入）。T8、F6 保留的是已經載入的映像 ✅。S-bench 有 `UNVERIFIED` 標記，節點不讀 ✅。F1、F3、F4、F5、S-slot、S-ota 不受影響 ✅。我沒有找到本單漏掉的節點狀態。
- 合併順序（§4）：E14 證明 ②→④ 之間 firmware CI 的 lint 不會紅，「不能簽 `rel`」的那段時間寫得正確 ✅。

## 6. 第一輪的 design MAJOR，v2 §0 是否真的關掉

| 第一輪 | v2 的處理 | 判定 |
|---|---|---|
| A-M1 RS fixture | §13 合成 fixture、pin 裡 commit 產生器、gh 多一個 subject、負對照 | **大致關掉**；fixture 要用 xz、以位元組 commit（M6）。另外 rootfs 裡的 `usr/share/batman/*`（R11 的 key gate 要用）必須屬於 fixture 的某個套件的 `.list`，不然 §3.3 第 4 條會讓每個正例都 rc 1（實作細節） |
| A-M2、B-F3 跨環境 | 子程序環境固定、bytes、ubuntu 容器、預檢 | **部分**：預檢的方向是對的，但 fixture 不可攜（M6）；容器比對的兩邊幾乎相同（m7） |
| A-M3、B-F6 workflow_run 吃 PR 產物 | 改由 Batman-P 只讀 main 的 dispatch run | **安全面關掉** ✅；但這個新結構會掃錯東西、5 天後就失效（M1） |
| A-M4、B-F5 標籤、manifest、讀者測試 | `docker tag`、格式寫明、runner 上 load、awk | **部分**：讀者用錯了版本（M5） |
| B-F1 R18 讓 C 解析器碰到簽章電腦 | 版本檢查、列表、只抽一般檔、O5 | **部分**：「只抽一般檔」被萬用字元破壞（M3） |
| B-F2 默默漏列 | §3.3 第 4 條（每個檔都要有歸屬）、Go 獨立列一次 | **關掉** ✅（E7 實測只有兩個戳記檔不屬於任何套件） |
| B-F4 OTS 來源證明的結構 | build／attest 拆開，只有 main dispatch 才證明 | **關掉** ✅；m3 是補強 |

## 7. 負對照要求（本輪新增）

- T-CVE4：產物過期後仍能掃到已簽的 SBOM。負對照：v2 的寫法第 6 天掃不到。
- T-SEC2(f)：glob 檔名加符號連結 → rc 1，暫存資料夾外面的 mode 不變。負對照：沒有 `-no-wildcards`。
- T-O2d：驗證之後換掉 tar → 不會燒進去。負對照：v2 的流程會燒進去。
- bench T2（M5）：CI 那一組燒卡，在節點上確認 `loaded+archived` ×3。負對照：一個用其他方式產生、標籤不對的 tar → `docker image inspect` 失敗。
- RS-SELF3：期望檔是 commit 進去的位元組；在 `mksquashfs` 版本不同的機器上預檢仍然通過。負對照：v2 那種現場產生 fixture 的寫法會失敗。
- T-OTS1b：只改 `ref`、不改 `digest` → 紅。

## 8. 判定

**APPROVE-WITH-CHANGES**：有 7 個 design MAJOR（M1–M7），要出 v3，整份再審。MINOR 中，m4、m5、m6 是實作細節，可以放進實作 PR 的檢查清單，各附上上面列的測試；m1、m2、m3、m7 屬於 design，要在 v3 裡寫進去。
