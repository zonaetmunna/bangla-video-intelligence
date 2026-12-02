# CPU image. Every light dependency has wheels for Python 3.14 (checked 2026-12-02).
# Fallback if a future dependency has no 3.14 wheel: change the base to python:3.12-slim.
FROM python:3.14-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 MODELS_DIR=/models
RUN useradd -m -u 10001 bvi && mkdir -p /models && chown bvi /models
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
COPY app ./app
USER bvi
EXPOSE 8000
CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
