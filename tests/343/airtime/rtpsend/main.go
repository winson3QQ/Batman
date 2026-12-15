// rtpsend — #343 airtime measurement (design v3 §12): a synthetic talker that sends the same traffic shape as
// openmanetd comms (RTP PT 111, one packet per 20 ms, Opus-sized payload) to 239.192.41.1:<port> out of one
// interface, so airtime can be measured without a VLM or a person pressing PTT. Stdlib only.
//
//	rtpsend -if br-ahwlan -port 38801 -secs 50 -size 80 -ssrc 0x343a0001
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"net"
	"os"
	"time"
)

func main() {
	ifName := flag.String("if", "br-ahwlan", "interface to send from")
	port := flag.Int("port", 38801, "talkgroup RTP port (38801, 38803, ...)")
	secs := flag.Int("secs", 50, "how long to talk, seconds (1..300)")
	size := flag.Int("size", 80, "Opus payload bytes (1..400)")
	ssrc := flag.Uint("ssrc", 0x343a0001, "RTP SSRC")
	opk := flag.String("opk", "", "optional file of real Opus frames ([u16 BE len][bytes]...), sent in a loop instead of filler")
	flag.Parse()
	if *secs < 1 || *secs > 300 || *size < 1 || *size > 400 || *port < 38801 || *port > 38864 {
		fmt.Fprintln(os.Stderr, "rtpsend: argument out of range")
		os.Exit(2)
	}
	ifi, err := net.InterfaceByName(*ifName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rtpsend:", err)
		os.Exit(2)
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		fmt.Fprintln(os.Stderr, "rtpsend:", err)
		os.Exit(2)
	}
	var src net.IP
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			src = n.IP
			break
		}
	}
	if src == nil {
		fmt.Fprintln(os.Stderr, "rtpsend: no IPv4 on", *ifName)
		os.Exit(2)
	}
	conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: src}, &net.UDPAddr{IP: net.IPv4(239, 192, 41, 1), Port: *port})
	if err != nil {
		fmt.Fprintln(os.Stderr, "rtpsend:", err)
		os.Exit(2)
	}
	defer conn.Close()
	pkt := make([]byte, 12+*size)
	pkt[0], pkt[1] = 0x80, 111
	binary.BigEndian.PutUint32(pkt[8:12], uint32(*ssrc))
	for i := range pkt[12:] {
		pkt[12+i] = byte(i * 7)
	}
	var frames [][]byte
	if *opk != "" {
		b, rerr := os.ReadFile(*opk)
		if rerr != nil {
			fmt.Fprintln(os.Stderr, "rtpsend:", rerr)
			os.Exit(2)
		}
		for len(b) >= 2 {
			l := int(binary.BigEndian.Uint16(b[:2]))
			if l == 0 || l > 400 || len(b) < 2+l {
				break
			}
			frames = append(frames, b[2:2+l])
			b = b[2+l:]
		}
		if len(frames) == 0 {
			fmt.Fprintln(os.Stderr, "rtpsend: no frames in", *opk)
			os.Exit(2)
		}
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	n, errs, end := 0, 0, time.Now().Add(time.Duration(*secs)*time.Second)
	for now := range tick.C {
		if now.After(end) {
			break
		}
		binary.BigEndian.PutUint16(pkt[2:4], uint16(n))
		binary.BigEndian.PutUint32(pkt[4:8], uint32(n*960))
		out := pkt
		if len(frames) > 0 {
			out = append(pkt[:12:12], frames[n%len(frames)]...)
		}
		if _, err := conn.Write(out); err != nil {
			errs++
		}
		n++
	}
	fmt.Printf("rtpsend: sent=%d errors=%d src=%s port=%d size=%d\n", n, errs, src, *port, *size)
}
