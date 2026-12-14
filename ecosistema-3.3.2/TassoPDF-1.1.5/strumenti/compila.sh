#!/bin/sh
# Tasso PDF - compila dist/TassoPDF.exe per Windows a 64 bit (senza internet: dipendenze in third_party).
# Uso: strumenti/compila.sh   (serve Go 1.26 nel PATH)
set -e
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=mod
go test -count=1 .
go vet .
GOOS=windows GOARCH=amd64 go vet .
# -buildvcs=false (giro 6): l'impronta dell'exe non dipende dalla cartella git (con .git Go ci scrive
# revisione e "modificato"); la versione resta quella delle risorse (rsrc_windows_amd64.syso) e del codice.
GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags "-H windowsgui -s -w" -o dist/TassoPDF.exe .
# checksum PE (Go lo lascia a 0; alcuni antivirus lo guardano): dopo go build, PRIMA della firma
go run ./strumenti/pe-checksum dist/TassoPDF.exe
cp LEGGIMI.txt LICENSE LICENZE.txt dist/ 2>/dev/null || true
ls -la dist/TassoPDF.exe
# icona e manifest: rsrc_windows_amd64.syso, si rifà con strumenti/risorse.sh.
# Controllo: l'exe contiene la nuova icona (byte per byte) e il manifest asInvoker.
if [ -d ../strumenti/risorse ]; then
  (cd ../strumenti/risorse && go run . controlla -exe "$OLDPWD/dist/TassoPDF.exe" -ico "$OLDPWD/risorse/TassoPDF.ico" -livello asInvoker)
fi
