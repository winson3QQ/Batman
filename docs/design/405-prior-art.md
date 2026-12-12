# #405 簽章開機：既有做法調查（prior art）

2026-12-12。來源都是一手文件或原始碼，每一條附網址。調查由子代理以 curl 讀原始檔完成（raspberrypi.com 的 HTML 回 403，讀的是它的文件 repo `raspberrypi/documentation`）。標 ⚠️ 的是沒能從一手來源確認的。調查中沒有遇到專利文件；沒有做專利檢索，是否可自由實施由擁有者（與法務）判斷。

縮寫：RPi-doc = `https://github.com/raspberrypi/documentation/blob/master/documentation/asciidoc`；usbboot = `https://github.com/raspberrypi/usbboot/blob/master`；rpi-eeprom = `https://github.com/raspberrypi/rpi-eeprom/blob/master`；image-gen = `https://github.com/raspberrypi/rpi-image-gen/blob/master`；WP-sec = `https://pip.raspberrypi.com/documents/RP-004651-WP`（Raspberry Pi 4 Boot Security v1.4）；WP-howto = `https://pip.raspberrypi.com/documents/RP-003466-WP`（How To Use Raspberry Pi Secure Boot v1.9）。

## A. Raspberry Pi 4 / CM4

### A.1 簽什麼
- `boot.img`：一個含 FAT 檔案系統的原始映像，開機程式把它當 ramdisk 掛載；建議無 MBR 的純 FAT32；Pi 4 以後上限 180 MB。內含 config.txt、device tree 與 overlays、start.elf / fixup.dat、kernel（、initramfs）。〔RPi-doc `/computers/config_txt/boot.adoc` 的 `boot_ramdisk`；usbboot `/docs/secure-boot.md`〕
- 演算法：SHA-256 + RSA-2048，PKCS#1 v1.5；金鑰必須 2048 bit。〔usbboot `/docs/secure-boot.md`〕
- `boot.sig` 的內容（讀 `rpi-eeprom-digest` 的 `writeSig()`）：第一行映像的 sha256；`ts: <epoch>`（有 `SOURCE_DATE_EPOCH` 就用它）；`target-soc:`（給 `-c` 才有）；`rsa2048: <hex>`（`openssl dgst -sign KEY -sha256` 對整個映像）。`-H <wrapper>` 可把簽章交給 HSM，私鑰不必是檔案。〔rpi-eeprom `/rpi-eeprom-digest`〕
- 驗證約 9 MB 的 boot.img 約多 3.5 秒（主要是 SHA256）。〔WP-sec〕
- 2026-10-30 之前的開機程式雜湊超過約 154 MiB 的簽章映像時會被 watchdog 重置。〔rpi-eeprom `/firmware-2711/release-notes.md`〕

### A.2 沒有啟用 secure boot 時
- config.txt 寫 `boot_ramdisk=1` → 開機程式載入 `boot.img`，之後的檔案（如 start4.elf）從 ramdisk 讀。未簽的 boot.img 也可用。預設 0。〔RPi-doc `/computers/config_txt/boot.adoc`〕
- **此時不驗 RSA 簽章**：`rpi-eeprom-digest` 的說明（只在 signed boot 模式才驗）；image-gen `signed_ota` 範例："Until then, the image boots but the signature is not checked."〔rpi-eeprom `/rpi-eeprom-digest`；image-gen `/examples/signed_ota/README.md`〕
- 官方工具產生的槽佈局：槽的 FAT 分割區放 `boot.img`、一個只有一行 `boot_ramdisk=1` 的 `config.txt`，有設簽章指令才再放 `boot.sig`。〔image-gen `/bin/bootimg`；`/image/gpt/ab_userdata/genimage.cfg.in.ext4`〕
- 需要的開機程式（EEPROM）版本〔rpi-eeprom `/firmware-2711/release-notes.md`〕：2022-01-25 起支援 ramdisk / boot.img；2022-12-01（pieeprom-2022-11-25）起有 `[tryboot]` 條件、`tryboot_a_b`、secure-boot 模式的 autoboot.txt；2024-04-15 修 secure-boot 初始化時 tryboot 旗標遺失；2026-02-23 修找不到 boot.img 時不做 partition walk；**2026-11-17（11-23 成為預設）：boot.img 掛載後失敗時繼續 partition walk，退到另一個槽；忽略 autoboot.txt 裡的 gpio 指令**。
- start.elf 也要夠新：開機程式會先檢查它支不支援 ramdisk。〔WP-sec〕

### A.3 `SIGNED_BOOT=1` 與 OTP
- `SIGNED_BOOT=1` 是 **EEPROM 設定**：開機程式只從 boot.img 載入並用 boot.sig 驗證。OTP 已啟用 secure boot 時它隱含為 1 且關不掉。〔usbboot `/secure-boot-recovery/README.md`〕
- **不動 OTP 就能演練驗證，而且可還原**：公鑰放在 EEPROM；弱點是 EEPROM 可以被換掉，只適合實體受控的環境。〔WP-sec〕還原：OTP 沒燒時，用 Raspberry Pi Imager 做的開機程式復原卡刷回未簽章的開機程式。〔WP-howto「Turning off signed booting」〕
- 陷阱：從系統內套用 `SIGNED_BOOT=1` 後若開不了機，卡上殘留的 `pieeprom.upd` 會一再把設定寫回，要手動刪。〔WP-howto〕
- 官方目前把 `SIGNED_BOOT=1` 定位成除錯用；`secure-boot-recovery/boot.conf` 裡沒有這一行，官方 bootloader 設定參考文件也沒有它的條目。〔usbboot commit `93f3b8f49eb680f9825d36c27d279c75d5b1c5fa`；usbboot `/secure-boot-recovery/boot.conf`〕
- **不可逆的**（都只能經 RPIBOOT 由 recovery.bin 寫 OTP）：`program_pubkey=1`（公鑰的 SHA-256 寫進 OTP；之後拒絕別的金鑰或未簽的 EEPROM 映像）、`revoke_devkey=1`（Pi 4；recovery.bin 2025-05-16 起只要 `program_pubkey=1` 就自動設定，所以「只燒金鑰不撤銷」的路在新版不存在）、`program_rpiboot_gpio=N`（只有 Pi 4B / Pi 400）、`program_jtag_lock=1`、`program_arb=1`。〔RPi-doc `/computers/config_txt/boot.adoc`；usbboot `/secure-boot-recovery/config.txt`、`/secure-boot-recovery/README.md`〕

### A.4 金鑰
- OTP 只有一組客戶公鑰雜湊（row 47–54）；啟用後不能停用，也不能改燒另一把。沒有多把、輪替或撤銷客戶金鑰的機制。〔usbboot `/docs/secure-boot.md`；RPi-doc `/computers/raspberry-pi/otp-bits.adoc`；WP-sec〕
- 私鑰遺失 → 那批裝置不能再更新；被偷 → 別人可以簽自己的映像。〔WP-howto〕
- **這回答了 `security-architecture.md` §11 的 V4：燒了就不能換。**

### A.5 與 A/B、tryboot
- `autoboot.txt` 放在第一個開機分割區，指定 `boot_partition`，支援 `[all]`、`[tryboot]`。**它不在簽章範圍內**：在 boot.img 驗證之前就被讀，官方說是 "deliberately not signed"。含意：改得到它的人可以選槽，也就是退回另一個簽章仍有效的槽。〔RPi-doc `/computers/config_txt/autoboot.adoc`；rpi-eeprom release notes 2026-11-17〕
- `tryboot_a_b=1`：tryboot 時照常載入 `config.txt` 與 `boot.img`，切換發生在分割區層級。沒有它時，secure-boot 下 tryboot 會改載 `tryboot.img`。〔同上；RPi-doc `/computers/raspberry-pi/bootflow-eeprom.adoc`〕
- 開機程式不解析 cmdline.txt。兩個槽可以內容完全相同，在 config.txt 裡用 `[boot_partition=N]` 條件選不同的 cmdline 檔 → **A/B 兩個 boot.img 逐位元組相同，只簽一次**。〔RPi-doc `/computers/config_txt/autoboot.adoc`〕
- **官方有 A/B + 簽章 boot.img 的範例**：image-gen `examples/signed_ota`。GPT：一個放 autoboot.txt 的 FAT 分割區、`boot_a` / `boot_b`（各含 boot.img + config.txt + boot.sig）、`system_a` / `system_b`、`persistent`。簽章指令是可抽換的介面（參數：映像、大小、輸出路徑），量產建議用 HSM、在專用主機簽。相同的 `SOURCE_DATE_EPOCH` 下 boot.img 可重現。〔image-gen `/examples/signed_ota/README.md`、`/bin/bootimg`〕
- Pi 4B rev 1.0 / 1.1 把 tryboot 狀態存在 EEPROM，所以 EEPROM 不能寫保護。〔RPi-doc `/computers/raspberry-pi/bootflow-eeprom.adoc`〕
- `PARTITION_WALK`（EEPROM 設定，預設 1）：指定的分割區開不了就找下一個；walk 期間不處理 autoboot.txt。〔RPi-doc `/computers/raspberry-pi/eeprom-bootloader.adoc`〕

### A.6 Pi 4B 與 CM4
- signed boot 只在 BCM2711 **B1 / C0** 步進可用；B0 的 ROM 沒有 RSA 公鑰。CM4、Pi 400 都是 C0 以上，舊的 Pi 4B 可能是 B0。查法：`busybox devmem 0xfc404000`（`0x27110010` = B0、`…11` = B1、`…20` = C0）。〔WP-sec〕
- 官方 provisioner 的支援名單不含 Pi 4B（只列 CM4、CM4S、CM5、Pi 5 系列）；低階工具有 4B 的路。和「CM4 才強制」的規劃一致。〔RPi-doc `/security/secure-boot-provisioner/secure-boot-provisioner.adoc`；usbboot `/secure-boot-example/README.md`〕

### A.7 防降版
- **boot.img 沒有防降版**：白皮書直接回答可以退回較早的已簽章軟體。〔WP-sec〕
- 開機程式層有 `revoke_devkey` 與新的 `program_arb`（只增不減，最多撤銷八個版本；release notes 標 preliminary）。〔usbboot `/secure-boot-recovery/README.md`〕
- → 系統層的防降版要自己在已驗證的系統裡做。我們已有：rom 裡的版本下限（#255 SL-7）。

## B. 其他系統怎麼做同一件事
- **U-Boot FIT verified boot**：要簽的是 configuration（把 kernel / FDT / ramdisk 的雜湊綁在一起），只簽個別 image 擋不住混搭與舊件替換。信任根是 control FDT 裡的公鑰。防降版不是內建。〔`https://github.com/u-boot/u-boot/blob/master/doc/usage/fit/signature.rst`〕
- **Android Verified Boot 2.0**：簽 vbmeta（含各分割區的雜湊與 dm-verity 根雜湊）。每個 vbmeta 帶 rollback index，裝置存已見過的最大值；**只有被標為成功的槽才能推進它，試開機的新槽不會**。建置預設用公開的 test key，量產要換成自己的。〔`https://android.googlesource.com/platform/external/avb/+/master/README.md`〕
- **UEFI Secure Boot + shim**：PK → KEK → db / dbx。撤銷原本靠 dbx 放雜湊，後來改用 SBAT 的世代號。〔`https://github.com/rhboot/shim/blob/main/SBAT.md`〕
- **ChromeOS verified boot**：唯讀韌體裡的根鑰匙（不能換）簽可輪替的簽章鑰匙；TPM 裡存版本號防降版；開發者模式切換時清資料並顯示警告。〔`https://www.chromium.org/chromium-os/chromiumos-design-docs/verified-boot/`〕
- 對照：Pi 的方案是單一金鑰、不能輪替、系統層無防降版、選槽的檔不簽。AVB 的「成功的槽才推進版本」與 ChromeOS 的「根簽可輪替的鑰匙」是它沒有的兩塊；我們的更新簽章（R → K、版本下限）正好補在這兩處。

## C. 把簽章延伸到根檔案系統
- kernel 的 `dm-mod.create=`（DM_INIT）可以不靠 initramfs 在開機早期建立 dm-verity 裝置。把帶根雜湊的 cmdline 放進簽過的 boot.img，根雜湊就被簽章涵蓋。〔`https://github.com/torvalds/linux/blob/master/Documentation/admin-guide/device-mapper/dm-init.rst`、`.../verity.rst`〕
- OpenWrt 上游：⚠️ 在 main 的四個檔（`include/image.mk`、`config/Config-images.in`、`config/Config-kernel.in`、`package/kernel/linux/modules/block.mk`）找不到 verity；不是對整棵樹的窮舉。進行中的 PR #22177 走 U-Boot FIT，不適用 Pi 的開機路徑。〔`https://github.com/openwrt/openwrt/pull/22177`〕
- Android 把 hashtree descriptor 放在簽過的 vbmeta；systemd 用 `roothash=`（要 initramfs，用不上，只作結構參考）。

## D. 建置管線：公開的開發金鑰與離線的量產簽章
- **Android `sign_target_files_apks`**：建置用公開的 test-keys；發行是另一個步驟，只吃建置產物、換鑰匙重簽。**建置與發行簽章是兩步，簽章步驟只吃建置產物。**〔`https://source.android.com/docs/core/ota/sign_builds`〕
- **Raspberry Pi 自己**：簽章是可抽換的指令，量產用 HSM、在專用主機簽、限制並記錄誰能呼叫。〔image-gen `/examples/signed_ota/README.md`〕
- **TUF**：root 離線；線上鑰匙被攻破的影響設計成很小。〔`https://github.com/theupdateframework/specification/blob/master/tuf-spec.md`〕
- **SLSA**：Build L2 = 由代管的建置平台產生並簽署來源證明。和開機簽章互補：簽章站可以先驗來源證明再簽。〔`https://slsa.dev/spec/v1.0/levels`〕
- **cosign**：只產生 ECDSA-P256，**不能**用來產生開機程式要的 RSA-2048 `boot.sig`；只適合簽 CI 產物本身。〔`https://github.com/sigstore/cosign/blob/main/README.md`〕
- OpenWrt 的 usign build key 只給 sysupgrade / 套件管理員在 userspace 驗，不是開機鏈的一部分。〔`https://github.com/openwrt/openwrt/blob/main/package/base-files/Makefile`〕

## 沒能從一手來源確認的（要在真機上查）
1. 非 signed 模式下 `boot.sig` 的 sha256 那一行會不會被檢查（只確認 RSA 不驗）。
2. `SIGNED_BOOT=1`（OTP 沒燒）時 autoboot.txt / tryboot / `tryboot_a_b` 的行為是否和 OTP 強制時相同（文件都統稱 secure-boot）。
3. `SIGNED_BOOT=1` 時槽外層的 config.txt 還會不會被讀。
4. `boot.sig` 的 `ts:` 是否被用於任何比較。
5. image-gen 的 signed_ota 範例有沒有在 Pi 4B / CM4 上驗過（repo 只看到 Pi 5 / CM5 的裝置文件）。
6. 手上 Pi 4B 的步進、板子版次、目前的 EEPROM 版本。
7. `program_arb` 在 CM4 上的成熟度。
