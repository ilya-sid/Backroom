#!/bin/bash
set -euo pipefail
umask 077
cd "$(dirname "$0")"
[[ $EUID == 0 && $(uname -m) == x86_64 ]] || exit 1
sha256sum -c SHA256SUMS
dst=/usr/local/lib/backroom
etc=/etc/backroom
if [[ ! -e $dst/backroom ]]; then
  if ss -H -ltn 'sport = :8787' | grep -q .; then echo 'Порт 8787 уже занят'; exit 1; fi
  if getent passwd backroom >/dev/null || getent group backroom >/dev/null || [[ -e $etc || -e $dst || -e /etc/systemd/system/backroom.service || -e /etc/systemd/system/backroom-helper.service ]]; then
    echo 'Имя или путь уже заняты. Проверьте прежнюю установку.'; exit 1
  fi
  if [[ ! -t 0 ]]; then read -r password; else read -rsp 'Пароль admin (от 12 символов) ' password; echo; fi
  tmp=$(mktemp -d)
  trap 'rm -f "$tmp/users.json"; rmdir "$tmp"' EXIT
  printf '%s\n' "$password" | BR_AUTH="$tmp/users.json" ./backroom password admin
  unset password
  useradd -r -U -M -d /var/lib/backroom -s /usr/sbin/nologin backroom
  install -d -m 0700 "$etc"
  install -d -m 0755 "$dst"
  install -m 0600 "$tmp/users.json" "$etc/"
  if [[ ! ${BACKROOM_ORIGIN:-} =~ ^https://[a-zA-Z0-9.-]+$ ]]; then
    echo 'Set BACKROOM_ORIGIN=https://dashboard.example.com'; exit 1
  fi
  printf 'BR_LISTEN=127.0.0.1:8787\nBR_ORIGIN=%s\n' "$BACKROOM_ORIGIN" > "$etc/listen.env"
  python3 -I import.py "$etc"
  if [[ ${BACKROOM_BIND:-127.0.0.1:8787} != "127.0.0.1:8787" ]]; then
    echo 'Only loopback is supported; configure HTTPS via a reverse proxy.'; exit 1
  fi
else
  [[ -e $etc/users.json && -f /etc/systemd/system/backroom.service ]]
  ./manage.sh backup
  install -m 0755 "$dst/backroom" "$dst/previous"
  for unit in backroom.service backroom-helper.service; do
    install -m 0644 "/etc/systemd/system/$unit" "$dst/$unit.previous"
  done
fi
install -m 0755 backroom "$dst/new"
mv -f "$dst/new" "$dst/backroom"
install -m 0755 manage.sh import.py "$dst/"
install -m 0644 backroom.service backroom-helper.service /etc/systemd/system/
if [[ -f $etc/tls.key ]]; then
  sed -i '/^LoadCredential=links/a LoadCredential=tls.key:/etc/backroom/tls.key\nLoadCredential=tls.crt:/etc/backroom/tls.crt' /etc/systemd/system/backroom.service
fi
systemd-analyze verify /etc/systemd/system/backroom{,-helper}.service
systemctl daemon-reload
systemctl enable backroom-helper.service backroom.service
systemctl restart backroom-helper.service
systemctl restart backroom.service
sleep 2
if ! systemctl is-active --quiet backroom.service || ! systemctl is-active --quiet backroom-helper.service; then
  if [[ -x "$dst/previous" ]]; then ./manage.sh rollback; fi
  exit 1
fi
systemctl is-active backroom-helper backroom
