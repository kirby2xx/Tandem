#!/bin/sh
# Builds the version named in main.go into download/. Commit and push the result to release it.
set -e
cd "$(dirname "$0")"
V=$(sed -n 's/^var appVersion = "\(.*\)"/\1/p' main.go)
grep -q "VERSION \"$V\"" setup.nsi || { echo "setup.nsi has a different version from main.go ($V)"; exit 1; }
GOFLAGS=-mod=vendor GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o Tandem.exe .
mkdir -p download; rm -f download/Tandem-[0-9]*.exe
makensis -V2 -DOUT="$PWD/download/Tandem-Setup.exe" setup.nsi
cp Tandem.exe "download/Tandem-$V.exe"
printf '{\n  "version": "%s",\n  "file": "Tandem-%s.exe",\n  "sha256": "%s"\n}\n' "$V" "$V" "$(sha256sum Tandem.exe | cut -d' ' -f1)" > download/latest.json
cat download/latest.json
