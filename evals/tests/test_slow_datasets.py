"""Real downloads. Skipped by default (see addopts in pyproject.toml).

Run by hand with: .venv/bin/pytest -m "slow and network" tests/test_slow_datasets.py
Needs: pip install -r requirements-bench.txt
"""

from itertools import islice

import pytest

from bvi_evals.asr import data


@pytest.mark.slow
@pytest.mark.network
def test_fleurs_streams_two_utterances() -> None:
    pytest.importorskip("datasets")
    spec = data.load_registry()["fleurs-bn"]
    utts = list(islice(data.load_hf(spec), 2))
    assert len(utts) == 2
    assert utts[0].sampling_rate == 16000 and utts[0].reference
