"""Print follow-up results from the archived proof artifacts."""
import gzip
import json
from pathlib import Path

root = Path(__file__).resolve().parent

def read(name):
    path = root / name
    if not path.exists():
        return ""
    if name.endswith(".gz"):
        with gzip.open(path, "rt") as stream:
            return stream.read()
    return path.read_text()

def verdict(completed, description, artifact):
    status = "PASS" if completed else "FAIL"
    print(f"{status} {description} ({artifact})")

gate_selection = json.loads(read("gates.json"))
verdict(gate_selection["head"] == "c5299a8d3d73a6a95abd90004d0d64be2b8c4db8",
        "Landing candidate and amended ruling", "REPORT.md")
for mode in ("factory", "entry", "directory"):
    summary = read(f"{mode}-compare.txt")
    complete = read(f"{mode}-compare.exit").strip() == "0" and "units newly stopping: 0" in summary
    verdict(complete, f"{mode} census pair", f"{mode}-compare.txt")
    for line in summary.splitlines():
        if line.startswith(("  units newly stopping:", "  units cleared:", "  units whose first stop moved:")):
            print(line)
identity = read("identity-counts.json")
oracle = read("identity-oracle.json")
whole_identity = False
if identity and oracle:
    measured = json.loads(oracle)
    whole_identity = (
        measured["counts"] == {"passing": 106366, "failing": 1, "pending": 0}
        and measured["phases"]["tests"]["exit"] == 1
        and json.loads(identity)["identityCandidates"] == 0
    )
verdict(whole_identity, "Identity premise over the whole baseline oracle", "identity-counts.json")
verdict(read("copy-lane.exit").strip() == "0", "Whole copying oracle", "copy-lane-report.json")
verdict("--- PASS: TestProduct_Stage3AdaptedTree" in read("product.log.gz"),
        "Adapted-tree product", "product.log.gz")
verdict(read("after-apply.log.gz").splitlines()[-1:] == ["/workspace/scratch/filter-copy-3/after"],
        "Whole head apply", "after-apply.log.gz")
verdict(bool(read("go-lane.log.gz")) and not any(
    line.startswith("FAIL") for line in read("go-lane.log.gz").splitlines()), "Whole Go lane suite", "go-lane.log.gz")
