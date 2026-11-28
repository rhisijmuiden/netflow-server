#!/bin/sh
# Builds dist/netflow-server_<version>_<arch>.deb from a compiled binary.
set -eu
BIN=${1:?usage: build-deb.sh path/to/netflow-server}
VERSION=${VERSION:-$(cat VERSION)}
ARCH=$(dpkg --print-architecture 2>/dev/null || echo amd64)
ROOT=$(mktemp -d)
trap 'rm -rf "$ROOT"' EXIT
chmod 0755 "$ROOT"

install -D -m 0755 "$BIN" "$ROOT/usr/bin/netflow-server"
install -D -m 0644 packaging/systemd/netflow-server.service "$ROOT/lib/systemd/system/netflow-server.service"
install -D -m 0644 branding/logo.svg "$ROOT/usr/share/netflow-server/logo.svg"
install -d "$ROOT/DEBIAN"
install -m 0755 packaging/debian/postinst packaging/debian/prerm "$ROOT/DEBIAN/"
SIZE=$(du -sk "$ROOT/usr" "$ROOT/lib" | awk '{s+=$1} END {print s}')
cat > "$ROOT/DEBIAN/control" <<CTRL
Package: netflow-server
Version: $VERSION
Section: net
Priority: optional
Architecture: $ARCH
Installed-Size: $SIZE
Depends: adduser
Recommends: clickhouse-server
Maintainer: Netflow Server maintainers
Homepage: https://github.com/rhisijmuiden/netflow-server
Description: NetFlow/IPFIX collector and network traffic analyzer
 Receives NetFlow v5/v9 and IPFIX (for example from UniFi gateways),
 stores the flows in ClickHouse and offers a web UI to look up what an
 IP address did on the network, with a visual connection map.
CTRL
mkdir -p dist
OUT="dist/netflow-server_${VERSION}_${ARCH}.deb"
dpkg-deb --root-owner-group --build "$ROOT" "$OUT" >/dev/null
echo "$OUT"
