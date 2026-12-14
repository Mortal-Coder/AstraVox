package main

import (
	"github.com/pion/rtp"
	"testing"
)

func TestRejoin(t *testing.T) {
	var tl timeline
	a, b := new(byte), new(byte)
	for _, x := range []struct {
		src      *byte
		in, out  uint16
		ts, want uint32
	}{
		{a, 65532, 65532, 0, 0},
		{a, 65534, 65534, 1920, 1920},
		{b, 42112, 65535, 789100, 2880},
		{b, 42113, 0, 790060, 3840},
		{a, 11, 1, 960, 4800},
	} {
		p := &rtp.Packet{Header: rtp.Header{SequenceNumber: x.in, Timestamp: x.ts}}
		tl.translate(x.src, p)
		if p.SequenceNumber != x.out || p.Timestamp != x.want {
			t.Fatalf("got %d/%d, expected %d/%d", p.SequenceNumber, p.Timestamp, x.out, x.want)
		}
	}
}
