"""The product-order generators refuse an argument they don't know (#rqse3a8).

A generator that only asks whether --check is among its arguments takes a typo such as --chek as no check at all: it
rewrites product-order.json and exits 0, so a test or a hand that mistypes the flag passes while changing the tree.
Each script in this folder that writes product-order.json runs here from a copy in a temporary tree of its own,
beside a stale product-order.json, with an argument it doesn't know, and must exit 2 with argparse's usage error and
leave that file byte for byte. go/command/steward/policy/fast_gate_test.go runs this suite so a gate does.
"""
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

folder = Path(__file__).resolve().parent

# Arguments no generator knows: a typo of --check, a flag nothing defines, one beside a real --check, a stray word,
# and --check cut short, which argparse would take for --check unless abbreviations are refused.
mistyped = [['--chek'], ['--no-such-flag'], ['--check', '--no-such-flag'], ['product-order.json'], ['--chec']]

# A stale order in a shape no generator writes (they write two-space indents and a final newline), so any write
# changes its bytes.
stale = b'{"version": 1, "waits": {}}'


def generators():
    """Every script in this folder that writes product-order.json, found by the path it names, so a new one is held
    without being listed here."""
    return [script for script in sorted(folder.glob('*.py'))
            if script.name != Path(__file__).name and "product-order.json'" in script.read_text()]


class Cases(unittest.TestCase):
    def test_the_walk_finds_the_generators(self):
        names = [script.name for script in generators()]
        self.assertIn('sources-product-order.py', names)
        self.assertIn('stdout-product-order.py', names)

    def test_a_mistyped_flag_exits_2_and_writes_nothing(self):
        for script in generators():
            for arguments in mistyped:
                with self.subTest(script=script.name, arguments=arguments), tempfile.TemporaryDirectory() as root:
                    # The copy sits where the original does, four folders under a root of its own, so a script that
                    # finds the order from its own path or from the root's finds the temporary one.
                    directory = Path(root) / 'go' / 'command' / 'steward' / 'policy'
                    directory.mkdir(parents=True)
                    copy = directory / script.name
                    copy.write_bytes(script.read_bytes())
                    order = directory / 'product-order.json'
                    order.write_bytes(stale)
                    ran = subprocess.run([sys.executable, '-B', '-s', str(copy), *arguments], cwd=root,
                                         capture_output=True, text=True, timeout=60)
                    self.assertEqual(order.read_bytes(), stale, f'{script.name} {arguments} rewrote the order')
                    self.assertEqual(ran.returncode, 2, f'{script.name} {arguments}: {ran.stdout}{ran.stderr}')
                    self.assertIn('error: unrecognized arguments:', ran.stderr)


if __name__ == '__main__':
    unittest.main()
