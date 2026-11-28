# Netflow Server

A NetFlow v5/v9 and IPFIX collector and traffic analyzer, built for UniFi gateways
(UDM-Pro, UDM Beast) and running natively on Debian 13. Look up any IP address and see
what it did on the network: who it talked to, which protocols and ports, how much
traffic, and when, with a visual connection map.

It is an analyzer and logging machine. It does not block traffic.

## Features

- IPFIX (v10), NetFlow v9 and v5 listener on UDP 2055, with templates kept per exporter
- Flows stored in ClickHouse: raw flows 30 days, hourly totals per address pair and service 90 days, per-minute totals a year, alerts and audit log 400 days; all adjustable under Settings, with the size of every table and the free disk space
- Overview with traffic graph, top talkers, top protocols and services (HTTPS, QUIC, DNS, ...), traffic per IP protocol, top countries and networks (ASN)
- World map of connections, split into outgoing (started by your network) and incoming (started from the internet), with lines from your own country (`geoip.home_country`), a switch for both/outgoing/incoming and the busiest addresses per country
- Filter every statistic on time range, protocol and port (also via the URL, e.g. `/?proto=udp&port=443`)
- IP lookup: connection map by protocol, destinations, in/out timeline, flow list, CSV export
- Country and network owner for every public address, from the free DB-IP Lite databases (downloaded monthly into `/var/lib/netflow-server/geoip`; turn off with `geoip: {enabled: false}`)
- Host names via reverse DNS next to addresses (on a UniFi network this also names local devices)
- UniFi device names: with a read-only UniFi Integration API key (Settings) the names of clients and UniFi devices replace bare local addresses everywhere, synced every 5 minutes
- DNS log (optional, Settings): this server forwards the DNS queries of your network to your router and records which device looked up which domain. Internet addresses then show the domain that pointed to them (for example `nos.nl` instead of a cloud host name), and the IP lookup lists the domains a device looked up, or the names that resolved to an internet address. Point the DHCP DNS server of a network at this server (UniFi: Settings → Networks → DHCP → DNS Server); the log follows the raw flows retention
- Incident timeline per address: every alert and every contact (peer, service, direction, bytes each way) in time order for a chosen period, with search and filters, CSV export and a print layout for PDF reports
- Device history: search a MAC address to see which IP addresses the device used and when
- Alerts (detection only, nothing is blocked):
  - threat intelligence: traffic with addresses on abuse.ch Feodo Tracker, Spamhaus DROP and Emerging Threats compromised-IP lists (refreshed every 6 hours into `/var/lib/netflow-server/intel`)
  - port scans and host scans from devices on your network
  - beaconing: very regular small connections to one internet address
  - first seen: new device (MAC), first traffic to a new country or network (after a 7-day learning period)
  - upload spikes: a device sends far more to the internet in an hour than in the last 14 days
- Notifications: alert e-mails through your own SMTP server (STARTTLS or SSL/TLS, TLS 1.2+, PLAIN/LOGIN/CRAM-MD5 or automatic authentication, HTML and plain text, English or Dutch), bundled to at most one mail per 5 minutes (critical within a minute), with a test button; and a webhook (generic JSON signed with HMAC-SHA256, Slack/Mattermost or Discord). Set up under Mail server (SMTP); stored in `/var/lib/netflow-server/notify.json`
- Exporters page with live packet, flow and error counters
- Login page with session cookie, forced password change on first login, lockout after 5 failed attempts
- Audit log: sign-ins (also failed ones), password changes, settings changes, test messages, handled alerts and exports, with user and client address, kept 400 days
- English and Dutch UI, dark and light theme, Info dialog with version and channel

Planned (see the roadmap): users and roles, full and
incremental backups to FTP/FTPS/SCP with restore, update from the UI with a
production and a test channel.

## Install on Debian 13

```sh
curl -fsSL https://raw.githubusercontent.com/rhisijmuiden/netflow-server/main/scripts/install.sh | sudo sh
```

This installs ClickHouse from its official repository and the latest `netflow-server`
package. The admin password is generated on first install:

```sh
sudo grep admin_password /etc/netflow-server/config.yaml
```

Open `http://<server-ip>:8080` and sign in as `admin` with that password. On the first
login the UI asks you to choose your own password; it is stored as a bcrypt hash in
`/var/lib/netflow-server/auth.json` and the config password stops working. Change it later
with the key icon at the bottom of the menu.

Forgot the password? Delete `/var/lib/netflow-server/auth.json` and run
`sudo systemctl restart netflow-server`: the password from `config.yaml` works again.

## Configure the UniFi gateway

In UniFi Network (9.1 or newer) go to **Settings → CyberSecure → Traffic Logging → NetFlow** and set:

| Setting   | Value                     |
|-----------|---------------------------|
| Server IP | the IP of this server     |
| Port      | 2055                      |
| Version   | IPFIX (v10)               |
| Sampling  | Off                       |
| Flow logging | All traffic            |

Flows show up within a minute on the **Exporters** page.

To see domain names per device, turn on the **DNS log** under Settings and set the
DHCP DNS server of your network to this server's address. The service may listen on
port 53 as the `netflow` user (systemd grants only `CAP_NET_BIND_SERVICE`). If
`systemd-resolved` already listens on port 53 on this machine, set `DNSStubListener=no`
in `/etc/systemd/resolved.conf` or use another listen address.

## Configuration

`/etc/netflow-server/config.yaml`:

```yaml
channel: production          # production or test
state_dir: /var/lib/netflow-server
collector:
  listen: ":2055"
  workers: 4
http:
  listen: ":8080"
  admin_user: admin
  admin_password: "..."
geoip:
  enabled: true
  home_country: NL           # the world map draws lines from here
alerts:
  enabled: true
  threat_intel: true
  learning_days: 7
  port_scan_ports: 100       # distinct ports from one source to one host in 5 minutes
  host_scan_hosts: 50        # distinct hosts from one source on one port in 5 minutes
clickhouse:
  addr: 127.0.0.1:9000
  database: netflow
  username: default
  password: ""
  retention_days: 30
```

Restart with `sudo systemctl restart netflow-server`. Logs: `journalctl -u netflow-server -f`.

## Development

Requirements: Go 1.26, Node.js 22.

```sh
make test         # go vet, go test, TypeScript check
make deb          # builds web UI, binary and dist/netflow-server_<version>_<arch>.deb
cd web && npm run dev   # UI dev server, proxies /api to 127.0.0.1:8080
```

Branches: `main` is production, `test` is the test channel. Tags `v*` publish a release
with the `.deb`.

House style: see [branding/](branding/README.md).

---

*Nederlands:* de interface is volledig in het Nederlands beschikbaar (taalknop linksonder).

IP geolocation data: [IP Geolocation by DB-IP](https://db-ip.com), licensed under CC BY 4.0.
