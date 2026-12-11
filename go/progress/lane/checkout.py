"""The checkout the lane runs in, found from the lane's own path, and stage3 in it: apply.sh, caches.py, the
adaptations and the stock TypeScript installs. The lane reaches them by their path from the checkout, never by its own
depth below it, so none of its files says where it sits, and a move of the lane leaves their bytes, and so the runtime
hash shard-plan.json carries, as they are."""
from pathlib import Path

MODULE = 'module github.com/system-inc/adamic'


def checkout_of(start):
    """The nearest directory at or above start whose go.mod declares adamic's module."""
    for directory in (start, *start.parents):
        module = directory / 'go.mod'
        if module.is_file() and MODULE in module.read_text().splitlines():
            return directory
    raise ValueError(f'no checkout holds {start}: no go.mod at or above it says {MODULE}')


ROOT = checkout_of(Path(__file__).resolve().parent)
STAGE = ROOT / 'adamic/language'
