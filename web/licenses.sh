#!/bin/sh
# Prints the licenses of Go and of every library in the Linux program, for web/static/licenses/go.txt. Run `make licenses`.
set -eu
echo "ShakerAuth's program contains these libraries."
show() {
  printf '\n%s\n%s\n%s\n\n' "================================================================" "$1" "================================================================"
  shift
  for f in "$@"; do
    case ${f##*/} in LICENSE-LOGO*) continue ;; esac
    [ ! -f "$f" ] || { cat "$f"; echo; }
  done
}
show "Go" "$(go env GOROOT)/LICENSE" "$(go env GOROOT)/PATENTS"
GOOS=linux go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . | sort -u | while read -r path version dir; do
  [ -n "$(ls "$dir" | grep -i '^licen')" ] || { echo "$path has no license file" >&2; exit 1; }
  show "$path $version" "$dir"/LICEN* "$dir"/NOTICE* "$dir"/PATENTS*
done
