# syntax=docker/dockerfile:1
FROM python:3.12-slim AS build
COPY requirements.txt /tmp/
RUN python -m venv /venv && /venv/bin/pip install --no-cache-dir -r /tmp/requirements.txt

# u2net fest ins Image, mit Prüfsumme
FROM python:3.12-slim AS model
ADD --checksum=sha256:8d10d2f3bb75ae3b6d527c77944fc5e7dcd94b29809d47a739a7a728a912b491 \
    https://github.com/danielgatis/rembg/releases/download/v0.0.0/u2net.onnx /u2net.onnx

FROM python:3.12-slim
ENV U2NET_HOME=/opt/models \
    NUMBA_CACHE_DIR=/opt/numba \
    ORT_DISABLE_TELEMETRY=1 \
    PYTHONUNBUFFERED=1
# Schriften für SVG-Logos mit Text
RUN apt-get update && apt-get install -y --no-install-recommends fonts-dejavu-core && rm -rf /var/lib/apt/lists/*
RUN useradd --system --uid 10001 --no-create-home rembg
COPY --from=build /venv /venv
COPY --from=model --chmod=0755 /u2net.onnx /opt/models/models/u2net/u2net.onnx
WORKDIR /app
COPY server.py .
# Testlauf: kompiliert den Numba-Cache vor und beweist, dass nichts nachgeladen werden muss
RUN install -d -o rembg /opt/numba
USER rembg
RUN ["/venv/bin/python", "-c", "import io, server; from PIL import Image; b = io.BytesIO(); Image.new('RGB', (64, 64)).save(b, 'PNG'); assert server.remove_background(b.getvalue())"]
EXPOSE 8000
HEALTHCHECK --interval=15s --timeout=5s --start-period=60s --retries=4 \
    CMD ["/venv/bin/python", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/health', timeout=4)"]
CMD ["/venv/bin/python", "server.py"]
