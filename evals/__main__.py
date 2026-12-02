"""``python -m evals`` (run from the repo root).

The real package is ``bvi_evals``. This file only puts ``evals/`` on the import
path and starts the same CLI.
"""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))

from bvi_evals.cli import main  # noqa: E402

raise SystemExit(main())
