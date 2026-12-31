#!/bin/sh
# Installs or upgrades ShakerAuth on Linux with systemd or OpenRC (Alpine), including a Proxmox LXC. Run as root:
#   ./install.sh <path to the shakerauth binary> [public address]
# For a first install, SHAKER_TRUSTED_PROXIES can be set too. After that, change /etc/shakerauth.env.
set -eu
bin=${1:?usage: install.sh <shakerauth binary> [public address]}
[ "$(id -u)" = 0 ] || { echo "Run this as root." >&2; exit 1; }
[ -f "$bin" ] || { echo "No file at $bin" >&2; exit 1; }
here=$(cd "$(dirname "$0")" && pwd)
if command -v systemctl >/dev/null 2>&1; then init=systemd
elif command -v rc-service >/dev/null 2>&1; then init=openrc
else echo "This needs systemd or OpenRC." >&2; exit 1
fi

first=
if [ ! -f /etc/shakerauth.env ]; then
  first=1
  url=${2:?For a first install, also give the public address, such as https://auth.example.com}
  umask 077
  cat > /etc/shakerauth.env <<ENV
SHAKER_URL=$url
SHAKER_LISTEN=:8080
SHAKER_DATA=/var/lib/shakerauth
# Your reverse proxy's IP address or range. Separate several with commas, without spaces.
SHAKER_TRUSTED_PROXIES=${SHAKER_TRUSTED_PROXIES:-}
ENV
fi
if ! id shakerauth >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --user-group --home-dir /var/lib/shakerauth --shell /usr/sbin/nologin shakerauth
  else # BusyBox
    grep -q '^shakerauth:' /etc/group || addgroup -S shakerauth
    adduser -S -D -H -h /var/lib/shakerauth -s /sbin/nologin -G shakerauth shakerauth
  fi
fi
mkdir -p /usr/local/bin
cp "$bin" /usr/local/bin/shakerauth.new
chmod 755 /usr/local/bin/shakerauth.new
mv /usr/local/bin/shakerauth.new /usr/local/bin/shakerauth
# Runs commands as the service's own user and settings, so files keep the right owner.
cat > /usr/local/bin/shakerauth-admin <<'ADMIN'
#!/bin/sh
set -eu
set -a; . /etc/shakerauth.env; set +a
cd /var/lib/shakerauth
if command -v runuser >/dev/null 2>&1; then exec runuser -u shakerauth -- /usr/local/bin/shakerauth "$@"; fi
exec su -s /bin/sh shakerauth -c 'exec /usr/local/bin/shakerauth "$@"' sh "$@"
ADMIN
chmod 755 /usr/local/bin/shakerauth-admin
if [ $init = systemd ]; then
  cp "$here/shakerauth.service" /etc/systemd/system/shakerauth.service
  chmod 644 /etc/systemd/system/shakerauth.service
  systemctl daemon-reload
  systemctl enable shakerauth >/dev/null 2>&1
  systemctl restart shakerauth
  logs="journalctl -u shakerauth -n 20"
else
  cp "$here/shakerauth.openrc" /etc/init.d/shakerauth
  chmod 755 /etc/init.d/shakerauth
  rc-update add shakerauth default >/dev/null
  rc-service shakerauth restart
  logs="tail -n 20 /var/log/shakerauth.log"
fi
n=0
until /usr/local/bin/shakerauth-admin health >/dev/null 2>&1; do
  n=$((n + 1))
  [ $n -lt 30 ] || { echo "ShakerAuth is installed, but it isn't answering. See why with: $logs" >&2; exit 1; }
  sleep 1
done
echo "ShakerAuth $(/usr/local/bin/shakerauth version) is running."
[ -z "$first" ] || echo "Get the setup code with: $logs"
