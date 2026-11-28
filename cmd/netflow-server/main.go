// Command netflow-server collects NetFlow/IPFIX (e.g. from UniFi gateways),
// stores the flows in ClickHouse and serves the analysis web UI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/rhisijmuiden/netflow-server/internal/api"
	"github.com/rhisijmuiden/netflow-server/internal/auth"
	"github.com/rhisijmuiden/netflow-server/internal/collector"
	"github.com/rhisijmuiden/netflow-server/internal/config"
	"github.com/rhisijmuiden/netflow-server/internal/detect"
	"github.com/rhisijmuiden/netflow-server/internal/dnslog"
	"github.com/rhisijmuiden/netflow-server/internal/geo"
	"github.com/rhisijmuiden/netflow-server/internal/intel"
	"github.com/rhisijmuiden/netflow-server/internal/notify"
	"github.com/rhisijmuiden/netflow-server/internal/store"
	"github.com/rhisijmuiden/netflow-server/internal/unifi"
	"github.com/rhisijmuiden/netflow-server/internal/version"
	"github.com/rhisijmuiden/netflow-server/internal/web"
)

func main() {
	cfgPath := flag.String("config", "/etc/netflow-server/config.yaml", "path to the configuration file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	debug := flag.Bool("debug", false, "verbose logging")
	flag.Parse()

	if *showVersion {
		fmt.Printf("netflow-server %s (%s, %s)\n", version.Version, version.Commit, version.Date)
		return
	}

	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	if err := run(*cfgPath, log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(cfgPath string, log *slog.Logger) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("starting", "version", version.Version, "channel", cfg.Channel)

	am, err := auth.New(cfg.StateDir, cfg.HTTP.AdminUser, cfg.HTTP.AdminPassword)
	if err != nil {
		return err
	}
	var gdb *geo.DB
	if cfg.GeoIP.Enabled {
		gdb = geo.Open(filepath.Join(cfg.StateDir, "geoip"), log)
		go gdb.Keep(ctx)
	}
	if !am.Enabled() {
		log.Warn("no admin password configured: the web UI is open to everyone")
	}

	st, err := openStore(ctx, cfg, log)
	if err != nil {
		return err
	}
	defer st.Close()

	flows := make(chan collector.Flow, 100000)
	col, err := collector.New(cfg.Collector.Listen, cfg.Collector.Workers, flows, log)
	if err != nil {
		return err
	}

	writerDone := make(chan struct{})
	go func() {
		st.Writer(ctx, flows, cfg.BatchSize, cfg.FlushInterval)
		close(writerDone)
	}()

	var tdb *intel.DB
	if cfg.Alerts.ThreatIntel {
		tdb = intel.Open(filepath.Join(cfg.StateDir, "intel"), log)
		go tdb.Keep(ctx)
	}
	nt, err := notify.Open(cfg.StateDir, log)
	if err != nil {
		return err
	}
	go nt.Run(ctx)
	ud, err := unifi.Open(cfg.StateDir, log)
	if err != nil {
		return err
	}
	go ud.Keep(ctx)
	dnsCh := make(chan dnslog.Entry, 10000)
	go st.DNSWriter(ctx, dnsCh)
	dl, err := dnslog.Open(cfg.StateDir, dnsCh, log)
	if err != nil {
		return err
	}
	if known, err := st.RecentNames(ctx, time.Now().Add(-24*time.Hour)); err == nil {
		dl.Learn(known)
	} else {
		log.Warn("dnslog: load recent names", "err", err)
	}
	go dl.Run(ctx)
	var det *detect.Engine
	if cfg.Alerts.Enabled {
		det = detect.New(st, gdb, tdb, detect.Settings{
			PortScanPorts:  cfg.Alerts.PortScanPorts,
			HostScanHosts:  cfg.Alerts.HostScanHosts,
			LearningPeriod: time.Duration(cfg.Alerts.LearningDays) * 24 * time.Hour,
		}, log)
		det.OnAlert = nt.Notify
		det.DeviceName = func(mac string) string {
			n, _ := ud.ByMAC(mac)
			return n.Name
		}
		go det.Run(ctx)
	}

	colErr := make(chan error, 1)
	go func() { colErr <- col.Run(ctx) }()

	srv := &http.Server{
		Addr:              cfg.HTTP.Listen,
		Handler:           api.New(cfg, api.Deps{Collector: col, Store: st, Auth: am, Geo: gdb, Intel: tdb, Detect: det, Notify: nt, UniFi: ud, DNS: dl, UI: web.FS()}, log),
		ReadHeaderTimeout: 10 * time.Second,
	}
	httpErr := make(chan error, 1)
	go func() {
		log.Info("http listening", "addr", cfg.HTTP.Listen)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			httpErr <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-colErr:
		if err != nil {
			return fmt.Errorf("collector: %w", err)
		}
	case err := <-httpErr:
		return fmt.Errorf("http: %w", err)
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	<-writerDone
	return nil
}

// openStore retries for a while so the service survives ClickHouse starting
// after us at boot.
func openStore(ctx context.Context, cfg config.Config, log *slog.Logger) (*store.Store, error) {
	var lastErr error
	for i := 0; i < 30; i++ {
		st, err := store.Open(ctx, cfg, log)
		if err == nil {
			return st, nil
		}
		lastErr = err
		log.Warn("clickhouse not ready, retrying", "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, lastErr
}
