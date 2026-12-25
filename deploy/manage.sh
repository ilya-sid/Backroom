#!/bin/bash
set -euo pipefail
umask 077
[[ $EUID == 0 ]]
dst=/usr/local/lib/backroom
case "${1:-}" in
backup)
  file="/var/backups/backroom-$(date +%Y%m%d-%H%M%S).tar.gz"
  tar -C / -czf "$file" etc/backroom var/lib/backroom usr/local/lib/backroom etc/systemd/system/backroom{,-helper}.service
  tar -tzf "$file" >/dev/null
  echo "$file";;
rollback)
  [[ -x "$dst/previous" ]]
  install -m 0755 "$dst/previous" "$dst/rollback"
  mv -f "$dst/rollback" "$dst/backroom"
  for unit in backroom.service backroom-helper.service; do
    install -m 0644 "$dst/$unit.previous" "/etc/systemd/system/$unit"
  done
  systemctl daemon-reload
  systemctl restart backroom-helper backroom;;
password)
  [[ ${2:-admin} == admin ]] || { echo 'Доступна только учётная запись admin'; exit 2; }
  read -rsp 'Пароль (от 12 символов) ' p; echo
  printf '%s\n' "$p" | "$dst/backroom" password admin
  rm -f /var/lib/backroom/admin.json
  rm -f /var/lib/backroom/sessions.json
  systemctl restart backroom;;
import)
  "$dst/manage.sh" backup
  python3 -I "$dst/import.py" /etc/backroom
  systemctl restart backroom;;
uninstall)
  "$dst/manage.sh" backup
  systemctl disable --now backroom.service backroom-helper.service
  rm -f /etc/systemd/system/backroom{,-helper}.service
  systemctl daemon-reload
  rm -f "$dst"/{backroom,previous,manage.sh,import.py,backroom.service.previous,backroom-helper.service.previous}
  rmdir "$dst";;
*) echo 'backup | rollback | import | password [admin] | uninstall'; exit 2;;
esac
