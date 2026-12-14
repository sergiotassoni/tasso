#!/bin/sh
# Compila dist/TassoSetup.exe (Windows 64 bit) anche da Linux, senza internet, con lo STESSO Go
# di Tasso, Tasso Zip e Tasso PDF (1.26, in ../toolchain/go1.26). Prima vanno compilati Tasso Zip
# e Tasso PDF (i loro dist/).
#
# Prova (niente firme):
#     TASSO_EXE=/percorso/Tasso.exe ./compila.sh
# Uscita vera (vedi /home/claude/collaudo-finale/firma-ordine.md):
#     ./compila.sh disinstallatore                 -> build/Disinstalla Tasso.exe, da firmare
#     FIRMA=si TASSO_EXE=Tasso-firmato.exe DISINSTALLA_EXE="build/Disinstalla Tasso.exe" ./compila.sh
#     (la versione si legge da main.go di Tasso: TASSO_SRC=/percorso/codice se non è ../../tasso/codice)
#     (firmare dist/TassoSetup.exe, poi: go run ./strumenti/impronta)
# Con FIRMA=si si ferma se Tasso.exe, TassoZip.exe, TassoPDF.exe o il disinstallatore non sono firmati.
set -e
cd "$(dirname "$0")"
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off GOFLAGS=-mod=mod
GO=${GO:-../toolchain/go1.26/bin/go}
if [ ! -x "$GO" ]; then
  echo "Manca Go 1.26 in $GO (lo stesso di Tasso, Zip e PDF): impostalo con GO=/percorso/bin/go" >&2
  exit 1
fi
GO="$(cd "$(dirname "$GO")" && pwd)/$(basename "$GO")"   # assoluto: sotto si cambia cartella
case "$($GO version)" in
  *go1.26*) ;;
  *) echo "Serve Go 1.26 (come Tasso, Zip e PDF), non: $($GO version)" >&2; exit 1 ;;
esac
export PATH="$(dirname "$GO"):$PATH"   # anche "go run" dentro strumenti usa lo stesso Go

LDF="-H windowsgui -s -w"
mkdir -p build dist
# Collaudo 3.3.2 (E-01): la versione viene da main.go di Tasso (const appVersion), MAI dal file VERSION
# del sito (fino alla pubblicazione dice la versione vecchia: TassoSetup.sha256 direbbe "tasso 3.3.1"
# e nessuna 3.3.1 vedrebbe l'aggiornamento). TASSO_SRC = cartella del codice di Tasso (con main.go).
TASSO_SRC=${TASSO_SRC:-../../tasso/codice}
VER_MAIN=$(sed -n 's/^const appVersion = "\([0-9.]*\)".*/\1/p' "$TASSO_SRC/main.go" 2>/dev/null | head -1)
if [ -z "$VER_MAIN" ]; then
  echo "Non trovo appVersion in $TASSO_SRC/main.go: imposta TASSO_SRC=/percorso/del/codice/di/Tasso" >&2
  exit 1
fi
if [ -n "$TASSO_VER" ] && [ "$TASSO_VER" != "$VER_MAIN" ]; then
  echo "TASSO_VER=$TASSO_VER ma main.go ($TASSO_SRC) dice $VER_MAIN: la versione si prende solo da main.go" >&2
  exit 1
fi
TASSO_VER=$VER_MAIN
ECO_VER=${ECO_VER:-$TASSO_VER}
if [ "$ECO_VER" != "$TASSO_VER" ]; then
  echo "ECO_VER=$ECO_VER diverso da appVersion $TASSO_VER: l'installatore deve avere la versione di Tasso" >&2
  exit 1
fi
# versione_exe <exe>: la versione scritta dentro Tasso.exe (TASSO-VERSIONE=x;, version.go di Tasso)
versione_exe() {
  LC_ALL=C grep -ao 'TASSO-VERSIONE=[0-9.][0-9.]*;' "$1" | sed 's/TASSO-VERSIONE=//; s/;//' | sort -u
}

# icona (Tasso Gaming, con gli occhi) + manifest requireAdministrator + versione. Lo stesso codice
# fa due exe, ognuno con il suo nome nelle Proprietà (OriginalFilename): le due risorse stanno in
# due pacchetti salvati nel repository (risorse/setup e risorse/disinstalla, scelti dal tag
# disinstallatore). Si rifanno a ogni compilazione, ma escono identiche a quelle salvate: la build
# non modifica niente e i due exe risultano puliti (vcs.modified=false, niente "+dirty").
# risorse <descrizione> <nome-file> <cartella>
QUI="$(pwd)"
risorse() {
  (cd ../strumenti/risorse && $GO run . crea -ico "$QUI/../icone/gaming/definitiva/tasso-gaming.ico" \
    -manifest "$QUI/setup.manifest" -o "$QUI/risorse/$3/rsrc_windows_amd64.syso" -versione "$ECO_VER" \
    -prodotto "Tasso Setup" -descrizione "$1" -azienda "Sergio Tassoni" -copyright "© 2026 Sergio Tassoni" -file "$2")
}
# pulito <exe>: si ferma se l'exe risulta compilato da file modificati (per esempio con ECO_VER
# diversa da quella delle risorse salvate: allora vanno salvate nel repository e si ricompila).
pulito() {
  if $GO version -m "$1" | grep -q 'vcs.modified=true'; then
    echo "$1 risulta compilato da file modificati (vcs.modified=true): salva le modifiche (git status) e ricompila." >&2
    git status --short >&2
    exit 1
  fi
}

# solo il disinstallatore (da firmare prima di metterlo dentro l'installatore)
if [ "$1" = "disinstallatore" ]; then
  GOOS=windows GOARCH=amd64 $GO vet -tags disinstallatore .
  risorse "Disinstalla Tasso" "Disinstalla Tasso.exe" disinstalla
  GOOS=windows GOARCH=amd64 $GO build -tags disinstallatore -trimpath -ldflags "$LDF" -o "build/Disinstalla Tasso.exe" .
  pulito "build/Disinstalla Tasso.exe"
  $GO run ./strumenti/pe-checksum "build/Disinstalla Tasso.exe"   # checksum PE, prima della firma
  ls -l "build/Disinstalla Tasso.exe"
  echo "Adesso firma build/Disinstalla Tasso.exe, poi rilancia con DISINSTALLA_EXE=\"build/Disinstalla Tasso.exe\"."
  exit 0
fi

if [ -z "$TASSO_EXE" ] || [ ! -f "$TASSO_EXE" ]; then
  echo "TASSO_EXE: indica il Tasso.exe da mettere dentro (per l'uscita vera quello FIRMATO)" >&2
  exit 1
fi
# E-01: Tasso.exe deve avere dentro proprio la versione di main.go (una sola)
DENTRO=$(versione_exe "$TASSO_EXE")
if [ "$DENTRO" != "$TASSO_VER" ]; then
  echo "Dentro $TASSO_EXE c'è la versione '$DENTRO', ma main.go dice $TASSO_VER: ricompila Tasso o controlla TASSO_SRC" >&2
  exit 1
fi
ZIP_VER=$(sed -n 's/^const Versione = "\(.*\)"/\1/p' ../tassozip/main_windows.go)
PDF_VER=$(sed -n 's/^const versione = "\(.*\)"/\1/p' ../tassopdf/app.go)

$GO vet ./...
GOOS=windows GOARCH=amd64 $GO vet ./...
GOOS=windows GOARCH=amd64 $GO vet -tags disinstallatore .
$GO test -count=1 ./...

# 1. il disinstallatore (stesso codice, senza i programmi dentro): già firmato, o lo compilo adesso
if [ -n "$DISINSTALLA_EXE" ]; then
  DISINST="$DISINSTALLA_EXE"
else
  risorse "Disinstalla Tasso" "Disinstalla Tasso.exe" disinstalla
  GOOS=windows GOARCH=amd64 $GO build -tags disinstallatore -trimpath -ldflags "$LDF" -o "build/Disinstalla Tasso.exe" .
  pulito "build/Disinstalla Tasso.exe"
  $GO run ./strumenti/pe-checksum "build/Disinstalla Tasso.exe"   # checksum PE, prima della firma
  DISINST="build/Disinstalla Tasso.exe"
fi
if [ "$FIRMA" = "si" ]; then
  $GO run ./strumenti/firmato "$TASSO_EXE" "$DISINST" ../tassozip/dist/TassoZip.exe ../tassopdf/dist/TassoPDF.exe
else
  echo "ATTENZIONE: installatore di PROVA (FIRMA=si non impostato): non pubblicarlo." >&2
fi
# 2. i programmi da incorporare, con le impronte SHA-256 (dei file già firmati)
$GO run ./strumenti/prepara -versione "$ECO_VER" \
  -tasso "$TASSO_EXE" -tasso-versione "$TASSO_VER" -tasso-licenza ../../tasso/LICENSE -tasso-avvisi ../../tasso/codice/dist \
  -zip-dir ../tassozip -zip-versione "$ZIP_VER" -pdf-dir ../tassopdf -pdf-versione "$PDF_VER" \
  -disinstalla "$DISINST" $( [ "$FIRMA" = "si" ] && echo -rilascio )
# 3. l'installatore (con la sua risorsa: nome TassoSetup.exe)
risorse "Tasso Setup" TassoSetup.exe setup
GOOS=windows GOARCH=amd64 $GO build -trimpath -ldflags "$LDF" -o dist/TassoSetup.exe .
pulito dist/TassoSetup.exe
$GO run ./strumenti/pe-checksum dist/TassoSetup.exe   # checksum PE, prima della firma
(cd ../strumenti/risorse && $GO run . controlla -exe "$QUI/dist/TassoSetup.exe" -ico "$QUI/../icone/gaming/definitiva/tasso-gaming.ico" -livello requireAdministrator)
# 4. TassoSetup.sha256 per l'aggiornamento da Tasso (DOPO la firma di TassoSetup.exe va rifatto:
#    go run ./strumenti/impronta)
$GO run ./strumenti/impronta
# E-01: il manifesto deve dire proprio "tasso <appVersion>", se no le versioni installate non si aggiornano
if ! grep -q "^tasso $TASSO_VER\b" dist/TassoSetup.sha256; then
  echo "dist/TassoSetup.sha256 non contiene la riga 'tasso $TASSO_VER':" >&2
  cat dist/TassoSetup.sha256 >&2
  exit 1
fi
$GO version -m dist/TassoSetup.exe | head -1
ls -l dist/TassoSetup.exe dist/TassoSetup.sha256
