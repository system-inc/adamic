"""Print the seven acceptance results. Missing evidence counts as FAIL."""
import json
from pathlib import Path

root = Path(__file__).resolve().parent
checks = (
    "Helper lowering and first stops",
    "Stock-checker overload census",
    "Whole-lane identity observation and copying lane",
    "Alias-restoring mutant",
    "Stock build and bundled declaration comparison",
    "Go lane suite and full apply",
    "Diff-selected gates",
)

if __name__ == "__main__":
    for index, check in enumerate(checks, 1):
        record = root / f"proof-{index}.json"
        result = json.loads(record.read_text()) if record.exists() else {}
        status = "PASS" if result.get("pass") is True else "FAIL"
        print(f"{status} {index}. {check} — {result.get('evidence', 'pending')}")
