package main

import (
	"log"
	"net"
	"sync/atomic"
	"time"
)

// Count UDP traffic at the socket, including estimated IPv4 and UDP headers.
// No payload is retained. TCP signaling is outside this counter.
type counter struct {
	net.PacketConn
	sent, received atomic.Uint64
}

func (c *counter) WriteTo(p []byte, addr net.Addr) (int, error) {
	n, e := c.PacketConn.WriteTo(p, addr)
	if e == nil {
		c.sent.Add(uint64(n) + 28)
	}
	return n, e
}
func (c *counter) ReadFrom(p []byte) (int, net.Addr, error) {
	n, addr, e := c.PacketConn.ReadFrom(p)
	if e == nil {
		c.received.Add(uint64(n) + 28)
	}
	return n, addr, e
}
func (c *counter) report() {
	last := time.Now()
	for now := range time.Tick(5 * time.Second) {
		k := 0.008 / now.Sub(last).Seconds()
		last = now
		out, in := c.sent.Swap(0), c.received.Swap(0)
		if in+out > 0 {
			log.Printf("UDP IPv4 | OUT %.1f kbps | IN %.1f kbps", float64(out)*k, float64(in)*k)
		}
	}
}
