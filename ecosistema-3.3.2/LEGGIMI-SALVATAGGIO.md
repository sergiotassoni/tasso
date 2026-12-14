# Salvataggio del codice dell'ecosistema Tasso 3.3.2 (14/12/2026)

Copia esatta dei sorgenti usati per la versione pubblicata il 13/12/2026:

- `../codice` — Tasso 3.3.2 (commit locale 53ea43d "Tasso 3.3.2: codice"; Tasso.exe firmato sha256 dc839338…)
- `Installatore-3.3.2` — TassoSetup 3.3.2 con correzione WebView2 (build "3.3.2.1"), lo stesso codice compilato con `-tags disinstallatore` dà "Disinstalla Tasso.exe" (firmato bc960e36…). TassoSetup.exe pubblicato e firmato: sha256 27f539c0b7de124cb635449d8cbac5bbed3e485e97e111b41e89391eafa33f96. Prima di ripubblicare rifare sempre `strumenti/prepara` (dist/ e pacco/file/ non sono salvati qui).
- `correzione-webview.patch` — la correzione WebView2 del 13/12 rispetto all'installatore 3.3.1.
- `TassoZip-1.3.5` (TassoZip.exe firmato cf3fea25…) e `TassoPDF-1.1.5` (TassoPDF.exe firmato 75acc981…).

Esclusi apposta: exe e cartelle di build (dist/, build/, pubblicare/, pacco/file/): si rifanno con compila.sh / strumenti/prepara e si firmano a mano.
Nessuna password, PIN o codice di accesso è in questi file.
