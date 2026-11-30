#!/usr/bin/env python3
"""Require the advisory checklist's fail-open mutant and the two steps.sh summary mutants to go red on their named tests.

The advisory ruling (#v3q9ayd, Nov 23 14:33Z) asked for the missing-gate mutant, caught by
test_a_missing_gate_is_reported_missing. The package-skip mutant goes red on
test_latent_whole_rejects_a_package_with_a_skipped_test. The dropped-failure mutant goes red on
test_latent_whole_rejects_a_failing_test.

Two more hold the base's history (Jobs on #system_loom_jobs, Nov 29, routed by Compiler): a recipe that reads its base
with no `--needs History` goes red on test_every_recipe_reading_its_base_asks_for_history, and gate_base's missing parent
read as the head's red, exit 1, goes red on test_a_missing_parent_is_the_boxs_gap_never_a_verdict. And a head of
several commits read as one, its HEAD^ the base with no refusal (Compiler on #vkg2c9v, Nov 29), goes red on
test_a_head_is_one_commit_on_main. And the overlap test with its shared-file refusal dropped, so a stale pair passes
on a file main changed under it (Compiler on #vkg2c9v, Nov 29 22:24:49Z), goes red on
test_a_stale_pair_sharing_a_file_refuses. And a stacked `--parent` child read as built on its parent with no count,
so one two commits on its parent passes (Compiler on #etgb12g, Nov 29), goes red on
test_a_child_two_commits_on_its_parent_refuses. And a wave job read for every head with its stack's check dropped, so
a head the wave never named is judged by another head's attribution (Compiler, Nov 30 on #bbssdcy), goes red on
test_a_head_the_wave_doesnt_name_falls_back_to_its_own_pair. And a stacked child's wave read with only the child's
own link checked, so a wave that left its parent out and laid it from main counts for it (Compiler, Nov 30 on #dkq37g5),
goes red on test_a_child_whose_chain_is_incomplete_falls_back_to_its_pair. And touched-packages-whole with its
platform filter undone, so a touched package whose Go files are all darwin's reaches products and go test on a linux
box (Compiler, Nov 30 on #0t7w29t), goes red on test_a_touched_package_the_box_cant_build_is_named_and_not_run, and so
does the same recipe dropping a package go list can't read for any reason but build constraints, a directory of
another module among them, as not tested here, and one reading a build tag's drop as the platform's, so the line
names no tag and no runner (Compiler, Nov 30 20:14:14Z on #0t7w29t), and one keeping only GoFiles, so a
package of cgo files alone stops the gate with cgo on, and one reading no cgo constraint, so the same package
stops it with cgo off. And units-compare.py with its moved-site category dropped, so a first stop that
moves site under the same words reads as nothing (Performance on #hj3ajhz), goes red on
test_a_first_stop_that_moves_site_under_the_same_words_is_listed_apart.

Each mutant is put into a copy of cloud/ in a scratch directory, so the tree is never written. A mutant is caught only when its
test fails on an assertion (`FAIL: <test>`), never on an error: a mutant that breaks the module proves nothing about the
check. It's a test itself, run as `python3 -B -m unittest -v submit_gates_mutants_test` from cloud/, red when the mutant
escapes or fails for the wrong reason. A test by name, as the Go mutants beside their packages are, since a script that
isn't one and runs submit_gates_test.py is gate logic at the queue's door. The authority rounds' 36 mutants are in
Loom's feed (#v3q9ayd, through J-ke9nhtw).
"""

from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

source = Path(__file__).resolve().parent
script, compare = "submit-gates.py", "gates/units-compare.py"
tests = "submit_gates_test.SubmitGatesTests."

# (name, file, [(old, new), ...], [tests that must go red])
mutants = [
    ("a gate with no evidence dropped from the report", script, [
        ('    report["missing"] = [entry["name"] for entry in report["gates"] + report["rows"]',
         '    report["missing"] = [entry["name"] for entry in report["rows"]'),
    ], [tests + "test_a_missing_gate_is_reported_missing"]),
    ("a package skip accepted with test results", "gates/steps.sh", [
        ("(action == 'skip' and not counted)", "action == 'skip'"),
    ], ["submit_gates_test.GoTestSummaryTests.test_latent_whole_rejects_a_package_with_a_skipped_test"]),
    ("a failing test dropped from the summary verdict", "gates/steps.sh", [
        ("passed and not failed", "passed"),
    ], ["submit_gates_test.GoTestSummaryTests.test_latent_whole_rejects_a_failing_test"]),
    ("a recipe reading its base that asks for no history", "gates/admission-delta.sh", [
        ("# ask: --size F64 --needs History\n", "# ask: --size F64\n"),
    ], ["submit_gates_test.GateTreeTests.test_every_recipe_reading_its_base_asks_for_history"]),
    ("a missing parent read as the head's red", "gates/steps.sh", [
        ("\t\tprintf '%s\\n' \"GAP base: the laid history holds no HEAD^, so the head's base can't be read on this box, which "
         "laid the tip alone; the recipe's ask needs --needs History\"\n\t\texit 3\n",
         "\t\tgateBase=none\n\t\tgate_abort base \"the laid history holds no HEAD^, so the head's base can't be read\"\n"),
    ], ["submit_gates_test.GateTreeTests.test_a_missing_parent_is_the_boxs_gap_never_a_verdict"]),
    ("a head of several commits read as one", script, [
        ("if parents else one_commit_refusal(repository, head, main)\n", "if parents else None\n"),
    ], [tests + "test_a_head_is_one_commit_on_main"]),
    ("a file the head shares with main read as no overlap", script, [
        ('    if overlap["shared"]:\n        refused.append(f"the head changes {\', \'.join(overlap[\'shared\'])}, which '
         'main changed since its base")\n', ""),
    ], [tests + "test_a_stale_pair_sharing_a_file_refuses"]),
    ("a stack member several commits on its parent read as one", script, [
        ('        if repository.commit(member + "^") != below:\n', '        if not repository.ancestor(below, member):\n'),
    ], [tests + "test_a_child_two_commits_on_its_parent_refuses"]),
    ("a wave read for a head its stack doesn't name", script, [
        ('        named = [number for number, item in enumerate(manifest["heads"], 1) if item["sha"] == head]\n',
         '        named = [number for number, item in enumerate(manifest["heads"], 1)]\n'),
    ], [tests + "test_a_head_the_wave_doesnt_name_falls_back_to_its_own_pair"]),
    ("a child counted without its whole chain", script, [
        ("    if walked != chain:\n", "    if walked[0] != chain[0]:\n"),
    ], [tests + "test_a_child_whose_chain_is_incomplete_falls_back_to_its_pair"]),
    ("a touched package the box can't build tested all the same", "gates/touched-packages-whole.sh", [
        ("\t'D '*)\n\t\tgateDropped+=(\"$gatePackage\")\n", "\t'D '*)\n\t\tgatePackages+=(\"$gatePackage\")\n"),
    ], ["submit_gates_test.GateTreeTests.test_a_touched_package_the_box_cant_build_is_named_and_not_run"]),
    ("a touched package go list can't read dropped as not tested here", "gates/touched-packages-whole.sh", [
        ("\t\tgate_abort packages \"go list $gatePackage: ${gateListed//$'\\n'/ }\"\n",
         '\t\tgateDropped+=("$gatePackage")\n'),
    ], ["submit_gates_test.GateTreeTests.test_a_touched_package_the_box_cant_build_is_named_and_not_run"]),
    ("a package dropped for a build tag read as dropped for the platform", "gates/touched-packages-whole.sh", [
        ("    if not tags:\n", "    if True:\n"),
    ], ["submit_gates_test.GateTreeTests.test_a_touched_package_the_box_cant_build_is_named_and_not_run"]),
    ("a package of cgo files alone read as one go list can't read", "gates/touched-packages-whole.sh", [
        ("{{if or .GoFiles .CgoFiles .TestGoFiles .XTestGoFiles}}", "{{if or .GoFiles .TestGoFiles .XTestGoFiles}}"),
    ], ["submit_gates_test.GateTreeTests.test_a_touched_package_the_box_cant_build_is_named_and_not_run"]),
    ("a file ignored for cgo read as ignored for no reason", "gates/touched-packages-whole.sh", [
        ("        return 'cgo'\n", "        pass\n"),
    ], ["submit_gates_test.GateTreeTests.test_a_touched_package_the_box_cant_build_is_named_and_not_run"]),
    ("a first stop moving site under the same words read as nothing", compare, [
        ("and base_first[u][2] == head_first[u][2] and base_first[u][1] != head_first[u][1])", "and False)"),
    ], ["submit_gates_test.UnitsCompareTests.test_a_first_stop_that_moves_site_under_the_same_words_is_listed_apart"]),
]


def copy(scratch):
    shutil.copy(source / script, scratch / script)
    shutil.copy(source / "submit_gates_test.py", scratch / "submit_gates_test.py")
    shutil.copytree(source / "gates", scratch / "gates")


def main():
    scratch = Path(tempfile.mkdtemp(prefix="submit-gates-mutants-"))
    escaped = 0
    for number, (name, path, edits, named) in enumerate(mutants):
        tree = scratch / f"mutant-{number}"
        tree.mkdir()
        copy(tree)
        text = (tree / path).read_text()
        for old, new in edits:
            if text.count(old) != 1:
                print(f"FAIL {name}: its original code isn't once in {path}: {old[:70]!r}")
                return 1
            text = text.replace(old, new)
        (tree / path).write_text(text)
        result = subprocess.run([sys.executable, "-B", "-m", "unittest", *named], cwd=tree,
                                capture_output=True, text=True)
        output = result.stdout + result.stderr
        missed = [test for test in named if f"FAIL: {test.rsplit('.', 1)[-1]} " not in output]
        if result.returncode == 0 or missed or "ERROR: " in output:
            escaped += 1
            print(f"FAIL {name}: escaped or failed for the wrong reason (exit {result.returncode}); "
                  f"not red: {', '.join(missed) or 'none'}\n{output[-1500:]}")
        else:
            print(f"PASS {name}: caught by {', '.join(test.rsplit('.', 1)[-1] for test in named)}")
    shutil.rmtree(scratch)
    print(f"mutants: {len(mutants) - escaped} of {len(mutants)} caught")
    return 1 if escaped else 0


class SubmitGatesMutants(unittest.TestCase):
    def test_each_mutant_turns_its_named_test_red(self):
        self.assertEqual(main(), 0)


if __name__ == "__main__":
    unittest.main()
