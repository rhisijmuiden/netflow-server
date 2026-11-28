package api

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/store"
)

func writeCSV(w http.ResponseWriter, ip netip.Addr, rows []store.FlowRow) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="flows-%s.csv"`, ip.String()))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"start", "end", "src", "src_port", "dst", "dst_port", "proto", "bytes", "packets", "exporter"})
	for _, f := range rows {
		_ = cw.Write([]string{
			f.Start.Format(time.RFC3339), f.End.Format(time.RFC3339),
			f.Src, strconv.Itoa(int(f.SrcPort)), f.Dst, strconv.Itoa(int(f.DstPort)),
			strconv.Itoa(int(f.Proto)), strconv.FormatUint(f.Bytes, 10), strconv.FormatUint(f.Packets, 10),
			f.Exporter,
		})
	}
	cw.Flush()
}
