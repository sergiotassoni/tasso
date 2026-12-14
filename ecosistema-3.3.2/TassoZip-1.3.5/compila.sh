#!/bin/sh
# Compila Tasso Zip per Windows 64 bit (anche da Linux), senza internet.
# Le librerie sono in third_party/ (vedi go.mod). Serve Go 1.25 o più nuovo.
set -e
cd "$(dirname "$0")"
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=mod
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
mkdir -p dist
# rsrc_windows_amd64.syso contiene icona e manifest (asInvoker: niente amministratore).
# Per rifarlo (anche versione e nome prodotto): ./risorse.sh  (usa ../strumenti/risorse)
# -buildvcs=false (giro 6): l'impronta dell'exe non dipende dalla cartella git (con .git Go ci scrive
# revisione e "modificato"); la versione resta quella delle risorse (rsrc_windows_amd64.syso) e del codice.
GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags "-H windowsgui -s -w" -o dist/TassoZip.exe .
# checksum PE (Go lo lascia a 0; alcuni antivirus lo guardano): dopo go build, PRIMA della firma
go run ./strumenti/pe-checksum dist/TassoZip.exe
# Licenze accanto all'exe (le licenze dei componenti chiedono che accompagnino anche il programma
# compilato; sono anche dentro l'exe, link "Licenze" in basso nella finestra).
cp LICENSE LICENZE.txt LEGGIMI.txt dist/
ls -l dist/
# controllo: l'exe contiene la nuova icona (byte per byte) e il manifest asInvoker
if [ -d ../strumenti/risorse ]; then
  (cd ../strumenti/risorse && go run . controlla -exe "$OLDPWD/dist/TassoZip.exe" -ico "$OLDPWD/assets/tasso.ico" -livello asInvoker)
fi
