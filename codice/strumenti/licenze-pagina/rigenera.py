#!/usr/bin/env python3
# Rimette in ui/index.html (pagina "Licenze dei componenti") il testo di dist/LICENZE.txt e
# dist/LICENSES.txt, come vuole i18n/lingue_test.go (TestLicenzeNellaFinestra).
# Uso (dalla cartella codice): python3 -I strumenti/licenze-pagina/rigenera.py [--controlla]
import json, sys
INIZIO = "<script>(function(){var L="
FINE = ";function f(){"
def testo(p):
    t = open(p, encoding="utf-8").read()
    return t.lstrip("\ufeff").replace("\r\n", "\n").strip("\n")
L = {"it": testo("dist/LICENZE.txt"), "en": testo("dist/LICENSES.txt")}
s = open("ui/index.html", encoding="utf-8").read()
i = s.index(INIZIO) + len(INIZIO)
j = s.index(FINE, i)
vecchio = json.loads(s[i:j])
if vecchio == L:
    print("licenze in index.html già uguali a dist/")
    sys.exit(0)
if "--controlla" in sys.argv:
    print("licenze in index.html DIVERSE da dist/: rilancia senza --controlla")
    sys.exit(1)
# stesso modo di scrivere di prima: caratteri non ASCII come sono, "</" mai dentro uno <script>
nuovo = json.dumps(L, ensure_ascii=False).replace("</", "<\\/")
s = s[:i] + nuovo + s[j:]
open("ui/index.html", "w", encoding="utf-8").write(s)
print("index.html aggiornato: %+d byte" % (len(nuovo.encode()) - len(json.dumps(vecchio, ensure_ascii=False).replace("</", "<\\/").encode())))
