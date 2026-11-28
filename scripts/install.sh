#!/bin/sh
# Installs Netflow Server on Debian 13 (trixie): ClickHouse from the official
# repository, then the netflow-server package.
#
#   curl -fsSL https://raw.githubusercontent.com/rhisijmuiden/netflow-server/main/scripts/install.sh | sudo sh
#   sudo sh install.sh ./netflow-server_0.1.0_amd64.deb   # install a local package
set -eu
REPO=rhisijmuiden/netflow-server
DEB=${1:-}

[ "$(id -u)" -eq 0 ] || { echo "Run as root (sudo)." >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive

apt-get update -q
apt-get install -y -q ca-certificates curl gnupg apt-transport-https

if ! command -v clickhouse-server >/dev/null 2>&1; then
  echo "==> Installing ClickHouse"
  install -d -m 0755 /usr/share/keyrings
  curl -fsSL https://packages.clickhouse.com/rpm/lts/repodata/repomd.xml.key \
    | gpg --dearmor --yes -o /usr/share/keyrings/clickhouse-keyring.gpg
  echo "deb [signed-by=/usr/share/keyrings/clickhouse-keyring.gpg arch=$(dpkg --print-architecture)] https://packages.clickhouse.com/deb stable main" \
    > /etc/apt/sources.list.d/clickhouse.list
  apt-get update -q
  if grep -qw avx2 /proc/cpuinfo; then
    apt-get install -y -q clickhouse-server clickhouse-client
  else
    # ClickHouse 26.8 and newer need AVX2 (x86-64-v3). On older CPUs, such as
    # Xeon E5 v2, or VMs with a generic CPU type, stay on the 26.3 LTS line.
    V=$(apt-cache madison clickhouse-server | awk '{print $3}' | grep '^26\.3\.' | sort -V | tail -n1)
    [ -n "$V" ] || { echo "No ClickHouse 26.3 LTS package found." >&2; exit 1; }
    echo "    CPU has no AVX2: installing ClickHouse $V (LTS) and holding it"
    apt-get install -y -q --allow-downgrades "clickhouse-server=$V" "clickhouse-client=$V" "clickhouse-common-static=$V"
    apt-mark hold clickhouse-server clickhouse-client clickhouse-common-static
  fi
fi
systemctl enable --now clickhouse-server

if [ -z "$DEB" ]; then
  echo "==> Downloading the latest release of $REPO"
  URL=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" \
    | grep -o "https://[^\"]*_$(dpkg --print-architecture)\.deb" | head -n1)
  [ -n "$URL" ] || { echo "No .deb found in the latest release." >&2; exit 1; }
  DEB=/tmp/$(basename "$URL")
  curl -fsSL -o "$DEB" "$URL"
fi

echo "==> Installing $DEB"
apt-get install -y -q "$(realpath "$DEB")"

IP=$(hostname -I | awk '{print $1}')
echo
echo "Netflow Server is running."
echo "  Web UI:      http://$IP:8080  (user: admin)"
echo "  Password:    sudo grep admin_password /etc/netflow-server/config.yaml"
echo "  Flow export: point your UniFi gateway at $IP, UDP port 2055 (IPFIX)"
