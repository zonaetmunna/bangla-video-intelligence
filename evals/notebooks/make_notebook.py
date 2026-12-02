"""Writes asr_benchmark.ipynb (nbformat 4). Edit this file, then run:

    .venv/bin/python notebooks/make_notebook.py

Keeping the notebook as generated code makes reviews and diffs easy.
"""

from __future__ import annotations

import json
from pathlib import Path

OUT = Path(__file__).with_name("asr_benchmark.ipynb")


def md(text: str) -> dict:
    return {
        "cell_type": "markdown",
        "metadata": {},
        "source": text.strip().splitlines(keepends=True),
    }


def code(text: str) -> dict:
    return {
        "cell_type": "code",
        "execution_count": None,
        "metadata": {},
        "outputs": [],
        "source": text.strip().splitlines(keepends=True),
    }


CELLS = [
    md(
        """
# Bangla ASR benchmark (BVI)

This notebook runs the BVI ASR benchmark on a **free Kaggle GPU** and saves the results.

- Cost: $0. Kaggle gives free GPU hours each week (verify your phone number, no card).
- Before you start: **Settings > Accelerator > GPU T4 x2 (or P100)** and **Settings > Internet > On**.
- It clones the project, installs the eval harness, transcribes each test set with each model,
  and writes `results/*.json` and `report.md` to `/kaggle/working/` (download them from the Output tab).
- We never re-host audio. Datasets are streamed from their source at run time.
- Licences: see `docs/DESIGN.md` section 6.1 and `evals/asr/datasets.yaml`.

Same decoding for all Whisper models: language `bn`, beam 5, temperature 0, no previous-text conditioning.
"""
    ),
    code(
        """
# Settings. Change these.
REPO_URL = "https://github.com/zonaetmunna/bangla-video-intelligence.git"  # TODO: your repo URL
BRANCH = "main"

# Models: (label, faster-whisper model id or local CTranslate2 folder)
MODELS = [
    ("whisper-large-v3-turbo", "large-v3-turbo"),
    # ("whisper-large-v3-turbo-bn", "/kaggle/working/whisper-large-v3-turbo-bn-ct2"),  # convert first, see below
]

# Datasets from evals/asr/datasets.yaml. Local sets use "lecture:<dir>" or "cv-local:<dir>".
DATASETS = ["fleurs-bn"]

LIMIT = 200          # None = full test split. Start small to check everything works.
HARDWARE = "Kaggle T4, float16"
WORK = "/kaggle/working"
"""
    ),
    code("!nvidia-smi || echo 'No GPU found: turn on the GPU accelerator in Settings.'"),
    code(
        """
import os
import subprocess
import sys

repo = os.path.join(WORK, "bvi")
if not os.path.isdir(repo):
    subprocess.run(["git", "clone", "--depth", "1", "--branch", BRANCH, REPO_URL, repo], check=True)
os.chdir(os.path.join(repo, "evals"))
print(os.getcwd())
"""
    ),
    code(
        """
# Kaggle images already have numpy and PyTorch. We add the small harness dependencies.
!pip install -q -r requirements.txt -r requirements-bench.txt
"""
    ),
    md(
        """
### Optional: convert the Bangla fine-tune to CTranslate2

`mozilla-ai/whisper-large-v3-turbo-bn` is a transformers checkpoint. faster-whisper needs a
CTranslate2 copy. Uncomment, run once, then add it to `MODELS` above.
Check the model card licence first.
"""
    ),
    code(
        """
# !pip install -q "transformers[torch]"
# !ct2-transformers-converter --model mozilla-ai/whisper-large-v3-turbo-bn \\
#     --output_dir /kaggle/working/whisper-large-v3-turbo-bn-ct2 --quantization float16 \\
#     --copy_files tokenizer.json preprocessor_config.json
"""
    ),
    code(
        """
results_dir = os.path.join(WORK, "results")
for label, model in MODELS:
    for dataset in DATASETS:
        cmd = [
            sys.executable, "-m", "bvi_evals", "asr", "run",
            "--dataset", dataset,
            "--backend", "faster-whisper",
            "--model", model,
            "--model-label", label,
            "--hardware", HARDWARE,
            "--out", results_dir,
            "--progress-every", "25",
        ]
        if LIMIT:
            cmd += ["--limit", str(LIMIT)]
        print(" ".join(cmd))
        done = subprocess.run(cmd)
        if done.returncode != 0:
            print(f"FAILED: {label} on {dataset} (exit {done.returncode})")
"""
    ),
    code(
        """
from IPython.display import Markdown, display

report = os.path.join(WORK, "report.md")
subprocess.run([sys.executable, "-m", "bvi_evals", "asr", "report",
                "--results", results_dir, "--out", report, "--ci"], check=True)
display(Markdown(open(report, encoding="utf-8").read()))
"""
    ),
    md(
        """
### Save

Download `results/` and `report.md` from the Output tab and copy them into
`evals/asr/results/` and `evals/asr/report.md` in the repo. Note the model ids in the results
files: the file name is `<model label>__<dataset>.json`.
"""
    ),
    code(
        """
import shutil

shutil.make_archive(os.path.join(WORK, "bvi-asr-results"), "zip", results_dir)
print("saved", os.path.join(WORK, "bvi-asr-results.zip"))
"""
    ),
]

NOTEBOOK = {
    "cells": CELLS,
    "metadata": {
        "kernelspec": {"display_name": "Python 3", "language": "python", "name": "python3"},
        "language_info": {"name": "python"},
        "kaggle": {"accelerator": "gpu", "isInternetEnabled": True},
    },
    "nbformat": 4,
    "nbformat_minor": 5,
}


def main() -> None:
    for i, cell in enumerate(NOTEBOOK["cells"]):
        cell["id"] = f"cell-{i:02d}"
    OUT.write_text(json.dumps(NOTEBOOK, ensure_ascii=False, indent=1) + "\n", encoding="utf-8")
    print(f"wrote {OUT}")


if __name__ == "__main__":
    main()
