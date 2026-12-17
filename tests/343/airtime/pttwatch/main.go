// ptt-watch polls a CM108B's GPIO input report over hidraw and prints
// every change. Scratch bench tool for Batman #406; stdlib only.
//
// Usage: ptt-watch /dev/hidraw0 30
package main

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

func ioc(nr, size uintptr) uintptr {
	return (3 << 30) | (size << 16) | (uintptr('H') << 8) | nr
}

var (
	hidiocginput  = ioc(0x0A, 5)
	hidiocsoutput = ioc(0x0B, 5)
)

func ioctl(fd int, req uintptr, buf []byte) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(unsafe.Pointer(&buf[0])))
	if e != 0 {
		return e
	}
	return nil
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: ptt-watch /dev/hidrawN seconds")
		os.Exit(2)
	}
	secs, err := strconv.Atoi(os.Args[2])
	if err != nil || secs <= 0 {
		fmt.Fprintln(os.Stderr, "bad seconds")
		os.Exit(2)
	}
	fd, err := syscall.Open(os.Args[1], syscall.O_RDWR, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open:", err)
		os.Exit(1)
	}
	defer syscall.Close(fd)

	// Same priming write openvlm identify uses (internal/cm108/identity.go).
	if err := ioctl(fd, hidiocsoutput, make([]byte, 5)); err != nil {
		fmt.Fprintln(os.Stderr, "set output report:", err)
		os.Exit(1)
	}
	start := time.Now()
	deadline := start.Add(time.Duration(secs) * time.Second)
	last := -1
	changes, polls, errs := 0, 0, 0
	buf := make([]byte, 5)
	for time.Now().Before(deadline) {
		for i := range buf {
			buf[i] = 0
		}
		polls++
		if err := ioctl(fd, hidiocginput, buf); err != nil {
			errs++
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if buf[1]&0xC0 != 0 {
			fmt.Printf("%7.2fs IR0=%08b not in GPIO input mode\n", time.Since(start).Seconds(), buf[1])
		}
		v := int(buf[2])
		if v != last {
			if last != -1 {
				changes++
			}
			fmt.Printf("wall=%.3f %7.2fs IR1=%08b GPIO1=%d GPIO3=%d raw=% x\n",
				float64(time.Now().UnixNano())/1e9, time.Since(start).Seconds(), v, v&1, (v>>2)&1, buf)
			last = v
		}
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Printf("done: polls=%d changes=%d ioctl_errors=%d\n", polls, changes, errs)
}
