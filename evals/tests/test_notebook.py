import json

from bvi_evals.paths import EVALS_DIR

NB = EVALS_DIR / "notebooks" / "asr_benchmark.ipynb"


def test_notebook_is_valid_nbformat4() -> None:
    nb = json.loads(NB.read_text(encoding="utf-8"))
    assert nb["nbformat"] == 4 and nb["nbformat_minor"] >= 4
    assert nb["metadata"]["kernelspec"]["language"] == "python"
    ids = set()
    for cell in nb["cells"]:
        assert cell["cell_type"] in ("markdown", "code")
        assert isinstance(cell["source"], list) and all(isinstance(s, str) for s in cell["source"])
        assert isinstance(cell["metadata"], dict)
        ids.add(cell["id"])
        if cell["cell_type"] == "code":
            assert cell["outputs"] == [] and cell["execution_count"] is None
    assert len(ids) == len(nb["cells"])


def test_notebook_code_cells_compile() -> None:
    nb = json.loads(NB.read_text(encoding="utf-8"))
    for cell in nb["cells"]:
        if cell["cell_type"] != "code":
            continue
        src = "".join(line for line in cell["source"] if not line.lstrip().startswith("!"))
        compile(src, f"cell-{cell['id']}", "exec")


def test_notebook_uses_the_cli() -> None:
    nb = json.loads(NB.read_text(encoding="utf-8"))
    text = "".join("".join(c["source"]) for c in nb["cells"])
    assert '"bvi_evals", "asr", "run"' in text and "requirements-bench.txt" in text


def test_notebook_is_up_to_date_with_generator() -> None:
    import runpy

    ns = runpy.run_path(str(EVALS_DIR / "notebooks" / "make_notebook.py"), run_name="not_main")
    expected = ns["NOTEBOOK"]
    for i, cell in enumerate(expected["cells"]):
        cell["id"] = f"cell-{i:02d}"
    assert json.loads(NB.read_text(encoding="utf-8")) == expected
