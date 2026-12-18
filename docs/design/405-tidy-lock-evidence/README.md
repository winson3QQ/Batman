# #405 boot-tidy rc 14 — raw records (2026-12-18)

Raw records behind `../405-tidy-lock-design-v5.md`. Bench node 45d7, build 27 (`2.0.2-wsl.27+93c9767.fwdbfc0dc.bench`), unless noted.

| File | What it is |
|---|---|
| `w14.sh`, `bt14watch.init`, `watch.sh` | boot recorder: an init script (S10, nice 19) lists who holds `batman-slot.flock` every 0.1 s for 60 s after boot; removed from the node afterwards |
| `tr0.txt`, `tr0b.txt` | 5 recorded boots: holder 1 (`bootinfo A`) ~23.8-25.7 s, holder 2 (`bootinfo B`) 2.2-4.8 s, boot-tidy gives up at 27-28 s (rc 14 in 5 of 5) |
| `tr1-neg-1.txt` | T-R1 negative control: the try-other marker survives the boot with rc 14; a manual boot-tidy clears it |
| `procd-stop.sh`, `procd-stop.txt` | procd stop does not signal a service's children (throwaway service) |
| `sim.sh`, `sim1.txt` | helper restart on a running node, then boot-tidy (the loop is tight because busybox `sleep 0.2` is invalid) |
| `ns-ro.sh`, `ns-ro.txt` | WSL 6.6.114: with a private-namespace rw copy of a vfat mount alive, a ro mount fails (rc 32) and a rw mount succeeds |
| `v5-as-reviewed.md` | design v5 as sent to review round 5 |
| `ns-rmdir.sh`, `ns-rmdir.txt` | WSL 6.6.114: removing the mount point in the init namespace detaches the copy in a private namespace (then a ro mount works); keeping the directory keeps the copy (ro rc 32). batman-slot removes its own mount point (`tboot_close`) |
