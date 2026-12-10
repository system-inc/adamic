"""Every *_test.py the meter owns is in exactly one of shards.py's groups, or says in its own source what runs it."""
import unittest

import shards

# The folders whose suites the meter owns, written here apart from shards.py's groups, so a folder dropped from the
# groups leaves its suites in none and this test red (shards.mutants.md).
OWNED = ['measure/typescript/meter', 'measure/typescript/census/latent/replay']


class ShardGroupTests(unittest.TestCase):
    def test_every_owned_suite_is_in_exactly_one_group(self):
        owned = sorted(path for folder in OWNED for path in (shards.ROOT / folder).rglob('*_test.py'))
        self.assertTrue(owned)
        placed = [path for group in shards.GROUPS for path in shards.suites(group)]
        for path in owned:
            with self.subTest(suite=str(path.relative_to(shards.ROOT))):
                self.assertEqual(placed.count(path), 0 if shards.unsharded(path) else 1)
        self.assertEqual([str(path.relative_to(shards.ROOT)) for path in placed if path not in owned], [])

    def test_a_suite_left_out_says_what_runs_it(self):
        for folder in OWNED:
            for path in sorted((shards.ROOT / folder).rglob('*_test.py')):
                reason = shards.unsharded(path)
                with self.subTest(suite=str(path.relative_to(shards.ROOT))):
                    self.assertTrue(reason is None or isinstance(reason, str) and reason.strip(), reason)


if __name__ == '__main__':
    unittest.main()
