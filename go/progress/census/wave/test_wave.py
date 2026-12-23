"""Wave tests use recorded tables and tiny Git repositories."""
from collections import Counter
from contextlib import redirect_stdout
from hashlib import sha256
import io
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from threading import Barrier
import unittest

from tables import Reading, attribute, changed_units, pair_units, read_table, site_changes
from tables import kit as units_compare
from wave import Wave, apply_input, build_dependencies, verdict

HERE = Path(__file__).resolve().parent
UNIT = ("src/compiler/binder.ts", "bind", "FunctionDeclaration", 1)
A = ("NotYet", "src/compiler/binder.ts:10:9", "first reason", "lowering")
B = ("NotYet", "src/compiler/binder.ts:20:8", "second reason", "lowering")
C = ("Refused", "src/compiler/binder.ts:35:1", "third reason", "lowering")


def attribute_tables(base, stack, prefixes, restricted_base, restricted_stack=None):
    readings = [Reading("full", table) for table in prefixes]
    return attribute(base, stack, readings, Reading("full", restricted_base),
                     Reading("full", stack if restricted_stack is None else restricted_stack))


class AttributionTests(unittest.TestCase):
    def test_one_move_blames_first_head_not_last(self):
        base, stack = {UNIT: A}, {UNIT: B}
        self.assertEqual(attribute_tables(base, stack, [stack, stack], base), [(1, "moved", UNIT, A, B)])

    def test_two_heads_move_the_same_unit_in_order(self):
        base, stack = {UNIT: A}, {UNIT: C}
        self.assertEqual(attribute_tables(base, stack, [{UNIT: B}], base),
                         [(1, "moved", UNIT, A, B), (2, "moved", UNIT, B, C)])

    def test_pair_clears_only_together(self):
        base, stack = {UNIT: A}, {UNIT: None}
        # Head 1 exposes head 3's stop. Each of 1 and 3 alone still
        # stops. Head 2 has no effect. The separate (1, 3) reading clears.
        head_one = {UNIT: B}
        changes = attribute_tables(base, stack, [head_one, head_one], base)
        self.assertEqual(changes, [(1, "moved", UNIT, A, B), (3, "cleared", UNIT, B, None)])
        self.assertEqual(pair_units(base, stack, changes), {(1, 3): {UNIT}})
        third_alone = attribute_tables(base, base, [], base)
        self.assertEqual(pair_units(base, base, third_alone), {})

    def test_unit_that_changes_back_is_outside_U(self):
        base = {UNIT: A}
        self.assertEqual(changed_units(base, base), set())
        self.assertEqual(attribute_tables(base, base, [{UNIT: B}], {}), [])

    def test_equal_interval_endpoints_can_hide_changes_inside_U(self):
        base, stack = {UNIT: A}, {UNIT: C}
        changes = attribute_tables(base, stack, [{UNIT: B}, base, base], base)
        self.assertEqual([change[0] for change in changes], [1, 2, 4])

    def test_restricted_base_disagreement_aborts_attribution(self):
        with self.assertRaisesRegex(ValueError, r"restricted base disagrees[\s\S]*first reason[\s\S]*second reason"):
            attribute_tables({UNIT: A}, {UNIT: C}, [{UNIT: B}], {UNIT: B})

    def test_missing_restricted_base_unit_is_not_a_clear(self):
        with self.assertRaisesRegex(ValueError, "present=False"):
            attribute_tables({UNIT: None}, {UNIT: C}, [], {})

    def test_restricted_stack_disagreement_aborts_attribution(self):
        base, stack = {UNIT: None}, {UNIT: C}
        with self.assertRaisesRegex(ValueError, "restricted stack disagrees with whole stack"):
            attribute_tables(base, stack, [{UNIT: None}], base, {UNIT: B})

    def test_unexplained_disappearance_and_missing_stack_measurement_are_refused(self):
        base, stack = {UNIT: None}, {UNIT: C}
        for tables, expected in (
            ((base, stack, [{}], base, stack), "prefix 1"),
            ((base, stack, [], base, {}), "restricted stack disagrees"),
        ):
            with self.subTest(expected=expected), self.assertRaisesRegex(ValueError, expected):
                attribute_tables(*tables)

    def test_interaction_with_one_visible_transition_has_no_pair(self):
        base, stack = {UNIT: A}, {UNIT: None}
        changes = attribute_tables(base, stack, [base], base)
        self.assertEqual(changes, [(2, "cleared", UNIT, A, None)])
        self.assertEqual(pair_units(base, stack, changes), {})

    def test_ambiguous_ordinal_with_an_existing_stop_fails_closed(self):
        namesake = (*UNIT[:3], 2)
        with self.assertRaisesRegex(ValueError, "changing number of same-name units"):
            changed_units({UNIT: A}, {UNIT: A, namesake: None})

    def test_line_shift_with_same_reason_stays_outside_U(self):
        self.assertEqual(changed_units({UNIT: A}, {UNIT: (A[0], B[1], A[2], A[3])}), set())


class StreamTests(unittest.TestCase):
    def test_restricted_first_stop_uses_source_position_and_top_level_units(self):
        with tempfile.TemporaryDirectory() as tmp:
            tree = Path(tmp)
            file = tree / UNIT[0]
            file.parent.mkdir(parents=True)
            file.touch()
            stream = tree / "pass.jsonl"
            owner = f"{file}:1:1"
            rows = [{"status": "measurement", "module_format": "CommonJSBundle", "latent_mode": "full"},
                    {"file": str(file),
                     "units": [{"where": owner, "name": UNIT[1], "kind": UNIT[2]},
                               {"where": f"{file}:2:1", "name": UNIT[1], "kind": UNIT[2], "parent": owner}],
                     "findings": [
                         {"unit": owner, "where": f"{file}:3:1", "phase": "lowering", "kind": "Boundary", "reason": "skip"},
                         {"unit": owner, "where": f"{file}:20:8", "phase": "lowering", "kind": B[0], "reason": B[2]},
                         {"unit": owner, "where": f"{file}:10:9", "phase": "lowering", "kind": A[0], "reason": A[2]},
                     ]},
                    {"status": "relation_report"}]
            stream.write_text("".join(json.dumps(row) + "\n" for row in rows))
            reading = read_table(stream, tree, "directory", UNIT[0])
            self.assertEqual(reading.stops, {UNIT: A})
            rows[0]["latent_mode"] = "first-error"
            stream.write_text("".join(json.dumps(row) + "\n" for row in rows))
            with self.assertRaisesRegex(ValueError, "wrong-mode full census"):
                read_table(stream, tree, "directory", UNIT[0])
            rows[0]["latent_mode"] = "full"
            stream.write_text("".join(json.dumps(row) + "\n" for row in rows[:-1]))
            with self.assertRaisesRegex(ValueError, "incomplete"):
                read_table(stream, tree, "directory", UNIT[0])


    def tail_stream(self, tmp, kind):
        """A whole directory census of 1,000 units, the first one's scoped tail ending in one finding of this kind."""
        tree = Path(tmp)
        file = tree / UNIT[0]
        file.parent.mkdir(parents=True)
        file.touch()
        stream = tree / "pass.jsonl"
        owner = f"{file}:1:1"
        rows = [{"status": "measurement", "module_format": "CommonJSBundle", "latent_mode": "first-error"},
                {"file": str(file),
                 "units": [{"where": f"{file}:{line}:1", "name": f"f{line}", "kind": UNIT[2]} for line in range(1, 1001)],
                 "findings": [{"unit": owner, "where": owner, "phase": "tail", "pass": "finishAccessors", "kind": kind,
                               "reason": "a pass's own words", "text": "a pass's own words"}]},
                {"status": "relation_report"}]
        stream.write_text("".join(json.dumps(row) + "\n" for row in rows))
        return stream, tree

    def test_a_panicked_scoped_tail_is_no_reading(self):
        with tempfile.TemporaryDirectory() as tmp:
            try:
                read_table(*self.tail_stream(tmp, "panic"), "directory")
            except ValueError as error:
                self.assertIn("the scoped tail panicked", str(error))
                self.assertIn("{'finishAccessors': 1}", str(error))
            else:
                self.fail("a panicked tail was read as a census")

    def test_a_scoped_tail_stop_is_counted_apart_from_the_bodies(self):
        with tempfile.TemporaryDirectory() as tmp:
            reading = read_table(*self.tail_stream(tmp, "NotYet"), "directory")
            self.assertEqual(reading.tail, {"finishAccessors": 1})
            self.assertEqual([unit for unit, stop in reading.stops.items() if stop], [])


class PrepareTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
        self.env.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1",
                        GIT_AUTHOR_NAME="Wave", GIT_COMMITTER_NAME="Wave",
                        GIT_AUTHOR_EMAIL="wave@example.com", GIT_COMMITTER_EMAIL="wave@example.com")
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Wave")
        self.git("config", "user.email", "wave@example.com")
        self.git("config", "commit.gpgsign", "false")
        self.fork = self.commit("a", "initial\n")
        self.git("switch", "-qc", "topic/one")
        self.one = self.commit("a", "topic one\n")
        self.git("switch", "-qc", "topic/two", self.fork)
        self.two = self.commit("b", "topic two\n")
        self.git("switch", "-qc", "topic/conflict", self.fork)
        self.commit("a", "conflict\n")
        self.git("switch", "-q", "main")
        self.base = self.commit("main-only", "main advance\n")
        self.git("update-ref", "refs/remotes/origin/main", self.base)

    def git(self, *args):
        return subprocess.check_output(("git", *args), cwd=self.repo, env=self.env, text=True).strip()

    def commit(self, file, text):
        (self.repo / file).write_text(text)
        self.git("add", file)
        self.git("commit", "-qm", file)
        return self.git("rev-parse", "HEAD")

    def prepare(self, *heads):
        return subprocess.run(("bash", HERE / "prepare.sh", self.root / "probe", self.base, *heads),
                              cwd=self.repo, env=self.env, capture_output=True, text=True)

    def test_prepares_ordered_merge_base_diffs_without_writing_repo(self):
        refs = self.git("show-ref")
        objects = sorted((self.repo / ".git" / "objects").rglob("*"))
        index = (self.repo / ".git" / "index").read_bytes()
        result = self.prepare("topic/one", self.two)
        self.assertEqual(result.returncode, 0, result.stderr)
        probe = self.root / "probe"
        manifest = json.loads((probe / "manifest.json").read_text())
        self.assertEqual(manifest["base"], self.base)
        self.assertEqual([item["sha"] for item in manifest["heads"]], [self.one, self.two])
        for number, item in enumerate(manifest["heads"], 1):
            self.assertEqual(item["merge_base"], self.fork)
            self.assertEqual(item["laid_from"], self.fork)
            self.assertIsNone(item["laid_from_head"])
            self.assertEqual(item["paths"], ["a" if number == 1 else "b"])
            self.assertTrue(item["patch"].startswith(f"{number:02d}-"))
            data = (probe / item["patch"]).read_bytes()
            self.assertEqual(item["sha256"], sha256(data).hexdigest())
            self.assertNotIn(b"main-only", data)
        checked = subprocess.run(("python3", "-E", "-S", "-B", probe / "wave.py", "--verify"),
                                 cwd=self.repo, env=self.env, capture_output=True, text=True)
        self.assertEqual(checked.returncode, 0, checked.stderr)
        comparator = HERE / "units-compare.py"
        self.assertEqual((probe / comparator.name).read_bytes(), comparator.read_bytes())
        self.assertEqual(self.git("show-ref"), refs)
        self.assertEqual((self.repo / ".git" / "index").read_bytes(), index)
        self.assertEqual(sorted((self.repo / ".git" / "objects").rglob("*")), objects)
        self.assertEqual(self.git("status", "--porcelain"), "")

    def test_conflict_names_the_conflicting_pair(self):
        result = self.prepare("topic/one", "topic/two", "topic/conflict")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("topic/conflict does not stack with topic/one", result.stderr)
        self.assertNotIn("topic/two", result.stderr)
        self.assertFalse((self.root / "probe").exists())


    def child(self):
        self.git("switch", "-qc", "topic/child", "topic/one")
        return self.commit("a", "topic child\n")

    def apply_prefixes(self, manifest, expected):
        self.git("switch", "-q", "main")
        for item, files in zip(manifest["heads"], expected, strict=True):
            patch = self.root / "probe" / item["patch"]
            self.git("apply", "--cached", str(patch))
            for file, text in files.items():
                self.assertEqual(self.git("show", f":{file}"), text)

    def test_two_head_chain_lays_child_from_parent_and_applies_both_prefixes(self):
        child = self.child()
        result = self.prepare("topic/one", "topic/child")
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads((self.root / "probe/manifest.json").read_text())
        parent, member = manifest["heads"]
        self.assertEqual((parent["laid_from"], parent["laid_from_head"]), (self.fork, None))
        self.assertEqual((member["sha"], member["merge_base"]), (child, self.fork))
        self.assertEqual((member["laid_from"], member["laid_from_head"]), (self.one, 1))
        self.apply_prefixes(manifest, [{"a": "topic one"}, {"a": "topic child"}])

    def test_child_lays_from_its_ancestor_across_an_independent_head(self):
        self.child()
        result = self.prepare("topic/one", "topic/two", "topic/child")
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads((self.root / "probe/manifest.json").read_text())
        _, independent, child = manifest["heads"]
        self.assertEqual((independent["laid_from"], independent["laid_from_head"]), (self.fork, None))
        self.assertEqual((child["laid_from"], child["laid_from_head"]), (self.one, 1))
        self.apply_prefixes(manifest, [{"a": "topic one"}, {"a": "topic one", "b": "topic two"},
                                       {"a": "topic child", "b": "topic two"}])

    def test_grandchild_lays_from_the_latest_earlier_ancestor(self):
        child = self.child()
        self.git("switch", "-qc", "topic/grandchild")
        self.commit("a", "topic grandchild\n")
        result = self.prepare("topic/one", "topic/child", "topic/grandchild")
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads((self.root / "probe/manifest.json").read_text())
        member = manifest["heads"][-1]
        self.assertEqual((member["laid_from"], member["laid_from_head"]), (child, 2))
        self.apply_prefixes(manifest, [{"a": "topic one"}, {"a": "topic child"}, {"a": "topic grandchild"}])

    def test_refuses_an_ancestor_listed_after_its_child(self):
        self.child()
        result = self.prepare("topic/child", "topic/one")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("out of order: topic/one is below topic/child but listed after it", result.stderr)
        self.assertFalse((self.root / "probe").exists())

    def test_refuses_two_incomparable_earlier_ancestors(self):
        self.git("switch", "-qc", "topic/merge", "topic/one")
        self.git("merge", "--no-ff", "--no-edit", "topic/two")
        result = self.prepare("topic/one", "topic/two", "topic/merge")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("topic/merge has incomparable earlier ancestors: topic/one and topic/two", result.stderr)
        self.assertFalse((self.root / "probe").exists())


    def test_refuses_a_nonadjacent_ancestor_listed_after_its_child(self):
        self.child()
        result = self.prepare("topic/child", "topic/two", "topic/one")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("out of order: topic/one is below topic/child but listed after it", result.stderr)
        self.assertFalse((self.root / "probe").exists())

    def test_child_overlap_names_the_independent_head_without_blaming_base(self):
        self.child()
        self.commit("b", "child also adds b\n")
        result = self.prepare("topic/one", "topic/two", "topic/child")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("topic/child does not stack with topic/two:", result.stderr)
        self.assertNotIn(self.base, result.stderr)
        self.assertFalse((self.root / "probe").exists())

    def test_rebased_child_lays_from_newer_main_instead_of_merged_head(self):
        self.git("merge", "--no-ff", "--no-edit", "topic/one")
        self.base = self.commit("main-extra", "already in main\n")
        self.git("update-ref", "refs/remotes/origin/main", self.base)
        self.git("switch", "-qc", "topic/rebased")
        self.commit("a", "rebased child\n")
        result = self.prepare("topic/one", "topic/rebased")
        self.assertEqual(result.returncode, 0, result.stderr)
        manifest = json.loads((self.root / "probe/manifest.json").read_text())
        child = manifest["heads"][1]
        self.assertEqual((child["merge_base"], child["laid_from"], child["laid_from_head"]),
                         (self.base, self.base, None))
        self.assertEqual(child["paths"], ["a"])

    def test_refuses_unrelated_earlier_head_and_main_merge_base(self):
        self.child()
        self.git("merge", "--no-ff", "--no-edit", "main")
        result = self.prepare("topic/one", "topic/child")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("topic/child has unrelated patch bases: earlier head topic/one", result.stderr)
        self.assertIn(f"main merge base {self.base}", result.stderr)
        self.assertFalse((self.root / "probe").exists())

    def test_repeated_sha_is_refused_even_when_named_differently(self):
        result = self.prepare("topic/one", self.one)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(f"repeated head: {self.one} is the same commit as topic/one", result.stderr)
        self.assertFalse((self.root / "probe").exists())

    def test_pair_probe_lays_stacked_child_ancestors_in_wave_order(self):
        self.child()
        result = self.prepare("topic/one", "topic/two", "topic/child")
        self.assertEqual(result.returncode, 0, result.stderr)
        probe = self.root / "probe"
        manifest = json.loads((probe / "manifest.json").read_text())
        environment = self.env
        applied = {}

        class RecordedWave(Wave):
            def setup(self):
                pass

            def prepare(self, label, patches, independent=False):
                directory = self.root / label
                directory.mkdir()
                (directory / "a").write_text("initial\n")
                applied[label] = []
                for number in patches:
                    patch = probe / self.heads[number - 1]["patch"]
                    result = subprocess.run(("git", "apply", "--allow-empty", patch),
                                            cwd=directory, env=environment, capture_output=True, text=True)
                    if result.returncode:
                        raise ValueError(result.stderr)
                    applied[label].append(number)
                return directory, patches

            def measure(self, label, products, file=None):
                directory, patches = products
                stop = A
                if (directory / "b").is_file():
                    stop = None if (directory / "a").read_text() == "topic child\n" else B
                mode = "full" if file else "first-error"
                return Reading(mode, {UNIT: stop}), 0

        output = io.StringIO()
        with redirect_stdout(output):
            try:
                result = RecordedWave(manifest, "entry", self.root).run()
            except ValueError as error:
                self.fail(str(error))
            self.assertEqual(verdict(*result), 0)
        self.assertEqual(applied["pair-02-03"], [1, 2, 3])
        pair, = [json.loads(row.removeprefix("PAIR ")) for row in output.getvalue().splitlines()
                 if row.startswith("PAIR ")]
        self.assertEqual(pair["heads"], ["topic/two", "topic/child"])
        self.assertEqual(pair["laid_heads"], ["topic/one", "topic/two", "topic/child"])
        self.assertTrue(pair["present"])
        self.assertIsNone(pair["pair"])


class ReuseTests(unittest.TestCase):
    def test_imported_bridge_package_invalidates_the_cached_binary(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            stream = root / "go-list.json"
            stream.write_text(json.dumps({"Dir": str(root / "go/compiler/bridge/typescript_go/spec")}) + "\n"
                              + json.dumps({"Dir": "/usr/local/go/src/fmt"}) + "\n")
            deps = build_dependencies(stream, root)
            self.assertEqual(deps, {"go/compiler/bridge/typescript_go/spec": False})
            class RecordedBuild(Wave):
                def make(self, phase, label, patches, source, scratch, store, path):
                    calls.append((phase, patches))
                    if phase == "build":
                        (scratch / "census-deps.json").write_text(
                            json.dumps({"Dir": str(source / "go/compiler/bridge/typescript_go/spec")}))

            paths = ("adamic/language/adapt/99-thing/adapt.cjs", "go/compiler/bridge/typescript_go/spec/new.go", "README.md")
            heads = [{"paths": [path], "patch": f"{i}.patch"} for i, path in enumerate(paths, 1)]
            calls = []
            wave = RecordedBuild({"heads": heads}, "entry", root)
            wave.binaries = {root / "census": ((), deps)}
            _, reused = wave.prepare("without-bridge", (1, 3))
            _, rebuilt = wave.prepare("with-bridge", (1, 2, 3))
            self.assertEqual(reused, root / "census")
            self.assertEqual(rebuilt, root / "with-bridge/census")
            self.assertEqual(calls, [("apply", (1, 3)), ("build", (1, 2, 3))])
            self.assertTrue(apply_input("adamic/language/source.json"))


class RunnerTests(unittest.TestCase):
    def test_attribution_requires_independent_restricted_base_and_runs_the_isolated_pair(self):
        class RecordedWave(Wave):
            def setup(self):
                self.both_started = Barrier(2)
                self.probes = {}

            def whole(self, label, patches):
                # A serial run never passes this barrier: the first `whole` waits for a partner that never starts,
                # red at the Go wrapper's teardown (lane's runPythonCommand under test_deadline), which kills this
                # process and its threads with its group.
                self.both_started.wait()
                where = A[1] if label == "base" else B[1]
                site = (A[0], where, A[2], where, A[3])
                reading = Reading("first-error", {UNIT: A if label == "base" else None},
                                  {UNIT: Counter({site: 1})})
                return (label, patches), reading, 0

            def prepare(self, label, patches):
                return label, patches

            def measure(self, label, products, file=None):
                self.probes[label] = (products[1], file)
                stop = A if label == "base" else (None if label == "stack" or label.startswith("pair") else B)
                return Reading("full", {UNIT: stop}), 0

        manifest = {"heads": [{"name": f"head-{i}", "patch": f"{i}.patch", "paths": []}
                              for i in range(1, 4)]}
        output = io.StringIO()
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(output):
            wave = RecordedWave(manifest, "entry", Path(tmp))
            try:
                result = wave.run()
            except ValueError as error:
                self.fail(str(error))
            self.assertEqual(verdict(*result), 0)
        self.assertEqual(wave.probes, {"base": ((), UNIT[0]), "stack": ((1, 2, 3), UNIT[0]), "prefix-01": ((1,), UNIT[0]),
                                       "prefix-02": ((1, 2), UNIT[0]), "pair-01-03": ((1, 3), UNIT[0])})
        rows = output.getvalue().splitlines()
        pair = json.loads(next(line.removeprefix("PAIR ") for line in rows if line.startswith("PAIR ")))
        self.assertEqual(pair["heads"], ["head-1", "head-3"])
        self.assertIsNone(pair["pair"])
        self.assertTrue(pair["present"])
        site, = [json.loads(row.removeprefix("SITE ")) for row in rows if row.startswith("SITE ")]
        self.assertEqual(site["change"], "relocated")
        self.assertEqual((site["before"][1], site["after"][1]), (A[1], B[1]))
        self.assertIn("TOTALS newly-stopping=0 cleared=1 moved=1 relocated=1", rows)
        self.assertEqual(rows[-1], "VERDICT clean")



    def run_added_unit(self, stop):
        class RecordedAddition(Wave):
            def setup(self):
                pass

            def whole(self, label, patches):
                return (label, patches), Reading("first-error", {UNIT: stop} if len(patches) >= 2 else {}), 0

            def prepare(self, label, patches):
                return label, patches

            def measure(self, label, products, file=None):
                if file != UNIT[0]:
                    raise AssertionError(f"expected restricted probe for {UNIT[0]}, got {file}")
                return Reading("full", {UNIT: stop} if len(products[1]) >= 2 else {}), 0

        manifest = {"heads": [{"name": f"head-{i}", "patch": f"{i}.patch", "paths": []}
                              for i in range(1, 4)]}
        output = io.StringIO()
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(output):
            wave = RecordedAddition(manifest, "entry", Path(tmp))
            try:
                changes, relocated = wave.run()
            except ValueError as error:
                self.fail(str(error))
            status = verdict(changes, relocated)
        return changes, status, output.getvalue().splitlines()

    def test_added_clean_unit_is_attributed_and_wave_stays_clean(self):
        changes, status, rows = self.run_added_unit(None)
        self.assertEqual(changes, [(2, "added", UNIT, None, None)])
        self.assertIn(f"ADDED {json.dumps(UNIT)} at head-2 first stop none", rows)
        self.assertEqual((status, rows[-1]), (0, "VERDICT clean"))

    def test_added_stopping_unit_is_attributed_and_fails_verdict(self):
        changes, status, rows = self.run_added_unit(A)
        self.assertEqual(changes, [(2, "added", UNIT, None, A)])
        self.assertIn(f"ADDED {json.dumps(UNIT)} at head-2 first stop {json.dumps(A)}", rows)
        self.assertEqual((status, rows[-1]), (1, "VERDICT newly-stopping 1"))
        self.assertIn("TOTALS newly-stopping=1 cleared=0 moved=0 relocated=0", rows)

    def run_removed_unit(self, mutation):
        unit = (UNIT[0], "", "VariableStatement", 1) if mutation == "edit" else UNIT

        class RecordedRemoval(Wave):
            def setup(self):
                pass

            def prepare(self, label, patches, independent=False):
                file = self.root / label / unit[0]
                file.parent.mkdir(parents=True)
                if len(patches) < 2 or mutation != "delete":
                    source = "const bind = 1;\n" if mutation != "edit" or len(patches) < 2 else "const keep = 1;\n"
                    file.write_text(source)
                return file, patches

            def measure(self, label, products, file=None):
                source, patches = products
                stops = {unit: A} if len(patches) < 2 else {}
                reading = Reading("full", stops, sources={file: source}) if file else Reading("first-error", stops)
                return reading, 0

        manifest = {"heads": [{"name": f"head-{i}", "patch": f"{i}.patch", "paths": []}
                              for i in range(1, 4)]}
        output = io.StringIO()
        with tempfile.TemporaryDirectory() as tmp, redirect_stdout(output):
            wave = RecordedRemoval(manifest, "entry", Path(tmp))
            status = verdict(*wave.run())
        return unit, status, output.getvalue().splitlines()

    def assert_removal_at_head_two(self, mutation):
        unit, status, rows = self.run_removed_unit(mutation)
        self.assertIn(f"REMOVED {json.dumps(unit)} at head-2", rows)
        self.assertEqual((status, rows[-1]), (0, "VERDICT clean"))
        report = json.loads(next(row.removeprefix("UNIT ") for row in rows if row.startswith("UNIT ")))
        self.assertTrue(report["base_present"])
        self.assertEqual(report["base"], list(A))
        self.assertFalse(report["stack_present"])
        self.assertIsNone(report["stack"])

    def test_removed_unit_is_attributed_when_its_file_is_edited(self):
        self.assert_removal_at_head_two("edit")

    def test_removed_unit_is_attributed_when_its_file_is_deleted(self):
        self.assert_removal_at_head_two("delete")

    def test_unit_gone_from_untouched_file_aborts_attribution(self):
        with self.assertRaisesRegex(ValueError, "missing unit at prefix 2 without a change to its source file"):
            self.run_removed_unit("untouched")

    def test_verdict_and_site_report_for_new_stops(self):
        first = ("NotYet", A[1], A[2], A[2], A[3])
        second = ("NotYet", B[1], B[2], B[2], B[3])
        before = Reading("first-error", {UNIT: None}, {UNIT: Counter([first])})
        after = Reading("first-error", {UNIT: B}, {UNIT: Counter([second])})
        self.assertEqual(list(site_changes(before, after)), [("added", UNIT, second), ("removed", UNIT, first)])
        changes = attribute_tables(before.stops, after.stops, [], before.stops)
        output = io.StringIO()
        with redirect_stdout(output):
            self.assertEqual(verdict(changes), 1)
        self.assertEqual(output.getvalue().splitlines(), [
            "TOTALS newly-stopping=1 cleared=0 moved=0 relocated=0", "VERDICT newly-stopping 1"])


class SiteRelocationTests(unittest.TestCase):
    def test_job_sites_collapse_to_68_relocations(self):
        base, stack = Reading("first-error", {}), Reading("first-error", {})
        readings = {"added": stack, "removed": base}
        fixture = HERE / "tests/j-87x3s1p-sites.txt"
        for line in fixture.read_text().splitlines():
            self.assertTrue(line.startswith("SITE "))
            record = json.loads(line.removeprefix("SITE "))
            sites = readings[record["change"]].sites
            sites.setdefault(tuple(record["unit"]), Counter())[tuple(record["site"])] += 1
        changes = list(site_changes(base, stack))
        self.assertEqual(Counter(label for label, _, _ in changes),
                         {"added": 2, "removed": 9, "relocated": 68})

    def test_relocations_pair_identical_occurrences_one_to_one(self):
        old = ("NotYet", "x.ts:10:1", "see y.ts:2:3", "x.ts:10:1 refused at y.ts:2:3", "lowering")
        new = ("NotYet", "x.ts:15:1", "see y.ts:7:3", "x.ts:15:1 refused at y.ts:7:3", "lowering")
        base = Reading("first-error", {}, {UNIT: Counter({old: 3})})
        stack = Reading("first-error", {}, {UNIT: Counter({old: 1, new: 1})})
        self.assertEqual(list(site_changes(base, stack)),
                         [("removed", UNIT, old), ("relocated", UNIT, (old, new))])
        output = io.StringIO()
        with redirect_stdout(output):
            self.assertEqual(verdict([], 1), 0)
        self.assertEqual(output.getvalue().splitlines(), [
            "TOTALS newly-stopping=0 cleared=0 moved=0 relocated=1", "VERDICT clean"])


class MutantTests(unittest.TestCase):
    def test_each_mutant_fails_its_named_test(self):
        mutants = (
            ("last head", "tables.py", "result.append((right, label,", "result.append((len(tables) - 1, label,",
             "AttributionTests.test_one_move_blames_first_head_not_last"),
            ("skip base check", "tables.py", '    check_endpoint("base", base, start, units)\n', "",
             "AttributionTests.test_restricted_base_disagreement_aborts_attribution"),
            ("skip stack check", "tables.py", '    check_endpoint("stack", stack, end, units)\n', "",
             "AttributionTests.test_restricted_stack_disagreement_aborts_attribution"),
            ("reuse whole base", "wave.py", 'probes["base"], probes["stack"])',
             'whole_base, probes["stack"])',
             "RunnerTests.test_attribution_requires_independent_restricted_base_and_runs_the_isolated_pair"),
            ("added unit treated as missing", "tables.py", 'result.append((right, "added", unit, None, after))',
             'raise ValueError(f"missing unit at prefix {left}: {unit}")',
             "RunnerTests.test_added_stopping_unit_is_attributed_and_fails_verdict"),
            ("treat every absence as a removal", "tables.py",
             "if not file_changed(unit[0], readings[left], readings[right]):", "if False:",
             "RunnerTests.test_unit_gone_from_untouched_file_aborts_attribution"),
            ("a first stop moving site under the same words read as nothing", "units-compare.py",
             "and base_first[u][2] == head_first[u][2] and base_first[u][1] != head_first[u][1])", "and False)",
             "UnitsCompareTests.test_a_first_stop_that_moves_site_under_the_same_words_is_listed_apart"),
            ("pair without stripping positions", "tables.py",
             'return kind, *(kit.position.sub(r"\\1", value) for value in (where, reason, text))',
             "return kind, where, reason, text",
             "SiteRelocationTests.test_job_sites_collapse_to_68_relocations"),
            ("always lay from main's merge base", "prepare.py",
             "laid_from = revisions[parent] if parent is not None else merge_base", "laid_from = merge_base",
             "PrepareTests.test_two_head_chain_lays_child_from_parent_and_applies_both_prefixes"),
            ("pair without prerequisite chain", "wave.py",
             "with_ancestors(self.heads, (a, b))", "(a, b)",
             "PrepareTests.test_pair_probe_lays_stacked_child_ancestors_in_wave_order"),
            ("a panicked scoped tail read as a census", "tables.py", "    if panics:\n", "    if False:\n",
             "StreamTests.test_a_panicked_scoped_tail_is_no_reading"),
            ("check only adjacent out-of-order heads", "prepare.py",
             "if is_ancestor(revisions[later], sha):",
             "if later == earlier + 1 and is_ancestor(revisions[later], sha):",
             "PrepareTests.test_refuses_a_nonadjacent_ancestor_listed_after_its_child"),
        )
        for mutant, file, original, replacement, test in mutants:
            with self.subTest(mutant=mutant), tempfile.TemporaryDirectory() as tmp:
                root = Path(tmp)
                directory = root / "go/progress/census/wave"
                directory.mkdir(parents=True)
                for name in ("tables.py", "wave.py", "test_wave.py", "prepare.py", "prepare.sh", "wave.sh", "run.sh",
                             "patches.py", "units-compare.py"):
                    shutil.copy2(HERE / name, directory)
                shutil.copytree(HERE / "tests", directory / "tests")
                path = directory / file
                source = path.read_text()
                self.assertEqual(source.count(original), 1, mutant)
                path.write_text(source.replace(original, replacement))
                result = subprocess.run((sys.executable, "-E", "-S", "-B", "-m", "unittest", "-v",
                                         f"test_wave.{test}"), cwd=directory, capture_output=True, text=True)
                self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
                self.assertIn(f"FAIL: {test.split('.', 1)[1]} ", result.stderr)
                if mutant == "always lay from main's merge base":
                    self.assertIn("topic/child does not stack", result.stderr)
                if mutant == "pair without prerequisite chain":
                    self.assertIn("patch failed", result.stderr)
                print(f"Mutant {mutant} failed {test}")



class UnitsCompareTests(unittest.TestCase):
    def census(self, tree, stops):
        units = [{"where": f"{tree}/src/a.ts:{line}:1", "name": name, "kind": "function"}
                 for line, name in enumerate(("first", "second", "third"), 1)]
        findings = [{"unit": f"{tree}/src/a.ts:{line}:1", "phase": phase, "kind": "NotYet",
                     "where": f"{tree}/src/a.ts:{line}:5", "reason": "a reason"} for line, phase in stops]
        return [{"file": f"{tree}/src/a.ts", "units": units, "findings": findings}]

    def units(self, tree, names, stops):
        """A census over src/a.ts holding the named units, each name's stop phase in stops when it stops."""
        units = [{"where": f"{tree}/src/a.ts:{line}:1", "name": name, "kind": "function"} for line, name in enumerate(names, 1)]
        findings = [{"unit": f"{tree}/src/a.ts:{line}:1", "phase": stops[name], "kind": "NotYet",
                     "where": f"{tree}/src/a.ts:{line}:5", "reason": "a reason"}
                    for line, name in enumerate(names, 1) if name in stops]
        return [{"file": f"{tree}/src/a.ts", "units": units, "findings": findings}]

    def test_a_head_only_unit_that_stops_is_newly_stopping(self):
        result = units_compare.compare(self.units("/base", ["kept"], {}), self.units("/head", ["kept", "added"], {"added": "lowering"}),
                                      "/base", "/head")
        self.assertEqual([unit[1] for unit in result["newly"]], ["added"])
        self.assertEqual(result["head_only_quiet"], [])

    def test_a_head_only_unit_with_no_stop_fails_nothing(self):
        result = units_compare.compare(self.units("/base", ["kept"], {}), self.units("/head", ["kept", "added"], {}),
                                      "/base", "/head")
        self.assertEqual(result["newly"], [])
        self.assertEqual([unit[1] for unit in result["head_only_quiet"]], ["added"])

    def test_a_base_only_unit_fails_nothing(self):
        result = units_compare.compare(self.units("/base", ["kept", "gone"], {"gone": "lowering"}), self.units("/head", ["kept"], {}),
                                      "/base", "/head")
        self.assertEqual(result["newly"], [])
        self.assertEqual([unit[1] for unit in result["base_only"]], ["gone"])

    def test_newly_stopping_is_read_by_unit_and_phase(self):
        base = self.census("/base", [(1, "lowering"), (2, "refusal_scan")])
        head = self.census("/head", [(2, "deferred"), (3, "prepass")])
        result = units_compare.compare(base, head, "/base", "/head")
        self.assertEqual([unit[1] for unit in result["newly"]], ["second", "third"])
        self.assertEqual([unit[1] for unit in result["cleared"]], ["first"])

    def test_a_first_stop_that_moves_site_under_the_same_words_is_listed_apart(self):
        # Performance on #hj3ajhz: engine 1's A moved binder.ts:3730's 14 units to binder.ts:3743 under the same words,
        # and the pass read 0 cleared and 0 moved. The unit reads as moved site and fails nothing; a change of words
        # still reads as moved; and a stop that kept its site and its words is neither
        def side(tree, where, reason):
            return [{"file": f"{tree}/src/a.ts",
                     "units": [{"where": f"{tree}/src/a.ts:1:1", "name": "f", "kind": "function"}],
                     "findings": [{"unit": f"{tree}/src/a.ts:1:1", "phase": "lowering", "kind": "NotYet",
                                   "where": f"{tree}/src/a.ts:{where}", "reason": reason}]}]
        for head, moved, movedSite in ((side("/head", "43:5", "a reason"), [], ["f"]),
                                       (side("/head", "43:5", "another reason"), ["f"], []),
                                       (side("/head", "30:5", "a reason"), [], [])):
            with self.subTest(head=head[0]["findings"][0]):
                result = units_compare.compare(side("/base", "30:5", "a reason"), head, "/base", "/head")
                self.assertEqual([unit[1] for unit in result["moved"]], moved)
                self.assertEqual([unit[1] for unit in result["moved_site"]], movedSite)
                self.assertEqual(result["newly"], [])
                self.assertEqual(result["cleared"], [])

    def test_a_newly_stopping_unit_is_allowed_by_its_line(self):
        unit, unique = ("src/a.ts", "third", "function", 1), {("src/a.ts", "third")}
        self.assertIsNone(units_compare.allowed(unit, "adapt: a change\n\nnothing named", unique))
        self.assertEqual(units_compare.allowed(unit, "x\n\n  allowed: src/a.ts third #abc1234\n", unique),
                         "allowed: src/a.ts third #abc1234")
        self.assertIsNone(units_compare.allowed(unit, "allowed: src/a.ts thirdly #abc1234", unique))
        self.assertIsNone(units_compare.allowed(unit, "allowed: src/a.ts third #abc1234, though not really", unique))

    def test_a_bare_mention_allows_nothing(self):
        unit, unique = ("src/a.ts", "third", "function", 1), {("src/a.ts", "third")}
        self.assertIsNone(units_compare.allowed(unit, "adapt: src/a.ts third now stops\n", unique))
        self.assertIsNone(units_compare.allowed(unit, "src/a.ts third stops, ruled on #abc1234\n", unique))
        self.assertIsNone(units_compare.allowed(unit, "allowed: src/a.ts third stops\n", unique))

    def test_a_denial_allows_nothing(self):
        unit = ("src/a.ts", "added", "function", 1)
        self.assertIsNone(units_compare.allowed(unit, "src/a.ts added stops and is not allowed by #abc1234\n",
                                               {("src/a.ts", "added")}))

    def test_a_ruling_covers_a_name_only_when_it_is_one_unit_on_each_side(self):
        # Seats' default for census instance identity (#v3q9ayd round 4): a line names a file and a name, never an
        # instance, so it covers a unit only when that name is one unit in its file at the base and at the head
        ruling = "allowed: src/a.ts f #abc1234\n"
        result = units_compare.compare(self.units("/base", ["f", "g"], {}), self.units("/head", ["f", "f", "g"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertEqual([unit[1] for unit in result["newly"]], ["f", "f"])
        for unit in result["newly"]:
            self.assertIsNone(units_compare.allowed(unit, ruling, result["unique"]), unit)
        result = units_compare.compare(self.units("/base", ["g"], {}), self.units("/head", ["g", "f"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertIsNone(units_compare.allowed(result["newly"][0], ruling, result["unique"]), "a name only the head holds")
        result = units_compare.compare(self.units("/base", ["f", "g"], {}), self.units("/head", ["f", "g"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertEqual(units_compare.allowed(result["newly"][0], ruling, result["unique"]), ruling.strip())

    def test_a_name_held_a_different_number_of_times_fails_closed(self):
        # review-r round 2: two base functions named f, the first stopping, against one head f, stopping
        base = self.units("/base", ["f", "f"], {})
        base[0]["findings"] = [{"unit": "/base/src/a.ts:1:1", "phase": "lowering", "kind": "NotYet",
                                "where": "/base/src/a.ts:1:5", "reason": "a reason"}]
        result = units_compare.compare(base, self.units("/head", ["f"], {"f": "lowering"}), "/base", "/head")
        self.assertEqual(result["newly"], [("src/a.ts", "f", "function", 1)])
        self.assertEqual(result["ambiguous"], [("src/a.ts", "f", "function")])


if __name__ == "__main__":
    unittest.main()
