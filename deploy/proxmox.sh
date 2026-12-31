#!/usr/bin/env bash
# Creates a Debian container on Proxmox VE and installs ShakerAuth in it. Run it in the host's shell:
#   bash -c "$(curl -fsSL https://raw.githubusercontent.com/ScripteJunkie/shakerauth/main/deploy/proxmox.sh)"
# or, with a package from `make package`:
#   bash proxmox.sh shakerauth.tgz
# Anything it asks for can be set beforehand instead: URL, PROXY, CTID, NAME, STORAGE, TEMPLATES, BRIDGE, VLAN, IP, GATEWAY, CORES, MEMORY, DISK.
set -euo pipefail

releases=${RELEASES:-https://github.com/ScripteJunkie/shakerauth/releases}
package=${1:-}

die() { echo "Error: $*" >&2; exit 1; }
say() { echo "==> $*"; }
# ask <variable> <question> <default>: skipped if the variable is set already.
ask() {
  local answer
  [ -z "${!1:-}" ] || return 0
  if ! read -r -p "$2${3:+ [$3]}: " answer; then
    [ -n "$3" ] || die "Set $1, or run this in a terminal."
  fi
  printf -v "$1" %s "${answer:-$3}"
}
storages() { pvesm status --content "$1" 2>/dev/null | awk 'NR > 1 && $3 == "active" { print $1 }'; }

main() {
  command -v pct >/dev/null && command -v pvesm >/dev/null || die "Run this in the Proxmox VE host's shell."
  [ "$(id -u)" = 0 ] || die "Run this as root."
  [ -z "$package" ] || [ -f "$package" ] || die "There's no file at $package."
  arch=$(dpkg --print-architecture)
  case $arch in amd64 | arm64) ;; *) die "ShakerAuth isn't built for $arch." ;; esac

  echo
  echo "ShakerAuth needs a name with HTTPS, served by your reverse proxy."
  echo "Passkeys are tied to this name, so choose one you'll keep."
  echo
  ask URL "Address, such as https://auth.example.com" ""
  URL=${URL%/}
  case $URL in *://*) ;; *) URL=https://$URL ;; esac
  [[ $URL =~ ^https://[A-Za-z0-9.-]*[A-Za-z][A-Za-z0-9.-]*(:[0-9]+)?$ ]] || die "$URL isn't an https:// address with a name."
  if [ -z "${PROXY+set}" ]; then
    read -r -p "Your reverse proxy's IP address, or empty to set it later: " PROXY || PROXY=
  fi
  [[ $PROXY =~ ^[0-9A-Fa-f.:/,]*$ ]] || die "$PROXY isn't an IP address or range."

  local disks places
  disks=$(storages rootdir)
  places=$(storages vztmpl)
  [ -n "$disks" ] || die "No active storage accepts containers. Turn that on in Datacenter > Storage."
  [ -n "$places" ] || die "No active storage accepts container templates. Turn that on in Datacenter > Storage."
  echo
  ask CTID "Container ID" "$(pvesh get /cluster/nextid)"
  [[ $CTID =~ ^[1-9][0-9]{2,8}$ ]] || die "$CTID isn't a container ID."
  ! pct status "$CTID" >/dev/null 2>&1 && ! qm status "$CTID" >/dev/null 2>&1 || die "$CTID is already in use."
  ask STORAGE "Storage for its disk ($(echo $disks))" "$(grep -m1 '^local-' <<<"$disks" || head -n1 <<<"$disks")"
  grep -qxF -- "$STORAGE" <<<"$disks" || die "$STORAGE doesn't accept containers."
  ask IP "IP address with its range, such as 10.0.20.10/24, or dhcp" dhcp
  if [ "$IP" != dhcp ]; then
    [[ $IP =~ ^[0-9.]+/[0-9]+$ ]] || die "$IP needs its range, such as 10.0.20.10/24."
    ask GATEWAY "Gateway" "${IP%.*}.1"
  fi
  : "${NAME:=shakerauth}" "${BRIDGE:=vmbr0}" "${VLAN:=}" "${CORES:=1}" "${MEMORY:=512}" "${DISK:=4}"
  : "${TEMPLATES:=$(head -n1 <<<"$places")}"
  local net="name=eth0,bridge=$BRIDGE,ip=$IP${GATEWAY:+,gw=$GATEWAY}${VLAN:+,tag=$VLAN}"

  echo
  echo "  Address      $URL"
  echo "  Container    $CTID ($NAME), Debian 13, unprivileged"
  echo "  Size         $CORES CPU, $MEMORY MB of memory, $DISK GB on $STORAGE"
  echo "  Network      $BRIDGE${VLAN:+, VLAN $VLAN}, $IP"
  echo
  if [ -t 0 ]; then
    local yes
    read -r -p "Create it? [Y/n]: " yes
    case $yes in "" | [Yy]*) ;; *) echo "Nothing was created."; exit 0 ;; esac
  fi

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  if [ -z "$package" ]; then
    local tag file=shakerauth-linux-$arch.tgz
    tag=$(curl -fsSL "$releases/latest/download/version.txt") || die "Couldn't find the newest version at $releases."
    [[ $tag =~ ^v[0-9][0-9A-Za-z.-]*$ ]] || die "The newest version is called \"$tag\", which isn't a version."
    say "Downloading ShakerAuth $tag"
    curl -fsSL -o "$tmp/$file" "$releases/download/$tag/$file"
    curl -fsSL -o "$tmp/SHA256SUMS" "$releases/download/$tag/SHA256SUMS"
    (cd "$tmp" && grep " $file\$" SHA256SUMS | sha256sum -c - >/dev/null) || die "The download doesn't match its checksum. Try again."
    package=$tmp/$file
  fi

  local template
  template=$(pveam list "$TEMPLATES" 2>/dev/null | awk '{ print $1 }' | sed 's|.*/||' | grep "^debian-13-standard_.*_$arch\." | sort -V | tail -n1 || true)
  if [ -z "$template" ]; then
    say "Downloading the Debian template"
    pveam update >/dev/null || true
    template=$(pveam available --section system | awk '{ print $2 }' | grep "^debian-13-standard_.*_$arch\." | sort -V | tail -n1 || true)
    [ -n "$template" ] || die "Proxmox doesn't list a Debian 13 template for $arch."
    pveam download "$TEMPLATES" "$template" >/dev/null
  fi

  say "Creating container $CTID"
  pct create "$CTID" "$TEMPLATES:vztmpl/$template" --hostname "$NAME" --unprivileged 1 --features nesting=1 \
    --cores "$CORES" --memory "$MEMORY" --rootfs "$STORAGE:$DISK" --net0 "$net" --onboot 1 >/dev/null
  trap 'code=$?; rm -rf "$tmp"; [ $code = 0 ] || echo "Container $CTID was created, but isn'"'"'t finished. To start over, remove it with: pct stop $CTID; pct destroy $CTID" >&2' EXIT
  pct start "$CTID"
  local n=0
  until case $(pct exec "$CTID" -- systemctl is-system-running 2>/dev/null || true) in running | degraded) ;; *) false ;; esac do
    n=$((n + 1))
    [ $n -lt 60 ] || die "The container didn't finish starting."
    sleep 1
  done

  say "Installing ShakerAuth"
  pct push "$CTID" "$package" /root/shakerauth.tgz
  pct exec "$CTID" -- sh -c 'mkdir -p /root/shakerauth && tar xzf /root/shakerauth.tgz -C /root/shakerauth'
  pct exec "$CTID" -- env SHAKER_TRUSTED_PROXIES="$PROXY" sh /root/shakerauth/deploy/install.sh /root/shakerauth/shakerauth "$URL" >/dev/null
  pct exec "$CTID" -- rm -rf /root/shakerauth /root/shakerauth.tgz

  local ip="" code=""
  n=0
  while [ -z "$ip" ] && [ $n -lt 20 ]; do
    ip=$(pct exec "$CTID" -- hostname -I | awk '{ print $1 }')
    n=$((n + 1))
    [ -n "$ip" ] || sleep 1
  done
  n=0
  while [ -z "$code" ] && [ $n -lt 10 ]; do
    code=$(pct exec "$CTID" -- journalctl -u shakerauth -o cat --no-pager | sed -n 's/.*Setup code: *//p' | tail -n1)
    n=$((n + 1))
    [ -n "$code" ] || sleep 1
  done
  echo
  echo "ShakerAuth is running in container $CTID."
  echo
  echo "  1. Point your reverse proxy at http://${ip:-CONTAINER-IP}:8080"
  [ "$IP" != dhcp ] || echo "     Keep that address the same by reserving it on your router."
  [ -n "$PROXY" ] || echo "     Then set SHAKER_TRUSTED_PROXIES in the container's /etc/shakerauth.env to the proxy's address."
  if [ -n "$code" ]; then
    echo "  2. Open $URL and enter this setup code: $code"
  else
    echo "  2. Open $URL. For the setup code, run: pct exec $CTID -- journalctl -u shakerauth -n 20"
  fi
  echo
  echo "To update it later:  pct exec $CTID -- shakerauth update"
}
main
