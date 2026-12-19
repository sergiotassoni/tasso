#!/bin/sh
# A8-6: rifà dist/Manuale_Tasso.pdf e dist/Manual_Tasso_EN.pdf da una copia pulita del codice.
# Serve Python 3 con reportlab (pip install reportlab). Caratteri Poppins (OFL) in manuale/caratteri,
# logo = assets/tasso.png (256x256, lo stesso di prima).
set -e
cd "$(dirname "$0")"
export TASSO_FONTS="$(pwd)/caratteri"
python3 -I make_manual.py ../dist/Manuale_Tasso.pdf ../assets/tasso.png
python3 -I make_manual_en.py ../dist/Manual_Tasso_EN.pdf ../assets/tasso.png
ls -l ../dist/Manuale_Tasso.pdf ../dist/Manual_Tasso_EN.pdf
