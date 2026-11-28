package api

import (
	"net/http"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

const (
	timelineMax   = 31 * 24 * time.Hour
	timelineLimit = 2000
)

// timelineFilter reads ?from=&to= (RFC 3339) or falls back to ?range=.
func timelineFilter(r *http.Request) (store.Filter, string) {
	q := r.URL.Query()
	f, ok := filter(r)
	if !ok {
		return f, "invalid protocol or port"
	}
	if q.Get("from") == "" && q.Get("to") == "" {
		return f, ""
	}
	from, err1 := time.Parse(time.RFC3339, q.Get("from"))
	to, err2 := time.Parse(time.RFC3339, q.Get("to"))
	switch {
	case err1 != nil || err2 != nil:
		return f, "from and to must be RFC 3339 times"
	case !to.After(from):
		return f, "to must be after from"
	case to.Sub(from) > timelineMax:
		return f, "the period can be at most 31 days"
	}
	f.From, f.To = from.UTC(), to.UTC()
	return f, ""
}

// timeline is everything known about one address in a period, for an
// incident report: alerts, devices (MACs) and every contact in time order.
func (s *Server) timeline(w http.ResponseWriter, r *http.Request) {
	ip, ok := parseIP(w, r.PathValue("ip"))
	if !ok {
		return
	}
	f, msg := timelineFilter(r)
	if msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	ctx := r.Context()
	contacts, more, err := s.st.Contacts(ctx, ip, f, timelineLimit)
	if err != nil {
		s.fail(w, err)
		return
	}
	alerts, err := s.st.Alerts(ctx, store.AlertQuery{From: f.From, To: f.To, IP: ip.String(), Limit: 1000})
	if err != nil {
		s.fail(w, err)
		return
	}
	devices, err := s.st.IPDevices(ctx, ip, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	addrs := []string{ip.String()}
	for _, c := range contacts {
		addrs = append(addrs, c.Peer)
	}
	for _, a := range alerts {
		addrs = append(addrs, a.Src, a.Dst)
	}
	if contacts == nil {
		contacts = []store.Contact{}
	}
	if alerts == nil {
		alerts = []store.Alert{}
	}
	if devices == nil {
		devices = []store.Binding{}
	}
	for i := range devices {
		if n, ok := s.unifi.ByMAC(devices[i].MAC); ok {
			devices[i].Addr = n.Name // the UI shows it as the device name
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ip": ip.String(), "from": f.From, "to": f.To,
		"contacts": contacts, "more": more, "alerts": alerts, "devices": devices,
		"geo": s.geoFor(addrs...),
	})
}
