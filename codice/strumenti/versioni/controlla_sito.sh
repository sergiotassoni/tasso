#!/bin/sh
# Controllo del sito PRIMA di ogni push (P5, E10, A10, C6B-10). Uso: sh controlla_sito.sh /percorso/docs
# Si ferma (uscita 1) se manca qualcosa del sito vero di main o se ci sono testi vecchi.
D=${1:-docs}
male=0
no() { echo "NO: $1" >&2; male=1; }
grep -q 'name="msvalidate.01"' "$D/index.html" || no "manca il tag di Bing (msvalidate.01) in index.html: è il sito vecchio 3.3.1?"
for f in google2236813e1b4cbe64.html js/conta.js termini.html en/terms.html llms.txt llms-full.txt tutto-su-tasso.html en/all-about-tasso.html sitemap.xml; do
  [ -f "$D/$f" ] || no "manca $f"
done
grep -qi telecomando "$D/index.html" || no "index.html non parla del Telecomando: è il sito vecchio?"
n=$(grep -rlE "60 secondi|60 seconds|minuti e mezzo|2\.5 minutes" "$D" | wc -l)
[ "$n" = 0 ] || no "testi vecchi del Test Boost (60 secondi / 2 minuti e mezzo) in $n file"
if [ -n "$2" ]; then   # versione attesa, es. 3.3.3
  grep -q "Tasso $2" "$D/index.html" || no "index.html non dice Tasso $2"
  v=$(grep -o 'Tasso 3\.[0-9]\.[0-9]' "$D/index.html" "$D/en/index.html" | grep -v "Tasso $2" | sort -u)
  [ -z "$v" ] || echo "ATTENZIONE, altre versioni citate (controlla che siano storia): $v" >&2
fi
[ $male = 0 ] && echo "SITO OK"
exit $male
