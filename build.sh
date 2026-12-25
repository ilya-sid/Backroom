#!/bin/bash
set -euo pipefail
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64 COPYFILE_DISABLE=1
go vet ./...
mkdir -p dist/backroom-linux-amd64
go build -trimpath -ldflags="-s -w" -o dist/backroom .
cp dist/backroom deploy/{backroom.service,backroom-helper.service,install.sh,manage.sh,import.py} dist/backroom-linux-amd64/
cp README.md LICENSE dist/backroom-linux-amd64/
mkdir -p dist/backroom-linux-amd64/docs
cp docs/*.md web/{OFL,LUCIDE}.txt docs/X-SYS.txt dist/backroom-linux-amd64/docs/
cd dist/backroom-linux-amd64
chmod 755 install.sh manage.sh backroom
shasum -a 256 backroom LICENSE *.service *.sh *.py > SHA256SUMS
cd ..
if [[ $(uname) == Darwin ]]; then
  tar --no-xattrs --no-mac-metadata -czf backroom-linux-amd64.tar.gz backroom-linux-amd64
else
  tar -czf backroom-linux-amd64.tar.gz backroom-linux-amd64
fi
shasum -a 256 backroom-linux-amd64.tar.gz > backroom-linux-amd64.tar.gz.sha256
