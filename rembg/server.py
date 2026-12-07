"""Interner Bilddienst: Freistellung (u2net), SVG-Rasterung, Farbprofil nach sRGB.

Nur im internen Docker-Netz erreichbar, ohne öffentliche Ports.
"""
import io
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# Keine Telemetrie, muss vor dem Import von onnxruntime gesetzt sein
os.environ["ORT_DISABLE_TELEMETRY"] = "1"

import onnxruntime  # noqa: E402
import resvg_py  # noqa: E402
from PIL import Image, ImageChops, ImageCms  # noqa: E402
from rembg import new_session, remove  # noqa: E402

onnxruntime.disable_telemetry_events()

MAX_BODY = 48 * 1024 * 1024
MAX_SVG = 2 * 1024 * 1024
SVG_SIDE = 500
Image.MAX_IMAGE_PIXELS = 12_000_000

# Ein Bild nach dem anderen: begrenzt den Speicherbedarf
_lock = threading.Lock()
_session = None


def session():
    global _session
    if _session is None:
        # Modell explizit wählen: der rembg-Standard ist ein anderes, nicht im Image enthaltenes
        _session = new_session("u2net")
    return _session


def to_png(img: Image.Image) -> bytes:
    out = io.BytesIO()
    img.save(out, format="PNG")
    return out.getvalue()


def remove_background(data: bytes) -> bytes:
    """Ändert ausschließlich den Alphakanal, die Farbwerte bleiben exakt erhalten."""
    img = Image.open(io.BytesIO(data)).convert("RGBA")
    mask = remove(img.convert("RGB"), session=session(), only_mask=True).convert("L")
    img.putalpha(ImageChops.darker(img.getchannel("A"), mask))
    return to_png(img)


def normalize(data: bytes) -> bytes:
    """Rechnet ein eingebettetes ICC-Profil nach sRGB um."""
    img = Image.open(io.BytesIO(data))
    icc = img.info.get("icc_profile")
    alpha = None
    if img.mode in ("RGBA", "LA", "PA") or "transparency" in img.info:
        img = img.convert("RGBA")
        alpha = img.getchannel("A")
    if img.mode not in ("L", "CMYK"):
        img = img.convert("RGB")
    if icc:
        try:
            img = ImageCms.profileToProfile(
                img, ImageCms.ImageCmsProfile(io.BytesIO(icc)), ImageCms.createProfile("sRGB"), outputMode="RGB")
        except ImageCms.PyCMSError:
            pass  # unbrauchbares Profil: Werte als sRGB behandeln
    img = img.convert("RGB")
    if alpha is not None:
        img.putalpha(alpha)
    img.info.pop("icc_profile", None)
    return to_png(img)


def svg_to_png(data: bytes) -> bytes:
    """Rastert in ein 500er-Quadrat hinein, das Seitenverhältnis bleibt erhalten."""
    if len(data) > MAX_SVG:
        raise ValueError("SVG zu groß")
    return bytes(resvg_py.svg_to_bytes(svg_string=data.decode("utf-8-sig"), width=SVG_SIDE, height=SVG_SIDE))


ROUTES = {"/remove": remove_background, "/normalize": normalize, "/svg2png": svg_to_png}


class Handler(BaseHTTPRequestHandler):
    timeout = 60

    def log_message(self, *args):  # kein Zugriffslog
        pass

    def reply(self, status: int, body: bytes, content_type: str = "text/plain"):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/health":
            self.reply(200, b"ok")
        else:
            self.reply(404, b"nicht gefunden")

    def do_POST(self):
        action = ROUTES.get(self.path)
        length = int(self.headers.get("Content-Length") or 0)
        if action is None:
            return self.reply(404, b"nicht gefunden")
        if not 0 < length <= MAX_BODY:
            return self.reply(413, b"ungueltige Groesse")
        data = self.rfile.read(length)
        try:
            with _lock:
                result = action(data)
        except Exception as error:  # Meldung ohne Bildinhalte
            print(f"Fehler bei {self.path}: {type(error).__name__}", flush=True)
            return self.reply(422, b"Verarbeitung fehlgeschlagen")
        self.reply(200, result, "image/png")


if __name__ == "__main__":
    session()  # Modell beim Start laden, damit Fehler sofort auffallen
    print("Bilddienst bereit", flush=True)
    ThreadingHTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
