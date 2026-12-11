# #174 bench procedures (real device, by hand)

The rows of `docs/design/174-rtc-trace.md` that need a power cut, a second slot, a local NTP server or a boot-partition
edit. They are not in `scripts/daily-validation.sh` (it has no Shelly control and must not edit boot partitions).
The node-local rows that need none of that are suites there: `rtc-local-174` (T15/T20/T25), `ntp-switch-174` (T27),
`faketime-174`. First runs: 47ee (Pi 4 + DS3231 + 608B), build 11, 2026-12-10/11; results in #174.

Before every power cut: re-identify the plug by CPU load (the plug must follow the node's load by >= 1.5 W), and
switch it off with `toggle_after=<s>` so the plug itself powers the node back on.

| Row | What | How |
|---|---|---|
| T2 | OSF=1 is not used at boot | The DS3231's OSF cannot be written to 1 (it only clears). Set EOSC: `c=$(i2ctransfer -f -y 1 w1@0x68 0x0e r1); i2ctransfer -f -y 1 w2@0x68 0x0e $(printf 0x%02x $((c\|0x80)))`, then cut power ~20 s (the chip runs on the battery with the oscillator stopped -> OSF). Expect `status=0x88`, `hctosys: unable to read the hardware clock`, `hctosys=0`, V8 `source=floor rtc=invalid`, `faketime-restore=advanced …`. Flip control: the same boot with OSF=0 and the RTC set 12 h back uses the RTC. The driver clears EOSC at probe. Restore: NTP / App step, then `hwclock -w` clears OSF. |
| T31 | RTC invalid + phone marker | As T2 with `state/time-phone-set` present: NTP stays off, ntpd does not start, the clock stays at the floor until the App logs in (auto-send, RTC written, OSF cleared). Flip: no marker -> NTP on. |
| T24 | DS3231 holding SDA after a cut mid-transfer (§12) | `HOST=<ip> PLUG=<shelly> t24-cut.sh 10` — a tight `i2ctransfer` loop on the node, a cut 2–8 s later, then RTC + 608B checked each boot. |
| T29 | fake NTP +2 days | A local SNTP server with an offset (any; the bench used a small Go one), add it to `system.ntp.server`, wait for the step, `batman-faketime save --strict`, stop the server, reboot: a valid RTC wins (`faketime-restore=unchanged`). |
| T14 | roll back to an image without #174 | `sysupgrade -n` the old payload to the other slot with `state/autocommit-hold-commit` = the old version and `state/autocommit.timeout` = 900: the trial is never committed and reverts by itself. |
| T33 variant | rtc0 present before batclock | Add `dtoverlay=i2c-rtc,ds3231` to the RUNNING slot's boot partition `config.txt` (Pi 4: bootB = p3), RTC valid -> `other-rtc`; RTC before BUILD -> `other-stale`. Put the file back (check `batman-slot bootinfo` `bootcfg=`). |
| T30 | the kernel never writes NTP time to the RTC | Needs a kernel with `CONFIG_RTC_SYSTOHC=y` as the negative control (a wbox build), and the kernel's NTP state forced to synced (busybox ntpd never sets maxerror). |

Never run `batman-provhelper` without arguments on a node: it starts a second helper server, which takes
`helper.sock` (and the socket is gone once it is killed) — provd then answers every claim "busy". Reboot to recover.
