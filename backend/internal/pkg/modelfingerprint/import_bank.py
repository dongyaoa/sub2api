"""Import the scoring data from a checked-out Dubias release (Python 3.14+)."""

import json
import sys
from compression import zstd
from pathlib import Path

source = Path(sys.argv[1])
dest = Path(__file__).parent
bank = json.loads((source / "data/unified_bank.json").read_bytes())
# The SDK's offline reader only needs these fields and validates their
# order, sample counts and build timestamp against the trained detector.
fields = ("id", "display_name", "family", "family_name", "response_count")
models = [{key: model[key] for key in fields} for model in bank["models"]]
catalog = {"built_at": bank["built_at"], "models": models}
detector = (source / "data/shared_detector.bin").read_bytes()
(dest / "shared_detector.bin.zst").write_bytes(zstd.compress(detector, level=15))
(dest / "bank.json").write_text(json.dumps(catalog, indent=2) + "\n", encoding="utf-8", newline="\n")
(dest / "LICENSE").write_bytes((source / "LICENSE").read_bytes())
print(bank["built_at"], len(models), sum(m["response_count"] for m in models))
