// Package collector receives NetFlow v5, NetFlow v9 and IPFIX (v10) over UDP
// and turns every flow record into a Flow.
//
// UniFi gateways export IPFIX (version 10) to UDP 2055 by default. Templates
// are kept per exporter (source address) and observation domain (UniFi
// "Engine ID"), which goflow2's template system handles for us.
package collector

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"net"
	"net/netip"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/netsampler/goflow2/v2/producer"
	protoproducer "github.com/netsampler/goflow2/v2/producer/proto"
	"github.com/netsampler/goflow2/v2/utils"
)

// Flow is one flow record, normalised across NetFlow versions.
type Flow struct {
	Received     time.Time
	Start        time.Time
	End          time.Time
	Exporter     netip.Addr
	Version      uint16
	SamplingRate uint64
	SrcAddr      netip.Addr
	DstAddr      netip.Addr
	SrcPort      uint16
	DstPort      uint16
	Proto        uint8
	TCPFlags     uint8
	Bytes        uint64
	Packets      uint64
	InIf         uint32
	OutIf        uint32
	SrcMAC       uint64
	DstMAC       uint64
	VLAN         uint16
}

// ExporterStats describes one device that sent us flows.
type ExporterStats struct {
	Address   string    `json:"address"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	Packets   uint64    `json:"packets"`
	Flows     uint64    `json:"flows"`
	Errors    uint64    `json:"errors"`
	Versions  []uint16  `json:"versions"`
}

type exporterState struct {
	firstSeen time.Time
	lastSeen  atomic.Int64
	packets   atomic.Uint64
	flows     atomic.Uint64
	errors    atomic.Uint64
	mu        sync.Mutex
	versions  map[uint16]struct{}
}

// Collector listens on a UDP socket and emits flows on a channel.
type Collector struct {
	listen  string
	workers int
	log     *slog.Logger
	out     chan<- Flow

	pipe *utils.NetFlowPipe

	mu        sync.RWMutex
	exporters map[netip.Addr]*exporterState

	dropped atomic.Uint64
}

// New creates a collector that sends decoded flows to out.
func New(listen string, workers int, out chan<- Flow, log *slog.Logger) (*Collector, error) {
	if workers < 1 {
		workers = 1
	}
	cfg, err := (&protoproducer.ProducerConfig{}).Compile()
	if err != nil {
		return nil, err
	}
	inner, err := protoproducer.CreateProtoProducer(cfg, protoproducer.CreateSamplingSystem)
	if err != nil {
		return nil, err
	}
	c := &Collector{
		listen:    listen,
		workers:   workers,
		log:       log,
		out:       out,
		exporters: make(map[netip.Addr]*exporterState),
	}
	c.pipe = utils.NewNetFlowPipe(&utils.PipeConfig{Producer: &sink{inner: inner, c: c}})
	return c, nil
}

// Dropped returns the number of flows dropped because the writer was too slow.
func (c *Collector) Dropped() uint64 { return c.dropped.Load() }

// Exporters returns a snapshot of all exporters seen since start.
func (c *Collector) Exporters() []ExporterStats {
	c.mu.RLock()
	defer c.mu.RUnlock()
	res := make([]ExporterStats, 0, len(c.exporters))
	for addr, st := range c.exporters {
		st.mu.Lock()
		vs := make([]uint16, 0, len(st.versions))
		for v := range st.versions {
			vs = append(vs, v)
		}
		st.mu.Unlock()
		sort.Slice(vs, func(i, j int) bool { return vs[i] < vs[j] })
		res = append(res, ExporterStats{
			Address:   addr.String(),
			FirstSeen: st.firstSeen,
			LastSeen:  time.Unix(0, st.lastSeen.Load()),
			Packets:   st.packets.Load(),
			Flows:     st.flows.Load(),
			Errors:    st.errors.Load(),
			Versions:  vs,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Address < res[j].Address })
	return res
}

func (c *Collector) exporter(addr netip.Addr, now time.Time) *exporterState {
	c.mu.RLock()
	st, ok := c.exporters[addr]
	c.mu.RUnlock()
	if ok {
		return st
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if st, ok = c.exporters[addr]; ok {
		return st
	}
	st = &exporterState{firstSeen: now, versions: map[uint16]struct{}{}}
	c.exporters[addr] = st
	return st
}

// Run listens until ctx is cancelled.
func (c *Collector) Run(ctx context.Context) error {
	pc, err := net.ListenPacket("udp", c.listen)
	if err != nil {
		return err
	}
	conn := pc.(*net.UDPConn)
	_ = conn.SetReadBuffer(16 << 20)
	c.log.Info("collector listening", "addr", conn.LocalAddr().String(), "workers", c.workers)

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	// One queue per worker; packets of one exporter always go to the same
	// worker so templates are seen before the data that uses them.
	queues := make([]chan *utils.Message, c.workers)
	var wg sync.WaitGroup
	for i := range queues {
		queues[i] = make(chan *utils.Message, 4096)
		wg.Add(1)
		go func(q chan *utils.Message) {
			defer wg.Done()
			for msg := range q {
				c.handle(msg)
			}
		}(queues[i])
	}
	defer func() {
		for _, q := range queues {
			close(q)
		}
		wg.Wait()
	}()

	local, _ := netip.ParseAddrPort(conn.LocalAddr().String())
	buf := make([]byte, 65535)
	for {
		n, src, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			c.log.Warn("udp read", "err", err)
			continue
		}
		payload := make([]byte, n)
		copy(payload, buf[:n])
		src = netip.AddrPortFrom(src.Addr().Unmap(), src.Port())
		msg := &utils.Message{Src: src, Dst: local, Payload: payload, Received: time.Now()}

		h := fnv.New32a()
		b, _ := src.Addr().MarshalBinary()
		_, _ = h.Write(b)
		q := queues[int(h.Sum32())%len(queues)]
		select {
		case q <- msg:
		default:
			c.dropped.Add(1)
		}
	}
}

func (c *Collector) handle(msg *utils.Message) {
	st := c.exporter(msg.Src.Addr(), msg.Received)
	st.packets.Add(1)
	st.lastSeen.Store(msg.Received.UnixNano())
	if len(msg.Payload) >= 2 {
		v := uint16(msg.Payload[0])<<8 | uint16(msg.Payload[1])
		st.mu.Lock()
		st.versions[v] = struct{}{}
		st.mu.Unlock()
	}
	if err := c.pipe.DecodeFlow(msg); err != nil {
		st.errors.Add(1)
		c.log.Debug("decode", "exporter", msg.Src.String(), "err", err)
	}
}

// HandlePacket decodes one datagram synchronously. It is used by tests.
func (c *Collector) HandlePacket(src netip.AddrPort, payload []byte) {
	c.handle(&utils.Message{Src: src, Payload: payload, Received: time.Now()})
}

// sink wraps goflow2's proto producer and converts its messages to Flow.
type sink struct {
	inner producer.ProducerInterface
	c     *Collector
}

func (s *sink) Produce(msg interface{}, args *producer.ProduceArgs) ([]producer.ProducerMessage, error) {
	set, err := s.inner.Produce(msg, args)
	version := versionOf(msg)
	st := s.c.exporter(args.Src.Addr(), args.TimeReceived)
	for _, m := range set {
		pm, ok := m.(*protoproducer.ProtoProducerMessage)
		if !ok {
			continue
		}
		f := toFlow(pm, args.Src.Addr(), version)
		st.flows.Add(1)
		select {
		case s.c.out <- f:
		default:
			s.c.dropped.Add(1)
		}
	}
	return set, err
}

func (s *sink) Commit(set []producer.ProducerMessage) { s.inner.Commit(set) }
func (s *sink) Close()                                { s.inner.Close() }

func addr(b []byte) netip.Addr {
	a, ok := netip.AddrFromSlice(b)
	if !ok {
		return netip.Addr{}
	}
	return a.Unmap()
}

func nsTime(ns uint64, fallback time.Time) time.Time {
	if ns == 0 {
		return fallback
	}
	return time.Unix(0, int64(ns)).UTC()
}

func toFlow(pm *protoproducer.ProtoProducerMessage, exporter netip.Addr, version uint16) Flow {
	fm := &pm.FlowMessage
	recv := nsTime(fm.TimeReceivedNs, time.Now().UTC())
	sr := fm.SamplingRate
	if sr == 0 {
		sr = 1
	}
	vlan := fm.VlanId
	if vlan == 0 {
		vlan = fm.SrcVlan
	}
	return Flow{
		Received:     recv,
		Start:        nsTime(fm.TimeFlowStartNs, recv),
		End:          nsTime(fm.TimeFlowEndNs, recv),
		Exporter:     exporter,
		Version:      version,
		SamplingRate: sr,
		SrcAddr:      addr(fm.SrcAddr),
		DstAddr:      addr(fm.DstAddr),
		SrcPort:      uint16(fm.SrcPort),
		DstPort:      uint16(fm.DstPort),
		Proto:        uint8(fm.Proto),
		TCPFlags:     uint8(fm.TcpFlags),
		Bytes:        fm.Bytes,
		Packets:      fm.Packets,
		InIf:         fm.InIf,
		OutIf:        fm.OutIf,
		SrcMAC:       fm.SrcMac,
		DstMAC:       fm.DstMac,
		VLAN:         uint16(vlan),
	}
}
