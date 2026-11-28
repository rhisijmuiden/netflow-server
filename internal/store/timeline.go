package store

import (
	"context"
	"fmt"
	"net/netip"
	"time"
)

// Contact is all traffic between one address and one peer on one service
// in a time range: when it started, when it ended and how much went each way.
type Contact struct {
	Peer      string    `json:"peer"`
	Proto     uint8     `json:"proto"`
	Port      uint16    `json:"port"`       // the service port (the lower of the two)
	Initiated bool      `json:"initiated"`  // the address itself started it
	First     time.Time `json:"first_seen"` // first flow start
	Last      time.Time `json:"last_seen"`  // last flow end
	BytesOut  uint64    `json:"bytes_out"`  // sent by the address
	BytesIn   uint64    `json:"bytes_in"`
	Flows     uint64    `json:"flows"`
}

// Contacts lists the contacts of ip in f, oldest first. It is the raw
// material of the incident timeline.
func (s *Store) Contacts(ctx context.Context, ip netip.Addr, f Filter, limit int) ([]Contact, bool, error) {
	a := v6(ip)
	w, args := f.where()
	rows, err := s.conn.Query(ctx, fmt.Sprintf(`
		SELECT if(src_addr = ?, dst_addr, src_addr) AS peer, proto, least(src_port, dst_port) AS port,
		       toUInt8((src_addr = ?) = (dst_port <= src_port)) AS initiated,
		       min(flow_start) AS fs, max(flow_end),
		       sumIf(bytes * sampling_rate, src_addr = ?), sumIf(bytes * sampling_rate, dst_addr = ?), count()
		FROM %s.flows WHERE %s AND (src_addr = ? OR dst_addr = ?)
		GROUP BY peer, proto, port, initiated
		ORDER BY fs LIMIT %d`, s.db, w, limit+1), cat([]any{a, a, a, a}, args, []any{a, a})...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var out []Contact
	for rows.Next() {
		var c Contact
		var peer netip.Addr
		var init uint8
		if err := rows.Scan(&peer, &c.Proto, &c.Port, &init, &c.First, &c.Last, &c.BytesOut, &c.BytesIn, &c.Flows); err != nil {
			return nil, false, err
		}
		c.Peer, c.Initiated = peer.Unmap().String(), init == 1
		out = append(out, c)
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, rows.Err()
}
