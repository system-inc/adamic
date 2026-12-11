#!/usr/bin/env python3
"""Exercise ordinary apply on a clean checkout with a deliberately stale table."""
import io
import os
import importlib.util
import json
import shutil
import sys
from unittest import mock
from types import SimpleNamespace
from pathlib import Path
import subprocess
import tempfile
import unittest

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parent.parent.parent
SPEC = importlib.util.spec_from_file_location('stage3_apply', ROOT / 'adamic/language/apply.py')
APPLY = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(APPLY)


def shard(case, count):
    return CASES.index(case) % count


def suite_cases():
    # Use the same discovery as unittest.main, including future test classes.
    suite = unittest.defaultTestLoader.loadTestsFromModule(SimpleNamespace(**globals()))
    def flatten(group):
        for test in group:
            if isinstance(test, unittest.TestSuite):
                yield from flatten(test)
            else:
                yield test
    return list(flatten(suite))


def case_name(test):
    return test.id().removeprefix(__name__ + '.')


def selected_suite(index, count):
    return unittest.TestSuite(test for test in suite_cases()
                              if shard(case_name(test), count) == index)

class ApplyCheckoutTests(unittest.TestCase):
    def test_ordinary_apply_leaves_git_clean(self):
        # A source checkout of the test's own: ordinary apply's inputs and adamic/language/adapt/00-setup alone, committed in a
        # repository the test makes, so it needs no history of the tree it runs in (a Loom runner's tree has no .git)
        # and runs at 28 s where every adaptation took 152 s (#4gp2ytz). What only the whole set showed, an adaptation
        # writing into the source checkout, TestProduct_Stage3AdaptedTree's traced build refuses: its read set holds
        # adamic/language/adapt whole, and a write into the tree refuses the run.
        with tempfile.TemporaryDirectory(prefix='stage3-apply-checkout-') as scratch:
            source = Path(scratch) / 'source'
            output = Path(scratch) / 'adapted'
            for name in ['apply.py', 'apply.sh', 'caches.py', 'source.json', 'patch-set.md', 'api/.gitignore',
                         'api/package.json', 'api/package-lock.json', 'api/node_modules.sha256']:
                (source / 'adamic/language' / name).parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(ROOT / 'adamic/language' / name, source / 'adamic/language' / name)
            shutil.copytree(ROOT / 'adamic/language/adapt/00-setup', source / 'adamic/language/adapt/00-setup')
            # adamic/language/api/.gitignore ignores node_modules as a directory (a symlink would show as untracked).
            shutil.copytree(APPLY.pinned_packages(ROOT / 'adamic/language/api'), source / 'adamic/language/api/node_modules',
                            symlinks=True)
            table = source / 'adamic/language/patch-set.md'
            # copy2 keeps the runner's mode bits, and a Loom runner's source tree is read-only, so the seeded table
            # gets its owner's write bit back before the test edits it.
            table.chmod(table.stat().st_mode | 0o200)
            table.write_text(table.read_text() + '\n<!-- Deliberately stale test table. -->\n')
            git = ['git', '-C', str(source), '-c', 'user.name=Apply test', '-c', 'user.email=apply-test@example.invalid']
            environment = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1')
            for arguments in (['init', '--quiet', '--template='], ['add', '--all'], ['commit', '--quiet', '-m', 'Seed the apply checkout test']):
                subprocess.run(git + arguments, check=True, env=environment)
            before = table.read_bytes()
            self.assertEqual(subprocess.check_output(git + ['status', '--porcelain'], env=environment), b'')
            command = ['bash', str(source / 'adamic/language/apply.sh'), str(output)]
            if os.environ.get('STAGE3_APPLY_MUTANT') == '1':
                # Force the real write-table path without altering build inputs:
                # changing apply.py's bytes must invalidate the product key.
                command.append('--write-table')
            subprocess.run(command, check=True)
            status = subprocess.check_output(git + ['status', '--porcelain'], text=True, env=environment)
            self.assertEqual(status, '', 'ordinary apply dirtied the source checkout')
            self.assertEqual(table.read_bytes(), before)
            generated = (output / 'patch-set.md').read_text()
            self.assertIn('| 00-setup |', generated)
            self.assertNotIn('Deliberately stale test table', generated)


class ProductTests(unittest.TestCase):
    def test_input_key_covers_all_inputs(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            inputs = ['source.json', 'apply.py', 'api/package.json',
                      'api/package-lock.json', 'api/node_modules.sha256', 'adapt/00-setup/adapt.cjs',
                      'adapt/99-probe/proof.a', 'adapt/99-probe/helper.json']
            for name in inputs:
                path = root / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text(name)
            with mock.patch.object(APPLY, 'stage', root):
                baseline = APPLY.product_key()
                for name in inputs:
                    path = root / name
                    before = path.read_bytes()
                    path.write_bytes(before + b'mutant')
                    self.assertNotEqual(APPLY.product_key(), baseline, name)
                    path.write_bytes(before)
                with mock.patch.object(APPLY.subprocess, 'check_output', return_value=b'v0.0.0'):
                    self.assertNotEqual(APPLY.product_key(), baseline, 'Node version')
                extra = root / 'adapt/99-probe/new.a'
                extra.write_text('new input')
                self.assertNotEqual(APPLY.product_key(), baseline)
                extra.unlink()
                empty = root / 'adapt/98-empty'
                empty.mkdir()
                self.assertNotEqual(APPLY.product_key(), baseline)
                (empty / 'adapt.cjs').write_text('module.exports = {};')
                added = APPLY.product_key()
                self.assertNotEqual(added, baseline, 'new adaptation directory and script')
                (empty / 'adapt.cjs').write_text('module.exports = {mutant: true};')
                self.assertNotEqual(APPLY.product_key(), added, 'new adaptation contents')
                (empty / 'adapt.cjs').unlink()
                empty.rmdir()
                file_link = root / 'adapt/99-probe/evidence-link'
                file_link.symlink_to('helper.json')
                linked_key = APPLY.product_key()
                self.assertNotEqual(linked_key, baseline)
                target = root / 'adapt/99-probe/helper.json'
                original = target.read_bytes()
                target.write_bytes(original + b'changed linked bytes')
                self.assertNotEqual(APPLY.product_key(), linked_key)
                target.write_bytes(original)
                file_link.unlink()
                link = root / 'adapt/99-probe/external'
                link.symlink_to(root / 'api', target_is_directory=True)
                with self.assertRaisesRegex(RuntimeError, 'unkeyed symlink'):
                    APPLY.product_key()
                link.unlink()
                (root / 'patch-set.md').write_text('stale generated output')
                self.assertEqual(APPLY.product_key(), baseline)

    def test_new_adaptation_directory_changes_hash(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            for name in ['source.json', 'apply.py', 'api/package.json', 'api/package-lock.json',
                         'api/node_modules.sha256']:
                target = root / name
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text(name)
            (root / 'adapt').mkdir()
            with mock.patch.object(APPLY, 'stage', root):
                original = APPLY.product_key()
                adaptation = root / 'adapt/43-late-adaptation'
                adaptation.mkdir()
                (adaptation / 'adapt.cjs').write_text('module.exports = {version: 1};')
                added = APPLY.product_key()
                self.assertNotEqual(added, original, 'a new adaptation must invalidate the product')
                (adaptation / 'adapt.cjs').write_text('module.exports = {version: 2};')
                self.assertNotEqual(APPLY.product_key(), added, 'new adaptation bytes must participate')

    def test_unkeyed_parser_override_is_refused(self):
        with tempfile.TemporaryDirectory() as scratch:
            with mock.patch.dict(os.environ, CENSUS_TYPESCRIPT='unkeyed-parser'), mock.patch.object(
                    APPLY, 'run', side_effect=AssertionError('unkeyed build ran')):
                with self.assertRaisesRegex(RuntimeError, 'without overrides'):
                    APPLY.build_product(Path(scratch) / 'output')
            self.assertFalse((Path(scratch) / 'output').exists())

    def test_packages_come_installed_from_the_lockfile(self):
        with tempfile.TemporaryDirectory() as scratch:
            api = Path(scratch) / 'api'
            packages = {'node_modules/typescript': dict(version='6.0.3', integrity='sha512-pinned')}
            other_platform = {'node_modules/@esbuild/other': dict(version='0.27.3', optional=True)}
            api.mkdir()
            (api / 'package-lock.json').write_text(json.dumps(dict(
                packages={'': dict(name='api'), **packages, **other_platform})))
            (api / 'node_modules/typescript').mkdir(parents=True)
            (api / 'node_modules/typescript/package.json').write_text(json.dumps(dict(version='6.0.3')))
            hidden = api / 'node_modules/.package-lock.json'
            with self.assertRaisesRegex(RuntimeError, 'is not an install of .*never runs npm'):
                APPLY.installed_packages(api)
            hidden.write_text(json.dumps(dict(packages=packages)))
            self.assertEqual(APPLY.installed_packages(api), api / 'node_modules')
            hidden.write_text(json.dumps(dict(packages={'node_modules/typescript': dict(
                version='6.0.3', integrity='sha512-other')})))
            with self.assertRaisesRegex(RuntimeError, 'hidden lockfile names other packages'):
                APPLY.installed_packages(api)
            hidden.write_text(json.dumps(dict(packages={})))
            with self.assertRaisesRegex(RuntimeError, 'node_modules/typescript is not installed'):
                APPLY.installed_packages(api)
            hidden.write_text(json.dumps(dict(packages=packages)))
            (api / 'node_modules/typescript/package.json').write_text(json.dumps(dict(version='6.0.2')))
            with self.assertRaisesRegex(RuntimeError, 'typescript is not version 6.0.3'):
                APPLY.installed_packages(api)

    def test_build_without_api_packages_installs_nothing(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            for name in ['source.json', 'api/package-lock.json']:
                (root / name).parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ROOT / 'adamic/language' / name, root / name)
            (root / 'adapt/00-setup').mkdir(parents=True)
            (root / 'adapt/10-adaptation').mkdir()
            with (mock.patch.object(APPLY, 'stage', root),
                    mock.patch.object(APPLY, 'typescript_source', return_value=root / 'typescript'),
                    mock.patch.object(APPLY, 'run', side_effect=AssertionError('ran before the packages were checked'))):
                with self.assertRaisesRegex(RuntimeError, 'node_modules is not an install'):
                    APPLY.build_product(root / 'output')

    def fake_api(self, root):
        api = root / 'api'
        packages = {'node_modules/typescript': dict(version='6.0.3', integrity='sha512-pinned')}
        (api / 'node_modules/typescript/bin').mkdir(parents=True)
        (api / 'package-lock.json').write_text(json.dumps(dict(packages={'': dict(name='api'), **packages})))
        (api / 'node_modules/.package-lock.json').write_text(json.dumps(dict(packages=packages)))
        (api / 'node_modules/typescript/package.json').write_text(json.dumps(dict(version='6.0.3')))
        (api / 'node_modules/typescript/bin/tsc').write_text('#!/usr/bin/env node\n')
        (api / 'node_modules/.bin').mkdir()
        (api / 'node_modules/.bin/tsc').symlink_to('../typescript/bin/tsc')
        (api / 'node_modules.sha256').write_text(APPLY.packages_digest(api / 'node_modules') + '\n')
        return api

    def test_packages_digest_pins_every_byte(self):
        with tempfile.TemporaryDirectory() as scratch:
            api = self.fake_api(Path(scratch))
            modules = api / 'node_modules'
            pinned = APPLY.packages_digest(modules)
            self.assertEqual(APPLY.pinned_packages(api), modules)
            # The runner's marker is no package byte: a linked checkout and a prebuilt tree pin alike.
            (modules / '.fast-gate-lockfile-sha256').write_text('a lockfile sha256\n')
            self.assertEqual(APPLY.packages_digest(modules), pinned)
            def refused():
                with self.assertRaisesRegex(RuntimeError, 'node_modules hashes to [0-9a-f]{64}, not the [0-9a-f]{64} '
                                                          'that .*node_modules.sha256 pins'):
                    APPLY.pinned_packages(api)
            tsc = modules / 'typescript/bin/tsc'
            tsc.write_text('#!/usr/bin/env node\n// foreign\n')
            refused()
            tsc.write_text('#!/usr/bin/env node\n')
            tsc.chmod(0o755)
            refused()
            tsc.chmod(0o644)
            link = modules / '.bin/tsc'
            link.unlink()
            link.symlink_to('tsc')
            refused()
            link.unlink()
            link.symlink_to('../typescript/bin/tsc')
            (modules / 'typescript/empty').mkdir()
            refused()
            (modules / 'typescript/empty').rmdir()
            self.assertEqual(APPLY.packages_digest(modules), pinned)

    def test_symlinked_directory_digests_as_its_link(self):
        with tempfile.TemporaryDirectory() as scratch:
            modules = self.fake_api(Path(scratch)) / 'node_modules'
            outside = Path(scratch) / 'outside'
            outside.mkdir()
            (outside / 'index.js').write_text('one')
            (modules / 'linked').symlink_to(outside, target_is_directory=True)
            linked = APPLY.packages_digest(modules)
            # The link's target text is recorded, never what it points at.
            (outside / 'index.js').write_text('two')
            (outside / 'added.js').write_text('three')
            self.assertEqual(APPLY.packages_digest(modules), linked)
            (modules / 'linked').unlink()
            (modules / 'linked').symlink_to(Path(scratch) / 'elsewhere', target_is_directory=True)
            self.assertNotEqual(APPLY.packages_digest(modules), linked)

    def test_build_with_pinned_packages_never_runs_npm(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            shutil.copyfile(ROOT / 'adamic/language/source.json', root / 'source.json')
            api = self.fake_api(root)
            for name in ['00-setup', '10-adaptation']:
                (root / 'adapt' / name).mkdir(parents=True)
            calls = []
            def record(*arguments, **kwargs):
                calls.append(arguments)
                if arguments[:2] == ('git', 'clone'):
                    Path(arguments[-1]).mkdir()
            with (mock.patch.object(APPLY, 'stage', root),
                    mock.patch.object(APPLY, 'typescript_source', return_value=root / 'typescript'),
                    mock.patch.object(APPLY, 'run', side_effect=record) as run,
                    mock.patch.object(APPLY.subprocess, 'check_output', return_value='')):
                APPLY.build_product(root / 'output')
            self.assertEqual([call for call in calls if call[0] in ('npm', 'npx')], [])
            adapter = [call for call in run.call_args_list
                       if call.args[:2] == ('node', str(root / 'adapt/10-adaptation/adapt.cjs'))]
            self.assertEqual(adapter[0].kwargs['env']['NODE_PATH'], str(api / 'node_modules'))
            self.assertIn('| 10-adaptation |', (root / 'output/patch-set.md').read_text())

    def test_failed_adaptation_leaves_no_output_and_a_rerun_starts_over(self):
        # #527y8x1: an adaptation that writes half a file and exits 1 fails the apply, leaves no tree at the output, and
        # the next apply to the same output plans from the original bytes. Mutant: build_product cloning and adapting in
        # out itself leaves the half-written tree there, and the second apply refuses to replace it.
        with tempfile.TemporaryDirectory() as scratch:
            # Resolved, since main resolves its output (macOS's /var is /private/var).
            scratch = Path(scratch).resolve()
            root = scratch / 'stage'
            root.mkdir()
            shutil.copyfile(ROOT / 'adamic/language/source.json', root / 'source.json')
            self.fake_api(root)
            for name in ['00-setup', '10-half-write']:
                (root / 'adapt' / name).mkdir(parents=True)
            output = scratch / 'output'
            original = b'export const value = 1;\n'
            adapted = b'export const value: number = 1;\n'
            attempt = dict(fail=True, reads=[])
            def record(*arguments, **kwargs):
                if arguments[:2] == ('git', 'clone'):
                    (Path(arguments[-1]) / 'src').mkdir(parents=True)
                    (Path(arguments[-1]) / 'src/value.ts').write_bytes(original)
                elif arguments[:2] == ('node', str(root / 'adapt/10-half-write/adapt.cjs')):
                    target = Path(arguments[2]) / 'src/value.ts'
                    attempt['reads'].append(target.read_bytes())
                    if attempt['fail']:
                        target.write_bytes(adapted[:len(adapted) // 2])
                        raise subprocess.CalledProcessError(1, arguments)
                    target.write_bytes(adapted)
            with (mock.patch.object(APPLY, 'stage', root),
                    mock.patch.object(APPLY, 'typescript_source', return_value=root / 'typescript'),
                    mock.patch.object(APPLY, 'run', side_effect=record),
                    mock.patch.object(APPLY.subprocess, 'check_output', return_value=''),
                    mock.patch.object(APPLY, 'product_key', return_value='missing'),
                    mock.patch.object(APPLY, 'save_product') as save,
                    mock.patch.dict(os.environ, STAGE3_PRODUCT_STORE=str(scratch / 'products'),
                                    STAGE3_CACHE=str(scratch / 'cache')),
                    mock.patch.object(sys, 'argv', ['apply.py', str(output)]),
                    mock.patch.object(sys, 'stderr', io.StringIO())):
                with self.assertRaisesRegex(RuntimeError, r'was not made; the partial tree is left in .*stage3-adapt-') as caught:
                    APPLY.main()
                self.assertIsInstance(caught.exception.__cause__, subprocess.CalledProcessError)
                self.assertFalse(output.exists(), 'a failed apply left a tree at its output')
                save.assert_not_called()
                partial = Path(str(caught.exception).rsplit(' ', 1)[-1])
                self.assertEqual((partial / 'src/value.ts').read_bytes(), adapted[:len(adapted) // 2])
                attempt['fail'] = False
                APPLY.main()
            self.assertEqual(attempt['reads'], [original, original], 'the rerun did not plan from the original bytes')
            self.assertEqual((output / 'src/value.ts').read_bytes(), adapted)
            self.assertIn('| 10-half-write |', (output / 'patch-set.md').read_text())
            save.assert_called_once_with(str(scratch / 'products'), 'missing', output)

    def test_adapt_checkout_refuses_a_dirty_checkout(self):
        # #527y8x1: --adapt-checkout adapts in place, so a checkout an earlier run stopped in is refused before 00-setup
        # runs, naming what changed. Mutant: the clean check dropped, and the dirty checkout reaches adapt.
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            checkout = scratch / 'checkout'
            (checkout / 'src').mkdir(parents=True)
            (checkout / 'src/value.ts').write_text('export const value = 1;\n')
            environment = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM='1')
            git = ['git', '-C', str(checkout), '-c', 'user.name=Apply test', '-c', 'user.email=apply-test@example.invalid']
            for arguments in (['init', '--quiet', '--template='], ['add', '--all'], ['commit', '--quiet', '-m', 'Seed the checkout']):
                subprocess.run(git + arguments, check=True, env=environment)
            head = subprocess.check_output(git + ['rev-parse', 'HEAD'], text=True, env=environment).strip()
            stage = scratch / 'stage'
            (stage / 'adapt/00-setup').mkdir(parents=True)
            (stage / 'source.json').write_text(json.dumps(dict(commit=head)))
            with (mock.patch.object(APPLY, 'stage', stage), mock.patch.dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull,
                                                                             GIT_CONFIG_NOSYSTEM='1'),
                    mock.patch.object(APPLY, 'adapt') as adapt):
                APPLY.adapt_checkout(checkout)
                adapt.assert_called_once()
                adapt.reset_mock()
                (checkout / 'src/value.ts').write_text('export const value: num')
                adapt.side_effect = AssertionError('adapted a dirty checkout')
                with self.assertRaisesRegex(RuntimeError, r'is not a clean checkout of the pin.*M src/value\.ts'):
                    APPLY.adapt_checkout(checkout)
                adapt.assert_not_called()

    def test_typescript_source_is_the_pinned_gate_input(self):
        pin = json.loads((ROOT / 'adamic/language/source.json').read_text())
        with tempfile.TemporaryDirectory() as scratch:
            source = Path(scratch) / 'typescript'
            with mock.patch.dict(os.environ, {'HOME': scratch}):
                os.environ.pop('ADAMIC_TYPESCRIPT_SOURCE', None)
                with self.assertRaisesRegex(RuntimeError, 'set ADAMIC_TYPESCRIPT_SOURCE'):
                    APPLY.typescript_source(pin)
                os.environ['ADAMIC_TYPESCRIPT_SOURCE'] = str(source)
                with self.assertRaisesRegex(RuntimeError, 'is at no commit'):
                    APPLY.typescript_source(pin)
                subprocess.run(['git', 'init', '-q', str(source)], check=True)
                subprocess.run(['git', '-C', str(source), '-c', 'user.name=Apply test', '-c',
                                'user.email=apply-test@example.invalid', 'commit', '-q', '--allow-empty', '-m',
                                'not the pin'], check=True)
                with self.assertRaisesRegex(RuntimeError, 'not the pinned ' + pin['commit']):
                    APPLY.typescript_source(pin)

    def product(self, scratch):
        source = scratch / 'source'
        source.mkdir()
        (source / 'patch-set.md').write_text('generated table')
        (source / 'input.a').write_text('const value = 1;')
        store = scratch / 'products'
        APPLY.save_product(str(store), 'test-key', source)
        return store

    def test_restore_fetches_verified_product(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            output = scratch / 'output'
            # file:// exercises the URL reader in a fresh destination.
            APPLY.restore_product(store.as_uri(), 'test-key', output)
            self.assertEqual((output / 'input.a').read_text(), 'const value = 1;')
            self.assertEqual((output / 'patch-set.md').read_text(), 'generated table')

    def test_payload_mutant_is_rejected(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            archive = store / 'test-key.p000'
            data = bytearray(archive.read_bytes())
            data[len(data) // 2] ^= 1
            archive.write_bytes(data)
            output = scratch / 'output'
            with self.assertRaisesRegex(RuntimeError, 'part hash mismatch'):
                APPLY.restore_product(str(store), 'test-key', output)
            self.assertFalse(output.exists())

    def test_payload_manifest_mutant_is_rejected(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            path = store / 'test-key.manifest'
            manifest = json.loads(path.read_text())
            manifest['sha256'] = '0' * 64
            path.write_text(json.dumps(manifest))
            with self.assertRaisesRegex(RuntimeError, 'payload hash mismatch'):
                APPLY.restore_product(str(store), 'test-key', scratch / 'output')
            self.assertFalse((scratch / 'output').exists())

    def test_manifest_mutant_is_rejected(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            path = store / 'test-key.manifest'
            manifest = json.loads(path.read_text())
            manifest['key'] = 'other-inputs'
            path.write_text(json.dumps(manifest))
            with self.assertRaisesRegex(RuntimeError, 'input key mismatch'):
                APPLY.restore_product(str(store), 'test-key', scratch / 'output')
            self.assertFalse((scratch / 'output').exists())

    def test_missing_product_builds_and_reports(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            output = scratch / 'output'
            def build(out):
                out.mkdir()
                (out / 'patch-set.md').write_text('fallback table')
            message = io.StringIO()
            with (mock.patch.object(APPLY, 'build_product', side_effect=build) as builder, mock.patch.object(
                    APPLY, 'product_key', return_value='missing'), mock.patch.dict(
                    os.environ, STAGE3_PRODUCT_STORE=str(scratch / 'products'), STAGE3_CACHE=str(scratch / 'cache')),
                    mock.patch.object(sys, 'argv', ['apply.py', str(output)]), mock.patch.object(sys, 'stderr', message)):
                APPLY.main()
            builder.assert_called_once_with(output)
            self.assertIn('cache miss: missing; building adapted tree locally', message.getvalue())
            self.assertEqual((output / 'patch-set.md').read_text(), 'fallback table')
            APPLY.restore_product(str(scratch / 'products'), 'missing', scratch / 'fetched')
            self.assertEqual((scratch / 'fetched/patch-set.md').read_text(), 'fallback table')

    def test_unconfigured_cold_cache_builds_without_remote_read(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            output = scratch / 'output'
            def build(out):
                out.mkdir()
                (out / 'patch-set.md').write_text('fallback table')
            original_fetch = APPLY.fetch
            def local_fetch(store, name, target):
                self.assertEqual(store, str(scratch / 'cache/products'))
                return original_fetch(store, name, target)
            with (mock.patch.dict(os.environ, {'STAGE3_CACHE': str(scratch / 'cache')}, clear=True),
                    mock.patch.object(APPLY, 'product_key', return_value='missing'),
                    mock.patch.object(APPLY, 'fetch', side_effect=local_fetch),
                    mock.patch.object(APPLY, 'build_product', side_effect=build) as builder,
                    mock.patch.object(sys, 'argv', ['apply.py', str(output)]),
                    mock.patch.object(sys, 'stderr', io.StringIO()) as message):
                APPLY.main()
            builder.assert_called_once_with(output)
            self.assertIn('cache miss: missing', message.getvalue())
            self.assertEqual((output / 'patch-set.md').read_text(), 'fallback table')

    def test_only_manifest_absence_is_a_cache_miss(self):
        with tempfile.TemporaryDirectory() as scratch:
            output = Path(scratch) / 'output'
            for error in [FileNotFoundError('missing'),
                          APPLY.urllib.error.HTTPError('https://cache/key.manifest', 404, 'missing', {}, None)]:
                with mock.patch.object(APPLY, 'fetch', side_effect=error):
                    with self.assertRaises(RuntimeError) as caught:
                        APPLY.restore_product('https://cache', 'key', output)
                    self.assertIsInstance(caught.exception, APPLY.ProductMissing)
            for error in [PermissionError('denied'),
                          APPLY.urllib.error.HTTPError('https://cache/key.manifest', 403, 'denied', {}, None)]:
                with mock.patch.object(APPLY, 'fetch', side_effect=error):
                    with self.assertRaises(RuntimeError) as caught:
                        APPLY.restore_product('https://cache', 'key', output)
                    self.assertNotIsInstance(caught.exception, APPLY.ProductMissing)
            self.assertFalse(output.exists())

    def test_corrupt_product_never_builds(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            (store / 'test-key.p000').write_bytes(b'corrupt')
            with (mock.patch.object(APPLY, 'build_product', side_effect=AssertionError('rebuilt corruption')),
                    mock.patch.object(APPLY, 'product_key', return_value='test-key'), mock.patch.dict(
                    os.environ, STAGE3_PRODUCT_STORE=str(store)), mock.patch.object(
                    sys, 'argv', ['apply.py', str(scratch / 'output')])):
                with self.assertRaisesRegex(RuntimeError, 'part hash mismatch'):
                    APPLY.main()

    def test_publish_hook_describes_local_payloads(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            hook = APPLY.publish_hook(str(store), 'test-key')
            self.assertEqual(hook['key'], 'test-key')
            self.assertEqual(hook['pinned_source'], json.loads((ROOT / 'adamic/language/source.json').read_text()))
            self.assertIn('adamic/language/apply.py', hook['inputs'])
            self.assertEqual([Path(p['path']).name for p in hook['payloads']],
                             ['test-key.p000', 'test-key.manifest'])
            self.assertTrue(all(p['asset'] == 'adamic/build-cache/' + Path(p['path']).name
                                for p in hook['payloads']))
            self.assertEqual(hook['publish_order'], 'parts first, manifest last')
            path = store / 'test-key.manifest'
            original = json.loads(path.read_text())
            for field, value, message in [('key', 'other', 'input key mismatch'),
                                           ('parts', [], 'part manifest mismatch'),
                                           ('parts', [dict(original['parts'][0], suffix='../../outside')], 'part manifest mismatch')]:
                path.write_text(json.dumps(dict(original, **{field: value})))
                with self.assertRaises(Exception) as caught:
                    APPLY.publish_hook(str(store), 'test-key')
                self.assertIsInstance(caught.exception, RuntimeError)
                self.assertRegex(str(caught.exception), message)
            path.write_text(json.dumps(original))
            (store / 'test-key.p000').write_bytes(b'corrupt')
            with self.assertRaisesRegex(RuntimeError, 'part hash mismatch'):
                APPLY.publish_hook(str(store), 'test-key')

    def test_write_table_is_explicit(self):
        with tempfile.TemporaryDirectory() as scratch:
            scratch = Path(scratch)
            store = self.product(scratch)
            stage = scratch / 'stage'
            stage.mkdir()
            table = stage / 'patch-set.md'
            table.write_text('stale table')
            with mock.patch.object(APPLY, 'stage', stage), mock.patch.object(
                    APPLY, 'product_key', return_value='test-key'), mock.patch.dict(
                    os.environ, STAGE3_PRODUCT_STORE=str(store)), mock.patch.object(
                    sys, 'argv', ['apply.py', str(scratch / 'output'), '--write-table']):
                APPLY.main()
            self.assertEqual(table.read_text(), 'generated table')

    def test_existing_output_is_refused(self):
        with tempfile.TemporaryDirectory() as scratch:
            with mock.patch.object(APPLY, 'product_key', return_value='test-key'), mock.patch.object(
                    sys, 'argv', ['apply.py', scratch]), mock.patch.object(
                    APPLY, 'restore_product', side_effect=AssertionError('attempted overwrite')):
                with self.assertRaisesRegex(SystemExit, 'refusing to replace'):
                    APPLY.main()

    def test_shards_partition_every_case(self):
        expected = sorted(case_name(test) for test in suite_cases())
        self.assertEqual(CASES, expected)
        self.assertEqual(len(CASES), len(set(CASES)))
        for count in [1, 2, 3, len(CASES), len(CASES) + 1]:
            groups = [[case_name(test) for test in selected_suite(index, count)]
                      for index in range(count)]
            self.assertEqual(sorted(case for group in groups for case in group), expected)
            for case in CASES:
                self.assertEqual(sum(case in group for group in groups), 1)
        # Print one case partition; the additional counts above are validations.
        for case in CASES:
            print(f'{case} shard={shard(case, len(CASES))}/{len(CASES)}')


class Family25Tests(unittest.TestCase):
    def test_call_written_read_adapter(self):
        adapter = ROOT / 'adamic/language/adapt/99-seats-family25-call-written-reads'
        env = dict(os.environ, NODE_PATH=str(APPLY.pinned_packages(ROOT / 'adamic/language/api')))
        subprocess.run(['node', '--test', str(adapter / 'test.cjs')],
                       cwd=ROOT, env=env, check=True)


class ProofShardTests(unittest.TestCase):
    def test_every_indexed_read_file_has_one_shard(self):
        script = """
const assert = require('node:assert/strict');
const {select} = require('./adamic/language/adapt/00-setup/test-shards.cjs');
for (const name of ['30-indexed-reads', '31-indexed-reads-checker',
                    '32-indexed-reads-program', '33-indexed-reads-emit']) {
    const {files} = require('./adamic/language/adapt/' + name + '/adapt.cjs');
    for (const count of [1, 2, 3, files.length, files.length + 1]) {
        const groups = [];
        for (let index = 0; index < count; index++) {
            process.env.ADAMIC_TEST_SHARD = `${index}/${count}`;
            groups.push(select(files));
        }
        assert.deepEqual(groups.flat().sort(), [...files].sort());
        for (const file of files) {
            assert.equal(groups.filter(group => group.includes(file)).length, 1);
            console.log(`${name}/${file} shard=${groups.findIndex(group => group.includes(file))}/${count}`);
        }
    }
}
"""
        env = dict(os.environ)
        env.pop('ADAMIC_TEST_LIST_SHARDS', None)
        subprocess.run(['node', '-e', script], cwd=ROOT, env=env, check=True)


CASES = sorted(case_name(test) for test in suite_cases())


if __name__ == '__main__':
    if len(sys.argv) == 3 and sys.argv[1] == '--list-shards':
        count = int(sys.argv[2])
        if count <= 0:
            raise SystemExit('shard count must be positive')
        print(json.dumps({case: f'{shard(case, count)}/{count}' for case in CASES}, indent=2))
    elif 'ADAMIC_TEST_SHARD' in os.environ:
        try:
            index, count = map(int, os.environ['ADAMIC_TEST_SHARD'].split('/'))
            if not 0 <= index < count:
                raise ValueError()
        except ValueError:
            raise SystemExit('ADAMIC_TEST_SHARD must be i/n with 0 <= i < n')
        suite = selected_suite(index, count)
        result = unittest.TextTestRunner(verbosity=2).run(suite)
        raise SystemExit(not result.wasSuccessful())
    else:
        unittest.main(verbosity=2)
