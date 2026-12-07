#!/usr/bin/env python3
"""Entfernt den Hintergrund eines Bildes. Aufruf: rembg-remove.py <eingabe> <ausgabe>"""
import os
import sys

# Keine Telemetrie (Datensparsamkeit), muss vor dem Import gesetzt sein
os.environ["ORT_DISABLE_TELEMETRY"] = "1"

# Numba braucht ein beschreibbares Cache-Verzeichnis. Im Image ist es vorkompiliert.
cache = "/opt/rembg/numba"
if not os.access(cache, os.W_OK) or os.getuid() == 0:
    cache = f"/tmp/numba-{os.getuid()}"
os.environ["NUMBA_CACHE_DIR"] = cache

from rembg import new_session, remove  # noqa: E402

with open(sys.argv[1], "rb") as f:
    data = f.read()

# Modell explizit wählen: der rembg-Standard ist ein anderes, nicht im Image enthaltenes
result = remove(data, session=new_session("u2net"))

with open(sys.argv[2], "wb") as f:
    f.write(result)
