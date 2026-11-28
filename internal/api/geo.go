package api

import (
	"net/netip"
	"sort"
	"strconv"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/geo"
)

// AddrInfo is what the UI shows next to an address.
type AddrInfo struct {
	geo.Info
	// Host is the UniFi client or device name, or else the reverse-DNS name.
	Host string `json:"host,omitempty"`
	// MAC is the device's MAC address, when UniFi knows it.
	MAC string `json:"mac,omitempty"`
	// Domain is the name a device on your network looked this address up
	// as (DNS log); for internet addresses it is shown instead of the
	// reverse-DNS name, which is often a generic cloud host name.
	Domain string `json:"domain,omitempty"`
}

// GeoMap maps an address (as shown in the UI) to its country, ASN and name.
type GeoMap map[string]AddrInfo

// nameWait is how long a page load waits for new reverse-DNS answers;
// slower ones show up on the next refresh.
const nameWait = 700 * time.Millisecond

func (s *Server) geoFor(addrs ...string) GeoMap {
	m := GeoMap{}
	var ips []netip.Addr
	for _, a := range addrs {
		if _, ok := m[a]; ok {
			continue
		}
		ip, err := netip.ParseAddr(a)
		if err != nil {
			continue
		}
		m[a] = AddrInfo{Info: s.geo.Lookup(ip)}
		ips = append(ips, ip.Unmap())
	}
	for ip, name := range s.names.Names(ips, nameWait) {
		k := ip.String()
		v := m[k]
		v.Host = name
		m[k] = v
	}
	for _, ip := range ips {
		if n, ok := s.dns.Name(ip); ok {
			k := ip.String()
			v := m[k]
			if !v.Private {
				v.Domain = n
			}
			m[k] = v
		}
	}
	// UniFi names are what you called the device, so they win.
	for _, ip := range ips {
		if n, ok := s.unifi.ByIP(ip); ok {
			k := ip.String()
			v := m[k]
			v.Host, v.MAC = n.Name, n.MAC
			m[k] = v
		}
	}
	for k, v := range m {
		if v == (AddrInfo{}) {
			delete(m, k)
		}
	}
	return m
}

// Share is the traffic of one country or network owner.
type Share struct {
	Key   string `json:"key"` // country code, or ASN as text
	Name  string `json:"name,omitempty"`
	Bytes uint64 `json:"bytes"`
	Flows uint64 `json:"flows"`
	Hosts int    `json:"hosts"`
	// Split by who started the connection: your network (out) or the
	// internet address (in).
	OutBytes uint64 `json:"out_bytes"`
	InBytes  uint64 `json:"in_bytes"`
	OutHosts int    `json:"out_hosts"`
	InHosts  int    `json:"in_hosts"`
}

// HostVol is one busy address inside a country, for the world map.
type HostVol struct {
	Addr  string `json:"addr"`
	Host  string `json:"host,omitempty"`
	Org   string `json:"org,omitempty"`
	Bytes uint64 `json:"bytes"`
	Out   uint64 `json:"out"`
	In    uint64 `json:"in"`
}

// countryHosts lists the busiest public addresses per country, n each.
func (s *Server) countryHosts(addrs []addrVol, n int) map[string][]HostVol {
	out := map[string][]HostVol{}
	for _, v := range addrs { // addrs is sorted by traffic, busiest first
		info := s.geo.Lookup(v.addr)
		if info.Private || info.Country == "" || len(out[info.Country]) >= n {
			continue
		}
		out[info.Country] = append(out[info.Country], HostVol{Addr: v.addr.String(), Org: info.Org, Bytes: v.bytes, Out: v.out, In: v.in})
	}
	return out
}

// shares groups public addresses by country and by ASN, top n each.
func (s *Server) shares(addrs []addrVol, n int) (countries, asns []Share) {
	byC := map[string]*Share{}
	byA := map[uint32]*Share{}
	for _, v := range addrs {
		info := s.geo.Lookup(v.addr)
		if info.Private {
			continue
		}
		c := info.Country
		if c == "" {
			c = "??"
		}
		if byC[c] == nil {
			byC[c] = &Share{Key: c}
		}
		byC[c].add(v)
		if info.ASN != 0 {
			if byA[info.ASN] == nil {
				byA[info.ASN] = &Share{Key: strconv.FormatUint(uint64(info.ASN), 10), Name: info.Org}
			}
			byA[info.ASN].add(v)
		}
	}
	return top(byC, n), top(byA, n)
}

type addrVol struct {
	addr         netip.Addr
	bytes, flows uint64
	out, in      uint64
}

func (sh *Share) add(v addrVol) {
	sh.Bytes += v.bytes
	sh.Flows += v.flows
	sh.Hosts++
	sh.OutBytes += v.out
	sh.InBytes += v.in
	if v.out > 0 {
		sh.OutHosts++
	}
	if v.in > 0 {
		sh.InHosts++
	}
}

func top[K comparable](m map[K]*Share, n int) []Share {
	out := make([]Share, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Bytes > out[j].Bytes })
	if len(out) > n {
		out = out[:n]
	}
	return out
}
