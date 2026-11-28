package collector

import (
	"bytes"
	"encoding/binary"
	"io"
	"log/slog"
	"net/netip"
	"testing"
	"time"
)

type field struct{ id, length uint16 }

// ipfixPacket builds an IPFIX message with one template set and one data
// set, shaped like what a UniFi gateway sends.
func ipfixPacket(t *testing.T, obsDomain uint32, withTemplate bool) []byte {
	t.Helper()
	fields := []field{
		{8, 4},   // sourceIPv4Address
		{12, 4},  // destinationIPv4Address
		{7, 2},   // sourceTransportPort
		{11, 2},  // destinationTransportPort
		{4, 1},   // protocolIdentifier
		{1, 8},   // octetDeltaCount
		{2, 8},   // packetDeltaCount
		{152, 8}, // flowStartMilliseconds
		{153, 8}, // flowEndMilliseconds
	}
	var sets bytes.Buffer
	if withTemplate {
		var tpl bytes.Buffer
		binary.Write(&tpl, binary.BigEndian, uint16(256))
		binary.Write(&tpl, binary.BigEndian, uint16(len(fields)))
		for _, f := range fields {
			binary.Write(&tpl, binary.BigEndian, f.id)
			binary.Write(&tpl, binary.BigEndian, f.length)
		}
		binary.Write(&sets, binary.BigEndian, uint16(2))
		binary.Write(&sets, binary.BigEndian, uint16(4+tpl.Len()))
		sets.Write(tpl.Bytes())
	}
	start := uint64(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC).UnixMilli())
	var data bytes.Buffer
	data.Write([]byte{10, 10, 20, 15})
	data.Write([]byte{198, 51, 100, 80})
	binary.Write(&data, binary.BigEndian, uint16(51234))
	binary.Write(&data, binary.BigEndian, uint16(443))
	data.WriteByte(6)
	binary.Write(&data, binary.BigEndian, uint64(123456))
	binary.Write(&data, binary.BigEndian, uint64(321))
	binary.Write(&data, binary.BigEndian, start)
	binary.Write(&data, binary.BigEndian, start+4000)
	binary.Write(&sets, binary.BigEndian, uint16(256))
	binary.Write(&sets, binary.BigEndian, uint16(4+data.Len()))
	sets.Write(data.Bytes())

	var msg bytes.Buffer
	binary.Write(&msg, binary.BigEndian, uint16(10))
	binary.Write(&msg, binary.BigEndian, uint16(16+sets.Len()))
	binary.Write(&msg, binary.BigEndian, uint32(start/1000))
	binary.Write(&msg, binary.BigEndian, uint32(1))
	binary.Write(&msg, binary.BigEndian, obsDomain)
	msg.Write(sets.Bytes())
	return msg.Bytes()
}

func newTestCollector(t *testing.T) (*Collector, chan Flow) {
	t.Helper()
	out := make(chan Flow, 16)
	c, err := New("127.0.0.1:0", 1, out, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return c, out
}

func TestIPFIXTemplateAndData(t *testing.T) {
	c, out := newTestCollector(t)
	src := netip.MustParseAddrPort("10.10.0.1:41000")
	c.HandlePacket(src, ipfixPacket(t, 1, true))

	select {
	case f := <-out:
		if f.Version != 10 {
			t.Errorf("version = %d, want 10", f.Version)
		}
		if f.SrcAddr.String() != "10.10.20.15" || f.DstAddr.String() != "198.51.100.80" {
			t.Errorf("addrs = %s -> %s", f.SrcAddr, f.DstAddr)
		}
		if f.SrcPort != 51234 || f.DstPort != 443 || f.Proto != 6 {
			t.Errorf("ports/proto = %d %d %d", f.SrcPort, f.DstPort, f.Proto)
		}
		if f.Bytes != 123456 || f.Packets != 321 {
			t.Errorf("bytes/packets = %d %d", f.Bytes, f.Packets)
		}
		if f.Exporter.String() != "10.10.0.1" {
			t.Errorf("exporter = %s", f.Exporter)
		}
		if got := f.End.Sub(f.Start); got != 4*time.Second {
			t.Errorf("duration = %s, want 4s", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no flow decoded")
	}

	ex := c.Exporters()
	if len(ex) != 1 || ex[0].Packets != 1 || ex[0].Flows != 1 || ex[0].Versions[0] != 10 {
		t.Fatalf("exporter stats = %+v", ex)
	}
}

func TestIPFIXDataBeforeTemplateIsCountedAsError(t *testing.T) {
	c, out := newTestCollector(t)
	src := netip.MustParseAddrPort("10.10.0.2:41000")
	c.HandlePacket(src, ipfixPacket(t, 7, false))
	select {
	case f := <-out:
		t.Fatalf("unexpected flow %+v", f)
	default:
	}
	if ex := c.Exporters(); ex[0].Errors != 1 {
		t.Fatalf("errors = %d, want 1", ex[0].Errors)
	}
	// Once the template arrives, data decodes.
	c.HandlePacket(src, ipfixPacket(t, 7, true))
	select {
	case <-out:
	case <-time.After(time.Second):
		t.Fatal("no flow after template")
	}
}

func TestTemplatesArePerExporter(t *testing.T) {
	c, out := newTestCollector(t)
	c.HandlePacket(netip.MustParseAddrPort("10.10.0.1:41000"), ipfixPacket(t, 1, true))
	<-out
	// Same observation domain, different gateway, no template yet: must not decode.
	c.HandlePacket(netip.MustParseAddrPort("10.10.0.3:41000"), ipfixPacket(t, 1, false))
	select {
	case f := <-out:
		t.Fatalf("template leaked between exporters: %+v", f)
	default:
	}
}

func TestNetFlowV5(t *testing.T) {
	c, out := newTestCollector(t)
	var b bytes.Buffer
	now := time.Now()
	binary.Write(&b, binary.BigEndian, uint16(5))
	binary.Write(&b, binary.BigEndian, uint16(1))      // count
	binary.Write(&b, binary.BigEndian, uint32(100000)) // sysuptime ms
	binary.Write(&b, binary.BigEndian, uint32(now.Unix()))
	binary.Write(&b, binary.BigEndian, uint32(0))
	binary.Write(&b, binary.BigEndian, uint32(1))     // flow sequence
	b.Write([]byte{0, 0})                             // engine type/id
	binary.Write(&b, binary.BigEndian, uint16(0))     // sampling
	b.Write([]byte{192, 168, 1, 10})                  // src
	b.Write([]byte{8, 8, 8, 8})                       // dst
	b.Write([]byte{0, 0, 0, 0})                       // nexthop
	binary.Write(&b, binary.BigEndian, uint16(1))     // input
	binary.Write(&b, binary.BigEndian, uint16(2))     // output
	binary.Write(&b, binary.BigEndian, uint32(4))     // packets
	binary.Write(&b, binary.BigEndian, uint32(300))   // bytes
	binary.Write(&b, binary.BigEndian, uint32(90000)) // first
	binary.Write(&b, binary.BigEndian, uint32(95000)) // last
	binary.Write(&b, binary.BigEndian, uint16(53000)) // src port
	binary.Write(&b, binary.BigEndian, uint16(53))    // dst port
	b.Write([]byte{0, 0, 17, 0})                      // pad, tcp flags, proto, tos
	binary.Write(&b, binary.BigEndian, uint16(0))     // src as
	binary.Write(&b, binary.BigEndian, uint16(0))     // dst as
	b.Write([]byte{24, 0, 0, 0})                      // masks + pad
	c.HandlePacket(netip.MustParseAddrPort("10.10.0.9:5000"), b.Bytes())
	select {
	case f := <-out:
		if f.Version != 5 || f.DstAddr.String() != "8.8.8.8" || f.DstPort != 53 || f.Proto != 17 || f.Bytes != 300 {
			t.Fatalf("v5 flow = %+v", f)
		}
	case <-time.After(time.Second):
		t.Fatal("no v5 flow")
	}
}
