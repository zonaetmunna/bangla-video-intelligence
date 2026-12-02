# CPU image for the inference service. No CUDA, no PyTorch: faster-whisper runs on
# CTranslate2 and decodes audio with PyAV (no ffmpeg binary needed).
# python:3.12-slim is used on purpose: it has wheels for every optional backend we may add
# later (NeMo for IndicConformer, PyTorch for sentence-transformers). The code also runs on 3.14.
FROM python:3.12-slim

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    MODELS_DIR=/models \
    ASR_DEVICE=cpu \
    ASR_COMPUTE_TYPE=int8

RUN useradd -m -u 10001 bvi && mkdir -p /models && chown bvi /models
WORKDIR /app

COPY requirements-runtime.txt .
RUN pip install -r requirements-runtime.txt

# Shared Bangla text package (normaliser + WebVTT writer), installed as a normal package.
COPY libs/bvi-text /tmp/bvi-text
RUN pip install /tmp/bvi-text && rm -rf /tmp/bvi-text

COPY app ./app
USER bvi
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
    CMD python -c "import urllib.request,sys; sys.exit(0 if urllib.request.urlopen('http://127.0.0.1:8000/health', timeout=4).status == 200 else 1)"
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
