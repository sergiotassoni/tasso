#!/bin/sh
# Compila Tasso Cattura per Windows 64 bit (anche da Linux), senza internet.
# Le librerie sono in third_party/ (vedi go.mod). Serve Go 1.25 o più nuovo.
set -e
cd "$(dirname "$0")"
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=mod
test -z "$(gofmt -l $(ls -d */ | grep -v third_party) *.go)"
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
mkdir -p dist
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o dist/TassoCattura.exe .
cp LICENSE LICENZE.txt LEGGIMI.txt dist/
ls -l dist/
if [ -d ../strumenti/risorse ]; then
  (cd ../strumenti/risorse && go run . controlla -exe "$OLDPWD/dist/TassoCattura.exe" -ico "$OLDPWD/assets/tasso-cattura.ico" -livello asInvoker)
fi
