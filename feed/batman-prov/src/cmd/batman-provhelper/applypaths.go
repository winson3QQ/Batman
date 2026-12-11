package main

// Paths of the runtime apply (#255). The two under the tmpfs are root's own: uci's save directory is made root 0700
// by base-files at boot and checked again before every use (uciSaveDirClean); netifd writes the generated radio
// configs into its root-owned run directory, and they are only hashed here (regular files, never through a symlink).
const (
	uciSaveDir    = "/tmp/.uci"
	genConfDir    = "/var/run"
	wirelessFile  = "/etc/config/wireless"
	firstloadInit = "/etc/init.d/batman-ots-firstload"
)
