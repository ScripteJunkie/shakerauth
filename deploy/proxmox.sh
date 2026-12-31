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
# ask <variable> <question> <default> <check>: asks until the check accepts the answer. If the variable is set already,
# it's only checked. A check gets the answer in $value, may tidy it, and prints what's wrong with it.
ask() {
  local value set=${!1+set} end=
  while :; do
    if [ -n "$set" ]; then
      value=${!1}
    else
      read -r -p "$2${3:+ [$3]}: " value || end=1
      value=${value:-$3}
    fi
    if "$4"; then
      printf -v "$1" %s "$value"
      return
    fi
    [ -z "$set" ] || die "Correct $1 and run this again."
    [ -z "$end" ] || die "Set $1, or run this in a terminal."
  done
}
bad() { echo "  $*" >&2; return 1; }

ipv4() {
  local part parts
  [[ $1 =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || return 1
  IFS=. read -r -a parts <<<"$1"
  for part in "${parts[@]}"; do
    [[ $part =~ ^(0|[1-9][0-9]*)$ ]] && [ "$part" -le 255 ] || return 1
  done
}
ipv6() { [[ $1 == *:* ]] && perl -MSocket=inet_pton,AF_INET6 -e 'exit !defined inet_pton(AF_INET6, shift)' -- "$1"; }
number() { local a b c d; IFS=. read -r a b c d <<<"$1"; echo $(((a << 24) + (b << 16) + (c << 8) + d)); }
whole() { [[ $1 =~ ^[1-9][0-9]{0,8}$ ]] && [ "$1" -ge "$2" ] && [ "$1" -le "$3" ]; }

check_url() {
  local port
  value=${value%/}
  [ -n "$value" ] || bad "Enter the address people will use." || return
  case $value in *://*) ;; *) value=https://$value ;; esac
  [[ $value =~ ^https:// ]] || bad "The address has to start with https://." || return
  [[ $value =~ ^https://([A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?\.)*[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(:([0-9]+))?$ ]] ||
    bad "$value isn't valid. Enter only the name, such as https://auth.example.com." || return
  port=${BASH_REMATCH[5]}
  [ -z "$port" ] || whole "$port" 1 65535 || bad "$port isn't a valid port." || return
  ! [[ $value =~ ^https://[0-9.]+(:|$) ]] || bad "Use a name, not an IP address. Passkeys need one."
}
check_proxy() {
  local one ip bits max list
  value=${value//[[:space:]]/}
  [ -n "$value" ] || return 0
  IFS=, read -r -a list <<<"$value"
  for one in "${list[@]}"; do
    ip=${one%%/*}
    if ipv4 "$ip"; then max=32; elif ipv6 "$ip"; then max=128; else bad "\"$one\" isn't an IP address, such as 10.0.20.5." || return; fi
    [[ $one == */* ]] || continue
    bits=${one#*/}
    [ "$bits" = 0 ] || whole "$bits" 1 $max || bad "\"$one\" isn't a valid range. The number after / goes up to $max." || return
  done
}
check_id() {
  whole "$value" 100 999999999 || bad "Enter a number from 100 up." || return
  # Asks the whole cluster, not only this node.
  pvesh get /cluster/nextid --vmid "$value" >/dev/null 2>&1 || bad "$value is already in use."
}
check_storage() { grep -qxF -- "$value" <<<"$disks" || bad "\"$value\" isn't one of: $(echo $disks)"; }
check_templates() { grep -qxF -- "$value" <<<"$places" || bad "\"$value\" isn't one of: $(echo $places)"; }
check_ip() {
  local ip bits n size
  case $value in [Dd][Hh][Cc][Pp]) value=dhcp; return ;; esac
  ip=${value%%/*}
  ipv4 "$ip" || bad "\"$value\" isn't valid. Enter an IPv4 address, such as 10.0.20.10/24, or dhcp." || return
  if [[ $value != */* ]]; then
    value=$ip/24
    echo "  Using $value. If your network isn't a /24, answer n at the end and start again."
  fi
  bits=${value#*/}
  whole "$bits" 1 30 || bad "\"$value\" isn't valid. The number after / is usually 24." || return
  n=$(number "$ip")
  size=$((1 << (32 - bits)))
  [ $((n % size)) != 0 ] && [ $((n % size)) != $((size - 1)) ] || bad "$ip is reserved for the network itself. Choose another address."
}
check_gateway() {
  local size=$((1 << (32 - ${IP#*/})))
  ipv4 "$value" || bad "\"$value\" isn't an IP address, such as ${IP%.*}.1." || return
  [ "$value" != "${IP%/*}" ] || bad "The gateway is your router, so it can't be the container's own address." || return
  [ $(($(number "$value") / size)) = $(($(number "${IP%/*}") / size)) ] || bad "$value isn't in the same network as $IP."
}
check_name() { [[ $value =~ ^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$ ]] || bad "NAME can only have letters, numbers and hyphens."; }
check_bridge() { [[ $value =~ ^[A-Za-z0-9_.-]+$ ]] && [ -d "/sys/class/net/$value" ] || bad "This host has no network bridge called \"$value\". Set BRIDGE to the right one."; }
check_vlan() { [ -z "$value" ] || whole "$value" 1 4094 || bad "VLAN has to be a number from 1 to 4094."; }
check_cores() { whole "$value" 1 8192 || bad "CORES has to be a whole number."; }
check_memory() { whole "$value" 128 9999999 || bad "MEMORY has to be a whole number of MB, at least 128."; }
check_disk() { whole "$value" 2 99999 || bad "DISK has to be a whole number of GB, at least 2."; }

storages() { pvesm status --content "$1" 2>/dev/null | awk 'NR > 1 && $3 == "active" { print $1 }'; }

main() {
  command -v pct >/dev/null && command -v pvesm >/dev/null || die "Run this in the Proxmox VE host's shell."
  [ "$(id -u)" = 0 ] || die "Run this as root."
  [ -z "$package" ] || [ -f "$package" ] || die "There's no file at $package."
  arch=$(dpkg --print-architecture)
  case $arch in amd64 | arm64) ;; *) die "ShakerAuth isn't built for $arch." ;; esac

  local disks places # the checks use these
  disks=$(storages rootdir)
  places=$(storages vztmpl)
  [ -n "$disks" ] || die "No active storage accepts containers. Turn that on in Datacenter > Storage."
  [ -n "$places" ] || die "No active storage accepts container templates. Turn that on in Datacenter > Storage."

  # These aren't asked for, only checked.
  : "${NAME:=shakerauth}" "${BRIDGE:=vmbr0}" "${VLAN:=}" "${CORES:=1}" "${MEMORY:=512}" "${DISK:=4}"
  : "${TEMPLATES:=$(head -n1 <<<"$places")}"
  ask NAME "" "" check_name
  ask BRIDGE "" "" check_bridge
  ask VLAN "" "" check_vlan
  ask CORES "" "" check_cores
  ask MEMORY "" "" check_memory
  ask DISK "" "" check_disk
  ask TEMPLATES "" "" check_templates
  local v # empty means ask
  for v in URL CTID STORAGE IP GATEWAY; do [ -n "${!v:-}" ] || unset "$v"; done

  echo
  echo "ShakerAuth needs a name with HTTPS, served by your reverse proxy."
  echo "Passkeys are tied to this name, so choose one you'll keep."
  echo
  ask URL "Address, such as https://auth.example.com" "" check_url
  ask PROXY "Your reverse proxy's IP address, or empty to set it later" "" check_proxy
  echo
  ask CTID "Container ID" "$(pvesh get /cluster/nextid)" check_id
  ask STORAGE "Storage for its disk ($(echo $disks))" "$(grep -m1 '^local-' <<<"$disks" || head -n1 <<<"$disks")" check_storage
  ask IP "IP address, such as 10.0.20.10/24, or dhcp" dhcp check_ip
  if [ "$IP" = dhcp ]; then
    GATEWAY=
  else
    ask GATEWAY "Gateway" "${IP%.*}.1" check_gateway
  fi
  local net="name=eth0,bridge=$BRIDGE,ip=$IP${GATEWAY:+,gw=$GATEWAY}${VLAN:+,tag=$VLAN}"

  echo
  echo "  Address      $URL"
  echo "  Container    $CTID ($NAME), Debian 13, unprivileged"
  echo "  Size         $CORES CPU, $MEMORY MB of memory, $DISK GB on $STORAGE"
  echo "  Network      $BRIDGE${VLAN:+, VLAN $VLAN}, $IP${GATEWAY:+, gateway $GATEWAY}"
  echo "  Proxy        ${PROXY:-not set}"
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
    curl -fsSL -o "$tmp/$file" "$releases/download/$tag/$file" || die "The download failed. Try again."
    curl -fsSL -o "$tmp/SHA256SUMS" "$releases/download/$tag/SHA256SUMS" || die "The download failed. Try again."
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
    pveam download "$TEMPLATES" "$template" >/dev/null || die "Proxmox couldn't download the template."
  fi

  say "Creating container $CTID"
  pct create "$CTID" "$TEMPLATES:vztmpl/$template" --hostname "$NAME" --unprivileged 1 --features nesting=1 \
    --cores "$CORES" --memory "$MEMORY" --rootfs "$STORAGE:$DISK" --net0 "$net" --onboot 1 >/dev/null ||
    die "Proxmox couldn't create the container. Its reason is above."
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
  echo "ShakerAuth is installed in container $CTID. It only works at $URL, so to finish:"
  echo
  echo "  1. In your reverse proxy, send $URL to http://${ip:-CONTAINER-IP}:8080"
  echo "     Opening that IP address in a browser won't work."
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
