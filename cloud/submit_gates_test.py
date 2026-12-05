"""submit-gates.py's sealed tests: a disposable git repository holding a small tree and the real cloud/gates, job rows
written here, no network, no Loom and no live repository. Git runs with no global or system configuration, so the
fixtures name every identity they commit with.

Run from cloud/: python3 -B -m unittest -v submit_gates_test (cloud/submit_gates_test.go runs it in the gate).
"""

import argparse
import contextlib
import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import unittest.mock

sys.dont_write_bytecode = True
Cloud = Path(__file__).resolve().parent
Script = Cloud / "submit-gates.py"
specification = importlib.util.spec_from_file_location("submit_gates", Script)
gates = importlib.util.module_from_spec(specification)
specification.loader.exec_module(gates)
compareSpecification = importlib.util.spec_from_file_location("units_compare", Cloud / "gates" / "units-compare.py")
unitsCompare = importlib.util.module_from_spec(compareSpecification)
compareSpecification.loader.exec_module(unitsCompare)

# Git sealed from the machine: no global or system configuration (a signing key, a hook path), a home of its own.
sealedGit = {"GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1", "GIT_TERMINAL_PROMPT": "0",
             "GIT_AUTHOR_NAME": "Submit gates test", "GIT_AUTHOR_EMAIL": "submit-gates-test@example.invalid",
             "GIT_COMMITTER_NAME": "Submit gates test", "GIT_COMMITTER_EMAIL": "submit-gates-test@example.invalid"}

lowerSource = """package lower

type lowering struct {
	debug   bool // a comment
	modules map[string]int
	*shared
}

func lowerTarget(options Options) (*Program, error) {
	built, err := lowerChecked(options)
	return built.result, err
}

func lowerChecked(options Options) (*lowering, error) {
	return lowerWithElementKey(options)
}

func lowerWithElementKey(options Options) (*lowering, error) {
	lowering := &lowering{}
	lowering.finishClassCalls()
	if err := lowering.certifySourceSlots(); err != nil {
		return nil, err
	}
	return lowering, nil
}

func (l *lowering) finishClassCalls() {}
"""

irSource = """package ir

type (
	Program struct {
		Main  []Node
		Units int
	}
	Function struct {
		Name string
		Body []Node
		kept bool
	}
)

type Call struct {
	Target string
}
"""

baseTree = {
    "go.mod": "module example\n",
    "internal/lower/lower.go": lowerSource,
    "internal/lower/lower_test.go": "package lower\n",
    "internal/lower/calls.go": "package lower\n\nfunc calls() {}\n",
    "internal/ir/ir.go": irSource,
    "internal/native/emit.go": "package native\n",
    "internal/native_runtime/runtime.go": "package native_runtime\n",
    "internal/build_cache/cache.go": "package build_cache\n",
    "internal/oracle/oracle_test.go": "package oracle\n",
    "stage3/census/latent/pass_ledger.go.txt": 'var latentPostLoweringSteps = []latent.PassStep{\n\t{Name: "finishClassCalls"},\n\t{Name: "certifySourceSlots"},\n}\n',
    "stage3/census/latent/state_copy/ir_fields.go": 'package main\n\nvar irSpecFields = map[string]irFieldPolicy{\n\t"Program.Main": {},\n}\n',
    "stage3/upstream/LEDGER.md": "# Ledger\n",
    "stage3/lane/check.py": "print('lane')\n",
    "README.md": "adamic\n",
}


class GoTestSummaryTests(unittest.TestCase):
    latent = "github.com/system-inc/adamic/stage3/census/latent"
    passing = ("", "/import_clean", "/overlay_text", "/refusal_rewrite", "/state_copy", "/statement_rewrite", "/timing")
    no_tests = ("/refusal_rewrite/cmd", "/replay", "/replay/worker", "/tool")

    def events(self, failed=False, latent_action=None, skipped_test=False):
        def event(package, action, **fields):
            return dict(Time="2026-11-24T00:00:00Z", Action=action, Package=package, **fields)

        events = []
        for suffix in self.passing + self.no_tests:
            package = self.latent + suffix
            events.append(event(package, "start"))
            if suffix in self.no_tests:
                events.append(event(package, "output", Output=f"?   \t{package}\t[no test files]\n"))
                events.append(event(package, "skip", Elapsed=0))
                continue
            test = "TestLatent" if not suffix else "TestPackage"
            action = "fail" if not suffix and failed else "pass"
            if not suffix and skipped_test:
                action = "skip"
            events.extend([
                event(package, "run", Test=test),
                event(package, "output", Test=test, OutputType="frame", Output=f"=== RUN   {test}\n"),
                event(package, "output", Test=test, OutputType="frame", Output=f"--- {action.upper()}: {test} (0.00s)\n"),
                event(package, action, Test=test, Elapsed=0),
                event(package, latent_action if not suffix and latent_action else action, Elapsed=0.01),
            ])
        return events

    def summary(self, events):
        lines = (Cloud / "gates" / "steps.sh").read_bytes().decode().split("\n")
        starts = [index for index, line in enumerate(lines) if line == "gate_go_test() {"]
        self.assertEqual(len(starts), 1, "steps.sh must define gate_go_test exactly once")
        start = starts[0] + 1
        end = next((index for index in range(start, len(lines)) if lines[index] == "}"), None)
        self.assertIsNotNone(end, "steps.sh must close gate_go_test")
        body = lines[start:end]
        opening = "<< 'PYTHON'"
        self.assertEqual(sum(line.count(opening) for line in body), 1,
                         "gate_go_test must open exactly one PYTHON heredoc")
        first = next(index for index, line in enumerate(body) if opening in line)
        closings = [index for index, line in enumerate(body) if line == "PYTHON"]
        self.assertEqual(len(closings), 1, "gate_go_test must have one exact PYTHON closing line")
        summary = "\n".join(body[first + 1:closings[0]])
        self.assertTrue(summary.strip(), "gate_go_test's PYTHON heredoc must contain a program")
        with tempfile.TemporaryDirectory(prefix="gate-summary-") as scratch:
            log = Path(scratch) / "test.jsonl"
            log.write_text("".join(json.dumps(event) + "\n" for event in events))
            return subprocess.run(["python3", "-I", "-", str(log)], input=summary, text=True, capture_output=True)

    def test_latent_whole_passes_with_packages_without_test_files(self):
        result = self.summary(self.events())
        self.assertEqual(result.returncode, 0, result.stderr or result.stdout)
        for suffix in self.no_tests:
            self.assertIn(f"  skip {self.latent}{suffix}: 0 pass, 0 fail, 0 skip", result.stdout)

    def test_latent_whole_rejects_a_failing_test(self):
        # Keep the test result even if a conflicting package verdict follows in the log.
        for package_action in ("fail", "pass", "skip"):
            with self.subTest(package_action=package_action):
                result = self.summary(self.events(failed=True, latent_action=package_action))
                self.assertEqual(result.returncode, 1, result.stderr or result.stdout)
                self.assertIn(f"  --- FAIL {self.latent} TestLatent, last 30 lines:", result.stdout)
                self.assertIn("--- FAIL: TestLatent (0.00s)", result.stdout)

    def test_latent_whole_rejects_a_package_with_a_skipped_test(self):
        result = self.summary(self.events(skipped_test=True))
        self.assertEqual(result.returncode, 1, result.stderr or result.stdout)
        self.assertIn(f"  skip {self.latent}: 0 pass, 0 fail, 1 skip", result.stdout)

    def test_the_summary_rejects_a_package_failure_with_passing_tests(self):
        result = self.summary(self.events(latent_action="fail"))
        self.assertEqual(result.returncode, 1, result.stderr or result.stdout)
        self.assertIn(f"  fail {self.latent}: 1 pass, 0 fail, 0 skip", result.stdout)

    def test_the_summary_rejects_an_empty_log(self):
        self.assertEqual(self.summary([]).returncode, 1)


class SubmitGatesTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temporary = tempfile.TemporaryDirectory(prefix="submit-gates-tests-")
        cls.root = Path(cls.temporary.name) / "adamic"
        cls.environment = dict(os.environ, HOME=cls.temporary.name, **sealedGit)
        cls.patch = unittest.mock.patch.dict(os.environ, {"HOME": cls.temporary.name, **sealedGit})
        cls.patch.start()
        cls.root.mkdir(parents=True)
        cls.git("init", "-q", "--initial-branch=main")
        cls.write_tree(baseTree)
        shutil.copytree(Cloud / "gates", cls.root / "cloud" / "gates")
        cls.git("add", "-A")
        cls.git("commit", "-qm", "main")
        cls.main = cls.git("rev-parse", "HEAD")

    @classmethod
    def tearDownClass(cls):
        cls.patch.stop()
        cls.temporary.cleanup()

    @classmethod
    def git(cls, *arguments):
        return subprocess.run(["git", "-C", str(cls.root), *arguments], check=True, capture_output=True,
                              env=cls.environment, text=True).stdout.strip()

    @classmethod
    def write_tree(cls, files):
        for path, content in files.items():
            target = cls.root / path
            if content is None:
                target.unlink()
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(content)

    def commit(self, files, message="a head", parent=None):
        """A head of one commit on parent (main's first commit unless named), its sha."""
        self.git("checkout", "-q", "--detach", parent or self.main)
        self.write_tree(files)
        self.git("add", "-A")
        self.git("commit", "-q", "--allow-empty", "-m", message)
        return self.git("rev-parse", "HEAD")

    def recipe_hash(self, gate, at):
        text = self.git("show", f"{at}:cloud/gates/{gate}.sh") + "\n"
        return hashlib.sha256(gates.recipe_command(text).encode()).hexdigest()

    def job(self, gate, head, base=None, exit=0, at=None, job_id=None):
        tail = f"PASS {gate}\nVERDICT {'PASS' if exit == 0 else 'FAIL'} {gate} head {head} base {base or 'none'}\n"
        return {"id": job_id or "J-" + hashlib.sha256((gate + head + str(base) + str(exit)).encode()).hexdigest()[:7],
                "atRepository": "adamic", "atSha": at or head, "commandSha256": self.recipe_hash(gate, self.main),
                "outcome": "Exit", "exit": exit, "tailText": tail, "title": f"{gate} at {head[:8]}", "task": "v3q9ayd",
                "endedAt": "2026-11-23T10:00:00Z"}

    def judge(self, head, rows=(), main=None, live_hole=False, parents=None, logs=None):
        jobs = Path(self.temporary.name) / "jobs.json"
        jobs.write_text(json.dumps(list(rows)))
        arguments = argparse.Namespace(head=head, main=main or self.main, repository=str(self.root), jobs=str(jobs),
                                       task="v3q9ayd", live_hole=live_hole, gates=None, json=True, parent=parents,
                                       log=logs)
        return gates.judge(arguments)

    def owed(self, report):
        return {entry["name"] for entry in report["gates"]}

    def rows(self, report):
        return {entry["name"]: entry for entry in report["rows"]}

    def every_green(self, head, report, base=None):
        return [self.job(entry["name"], head, base or self.main) for entry in report["gates"] if not entry.get("byHand")]

    # Each rule's trigger, firing and not.

    def assertFires(self, files, rule, gate=None, message="a head"):
        report = self.judge(self.commit(files, message))
        self.assertIn(rule, report["fired"], report["fired"])
        if gate:
            self.assertIn(gate, self.owed(report))
        return report

    def assertQuiet(self, files, rule, message="a head"):
        report = self.judge(self.commit(files, message))
        self.assertNotIn(rule, report["fired"], report["fired"])
        return report

    def test_every_head_owes_the_guards(self):
        report = self.assertFires({"README.md": "adamic, read\n"}, "every-head")
        self.assertEqual(self.owed(report), {"format", "touched-packages-whole", "compilercensus", "parallelcensus"})

    def test_compiler_change(self):
        self.assertFires({"internal/native/emit.go": "package native\n\nvar emitted = 1\n"}, "compiler-change", "native-whole-wasi")
        self.assertQuiet({"internal/native_runtime/runtime.go": "package native_runtime\n\nvar x = 1\n"}, "compiler-change")
        self.assertQuiet({"internal/lower/lower_test.go": "package lower\n\nvar x = 1\n"}, "compiler-change")

    def test_a_compiler_change_owes_lower_subpackages_beside_lower(self):
        report = self.assertFires({"internal/native/emit.go": "package native\n\nvar emitted = 1\n"}, "compiler-change",
                                  "lower-subpackages-whole")
        self.assertIn("lower-whole", self.owed(report))

    def test_lower_subpackages_whole_runs_every_package_under_lower_but_lower(self):
        # Its list is go's own, read at the head, so a subpackage added later needs no new recipe; lower-whole keeps
        # ./internal/lower/ alone, byte for byte, so its jobs still count (#ezmc8kq).
        recipe = (Cloud / "gates" / "lower-subpackages-whole.sh").read_text()
        self.assertIn("go list -f '{{.Dir}}' ./internal/lower/... ", recipe)
        self.assertIn("grep -v '^\\./internal/lower$'", recipe)
        self.assertIn('gate_products "${gatePackages[@]}"', recipe)
        self.assertIn('gate_go_test lower-subpackages-whole "${gatePackages[@]/%//}"', recipe)
        whole = (Cloud / "gates" / "lower-whole.sh").read_text().splitlines()
        self.assertIn("gate_go_test lower-whole ./internal/lower/", whole)

    def test_refusal_added(self):
        self.assertFires({"internal/lower/calls.go": "package lower\n\nfunc calls() error { return &Refused{} }\n"},
                         "refusal-added", "oracle-whole")
        self.assertQuiet({"internal/lower/lower_test.go": "package lower\n\nvar x = &Refused{}\n"}, "refusal-added")

    def test_whole_gap_and_fixture_gates_follow_compiler_changes_and_refusals(self):
        owed = ("stage1-gaps-whole", "stage3-fixtures-whole")
        for rule, files in (
            ("compiler-change", {"internal/native/emit.go": "package native\n\nvar emitted = 1\n"}),
            ("refusal-added", {"internal/example/example.go": "package example\n\nvar stop = &Refused{}\n"}),
        ):
            with self.subTest(rule=rule):
                head = self.commit(files)
                report = self.judge(head)
                self.assertIn(rule, report["fired"])
                if rule == "refusal-added":
                    self.assertNotIn("compiler-change", report["fired"])
                self.assertTrue(set(owed) <= self.owed(report), report["gates"])
                for gate in owed:
                    self.assertFalse(self.gate(report, gate)["satisfied"])
                jobs = [self.job(gate, head) for gate in owed]
                report = self.judge(head, jobs)
                for gate, job in zip(owed, jobs):
                    entry = self.gate(report, gate)
                    self.assertTrue(entry["satisfied"], entry)
                    self.assertEqual(entry["job"], job["id"])
        quiet = self.judge(self.commit({"README.md": "adamic, quiet\n"}))
        self.assertTrue(set(owed).isdisjoint(self.owed(quiet)))

    def test_lower_tests_fire(self):
        self.assertFires({"internal/lower/lower_test.go": "package lower\n\nvar x = 1\n"}, "lower-tests-or-pass", "ir-whole")
        self.assertQuiet({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 1 }\n"}, "lower-tests-or-pass")

    def test_pass_list_body_changed_by_text(self):
        added = lowerSource.replace("\tlowering.finishClassCalls()\n", "\tlowering.finishClassCalls()\n\tlowering.checkWorkers()\n")
        report = self.assertFires({"internal/lower/lower.go": added}, "pass-added", "latent-whole")
        self.assertIn("internal/lower/lower.go changed", report["fired"]["pass-added"])
        row = self.rows(report)["pass-ledger-row"]
        self.assertFalse(row["satisfied"])
        self.assertIn("checkWorkers (not named)", row["why"])
        # A comment is a change: the file is read byte for byte
        commented = lowerSource.replace("\treturn lowerWithElementKey(options)\n", "\t// forwards\n\treturn lowerWithElementKey(options)\n")
        self.assertFires({"internal/lower/lower.go": commented}, "pass-added")
        # Any change to the file fires, even to a function the pass lists never name: no span is selected
        elsewhere = lowerSource.replace("func (l *lowering) finishClassCalls() {}", "func (l *lowering) finishClassCalls() { _ = l }")
        self.assertFires({"internal/lower/lower.go": elsewhere}, "pass-added")

    def test_a_declaration_shaped_comment_hides_no_change(self):
        # review-r round 3: a block comment before the real lowerTarget holds a column-zero line shaped like its
        # declaration, so a span selected by a declaration's line is the comment's on both sides and the real body's
        # change is unseen. Both sides compile; only the real body changes.
        base = ("package lower\n\n/*\nfunc lowerTarget() is where lowering starts, read before the passes\n*/\n"
                "func lowerChecked() {}\n\nfunc lowerTarget() (result int) {\n\tresult = 1\n\treturn\n}\n")
        first = self.commit({"internal/lower/lower.go": base})
        head = self.commit({"internal/lower/lower.go": base.replace("\tresult = 1\n", "\tresult = 2\n")}, parent=first)
        report = self.judge(head, main=first)
        for rule in ("pass-added", "lower-tests-or-pass"):
            self.assertIn(rule, report["fired"], report["fired"])
        self.assertIn("internal/lower/lower.go changed", report["fired"]["pass-added"])
        self.assertTrue({"latent-whole", "ir-whole"} <= self.owed(report), self.owed(report))
        # A pass list moved to another file of the package is still read there, by its name in that file's bytes
        moved = self.commit({"internal/lower/entry.go": "package lower\n\n// lowerTarget's passes live here now\nvar entry = 1\n"})
        self.assertIn("pass-added", self.judge(moved)["fired"])
        self.assertIn("internal/lower/entry.go changed and holds the word lowerTarget", self.judge(moved)["fired"]["pass-added"])

    def test_a_unicode_statement_split_fires(self):
        # review-r round 2's pair, both forms gofmt-clean and compiling: one assignment of a nested call's result, against
        # assigning the function and then a separate call. They differ by whitespace alone, a newline and a tab, which
        # Go reads as a semicolon. Both named functions are there, unchanged but for that, so only the compare can fire.
        base = ("package lower\n\nfunc α(callback func()) func() int { return func() int { return 1 } }\n\n"
                "func lowerChecked() {}\n\n"
                "func lowerTarget() (result any) {\n\tf := func() {}\n\tresult = α(f)()\n\treturn\n}\n")
        first = self.commit({"internal/lower/lower.go": base})
        split = base.replace("\tresult = α(f)()\n", "\tresult = α\n\t(f)()\n")
        self.assertEqual(re.sub(r"\s+", "", split), re.sub(r"\s+", "", base))
        head = self.commit({"internal/lower/lower.go": split}, parent=first)
        report = self.judge(head, main=first)
        self.assertIn("pass-added", report["fired"], report["fired"])
        self.assertIn("internal/lower/lower.go changed", report["fired"]["pass-added"])
        self.assertTrue({"latent-whole", "ir-whole"} <= self.owed(report))

    def test_inserted_semicolons_split_a_statement(self):
        # review-r's pair: one return of a call against a bare return and then a call, the same tokens but for the
        # semicolon Go inserts at the line end, one statement against two
        split = lowerSource.replace("\treturn lowerWithElementKey(options)\n", "\treturn\n\tlowerWithElementKey(options)\n")
        report = self.assertFires({"internal/lower/lower.go": split}, "pass-added")
        self.assertTrue({"latent-whole", "ir-whole"} <= self.owed(report), self.owed(report))
        self.assertEqual([token[1] for token in gates.go_tokens("return\nf()\n")], ["return", ";", "f", "(", ")", ";"])
        self.assertEqual([token[1] for token in gates.go_tokens("return f()\n")], ["return", "f", "(", ")", ";"])

    def test_the_pass_ledger_row_is_owed_by_hand(self):
        # Whether a call was added is go/ast's question: the ledger naming every callee-shaped word is no proof (an
        # added line can open or close a comment around unchanged calls), so the row is the accepter's read
        added = lowerSource.replace("\tlowering.finishClassCalls()\n", "\tlowering.finishClassCalls()\n\tcheckWorkers(lowering)\n")
        ledger = baseTree["stage3/census/latent/pass_ledger.go.txt"][:-2] + '\t{Name: "checkWorkers"},\n}\n'
        head = self.commit({"internal/lower/lower.go": added, "stage3/census/latent/pass_ledger.go.txt": ledger})
        row = self.rows(self.judge(head))["pass-ledger-row"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("owed by hand, the accepter checks", row["why"])
        self.assertIn("checkWorkers (named)", row["why"])
        # A change that adds no call still owes the row: the script can't say no call was added
        changed = lowerSource.replace("return nil, err", "return lowering, err")
        report = self.judge(self.commit({"internal/lower/lower.go": changed}))
        self.assertIn("pass-added", report["fired"])
        self.assertFalse(self.rows(report)["pass-ledger-row"]["satisfied"])

    def test_new_call_site(self):
        self.assertFires({"internal/lower/calls.go": "package lower\n\nvar call = ir.Call{}\n"}, "new-call-site", "ir-whole")
        self.assertQuiet({"internal/native/emit.go": "package native\n\nvar call = ir.Call{}\n"}, "new-call-site")

    def test_lowering_struct_field(self):
        added = lowerSource.replace("\tdebug   bool // a comment\n", "\tdebug   bool // a comment\n\tworkers []string\n")
        self.assertFires({"internal/lower/lower.go": added}, "lowering-struct-field", "latent-whole")
        # whether a change adds a field is go/ast's question, so any change to the directory's files fires
        recommented = lowerSource.replace("// a comment", "// a different comment")
        self.assertFires({"internal/lower/lower.go": recommented}, "lowering-struct-field", "latent-whole")
        self.assertQuiet({"internal/lower/lower_test.go": "package lower\n\nvar y = 1\n"}, "lowering-struct-field")

    def test_ir_field_and_its_statecopy_row(self):
        added = irSource.replace("\t\tUnits int\n", "\t\tUnits int\n\t\tRegions []int\n")
        report = self.assertFires({"internal/ir/ir.go": added}, "ir-field", "latent-whole")
        self.assertFalse(self.rows(report)["statecopy-row"]["satisfied"])
        self.assertIn("Program.Regions (not named)", self.rows(report)["statecopy-row"]["why"])
        # irSpecFields naming every field a token read finds is no proof: the row is the accepter's read
        named = baseTree["stage3/census/latent/state_copy/ir_fields.go"].replace("}\n", '\t"Program.Regions": {},\n}\n')
        head = self.commit({"internal/ir/ir.go": added, "stage3/census/latent/state_copy/ir_fields.go": named})
        row = self.rows(self.judge(head))["statecopy-row"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("Program.Regions (named)", row["why"])
        self.assertIn("owed by hand, the accepter checks", row["why"])
        # any change to internal/ir fires, an unexported field's included
        unexported = irSource.replace("\t\tkept bool\n", "\t\tkept bool\n\t\tseen bool\n")
        self.assertFires({"internal/ir/ir.go": unexported}, "ir-field", "ir-whole")

    def test_test_skip_owes_its_row_by_hand(self):
        report = self.assertFires({"internal/oracle/oracle_test.go": 'package oracle\n\nfunc TestX(t *testing.T) { t.Skip("why") }\n'},
                                  "test-skip")
        row = self.rows(report)["skip-census-row"]
        self.assertFalse(row["satisfied"])
        self.assertIn("oracle_test.go", row["why"])
        self.assertQuiet({"internal/oracle/oracle_test.go": "package oracle\n\nvar skipped = 1\n"}, "test-skip")

    def test_a_skip_row_is_owed_by_hand(self):
        head = self.commit({"internal/oracle/oracle_test.go": 'package oracle\n\nfunc TestX(t *testing.T) {\n\tt.Skip("why")\n}\n'})
        row = self.rows(self.judge(head))["skip-census-row"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("owed by hand, the accepter checks", row["why"])
        self.assertIn("internal/oracle/oracle_test.go:TestX", row["why"])

    def test_stopping_pin(self):
        report = self.assertFires({"internal/oracle/testdata/x_new.a": "console.log(1);\n",
                                   "internal/oracle/testdata/x_new.stop": "NotYet\n"}, "stopping-pin")
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        report = self.judge(self.commit({"internal/oracle/testdata/x_new.a": "console.log(1);\n",
                                         "internal/oracle/testdata/x_new.stop": "NotYet\n",
                                         "internal/oracle/testdata/x_new.pending": "awaits #v3q9ayd: the lift\n"}))
        self.assertTrue(self.rows(report)["pending-sidecar"]["satisfied"])
        report = self.judge(self.commit({"internal/oracle/testdata/y_new.ts": "console.log(1);\n"}))
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        # the commit message is no file: saying the program agrees holds nothing
        report = self.judge(self.commit({"internal/oracle/testdata/y_new.ts": "console.log(1);\n"},
                                        message="oracle: y_new.ts agrees with Node"))
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        self.assertIn("y_new.stop reading `lowers`", self.rows(report)["pending-sidecar"]["why"])
        report = self.judge(self.commit({"internal/oracle/testdata/y_new.ts": "console.log(1);\n",
                                         "internal/oracle/testdata/y_new.stop": "lowers\n"}))
        self.assertTrue(self.rows(report)["pending-sidecar"]["satisfied"])
        self.assertQuiet({"internal/oracle/testdata/notes.md": "notes\n"}, "stopping-pin")

    def test_a_stop_by_the_programs_whole_name(self):
        # the dead-zone pins' convention, internal/oracle/dead_zone_stops_test.go: x.a.stop beside x.a
        files = {"internal/oracle/testdata/x_whole.a": "console.log(1);\n",
                 "internal/oracle/testdata/x_whole.a.stop": "NotYet: a reason\n"}
        report = self.judge(self.commit(files))
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        self.assertIn("x_whole.a.stop expects a stop", self.rows(report)["pending-sidecar"]["why"])
        report = self.judge(self.commit(dict(files, **{"internal/oracle/testdata/x_whole.pending": "awaits #v3q9ayd: the lift\n"})))
        self.assertTrue(self.rows(report)["pending-sidecar"]["satisfied"], self.rows(report)["pending-sidecar"])
        report = self.judge(self.commit({"internal/oracle/testdata/x_lowers.a": "console.log(1);\n",
                                         "internal/oracle/testdata/x_lowers.a.stop": "lowers\n"}))
        self.assertTrue(self.rows(report)["pending-sidecar"]["satisfied"])

    def test_sidecars_that_disagree_refuse(self):
        report = self.judge(self.commit({"internal/oracle/testdata/x_both.a": "console.log(1);\n",
                                         "internal/oracle/testdata/x_both.stop": "lowers\n",
                                         "internal/oracle/testdata/x_both.a.stop": "NotYet: a reason\n"}))
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        self.assertIn("disagree", self.rows(report)["pending-sidecar"]["why"])

    def test_a_stop_is_read_from_its_sidecar_alone(self):
        # a stop the commit message declares, with its .pending, is still owed its sidecar
        program = {"internal/oracle/testdata/x_declared.a": "console.log(1);\n",
                   "internal/oracle/testdata/x_declared.pending": "awaits #v3q9ayd: the lift\n"}
        report = self.judge(self.commit(program, message="oracle: x_declared.a stops on purpose"))
        self.assertFalse(self.rows(report)["pending-sidecar"]["satisfied"])
        self.assertIn("x_declared.a has no expected-outcome sidecar", self.rows(report)["pending-sidecar"]["why"])
        report = self.judge(self.commit(dict(program, **{"internal/oracle/testdata/x_declared.stop": "NotYet\n"})))
        self.assertTrue(self.rows(report)["pending-sidecar"]["satisfied"], self.rows(report)["pending-sidecar"])
        # a .pending whose words aren't `awaits #<task>: <reason>` whole names no task
        loose = dict(program, **{"internal/oracle/testdata/x_declared.stop": "NotYet\n",
                                 "internal/oracle/testdata/x_declared.pending": "awaits #v3q9ayd:\n"})
        self.assertFalse(self.rows(self.judge(self.commit(loose)))["pending-sidecar"]["satisfied"])

    def test_harness_and_its_mutant_evidence(self):
        report = self.assertFires({"stage3/lane/check.py": "print('lane, checked')\n"}, "harness", "lane-whole-sealed")
        self.assertFalse(self.rows(report)["mutant-evidence-path"]["satisfied"])
        # a test's name in prose is no declaration: the row is held by the machine form's Red cell
        report = self.judge(self.commit({"stage3/lane/check.py": "print('lane, checked')\n",
                                         "stage3/lane/check.mutants.md": "Undo check.py's line and test_check_rows goes red.\n"}))
        self.assertFalse(self.rows(report)["mutant-evidence-path"]["satisfied"])
        self.assertIn("mutants", report["fired"])  # the .mutants.md fires its own rule
        self.assertIn("mutants-red", self.owed(report))
        declared = ("| Mutant | Patch | Red | Run |\n|---|---|---|---|\n"
                    "| The line undone | `stage3/lane/check.patch` | `test_check_rows` | `python3 -m unittest stage3.lane.test_check` |\n")
        report = self.judge(self.commit({"stage3/lane/check.py": "print('lane, checked')\n", "stage3/lane/check.mutants.md": declared}))
        row = self.rows(report)["mutant-evidence-path"]
        self.assertTrue(row["satisfied"], row)
        self.assertIn("stage3/lane/check.mutants.md:1 names test_check_rows", row["why"])
        self.assertQuiet({"stage3/upstream/LEDGER.md": "# Ledger\n\nA line.\n"}, "harness")

    def test_adaptation_owes_its_gates_its_ledger_and_its_value_count(self):
        files = {"stage3/adapt/99-x/adapt.cjs": "module.exports = 1;\n",
                 "stage3/adapt/99-y/proofs/nested.cjs": "module.exports = 2;\n",
                 "stage3/upstream/LEDGER.md": "# Ledger\n\n99-x and 99-y\n"}
        report = self.assertFires(files, "adaptation", "unit-census-entry")
        self.assertNotIn("mutants", report["fired"])
        self.assertNotIn("mutants-red", self.owed(report))
        self.assertTrue({"unit-census-directory", "stock-js-identical", "declarations-identical",
                         "adapter-plants-red", "value-count-reached"} <= self.owed(report))
        row = self.rows(report)["ledger-line"]
        self.assertFalse(row["satisfied"])
        self.assertIn("stage3/adapt/99-x/LEDGER.md", row["why"])
        self.assertIn("stage3/adapt/99-y/LEDGER.md", row["why"])
        files["stage3/adapt/99-x/LEDGER.md"] = "# 99-x\n"
        row = self.rows(self.judge(self.commit(files)))["ledger-line"]
        self.assertFalse(row["satisfied"])
        self.assertNotIn("stage3/adapt/99-x/LEDGER.md", row["why"])
        self.assertIn("stage3/adapt/99-y/LEDGER.md", row["why"])
        files["stage3/adapt/99-y/LEDGER.md"] = "# 99-y\n"
        self.assertTrue(self.rows(self.judge(self.commit(files)))["ledger-line"]["satisfied"])

    def test_a_deleted_file_in_a_remaining_adapter_owes_its_ledger(self):
        adapter = "stage3/adapt/99-x/adapt.cjs"
        ledger = "stage3/adapt/99-x/LEDGER.md"
        note = "stage3/adapt/99-x/note.md"
        main = self.commit({adapter: "module.exports = 1;\n", ledger: "# 99-x\n", note: "a note\n"})
        for files in ({note: None}, {ledger: None}):
            with self.subTest(files=files):
                row = self.rows(self.judge(self.commit(files, parent=main), main=main))["ledger-line"]
                self.assertFalse(row["satisfied"])
                self.assertIn(ledger, row["why"])
        files = {note: None, ledger: "# 99-x\n\nRemoved the note.\n"}
        self.assertTrue(self.rows(self.judge(self.commit(files, parent=main), main=main))["ledger-line"]["satisfied"])
        files = {adapter: None, ledger: None, note: None}
        self.assertTrue(self.rows(self.judge(self.commit(files, parent=main), main=main))["ledger-line"]["satisfied"])

    def test_an_adapter_plant_job_is_owed_by_hand(self):
        head = self.commit({"stage3/adapt/99-x/adapt.cjs": "module.exports = 1;\n",
                            "stage3/adapt/99-x/LEDGER.md": "# 99-x\n"})
        labelled = self.hand_job(head, "J-plant", "adapter-plants-red", tail="PLANT swap red with TestAdapted\n"
                                 "VERDICT 1 of 1 red (swap)\n")
        report = self.judge(head, [labelled])
        gate = self.gate(report, "adapter-plants-red")
        self.assertTrue(gate["byHand"])
        self.assertFalse(gate["satisfied"])
        self.assertIsNone(gate["job"])
        self.assertIsNone(gate["ask"])
        self.assertIn("owed by hand, the accepter checks: ", gate["why"])
        self.assertIn("each plant in the kit is red on its expected line", gate["why"])
        self.assertIn("adapter-plants-red", report["missing"])

    def test_an_adapter_table_audit_is_owed_by_hand(self):
        head = self.commit({"stage3/adapt/99-x/adapt.cjs": "module.exports = 1;\n"})
        row = self.rows(self.judge(head))["adapter-table-mentions"]
        self.assertTrue(row["byHand"])
        self.assertFalse(row["satisfied"])
        self.assertEqual(row["why"], "owed by hand, the accepter checks: " + gates.ByHandRows["adapter-table-mentions"])
        self.assertIn("where the adapter rests on a table tsc declares,", row["why"])
        self.assertIn("each pinned by its -before text and declared once", row["why"])
        quiet = self.judge(self.commit({"README.md": "adamic, quiet\n"}))
        self.assertNotIn("adapter-table-mentions", self.rows(quiet))

    def test_a_typescript_pin_owes_its_censuses_declarations_and_the_lane_whole(self):
        # Compiler on #b81yh6t and #7jwbn8y, Nov 29: a bump re-pins stage3/source.json, so the pin alone owes the new
        # tree's stops, the moved sanction and every adapter re-applied with its own tests, and never stock-js-identical
        # (no pin-only bump could meet it) or adapter-plants-red (it changes no adapter). Before its row, review-i read
        # 28 ran this matcher on that diff and every-head alone fired.
        pin = '{\n  "tag": "v6.0.3"\n}\n'
        main = self.commit({"stage3/source.json": pin})
        head = self.commit({"stage3/source.json": pin.replace("v6.0.3", "v6.0.4")}, parent=main)
        report = self.judge(head, main=main)
        self.assertEqual(set(report["fired"]), {"every-head", "typescript-source-pin"}, report["fired"])
        self.assertEqual(self.owed(report), {"format", "touched-packages-whole", "compilercensus", "parallelcensus",
                                             "unit-census-entry", "unit-census-directory", "declarations-identical",
                                             "lane-whole-sealed"}, report["gates"])
        # A path that isn't the pin, unrelated or only named like it, fires neither the row nor the gate
        for path in ("README.md", "stage3/meter/source.json"):
            with self.subTest(path=path):
                quiet = self.judge(self.commit({path: "adamic, quiet\n"}, parent=main), main=main)
                self.assertNotIn("typescript-source-pin", quiet["fired"])
                self.assertNotIn("declarations-identical", self.owed(quiet))

    def test_a_typescript_pin_with_an_adapter_keeps_the_adaptation_choice(self):
        # Compiler's road 2 on #7jwbn8y: a bump that also changes an adapter fires adaptation itself, with its own gates
        # and its choice intact, so the pin's row never cancels the value branch a JavaScript-changing adapter owes
        pin = '{\n  "tag": "v6.0.3"\n}\n'
        main = self.commit({"stage3/source.json": pin})
        head = self.commit({"stage3/source.json": pin.replace("v6.0.3", "v6.0.4"),
                            "stage3/adapt/99-y/adapt.cjs": "module.exports = 2;\n",
                            "stage3/adapt/99-y/LEDGER.md": "# 99-y\n"}, parent=main)
        report = self.judge(head, main=main)
        self.assertEqual(set(report["fired"]), {"every-head", "typescript-source-pin", "adaptation"}, report["fired"])
        self.assertTrue({"stock-js-identical", "adapter-plants-red", "lane-whole-sealed", "value-count-reached",
                         "adaptation-value-identical"} <= self.owed(report), report["gates"])
        self.assertIn("adapter-output-test", self.rows(report))
        self.assertEqual([(choice["rule"], choice["identity"], choice["value"]) for choice in report["choices"]],
                         [("adaptation", "stock-js-identical",
                           ["value-count-reached", "adaptation-value-identical", "adapter-output-test"])],
                         report["choices"])

    def test_buildcache_routes_alone(self):
        report = self.assertFires({"internal/build_cache/cache.go": "package build_cache\n\nvar x = 1\n"}, "buildcache")
        self.assertTrue(any("alone" in note for note in report["notes"]))

    # Freshness, hashes and the refusal.

    def test_a_head_with_every_job_is_ready(self):
        head = self.commit({"internal/native/emit.go": "package native\n\nvar ready = 1\n"})
        report = self.judge(head)
        report = self.judge(head, self.every_green(head, report))
        self.assertEqual(report["missing"], [], report)

    def test_fresh_base(self):
        # main moves twice past the head's base: once outside lowering, once inside it, there changing the head's own
        # file, so the overlap test fails and the stale pair is refused (test_a_stale_pair_* hold the overlap's cases)
        head = self.commit({"internal/native/emit.go": "package native\n\nvar fresh = 1\n"})
        quiet = self.commit({"README.md": "adamic, moved\n"})
        lowered = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 2 }\n",
                               "internal/native/emit.go": "package native\n\nvar lowered = 1\n"}, parent=quiet)
        rows = self.every_green(head, self.judge(head))
        report = self.judge(head, rows, main=quiet)
        self.assertEqual(report["missing"], [], "a base with no lowering change since is fresh")
        self.assertIsNone(report["overlap"])
        self.assertNotIn("paired-overlap", self.rows(report))
        report = self.judge(head, rows, main=lowered)
        self.assertEqual(sorted(report["missing"]),
                         ["admission-delta", "paired-overlap", "unit-census-directory", "unit-census-entry"])
        for gate in ("unit-census-entry", "unit-census-directory"):
            entry = next(e for e in report["gates"] if e["name"] == gate)
            self.assertIn("stale", entry["why"])
            # the printed ask is main's own recipe, on a machine that lays the history its base is read from
            self.assertIn(f'"$(git -C {self.root} show {lowered}:cloud/gates/{gate}.sh)" --kind proof', entry["ask"])
            self.assertTrue(entry["ask"].endswith(f"--at adamic@{head} --size F64 --ceiling 120m --needs History"),
                            entry["ask"])
        # a base off main is never fresh
        side = self.commit({"README.md": "a side branch\n"})
        rows = [row if row["title"].split()[0] not in gates.PairedGates else self.job(row["title"].split()[0], head, side)
                for row in rows]
        self.assertEqual(sorted(self.judge(head, rows)["missing"]),
                         ["admission-delta", "unit-census-directory", "unit-census-entry"])

    # Compiler's overlap test (#vkg2c9v, Nov 29 22:24:49Z): a pair stale at its base passes there, named stale, when the
    # merge with main's tip is clean and no file is shared, and refuses with a re-cut when either fails.
    noneAdmitted = "  verdict pass, admitted 0, admitted_paths listed 0\n"

    def stale_pair(self, on_main, on_head, admitted=noneAdmitted, start=None):
        """A compiler head cut on start (main's first commit unless named), main moved past it by a lowering-side change
        and on_main, every gate's job green at the head's base, the admission delta's tail listing what it admitted, and
        the report against the moved main."""
        start = start or self.main
        moved = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 3 }\n", **on_main},
                            parent=start)
        head = self.commit({"internal/native/emit.go": "package native\n\nvar stale = 1\n", **on_head}, parent=start)
        rows = [dict(row, tailText=admitted + row["tailText"]) if row["title"].startswith("admission-delta ") else row
                for row in self.every_green(head, self.judge(head, main=moved), base=start)]
        return self.judge(head, rows, main=moved)

    def test_a_stale_pair_with_an_empty_overlap_passes_at_its_base(self):
        listed = ("  verdict pass, admitted 2, admitted_paths listed 2\n    admitted internal/oracle/testdata/a.ts\n"
                  "    admitted internal/oracle/testdata/b.ts\n")
        report = self.stale_pair({"README.md": "adamic, moved on main\n"}, {}, listed)
        self.assertEqual(report["missing"], [], report)
        self.assertEqual((report["overlap"]["mergeTree"], report["overlap"]["shared"]), ("clean", []))
        for gate in gates.PairedGates:
            with self.subTest(gate=gate):
                self.assertTrue(self.gate(report, gate)["why"].startswith(
                    f"passed at base {self.main[:8]}, stale by 1 lowering-side files, overlap empty"), self.gate(report, gate))
        self.assertTrue(self.gate(report, "admission-delta")["why"].endswith(
            ", newly admitted 2: internal/oracle/testdata/a.ts, internal/oracle/testdata/b.ts"))
        row = self.rows(report)["paired-overlap"]
        self.assertTrue(row["satisfied"], row)
        self.assertEqual(row["rule"], "compiler-change")
        for part in (f"base {self.main[:8]}, stale by 1 lowering-side files of the 2 main changed since",
                     "merge-tree --write-tree against main's tip: clean",
                     "files both the head and main changed since the base: none",
                     "newly admitted 2: internal/oracle/testdata/a.ts, internal/oracle/testdata/b.ts"):
            self.assertIn(part, row["why"])
        # printed whole, for the accept comment
        printed = io.StringIO()
        with contextlib.redirect_stdout(printed):
            gates.print_report(report)
        self.assertIn("  found      paired-overlap           (compiler-change) base ", printed.getvalue())

    def test_a_stale_pair_sharing_a_file_refuses(self):
        # main and the head change one file on lines apart, so the merge is clean and only the shared file refuses
        shared = "".join(f"line {number}\n" for number in range(1, 8))
        start = self.commit({"notes/shared.md": shared})
        report = self.stale_pair({"notes/shared.md": shared.replace("line 1\n", "line one\n")},
                                 {"notes/shared.md": shared.replace("line 7\n", "line seven\n")}, start=start)
        self.assertEqual((report["overlap"]["mergeTree"], report["overlap"]["shared"]), ("clean", ["notes/shared.md"]))
        self.assertEqual(sorted(report["missing"]),
                         ["admission-delta", "paired-overlap", "unit-census-directory", "unit-census-entry"])
        for gate in gates.PairedGates:
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertIn("is stale", entry["why"])
                self.assertIn("the head changes notes/shared.md, which main changed since its base: re-cut onto main's "
                              "tip and rerun every gate the head owes", entry["why"])
                self.assertIsNotNone(entry["ask"])
        row = self.rows(report)["paired-overlap"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("files both the head and main changed since the base: notes/shared.md", row["why"])
        self.assertTrue(row["why"].endswith("re-cut onto main's tip and rerun every gate the head owes"), row["why"])

    def test_a_stale_pair_whose_merge_conflicts_refuses(self):
        # a file on main where the head adds a directory: no path is shared, so the merge alone refuses
        report = self.stale_pair({"notes": "a file on main\n"}, {"notes/a.md": "a directory on the head\n"})
        self.assertEqual((report["overlap"]["mergeTree"], report["overlap"]["shared"]), ("conflicts", []))
        self.assertEqual(sorted(report["missing"]),
                         ["admission-delta", "paired-overlap", "unit-census-directory", "unit-census-entry"])
        for gate in gates.PairedGates:
            with self.subTest(gate=gate):
                self.assertIn("git merge-tree against main's tip conflicts in notes", self.gate(report, gate)["why"])
        self.assertIn("merge-tree --write-tree against main's tip: conflicts in notes", self.rows(report)["paired-overlap"]["why"])

    def test_a_stale_head_that_admitted_none_says_zero(self):
        report = self.stale_pair({}, {})
        self.assertEqual(report["missing"], [], report)
        self.assertEqual(report["overlap"]["admitted"], [])
        self.assertTrue(self.gate(report, "admission-delta")["why"].endswith(", newly admitted 0"))
        self.assertIn("; newly admitted 0;", self.rows(report)["paired-overlap"]["why"])
        # a tail listing fewer than it admitted, as the recipe's first 40 of more, can't list them, so the stale delta refuses
        report = self.stale_pair({}, {}, "  verdict pass, admitted 41, admitted_paths listed 41\n    admitted a.ts\n")
        self.assertEqual(report["missing"], ["admission-delta"], report)
        self.assertIn("its tail lists 1 of the 41 programs it admitted", self.gate(report, "admission-delta")["why"])
        self.assertIn("newly admitted none listed: admission-delta isn't held at the head",
                      self.rows(report)["paired-overlap"]["why"])
        # a head that owes no admission delta, an adapter's, says so
        moved = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 4 }\n"})
        head = self.commit({"stage3/adapt/99-x/adapt.cjs": "module.exports = 1;\n"})
        report = self.judge(head, self.every_green(head, self.judge(head, main=moved)), main=moved)
        self.assertNotIn("admission-delta", self.owed(report))
        self.assertIn("newly admitted none listed: the head owes no admission-delta",
                      self.rows(report)["paired-overlap"]["why"])

    def test_a_recipe_whose_hash_differs_is_missing(self):
        head = self.commit({"README.md": "adamic, hashed\n"})
        rows = self.every_green(head, self.judge(head))
        rows[0] = dict(rows[0], commandSha256=hashlib.sha256(b"go test ./internal/compiler_census/").hexdigest())
        report = self.judge(head, rows)
        self.assertEqual(report["missing"], [rows[0]["title"].split()[0]])
        entry = next(e for e in report["gates"] if e["name"] == report["missing"][0])
        self.assertIn("command isn't the recipe", entry["why"])

    def test_a_job_at_another_sha_or_red_is_missing(self):
        head = self.commit({"README.md": "adamic, elsewhere\n"})
        rows = self.every_green(head, self.judge(head))
        rows[0] = dict(rows[0], atSha=self.main)
        rows[1] = dict(rows[1], exit=1)
        report = self.judge(head, rows)
        self.assertEqual(sorted(report["missing"]), sorted(row["title"].split()[0] for row in rows[:2]))

    def test_the_newest_verdict_at_the_head_decides(self):
        head = self.commit({"README.md": "adamic, flaked\n"})
        rows = self.every_green(head, self.judge(head))
        green = next(row for row in rows if row["title"].startswith("compilercensus "))
        red = dict(self.job("compilercensus", head, exit=1, job_id="J-redlast"), endedAt="2026-11-23T11:00:00Z")
        report = self.judge(head, rows + [red])
        self.assertEqual(report["missing"], ["compilercensus"])
        self.assertIn("J-redlast", next(e for e in report["gates"] if e["name"] == "compilercensus")["why"])
        # red first, then green: the green is the newest verdict
        earlier = dict(red, endedAt="2026-11-23T09:00:00Z")
        report = self.judge(head, rows + [earlier])
        self.assertEqual(report["missing"], [])
        self.assertEqual(next(e for e in report["gates"] if e["name"] == "compilercensus")["job"], green["id"])
        # a run that ended with no verdict of its own is passed over
        for outcome in ("Infrastructure", "Cancelled", "Superseded", None):
            with self.subTest(outcome=outcome):
                passed = dict(red, id="J-noverdc", outcome=outcome, exit=None)
                self.assertEqual(self.judge(head, rows + [passed])["missing"], [])
        # a paired gate's newest verdict, red, refuses it though an older green is fresh
        native = self.commit({"internal/native/emit.go": "package native\n\nvar paired = 1\n"})
        rows = self.every_green(native, self.judge(native))
        paired = dict(self.job("unit-census-entry", native, self.main, exit=1, job_id="J-pairred"), endedAt="2026-11-23T11:00:00Z")
        self.assertEqual(self.judge(native, rows + [paired])["missing"], ["unit-census-entry"])

    def test_ends_read_as_instants_and_a_tie_refuses(self):
        head = self.commit({"README.md": "adamic, at the same time\n"})
        rows = self.every_green(head, self.judge(head))
        green = next(row for row in rows if row["title"].startswith("compilercensus "))
        # a red a tenth of a second later, its end spelled with more precision than the green's
        red = dict(self.job("compilercensus", head, exit=1, job_id="J-tenthrd"), endedAt="2026-11-23T10:00:00.100Z")
        self.assertEqual(self.judge(head, rows + [red])["missing"], ["compilercensus"])
        tied = dict(red, endedAt=green["endedAt"])
        self.assertEqual(self.judge(head, rows + [tied])["missing"], ["compilercensus"])

    def test_an_end_with_no_zone_is_a_missing_proof(self):
        head = self.commit({"README.md": "adamic, zoneless\n"})
        rows = [dict(row, endedAt="2026-11-23T10:00:00") if row["title"].startswith("compilercensus ") else row
                for row in self.every_green(head, self.judge(head))]
        report = self.judge(head, rows)
        self.assertEqual(report["missing"], ["compilercensus"])
        self.assertIn("no end that reads", next(e for e in report["gates"] if e["name"] == "compilercensus")["why"])

    def paired(self, tail, head=None, main=None):
        """The report for a compiler head whose unit-census-entry job ends on this tail."""
        head = head or self.commit({"internal/native/emit.go": "package native\n\nvar verdict = 1\n"})
        rows = [dict(row, tailText=tail(head)) if row["title"].startswith("unit-census-entry ") else row
                for row in self.every_green(head, self.judge(head, main=main), base=self.git("rev-parse", head + "^"))]
        return self.judge(head, rows, main=main)

    def test_a_paired_verdict_names_the_jobs_head(self):
        self.assertEqual(self.paired(lambda head: f"VERDICT PASS unit-census-entry head {head} base {self.main}\n")["missing"], [])
        report = self.paired(lambda head: f"VERDICT PASS unit-census-entry head {'e' * 40} base {self.main}\n")
        self.assertEqual(report["missing"], ["unit-census-entry"])
        self.assertIn("names the head eeeeeeee", next(e for e in report["gates"] if e["name"] == "unit-census-entry")["why"])

    def test_a_paired_verdict_measured_the_heads_parent(self):
        # main moves outside lowering and the head is cut on it: the old main is fresh, but it isn't what HEAD^ measured
        moved = self.commit({"README.md": "adamic, before the head\n"})
        head = self.commit({"internal/native/emit.go": "package native\n\nvar parent = 1\n"}, parent=moved)
        report = self.paired(lambda head: f"VERDICT PASS unit-census-entry head {head} base {self.main}\n", head=head, main=moved)
        self.assertEqual(report["missing"], ["unit-census-entry"])
        self.assertIn("not the head's parent", next(e for e in report["gates"] if e["name"] == "unit-census-entry")["why"])

    def test_a_paired_verdict_is_the_tails_final_line(self):
        report = self.paired(lambda head: f"VERDICT PASS unit-census-entry head {head} base {self.main}\n"
                                          "Traceback (most recent call last):\n  a later failure\n")
        self.assertEqual(report["missing"], ["unit-census-entry"])
        self.assertIn("doesn't end on a passing verdict line", next(e for e in report["gates"] if e["name"] == "unit-census-entry")["why"])

    def test_a_head_is_one_change(self):
        # Adamic's rule (14:33Z): a head is one change's diff against main's tip
        head = self.commit({"README.md": "one\n"})
        self.assertTrue(self.rows(self.judge(head))["one-head"]["satisfied"], "one commit is one change")
        # a merge on main that joins two heads is two, and the report says so
        other = self.commit({"cloud/other.md": "another head\n"})
        self.git("checkout", "-q", "--detach", head)
        self.git("merge", "-q", "--no-ff", "-m", "two heads", other)
        pair = self.git("rev-parse", "HEAD")
        self.git("checkout", "-q", "--detach", self.main)
        self.git("merge", "-q", "--no-ff", "-m", "two heads onto main", pair)
        joined = self.git("rev-parse", "HEAD")
        row = self.rows(self.judge(joined))["one-head"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("merges 2 heads main doesn't hold", row["why"])
        self.assertIn("more than one head", row["why"])

    def test_a_head_is_one_commit_on_main(self):
        # Every recipe reads its base as HEAD^ (gate_base), so on a head of several commits each paired gate measures
        # the last commit alone: family 26's census at 6d87748c measured part (b) alone (Compiler on #vkg2c9v, Nov 29).
        # The script refuses it before anything else is read, by its count of commits past main's tip
        one = self.commit({"internal/native/emit.go": "package native\n\nvar stacked = 1\n"})
        self.assertEqual(self.judge(one)["commits"], 1)
        # one commit on a main that has moved on since its cut is still one commit on main, for fresh to judge
        moved = self.commit({"README.md": "adamic, moved past the cut\n"})
        self.assertEqual(self.judge(one, main=moved)["commits"], 1)
        two = self.commit({"internal/native/emit.go": "package native\n\nvar stacked = 2\n"}, parent=one)
        three = self.commit({"internal/native/emit.go": "package native\n\nvar stacked = 3\n"}, parent=two)
        for head, commits, main in ((two, 2, self.main), (three, 3, self.main), (three, 3, moved)):
            with self.subTest(commits=commits, main=main[:8]):
                with self.assertRaises(gates.Unreadable) as refused:
                    self.judge(head, main=main)
                self.assertEqual(str(refused.exception), f"FAIL base: head is {commits} commits on main; squash to one")
        # a merge of main into a head reads the head's own commit as HEAD^, so it is refused too
        self.git("checkout", "-q", "--detach", one)
        self.git("merge", "-q", "--no-ff", "-m", "main into the head", moved)
        merged = self.git("rev-parse", "HEAD")
        with self.assertRaises(gates.Unreadable) as refused:
            self.judge(merged, main=moved)
        self.assertEqual(str(refused.exception), "FAIL base: head is 2 commits on main; squash to one")
        # from the command line it asks nothing: exit 2, the words on stderr and no report
        jobs = Path(self.temporary.name) / "stacked.json"
        jobs.write_text("[]")
        result = subprocess.run([sys.executable, "-B", str(Script), "--head", three, "--main", self.main,
                                 "--repository", str(self.root), "--jobs", str(jobs), "--task", "v3q9ayd"],
                                capture_output=True, text=True, env=self.environment)
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertEqual(result.stderr, "submit-gates: FAIL base: head is 3 commits on main; squash to one\n")
        self.assertEqual(result.stdout, "")

    # A stack submitted with `ahra loom submit --parent` (Compiler on #etgb12g, Nov 29): each member one commit on its
    # parent, the root one commit on main, at most five deep, and a member's paired base its parent's sha.

    def stack(self, depth, start=None, on_member=None):
        """A stack of depth one-commit compiler members on start (main's first commit unless named), each with its files,
        as [head, its parent, ..., the root]."""
        members = [start or self.main]
        for number in range(depth):
            files = (on_member or {}).get(number, {"internal/native/emit.go": f"package native\n\nvar member = {number}\n"})
            members.insert(0, self.commit(files, f"member {number}", parent=members[0]))
        return members[:-1]

    def refused(self, head, parents, main=None):
        with self.assertRaises(gates.Unreadable) as refused:
            self.judge(head, main=main, parents=parents)
        return str(refused.exception)

    def test_a_stack_of_one_commit_members_passes(self):
        for depth in (2, 4, 5):
            with self.subTest(depth=depth):
                head, *parents = self.stack(depth, on_member={depth - 1: {"README.md": f"the head of {depth}\n"}})
                rows = self.every_green(head, self.judge(head, parents=parents), base=parents[0])
                report = self.judge(head, rows, parents=parents)
                self.assertEqual(report["missing"], [], report)
                self.assertEqual((report["stack"], report["base"], report["overlap"]), ([head, *parents], self.main, None))
                for gate in gates.PairedGates:
                    self.assertEqual(self.gate(report, gate)["why"],
                                     f"green at its parent {parents[0][:8]}, on the stack's base {self.main[:8]}, fresh")
                # its rules fire on the stack's whole change: the members' internal/native fires compiler-change on
                # a head that changes only README.md
                self.assertIn("compiler-change", report["fired"])
                # a member's paired base is its parent: a job that measured the stack's base is no evidence
                measured_main = [self.job(row["title"].split()[0], head, self.main) if row["title"].split()[0] in
                                 gates.PairedGates else row for row in rows]
                self.assertEqual(sorted(self.judge(head, measured_main, parents=parents)["missing"]),
                                 sorted(gates.PairedGates))
                # with no --parent, today's rule stands: a child is several commits on main
                self.assertEqual(self.refused(head, None), f"FAIL base: head is {depth} commits on main; squash to one")

    def test_a_stale_stack_reads_its_overlap_at_the_stacks_base(self):
        # main moves past the root's base by a lowering-side change; the members' own changes to one file are the
        # stack's, never main's, so the overlap is empty and the pair passes at the head's parent, named stale
        head, parent = self.stack(2)
        moved = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 5 }\n"})
        rows = [dict(row, tailText=self.noneAdmitted + row["tailText"]) if row["title"].startswith("admission-delta ")
                else row for row in self.every_green(head, self.judge(head, main=moved, parents=[parent]), base=parent)]
        report = self.judge(head, rows, main=moved, parents=[parent])
        self.assertEqual(report["missing"], [], report)
        self.assertEqual((report["overlap"]["base"], report["overlap"]["shared"]), (self.main, []))
        self.assertTrue(self.gate(report, "unit-census-entry")["why"].startswith(
            f"passed at its parent {parent[:8]}, on the stack's base {self.main[:8]}, stale by 1 lowering-side files, "
            "overlap empty"), self.gate(report, "unit-census-entry"))
        # a file main changed under the root's base that a member changes too refuses the pair
        moved = self.commit({"internal/native/emit.go": "package native\n\nvar moved = 1\n"})
        self.assertEqual(sorted(self.judge(head, rows, main=moved, parents=[parent])["missing"]),
                         ["admission-delta", "paired-overlap", "unit-census-directory", "unit-census-entry"])

    def test_a_child_two_commits_on_its_parent_refuses(self):
        root, = self.stack(1)
        middle = self.commit({"README.md": "a commit the child never named\n"}, parent=root)
        head = self.commit({"internal/native/emit.go": "package native\n\nvar child = 1\n"}, parent=middle)
        self.assertEqual(self.refused(head, [root]),
                         f"FAIL base: head {head[:8]} is 2 commits on its parent {root[:8]}; squash to one")
        off = self.commit({"README.md": "off the stack\n"})
        self.assertEqual(self.refused(head, [off]), f"FAIL base: head {head[:8]} isn't built on its parent {off[:8]}")

    def test_a_stack_more_than_five_deep_refuses(self):
        head, *parents = self.stack(6)
        self.assertEqual(self.refused(head, parents), "FAIL base: the stack is 6 deep counting the head; Loom stacks at most 5")

    def test_a_parent_not_one_commit_on_its_own_parent_refuses(self):
        root, = self.stack(1)
        first = self.commit({"README.md": "the parent's first commit\n"}, parent=root)
        second = self.commit({"internal/native/emit.go": "package native\n\nvar parent = 2\n"}, parent=first)
        head = self.commit({"internal/native/emit.go": "package native\n\nvar child = 2\n"}, parent=second)
        self.assertEqual(self.refused(head, [second, root]),
                         f"FAIL base: stack member {second[:8]} is 2 commits on its parent {root[:8]}; squash to one")
        # named without its own parent, the root it stands on is two commits on main
        self.assertEqual(self.refused(head, [second]),
                         f"FAIL base: the stack's root, stack member {second[:8]}, is 3 commits on main; squash to one")
        # a member main already holds, or a merge, is never a member
        child = self.commit({"internal/native/emit.go": "package native\n\nvar child = 4\n"}, parent=root)
        self.assertEqual(self.refused(child, [root, self.main]),
                         f"FAIL base: stack member {self.main[:8]} is already on main {self.main[:8]}; name the stack "
                         "from its first member main doesn't hold")
        side = self.commit({"README.md": "a side line\n"})
        self.git("checkout", "-q", "--detach", root)
        self.git("merge", "-q", "--no-ff", "-m", "a side line into a member", side)
        merged = self.git("rev-parse", "HEAD")
        child = self.commit({"internal/native/emit.go": "package native\n\nvar child = 3\n"}, parent=merged)
        self.assertEqual(self.refused(child, [merged, root]),
                         f"FAIL base: stack member {merged[:8]} is a merge or has no parent; each member is one commit "
                         "on its parent")

    def test_a_stack_from_the_command_line(self):
        head, parent = self.stack(2)
        jobs = Path(self.temporary.name) / "stack.json"
        jobs.write_text("[]")
        command = [sys.executable, "-B", str(Script), "--head", head, "--main", self.main, "--repository", str(self.root),
                   "--jobs", str(jobs), "--task", "v3q9ayd", "--parent", parent]
        result = subprocess.run(command, capture_output=True, text=True, env=self.environment)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn(f"submit-gates: head {head[:8]} on {self.main[:8]}, main's tip {self.main[:8]}, stacked 2 deep on "
                      f"its parent {parent[:8]}", result.stdout)
        # --parent names one head's stack
        result = subprocess.run(command + ["--head", parent], capture_output=True, text=True, env=self.environment)
        self.assertEqual((result.returncode, result.stderr),
                         (2, "submit-gates: --parent names one head's stack; give it one --head\n"))

    # Compiler's wave census (Nov 30 on #bbssdcy): one probe job per pass runs stage3/census/wave over a stack of heads at
    # a main commit, and holds a head's census gates when its stack names the head and attributes 0 units newly stopping
    # to it; a head it doesn't name falls back to its own pair.
    waveCode = {f"stage3/census/wave/{name}": f"# stage3/census/wave/{name}, as main holds it\n"
                for name in ("wave.sh", "wave.py", "run.sh", "tables.py", "patches.py")}
    # main's prepare.py, whose SCRIPTS the script reads for the code a probe lays, never running it
    wavePrepare = ('"""Lay a wave probe without updating the source repository."""\nimport sys\n\n'
                   'SCRIPTS = ("wave.sh", "wave.py", "run.sh", "tables.py", "patches.py")\n\n\n'
                   'def prepare(out, base, names):\n    raise SystemExit("a stand-in")\n')
    waveIds = {"unit-census-entry": "J-waveent", "unit-census-directory": "J-wavedir"}
    waveStop = ["NotYet", "src/compiler/binder.ts:10:9", "first reason", "lowering"]

    def wave_unit(self, name):
        return ["src/compiler/binder.ts", name, "KindFunctionDeclaration", 1]

    def wave_log(self, manifest, selected, stopping=1):
        """A wave's whole log as stage3/census/wave/wave.py prints it (main, Wave.run and verdict), its SITE record in
        testdata/j-87x3s1p-sites.txt's form: the stopping head, the first unless named, newly stops one unit and adds
        another that stops, the other clears one and moves one, so the wave ends newly-stopping 2 on that head's units."""
        moved = ["NotYet", "src/compiler/binder.ts:20:8", "second reason", "lowering"]
        site = ["NotYet", "src/compiler/binder.ts:20:8", "second reason", "src/compiler/binder.ts: stage 0 can't lower "
                "second reason yet", "lowering"]
        lines = [
            "PHASE shared-setup wall_seconds=41.0",
            f"WAVE base={manifest['base']} pass={selected} scratch=/run/loom-scratch/wave-q0tyz8uw",
            "RESTRICTED workers=4 slot_bytes=25769803776 files=1 units=4",
        ]
        for number, head in enumerate(manifest["heads"], 1):
            lines.append("HEAD " + json.dumps({"number": number, **head}))
            if number == stopping:
                lines.append("CHANGE " + json.dumps({"change": "newly stopping", "unit": self.wave_unit("bind"),
                                                     "before": None, "after": self.waveStop}))
            else:
                lines.append("CHANGE " + json.dumps({"change": "cleared", "unit": self.wave_unit("bindEach"),
                                                     "before": self.waveStop, "after": None}))
                lines.append("CHANGE " + json.dumps({"change": "moved", "unit": self.wave_unit("bindChildren"),
                                                     "before": self.waveStop, "after": moved}))
        lines += [
            f"ADDED {json.dumps(self.wave_unit('bindAdded'))} at {manifest['heads'][stopping - 1]['name']} first stop "
            f"{json.dumps(self.waveStop)}",
            "SITE " + json.dumps({"change": "added", "unit": self.wave_unit("bindChildren"), "site": site}),
            "PHASE total wall_seconds=3527.5",
            "TOTALS newly-stopping=2 cleared=1 moved=1 relocated=0",
            "VERDICT newly-stopping 2",
        ]
        return "\n".join(lines) + "\n"

    def wave(self, probe_files=None, layout="side", stopping=1, prepare=None):
        """A main holding the wave's code and prepare.py (prepare in its place when named); three adaptation heads cut on
        it, a, b and c, and a child stacked on a; a wave of two of them, laid as layout names; the probe commit Loom lays
        on that main, with the manifest prepare.py writes and the wave's code (probe_files added or in its place); and the
        wave's entry and directory jobs, each exit 1 on the stopping head's units, with their whole logs for --log.

        The layouts, each as (head, laid_from, laid_from_head): side, a and b each laid from main; stacked, a from main
        and the child from a; reversed, the child listed before a and laid from it; unchained, c and then the child laid
        from main, its parent a left out; old, a and the child in a manifest from before laid_from_head."""
        main = self.commit({**self.waveCode, "stage3/census/wave/prepare.py": prepare or self.wavePrepare},
                           "the wave's code on main")
        heads = [self.commit({f"stage3/adapt/99-{name}/adapt.cjs": f"module.exports = '{name}';\n",
                              f"stage3/adapt/99-{name}/LEDGER.md": f"# 99-{name}\n"}, f"head {name}", parent=main)
                 for name in "abc"]
        a, b, c = heads
        child = self.commit({"stage3/adapt/99-d/adapt.cjs": "module.exports = 'd';\n",
                             "stage3/adapt/99-d/LEDGER.md": "# 99-d\n"}, "a child stacked on a", parent=a)
        layouts = {"side": [(a, main, None), (b, main, None)], "stacked": [(a, main, None), (child, a, 1)],
                   "reversed": [(child, a, 2), (a, main, None)], "unchained": [(c, main, None), (child, main, None)],
                   "old": [(a, main, None), (child, a, 1)]}
        manifest = {"base": main, "main": main, "heads": [
            {"name": sha, "sha": sha, "merge_base": main,
             **({} if layout == "old" else {"laid_from": laid_from, "laid_from_head": laid_from_head}),
             "patch": f"{number:02d}-{sha}.patch", "sha256": hashlib.sha256(sha.encode()).hexdigest(),
             "paths": [f"stage3/adapt/{sha[:8]}/adapt.cjs"]}
            for number, (sha, laid_from, laid_from_head) in enumerate(layouts[layout], 1)]}
        laid = {"probe/manifest.json": json.dumps(manifest, indent=2) + "\n",
                "probe/units-compare.py": (Cloud / "gates" / "units-compare.py").read_text(),
                **{f"probe/{item['patch']}": f"a patch from {item['merge_base']}\n" for item in manifest["heads"]},
                **{"probe/" + path.rsplit("/", 1)[1]: text for path, text in self.waveCode.items()}, **(probe_files or {})}
        probe = self.commit(laid, f"probe: {len(laid)} files laid at probe/ on {main}", parent=main)
        recipes = json.loads((Cloud / "gates" / "diff-to-gates.json").read_text())["waveRecipes"]
        rows, logs = [], []
        for gate, selected in gates.WaveGates.items():
            log = self.wave_log(manifest, selected, stopping)
            path = Path(self.temporary.name) / f"{self.waveIds[gate]}-{probe}.log"
            path.write_bytes(log.encode())
            logs.append(str(path))
            rows.append({"id": self.waveIds[gate], "atRepository": "adamic", "atSha": probe,
                         "commandSha256": hashlib.sha256(recipes[gate].encode()).hexdigest(), "outcome": "Exit",
                         "exit": 1, "tailText": "".join(log.splitlines(keepends=True)[-2:]),
                         "logSha256": hashlib.sha256(log.encode()).hexdigest(), "title": f"wave census, {selected} pass",
                         "task": "s6hy850", "endedAt": "2026-11-30T00:13:25.060Z"})
        return {"main": main, "heads": heads, "child": child, "probe": probe, "rows": rows, "logs": logs}

    def test_a_wave_naming_the_head_with_none_newly_stopping_holds_its_censuses(self):
        # the second head of the wave: the job exits 1 on the first head's units, which aren't this head's
        wave = self.wave()
        head = wave["heads"][1]
        report = self.judge(head, wave["rows"], main=wave["main"], logs=wave["logs"])
        for gate, selected in gates.WaveGates.items():
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertEqual(entry["job"], self.waveIds[gate], entry)
                self.assertEqual(entry["why"], f"{self.waveIds[gate]}'s {selected} wave on base {wave['main'][:8]}, the "
                                 "head 2 of 2: 0 newly stopping at the head (1 cleared, 1 moved), fresh; the wave's "
                                 "TOTALS newly-stopping=2 cleared=1 moved=1 relocated=0, VERDICT newly-stopping 2")
                self.assertNotIn(gate, report["missing"])
        row = self.rows(report)["wave-census"]
        self.assertTrue(row["satisfied"], row)
        self.assertEqual(row["rule"], "adaptation")
        self.assertTrue(row["why"].startswith(f"unit-census-entry: J-waveent's entry wave on base {wave['main'][:8]}, "
                                              "the head 2 of 2: 0 newly stopping"), row["why"])
        # the whole log is the evidence, since a row's tail holds only the last lines: without it the pair decides, and
        # the head has none
        report = self.judge(head, wave["rows"], main=wave["main"])
        entry = self.gate(report, "unit-census-entry")
        self.assertFalse(entry["satisfied"], entry)
        self.assertIn("no job ran the command; no wave holds it: J-waveent's entry wave on base", entry["why"])
        self.assertIn(f"isn't read: its whole log isn't given, `ahra loom job J-waveent --log --sha256 "
                      f"{wave['rows'][0]['logSha256']} > <file>` and then --log <file>", entry["why"])
        self.assertNotIn("wave-census", self.rows(report))
        # a probe whose code isn't main's is no evidence, since the probe's code is the judge
        forged = self.wave({"probe/wave.py": "print('VERDICT clean')\n"})
        entry = self.gate(self.judge(forged["heads"][1], forged["rows"], main=forged["main"], logs=forged["logs"]),
                          "unit-census-entry")
        self.assertFalse(entry["satisfied"], entry)
        self.assertIn("ran a probe/wave.py that isn't main's stage3/census/wave/wave.py", entry["why"])
        # main moved past the wave's base by a lowering-side change: freshness is read at the wave's base, where an empty
        # overlap passes it, named stale
        moved = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() { _ = 6 }\n"}, parent=wave["main"])
        report = self.judge(head, wave["rows"], main=moved, logs=wave["logs"])
        self.assertEqual(report["overlap"]["base"], wave["main"])
        entry = self.gate(report, "unit-census-entry")
        self.assertEqual(entry["job"], "J-waveent", entry)
        self.assertIn(f"(1 cleared, 1 moved), passed at the wave's base {wave['main'][:8]}, stale by 1 lowering-side "
                      "files, overlap empty", entry["why"])

    def test_a_wave_naming_the_head_with_a_unit_newly_stopping_refuses_naming_it(self):
        wave = self.wave()
        head = wave["heads"][0]
        # the head's own pair, green at its parent, doesn't lift what the wave attributes to it
        pairs = [self.job(gate, head, wave["main"]) for gate in gates.WaveGates]
        report = self.judge(head, wave["rows"] + pairs, main=wave["main"], logs=wave["logs"])
        for gate, selected in gates.WaveGates.items():
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertFalse(entry["satisfied"], entry)
                self.assertIn(gate, report["missing"])
                self.assertEqual(entry["why"], f"{self.waveIds[gate]}'s {selected} wave on base {wave['main'][:8]}, the "
                                 "head 1 of 2, attributes 2 units newly stopping to the head: src/compiler/binder.ts bind "
                                 "KindFunctionDeclaration 1, src/compiler/binder.ts bindAdded KindFunctionDeclaration 1")
        row = self.rows(report)["wave-census"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("wave-census", report["missing"])

    def test_a_head_the_wave_doesnt_name_falls_back_to_its_own_pair(self):
        wave = self.wave()
        head = wave["heads"][2]
        report = self.judge(head, wave["rows"], main=wave["main"], logs=wave["logs"])
        for gate in gates.WaveGates:
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertFalse(entry["satisfied"], entry)
                self.assertEqual(entry["why"], "no job ran the command")
        self.assertNotIn("wave-census", self.rows(report))
        pairs = [self.job(gate, head, wave["main"]) for gate in gates.WaveGates]
        report = self.judge(head, wave["rows"] + pairs, main=wave["main"], logs=wave["logs"])
        for gate, pair in zip(gates.WaveGates, pairs):
            with self.subTest(gate=gate):
                self.assertEqual((self.gate(report, gate)["job"], self.gate(report, gate)["why"]),
                                 (pair["id"], "fresh and green"))

    # A stacked `--parent` child (Compiler, Nov 30 on #dkq37g5): it counts a wave that lays the stack cumulatively, each
    # head on the one below, its manifest naming the child's whole parent chain in order, and is judged by its own
    # attribution; a chain out of order or incomplete falls back to its pair.

    def child_report(self, wave, pairs=False):
        """The report for the wave's child, stacked on a, with its own pair green at a when pairs is set."""
        rows = wave["rows"] + ([self.job(gate, wave["child"], wave["heads"][0]) for gate in gates.WaveGates] if pairs else [])
        return self.judge(wave["child"], rows, main=wave["main"], parents=[wave["heads"][0]], logs=wave["logs"])

    def assertFallsBack(self, wave, words):
        """The child's census gates aren't held by the wave, saying why in words, and its own pair holds them."""
        report = self.child_report(wave)
        for gate in gates.WaveGates:
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertFalse(entry["satisfied"], entry)
                self.assertIn(f"no wave holds it: {self.waveIds[gate]}'s {gates.WaveGates[gate]} wave on base "
                              f"{wave['main'][:8]}", entry["why"])
                self.assertIn(f", doesn't count for a stacked child: {words}", entry["why"])
        self.assertNotIn("wave-census", self.rows(report))
        report = self.child_report(wave, pairs=True)
        for gate in gates.WaveGates:
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertTrue(entry["satisfied"], entry)
                self.assertTrue(entry["why"].startswith(f"green at its parent {wave['heads'][0][:8]}, on the stack's base "
                                                        f"{wave['main'][:8]}, fresh"), entry["why"])

    def test_a_child_named_in_order_is_held_by_its_own_attribution(self):
        # its parent a, head 1, newly stops two units, which aren't the child's
        wave = self.wave(layout="stacked", stopping=1)
        report = self.child_report(wave)
        for gate, selected in gates.WaveGates.items():
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertEqual(entry["job"], self.waveIds[gate], entry)
                self.assertEqual(entry["why"], f"{self.waveIds[gate]}'s {selected} wave on base {wave['main'][:8]}, the "
                                 f"head 2 of 2, laid on its whole parent chain {wave['heads'][0][:8]}: 0 newly stopping at "
                                 "the head (1 cleared, 1 moved), fresh; the wave's TOTALS newly-stopping=2 cleared=1 "
                                 "moved=1 relocated=0, VERDICT newly-stopping 2")
        self.assertTrue(self.rows(report)["wave-census"]["satisfied"])

    def test_a_child_newly_stopping_at_itself_refuses_naming_the_unit(self):
        report = self.child_report(self.wave(layout="stacked", stopping=2), pairs=True)
        for gate, selected in gates.WaveGates.items():
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertFalse(entry["satisfied"], entry)
                self.assertTrue(entry["why"].endswith(
                    "the head 2 of 2, attributes 2 units newly stopping to the head: src/compiler/binder.ts bind "
                    "KindFunctionDeclaration 1, src/compiler/binder.ts bindAdded KindFunctionDeclaration 1"), entry["why"])
        self.assertFalse(self.rows(report)["wave-census"]["satisfied"])

    def test_a_child_whose_chain_is_out_of_order_falls_back_to_its_pair(self):
        # the child listed first and laid from a, listed after it: prefix 1 would be the child without its parent
        wave = self.wave(layout="reversed", stopping=2)
        self.assertFallsBack(wave, f"its chain is out of order: head 1, {wave['child'][:8]}, is laid from head 2, which "
                                   "isn't listed before it")

    def test_a_child_whose_chain_is_incomplete_falls_back_to_its_pair(self):
        # its parent a left out of the wave, so the child is laid from main and its patch holds a's change too
        wave = self.wave(layout="unchained", stopping=1)
        a = wave["heads"][0][:8]
        self.assertFallsBack(wave, f"it lays the child on main, not its whole parent chain {a}: {a} isn't in the wave")

    def test_a_child_in_a_manifest_before_laid_from_head_falls_back_to_its_pair(self):
        self.assertFallsBack(self.wave(layout="old", stopping=1),
                             "its manifest names no laid_from_head, as stage3/census/wave/prepare.py wrote before stacked "
                             "heads were laid on their parents")

    def test_a_probe_lays_only_the_code_main_s_prepare_copies_as_main_holds_it(self):
        # the code checked is every script in main's prepare.py SCRIPTS, read by its parser: patches.py among them
        def entry(wave):
            report = self.judge(wave["heads"][1], wave["rows"], main=wave["main"], logs=wave["logs"])
            return self.gate(report, "unit-census-entry")

        forged = entry(self.wave({"probe/patches.py": "def with_ancestors(heads, members):\n    return members\n"}))
        self.assertFalse(forged["satisfied"], forged)
        self.assertIn("ran a probe/patches.py that isn't main's stage3/census/wave/patches.py", forged["why"])
        # a file beside them that prepare doesn't lay, which wave.py would import first
        extra = entry(self.wave({"probe/json.py": "dumps = repr\n"}))
        self.assertFalse(extra["satisfied"], extra)
        self.assertIn("laid probe/json.py in its probe, which prepare.py doesn't lay", extra["why"])
        # a main whose prepare copies no patches.py checks none, and a probe holding one lays a file prepare doesn't
        older = self.wavePrepare.replace(', "patches.py")', ")")
        self.assertIn("laid probe/patches.py in its probe", entry(self.wave(prepare=older))["why"])
        # a SCRIPTS assigned twice, or naming a path out of prepare's directory, can't be read, so no wave counts
        for prepare, words in ((self.wavePrepare + 'SCRIPTS += ("extra.py",)\n', "assigns SCRIPTS 2 times"),
                               (self.wavePrepare.replace('"tables.py"', '"../tables.py"'), "SCRIPTS isn't a tuple of file names")):
            with self.subTest(words=words):
                unread = entry(self.wave(prepare=prepare))
                self.assertFalse(unread["satisfied"], unread)
                self.assertIn(f"isn't read: main's stage3/census/wave/prepare.py {words}", unread["why"])

    # A mutant in the machine form cloud/gates/mutants-red.sh runs: an exact patch, its one test, and its run.
    mutantsFile = "stage3/adapt/99-y/adapt.mutants.md"
    swapRow = "| The pair swapped | `stage3/adapt/99-y/swap.patch` | `TestAdapted` | `go test -count=1 -run '^TestAdapted$' ./stage3/adapt/` |\n"
    dropRow = "| The entry dropped | `stage3/adapt/99-y/drop.patch` | `TestAdapted` | `go test -count=1 -run '^TestAdapted$' ./stage3/adapt/` |\n"
    oneMutant = "# Mutants\n\n| Mutant | Patch | Red | Run |\n|---|---|---|---|\n" + swapRow
    twoOnOneTest = oneMutant + dropRow

    def by_hand_head(self, mutants=None, adapter="module.exports = 2;\n", extra=None):
        """An adaptation head, its *.mutants.md as given (one machine-form mutant unless named), and its green recipe jobs."""
        files = {"stage3/adapt/99-y/adapt.cjs": adapter, "stage3/adapt/99-y/LEDGER.md": "# 99-y\n",
                 self.mutantsFile: self.oneMutant if mutants is None else mutants, **(extra or {})}
        head = self.commit(files)
        return head, self.every_green(head, self.judge(head))

    def hand_job(self, head, job_id, title, exit=0, tail=""):
        return {"id": job_id, "atRepository": "adamic", "atSha": head, "commandSha256": "0" * 64, "outcome": "Exit",
                "exit": exit, "tailText": tail, "title": title, "task": "v3q9ayd", "endedAt": "2026-11-23T10:00:00Z"}

    def red_line(self, head, row=1, patch="stage3/adapt/99-y/swap.patch", test="TestAdapted",
                 run="go test -count=1 -run '^TestAdapted$' ./stage3/adapt/"):
        return (f"VERDICT RED mutants-red {self.mutantsFile}:{row} patch {patch} test {test} "
                f"run {hashlib.sha256(run.encode()).hexdigest()} head {head}")

    def mutant_job(self, head, job_id, row=1, exit=1, tail=None):
        """A job of the mutants-red recipe for the declared mutant at row, its command the recipe with the mutant's name
        written in, ending as the recipe ends when the mutant's test is red, unless the tail is given."""
        command = self.git("show", f"{self.main}:cloud/gates/mutants-red.sh").replace("@MUTANT@", f"{self.mutantsFile}:{row}")
        tail = tail if tail is not None else f"--- FAIL: TestAdapted (0.01s)\nFAIL\n{self.red_line(head, row)}\n"
        return dict(self.hand_job(head, job_id, f"mutants-red {self.mutantsFile}:{row}", exit, tail),
                    commandSha256=hashlib.sha256(command.encode()).hexdigest())

    def gate(self, report, name):
        return next(entry for entry in report["gates"] if entry["name"] == name)

    def test_by_hand_gates_say_what_the_accepter_checks(self):
        # Advisory (Adamic, 14:33Z): no attestation counts; a gate no recipe proves is printed with what to check
        head, rows = self.by_hand_head()
        report = self.judge(head, rows + [self.mutant_job(head, "J-mutant1")])
        for gate in ("stock-js-identical", "value-count-reached", "adapter-plants-red"):
            with self.subTest(gate=gate):
                entry = self.gate(report, gate)
                self.assertFalse(entry["satisfied"])
                self.assertTrue(entry["why"].startswith("owed by hand, the accepter checks: "), entry["why"])
        self.assertTrue(self.gate(report, "mutants-red")["satisfied"], self.gate(report, "mutants-red"))
        # identity or value, the map's thenIf: neither side found, so the identity and the whole branch are listed
        self.assertEqual([choice["by"] for choice in report["choices"]], [None])
        self.assertEqual(sorted(report["missing"]), ["adaptation-value-identical", "adapter-output-test",
                                                     "adapter-plants-red", "adapter-table-mentions",
                                                     "stock-js-identical", "value-count-reached"])

    def test_adaptation_value_identity_is_owed_by_hand(self):
        name = "adaptation-value-identical"
        head = self.commit({"stage3/adapt/99-y/adapt.cjs": "module.exports = 2;\n"})
        report = self.judge(head)
        self.assertIn(name, self.owed(report))
        self.assertIn("value-count-reached", self.owed(report))
        entry = self.gate(report, name)
        self.assertTrue(entry["byHand"])
        self.assertFalse(entry["satisfied"])
        self.assertEqual(entry["why"], "owed by hand, the accepter checks: " + gates.ByHandGates[name])
        quiet = self.judge(self.commit({"README.md": "adamic, quiet\n"}))
        self.assertNotIn(name, self.owed(quiet))

    def test_the_adaptation_accepter_reads_as_compiler_ruled(self):
        accepter = ("Adamic, unless the shape is one she ruled Compiler's (the enumerated-table shape), "
                    "or the head shows value-identity under adaptation-value-identical (her Nov 24 widening); "
                    "anything that changes identity, key order or a failure path stays hers")
        gates_map = json.loads((Cloud / "gates" / "diff-to-gates.json").read_text())
        rule = next(rule for rule in gates_map["rules"] if rule["id"] == "adaptation")
        self.assertEqual(rule["thenIf"]["accepter"], accepter)
        head = self.commit({"stage3/adapt/99-y/adapt.cjs": "module.exports = 2;\n"})
        self.assertIn("adaptation: its accepter is " + accepter, self.judge(head)["notes"])
        quiet = self.commit({"README.md": "adamic, quiet\n"})
        self.assertFalse(any(note.startswith("adaptation: its accepter is") for note in self.judge(quiet)["notes"]))

    def test_a_labelled_green_is_no_evidence(self):
        head, rows = self.by_hand_head()
        labelled = self.hand_job(head, "J-identic", f"stock-js-identical at {head[:8]}: emit byte for byte",
                                 tail="VERDICT PASS stock-js-identical\n")
        entry = self.gate(self.judge(head, rows + [labelled]), "stock-js-identical")
        self.assertFalse(entry["satisfied"])
        self.assertIn("owed by hand", entry["why"])

    def test_a_mutant_is_red_only_by_its_own_line(self):
        # The map's red: exit non-zero with the named test's FAIL line. The recipe prints its RED line only then, so a
        # job is evidence by that line, ending its tail, naming this mutant, its patch, its test, its run and the head
        head, rows = self.by_hand_head()
        judged = lambda job: self.gate(self.judge(head, rows + [job]), "mutants-red")
        self.assertTrue(judged(self.mutant_job(head, "J-mutant1"))["satisfied"])
        # a setup that failed at the right head, exit 1, no test run
        setup = self.mutant_job(head, "J-mutant1", tail="FAIL patch: stage3/adapt/99-y/swap.patch doesn't apply to the head\n"
                                                        f"VERDICT FAIL mutants-red head {head} base none failed: patch\n")
        self.assertFalse(judged(setup)["satisfied"])
        self.assertIn("doesn't end on the line that names TestAdapted red", judged(setup)["why"])
        # another test failed, the named one not
        other = self.mutant_job(head, "J-mutant1", tail="--- FAIL: TestOther (0.01s)\nFAIL\n"
                                                        f"VERDICT FAIL mutants-red head {head} base none failed: red\n")
        self.assertFalse(judged(other)["satisfied"])
        renamed = self.mutant_job(head, "J-mutant1", tail=self.red_line(head, test="TestOther") + "\n")
        self.assertFalse(judged(renamed)["satisfied"])
        # the right line and exit, but another command, or a green, or another sha
        self.assertIn("no job ran the command", judged(dict(self.mutant_job(head, "J-mutant1"), commandSha256="0" * 64))["why"])
        self.assertIn("not red", judged(self.mutant_job(head, "J-mutant1", exit=0))["why"])
        self.assertFalse(judged(dict(self.mutant_job(head, "J-mutant1"), atSha=self.main))["satisfied"])

    def test_a_mutant_not_in_the_machine_form_is_owed(self):
        head, rows = self.by_hand_head(mutants="Undo the table and TestAdapted goes red.\n")
        entry = self.gate(self.judge(head, rows + [self.mutant_job(head, "J-mutant1")]), "mutants-red")
        self.assertFalse(entry["satisfied"])
        self.assertIn("no recipe can run its mutant", entry["why"])

    def test_two_mutants_on_one_test_need_two_jobs(self):
        head, rows = self.by_hand_head(mutants=self.twoOnOneTest)
        first = self.mutant_job(head, "J-mutant1")
        second = self.mutant_job(head, "J-mutant2", row=2,
                                 tail="--- FAIL: TestAdapted (0.02s)\n" + self.red_line(head, 2, "stage3/adapt/99-y/drop.patch") + "\n")
        entry = self.gate(self.judge(head, rows + [first]), "mutants-red")
        self.assertFalse(entry["satisfied"])
        self.assertIn(f"{self.mutantsFile}:2: no job ran the command", entry["why"])
        report = self.judge(head, rows + [first, second])
        self.assertTrue(self.gate(report, "mutants-red")["satisfied"], self.gate(report, "mutants-red"))
        # each mutant's ask writes its own name into the recipe
        asks = self.gate(self.judge(head, rows), "mutants-red")["ask"]
        self.assertEqual(len(asks), 2)
        self.assertIn(f"show {self.main}:cloud/gates/mutants-red.sh | sed 's|@MUTANT@|{self.mutantsFile}:2|'", asks[1])

    def test_an_adapter_pins_nodes_never_a_whole_file(self):
        hashing = "const crypto = require('crypto');\nfunction hash(text) { return crypto.createHash('sha256').update(text).digest('hex'); }\n"
        whole = ("const crypto = require('crypto');\nconst fs = require('fs');\n"
                 "const sha = value => crypto.createHash('sha256').update(value).digest('hex');\n"
                 "assert.equal(sha(fs.readFileSync(path, 'utf8')), pin.fileSha256);\n")
        head, rows = self.by_hand_head(adapter=whole)
        row = self.rows(self.judge(head))["adapter-structural-pins"]
        self.assertFalse(row["satisfied"])
        self.assertIn("a whole file", row["why"])
        # a SourceFile's getText is a whole file's: review-r round 3's receiver
        source_file = (hashing + "const sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true);\n"
                       "assert.equal(hash(sf.getText()), pin.sha256);\n")
        head, rows = self.by_hand_head(adapter=source_file)
        row = self.rows(self.judge(head))["adapter-structural-pins"]
        self.assertFalse(row["satisfied"], row)
        self.assertIn("hashes 'sf.getText()', a whole file", row["why"])
        # a node's getText is never evidence: whether it is a node is its receiver's type, the accepter's read
        for adapter in (hashing + "assert.equal(hash(owner.getText(file)), pin.ownerBeforeSha256);\n",
                        hashing + "assert.equal(hash(pins[state]), pin.ownerBeforeSha256);\n",
                        "const host = require('../47-host-errors/adapt.cjs');\nhost.pin(file);\n"):
            with self.subTest(adapter=adapter.splitlines()[-1]):
                head, rows = self.by_hand_head(adapter=adapter)
                row = self.rows(self.judge(head))["adapter-structural-pins"]
                self.assertFalse(row["satisfied"], row)
                self.assertIn("owed by hand, the accepter checks", row["why"])
        # an adapter that makes no digest, reads no getText( and requires no code of its own shows no pin
        head, rows = self.by_hand_head(adapter="const owners = require('./owners.json');\nmodule.exports = owners;\n")
        self.assertTrue(self.rows(self.judge(head))["adapter-structural-pins"]["satisfied"])

    def test_a_javascript_changing_adapter_carries_an_output_test(self):
        head, rows = self.by_hand_head()
        row = self.rows(self.judge(head))["adapter-output-test"]
        self.assertFalse(row["satisfied"])
        self.assertIn("no test.cjs", row["why"])
        head, rows = self.by_hand_head(extra={"stage3/adapt/99-y/test.cjs": "require('assert');\n"})
        row = self.rows(self.judge(head))["adapter-output-test"]
        self.assertFalse(row["satisfied"])
        self.assertIn("owed by hand, the accepter checks", row["why"])
        self.assertIn("compares against the -after ref", row["why"])

    def test_live_hole_submits_on_its_gates(self):
        head = self.commit({"internal/lower/calls.go": "package lower\n\nfunc calls() error { return &Refused{} }\n"})
        rows = [self.job(gate, head) for gate in gates.LiveHoleGates]
        report = self.judge(head, rows, live_hole=True)
        self.assertEqual(report["missing"], [], report)
        self.assertIn("oracle-whole", report["owedToday"])
        self.assertTrue(self.judge(head, rows[1:], live_hole=True)["missing"])

    def test_a_missing_gate_is_reported_missing(self):
        # Adamic's one mutant (14:33Z): a gate whose job is deleted is reported as missing, by name, with its ask
        head = self.commit({"internal/native/emit.go": "package native\n\nvar mutant = 1\n"})
        rows = self.every_green(head, self.judge(head))
        jobs = Path(self.temporary.name) / "mutant-jobs.json"

        def run(kept):
            jobs.write_text(json.dumps(kept))
            return subprocess.run([sys.executable, "-B", str(Script), "--head", head, "--main", self.main, "--repository",
                                   str(self.root), "--jobs", str(jobs), "--task", "v3q9ayd"],
                                  capture_output=True, text=True, env=self.environment)

        whole = run(rows)
        self.assertEqual(whole.returncode, 0, whole.stdout + whole.stderr)
        self.assertIn("verdict: evidence found for every owed gate and row", whole.stdout)
        self.assertIn(gates.Advisory, whole.stdout)
        deleted = next(row for row in rows if row["title"].startswith("native-whole-wasi "))
        missing = run([row for row in rows if row is not deleted])
        self.assertEqual(missing.returncode, 1, missing.stdout + missing.stderr)
        self.assertIn("verdict: 1 owed with no evidence found, each for the accepter to check: native-whole-wasi",
                      missing.stdout)
        self.assertRegex(missing.stdout, r"\n  unproven +native-whole-wasi ")
        self.assertIn(gates.Advisory, missing.stdout)
        self.assertIn(f'ahra loom job "$(git -C {self.root} show {self.main}:cloud/gates/native-whole-wasi.sh)" --kind proof '
                      f'--task v3q9ayd --title "native-whole-wasi at {head[:8]}" --at adamic@{head} --size F64', missing.stdout)

    def test_several_heads_are_each_reported(self):
        first = self.commit({"README.md": "a set, one\n"})
        second = self.commit({"README.md": "a set, two\n"})
        jobs = Path(self.temporary.name) / "set.json"
        jobs.write_text("[]")
        result = subprocess.run([sys.executable, "-B", str(Script), "--head", first, "--head", second, "--main", self.main,
                                 "--repository", str(self.root), "--jobs", str(jobs), "--task", "v3q9ayd"],
                                capture_output=True, text=True, env=self.environment)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertIn("2 heads given, each reported on its own", result.stdout)
        self.assertIn(f"submit-gates: head {first[:8]}", result.stdout)
        self.assertIn(f"submit-gates: head {second[:8]}", result.stdout)

    def test_a_main_before_the_map_exits_two(self):
        bare = self.commit({"cloud/gates/diff-to-gates.json": None})
        head = self.commit({"README.md": "adamic, on a bare main\n"}, parent=bare)
        jobs = Path(self.temporary.name) / "empty.json"
        jobs.write_text("[]")
        result = subprocess.run([sys.executable, "-B", str(Script), "--head", head, "--main", bare, "--repository",
                                 str(self.root), "--jobs", str(jobs), "--task", "v3q9ayd"],
                                capture_output=True, text=True, env=self.environment)
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn("--gates", result.stderr)

    def test_the_judge_reads_main_never_the_head(self):
        # Seats' call for round 5: a head that rewrites a recipe is judged by main's recipe, and owes gates-changed
        forged = "source /opt/adamic-block/environment.sh && echo 'VERDICT PASS format head x base none'\n"
        head = self.commit({"cloud/gates/format.sh": forged})
        rows = self.every_green(head, self.judge(head))
        own = dict(next(row for row in rows if row["title"].startswith("format ")), id="J-forged1",
                   commandSha256=hashlib.sha256(gates.recipe_command(forged).encode()).hexdigest())
        report = self.judge(head, [row for row in rows if not row["title"].startswith("format ")] + [own])
        self.assertFalse(self.gate(report, "format")["satisfied"], self.gate(report, "format"))
        self.assertIn("format", report["missing"])
        # the rows asked with main's recipe hold the gates, and the judging code changed is owed by hand
        report = self.judge(head, rows)
        self.assertTrue(self.gate(report, "format")["satisfied"])
        changed = self.rows(report)["gates-changed"]
        self.assertFalse(changed["satisfied"], changed)
        self.assertIn("cloud/gates/format.sh", changed["why"])
        self.assertIn("owed by hand, the accepter checks", changed["why"])
        self.assertEqual(report["missing"], ["gates-changed"], report)
        # a head that changes no judging code owes nothing for it
        self.assertTrue(self.rows(self.judge(self.commit({"README.md": "adamic, unjudged\n"})))["gates-changed"]["satisfied"])

    def test_the_census_tooling_is_judging_code(self):
        # Seats' call for round 6: a head that changes what the census measures owes gates-changed like the judge's own
        for path in ("stage3/census/latent/make_overlay.py", "stage3/apply.py", "stage3/apply.sh", "stage3/caches.py",
                     "stage3/meter/entry_overlay.py", "stage3/api/package-lock.json"):
            with self.subTest(path=path):
                changed = self.rows(self.judge(self.commit({path: "# changed by the head\n"})))["gates-changed"]
                self.assertFalse(changed["satisfied"], changed)
                self.assertIn(path, changed["why"])
        # every tree path the census recipes name is judging code, but the npm project they install in, whose package
        # files are named, and the node_modules they link
        for recipe in ("unit-census-entry.sh", "unit-census-directory.sh"):
            with self.subTest(recipe=recipe):
                named = set(re.findall(r"(?:cloud|stage3)/[A-Za-z0-9_./-]*[A-Za-z0-9_]", (Cloud / "gates" / recipe).read_text()))
                self.assertEqual(sorted(path for path in named - {"stage3/api", "stage3/api/node_modules"}
                                        if not path.startswith(gates.JudgePaths)), [])

    def test_the_script_runs_as_main_holds_it(self):
        other = self.commit({"cloud/submit-gates.py": "print('another judge')\n"})
        head = self.commit({"README.md": "adamic, judged\n"}, parent=other)
        with self.assertRaises(gates.Unreadable) as refused:
            self.judge(head, main=other)
        self.assertIn("isn't main's", str(refused.exception))
        same = self.commit({"cloud/submit-gates.py": Script.read_text()})
        head = self.commit({"README.md": "adamic, judged by main's own\n"}, parent=same)
        report = self.judge(head, main=same)
        self.assertFalse(any(note.startswith("bootstrap:") for note in report["notes"]), report["notes"])
        # a main with no script is the bootstrap, and says so
        self.assertTrue(any(note.startswith("bootstrap:") for note in self.judge(self.commit({"README.md": "x\n"}))["notes"]))


class GateTreeTests(unittest.TestCase):
    """The map and recipes as committed in cloud/gates."""

    def setUp(self):
        self.map = gates.read_map((Cloud / "gates" / "diff-to-gates.json").read_text())

    def test_every_gate_has_a_recipe_or_is_owed_by_hand(self):
        recipes = {path.stem for path in (Cloud / "gates").glob("*.sh")} - {"steps"}
        self.assertEqual(recipes | set(gates.ByHandGates), set(self.map["gates"]))
        self.assertFalse(recipes & set(gates.ByHandGates))
        self.assertEqual((Cloud / "gates" / "mutants-red.sh").read_text().count(gates.MutantPlaceholder), 1)
        self.assertTrue(set(gates.PairedGates) <= recipes and set(gates.LiveHoleGates) <= recipes)
        # gates-changed is the judge's own row, owed by hand beside the map's
        self.assertEqual(set(gates.RowReaders) | set(gates.ByHandRows) - {"gates-changed"}, set(self.map["sameDiff"]))
        self.assertNotIn("gates-changed", self.map["sameDiff"])
        self.assertTrue((Cloud / "gates" / "README.md").exists())

    def test_every_recipe_opens_sealed_parses_and_ends_on_its_verdict(self):
        for path in sorted((Cloud / "gates").glob("*.sh")):
            if path.stem == "steps":
                continue
            with self.subTest(recipe=path.name):
                text = path.read_text()
                self.assertTrue(text.startswith("source /opt/adamic-block/environment.sh && source cloud/sandboxed-job.sh "
                                                f"&& source cloud/gates/steps.sh && gate_begin {path.stem} || exit 1\n"))
                self.assertTrue(text.rstrip("\n").endswith("gate_end"))
                gates.ask_flags(text)
                parsed = subprocess.run(["bash", "-n", str(path)], capture_output=True, text=True)
                self.assertEqual(parsed.returncode, 0, parsed.stderr)
                self.assertNotIn("\u2014", text)
                self.assertNotIn("\u2013", text)

    def test_every_recipe_reading_its_base_asks_for_history(self):
        # A box on the node road lays the tip alone (#zx98rbc), so a recipe that reads HEAD^ through gate_base asks for a
        # box that lays history, or it goes red on a missing parent that was never the head's (Jobs, Nov 29)
        reading = []
        for path in sorted((Cloud / "gates").glob("*.sh")):
            text = path.read_text()
            if path.stem == "steps" or not re.search(r"^\s*gate_base\b", text, re.MULTILINE):
                continue
            reading.append(path.stem)
            flags = gates.ask_flags(text)
            with self.subTest(recipe=path.name):
                self.assertIn(("--needs", "History"), list(zip(flags[0::2], flags[1::2])),
                              f"{path.name} reads its base through gate_base, so its # ask: line needs --needs History")
        self.assertEqual(reading, ["admission-delta", "declarations-identical", "format", "touched-packages-whole",
                                   "unit-census-directory", "unit-census-entry"])

    def test_a_missing_parent_is_the_boxs_gap_never_a_verdict(self):
        # gate_base in a laid history holding the head alone ends the job on one GAP line and exit 3, with no verdict line
        # to read as the head's red; with the parent there, it prints the base and the recipe goes on
        environment = {"PATH": os.environ["PATH"], "HOME": os.devnull, "GIT_CONFIG_GLOBAL": os.devnull,
                       "GIT_CONFIG_NOSYSTEM": "1"}
        script = f'source "{Cloud / "gates" / "steps.sh"}"\ngate_base\necho "the recipe went on"\n'
        with tempfile.TemporaryDirectory() as scratch:
            def git(*arguments):
                return subprocess.run(["git", "-c", "user.name=Gate Test", "-c", "user.email=gate@test.invalid",
                                       *arguments], cwd=scratch, env=environment, capture_output=True, text=True,
                                      check=True).stdout.strip()
            git("init", "-q")
            git("commit", "-q", "--allow-empty", "-m", "the head alone")
            alone = subprocess.run(["bash", "-c", script], cwd=scratch, env=environment, capture_output=True, text=True)
            self.assertEqual(alone.returncode, 3, alone.stdout + alone.stderr)
            lines = alone.stdout.splitlines()
            self.assertEqual(len(lines), 1, alone.stdout)
            self.assertTrue(lines[0].startswith("GAP base: the laid history holds no HEAD^"), alone.stdout)
            self.assertNotIn("VERDICT", alone.stdout)
            base = git("rev-parse", "HEAD")
            git("commit", "-q", "--allow-empty", "-m", "the head on its base")
            laid = subprocess.run(["bash", "-c", script], cwd=scratch, env=environment, capture_output=True, text=True)
            self.assertEqual(laid.returncode, 0, laid.stdout + laid.stderr)
            self.assertEqual(laid.stdout.splitlines(), [f"base {base}", "the recipe went on"])

    def test_a_touched_package_the_box_cant_build_is_named_and_not_run(self):
        # A codemod touched ./bench/apple's testdata, and its one Go file is darwin's, so on a linux box its go test
        # -list stopped touched-packages-whole at setup, the box's red and never the head's (Library's red on #0t7w29t,
        # J-r12y51n). The recipe runs whole in bash on a fixture tree with real go list for linux, its products and go
        # test replaced: the darwin package is named on the line above the verdict and never reaches products or go
        # test, alone or beside a package the box builds. A package whose one Go file is under a build tag is dropped
        # the same way, as stage1/cohere/lint/rules/base-consistency-no-console's lintoracle file is (Compiler on
        # #0t7w29t, 20:14:14Z, J-sc90d8h), its line naming the tag and who runs it with the tag, or that none does. The
        # drop is for build constraints alone: a touched directory of another module, as bench/game is outside go.work,
        # stops the gate at packages naming go's error, and nothing reaches products or go test
        self.assertIsNotNone(shutil.which("go"), "go list decides what the box builds, so the test needs go on PATH")
        stubs = f"""
sandboxed_npm() {{ :; }}
sandboxed_products() {{ printf 'products %s\\n' "$*" >> "$GATE_TRACE"; }}
go() {{
    case "$1" in
    list) command go "$@" ;;
    test)
        printf 'test %s\\n' "${{*: 6}}" >> "$GATE_TRACE"
        local package
        for package in "${{@: 6}}"; do printf '{{"Action":"pass","Package":"%s"}}\\n' "$package"; done ;;
    *) return 9 ;;
    esac
}}
source "{Cloud / "gates" / "steps.sh"}"
"""
        opening, body = (Cloud / "gates" / "touched-packages-whole.sh").read_text().split("\n", 1)
        self.assertTrue(opening.endswith(" && gate_begin touched-packages-whole || exit 1"), opening)
        tree = {"go.mod": "module example\n\ngo 1.21\n", "README.md": "example\n",
                "internal/kept/kept.go": "package kept\n", "bench/apple/run.go": "//go:build darwin\n\npackage main\n",
                "bench/apple/testdata/loops.txt": "loops\n", "tools/nested/go.mod": "module nested\n\ngo 1.21\n",
                "tools/nested/main.go": "package main\n",
                "stage1/lint/rules/no-console/oracle.go": "//go:build lintoracle\n\npackage main\n",
                "stage1/lint/rules/no-console/rule.ts": "export {}\n",
                "tools/probe/probe.go": "//go:build integration\n\npackage probe\n",
                "internal/withc/c.go": "package withc\n\n// #include <stdlib.h>\nimport \"C\"\n"}
        apple = "# ./bench/apple: no Go files for linux (darwin), not tested here"
        console = ("# ./stage1/lint/rules/no-console: only under build tag lintoracle, not tested here; run with it by "
                   "stage1/cohere/lint/oracles TestProduct_LintGoOracle")
        probe = "# ./tools/probe: only under build tag integration, not tested here; none does run it with the tag"
        # A package of cgo files alone is go's CgoFiles while cgo is on, never its GoFiles, so it's kept and tested;
        # with cgo off go ignores its file for cgo, and the line names that constraint
        withc = "# ./internal/withc: no Go files for linux (cgo), not tested here"
        # (touched files, the walk's packages, the dropped lines above the verdict, what reached products and go test,
        # or None for a gate that stops at packages, and CGO_ENABLED)
        for touched, packages, dropped, tested, cgo in (
                (["bench/apple/testdata/loops.txt"], "./bench/apple", [apple], [], "1"),
                (["stage1/lint/rules/no-console/rule.ts", "tools/probe/probe.go"],
                 "./stage1/lint/rules/no-console ./tools/probe", [console, probe], [], "1"),
                (["bench/apple/testdata/loops.txt", "internal/kept/kept.go"], "./bench/apple ./internal/kept", [apple],
                 ["products ./internal/kept", "test ./internal/kept/"], "1"),
                (["internal/kept/kept.go", "tools/nested/main.go"], "./internal/kept ./tools/nested", [], None, "1"),
                (["internal/withc/c.go"], "./internal/withc", [], ["products ./internal/withc", "test ./internal/withc/"],
                 "1"),
                (["internal/withc/c.go"], "./internal/withc", [withc], [], "0")):
            with self.subTest(touched=touched, cgo=cgo), tempfile.TemporaryDirectory(
                    prefix="touched-packages-") as scratch:
                scratch = Path(scratch)
                repository = scratch / "tree"
                for path, text in tree.items():
                    (repository / path).parent.mkdir(parents=True, exist_ok=True)
                    (repository / path).write_text(text)
                gitEnvironment = {"PATH": os.environ["PATH"], "HOME": os.devnull, **sealedGit}

                def git(*arguments):
                    return subprocess.run(["git", *arguments], cwd=repository, env=gitEnvironment, capture_output=True,
                                          text=True, check=True).stdout.strip()
                git("init", "-q")
                git("add", "-A")
                git("commit", "-q", "-m", "the base")
                base = git("rev-parse", "HEAD")
                for path in touched:
                    (repository / path).write_text((repository / path).read_text() + "// touched\n")
                git("commit", "-q", "-am", "the head")
                head = git("rev-parse", "HEAD")
                trace = scratch / "trace"
                trace.touch()
                environment = {**gitEnvironment, "LOOM_JOB_SCRATCH": str(scratch), "TMPDIR": str(scratch),
                               "GATE_TRACE": str(trace), "GOOS": "linux", "GOARCH": "amd64", "GOENV": "off",
                               "GOFLAGS": "", "GOWORK": "off", "GOTOOLCHAIN": "local", "GOPROXY": "off",
                               "GOCACHE": str(scratch / "go-cache"), "GOPATH": str(scratch / "go-path"), "LC_ALL": "C",
                               "CGO_ENABLED": cgo}
                result = subprocess.run(["bash", "-c", stubs + "gate_begin touched-packages-whole || exit 1\n" + body],
                                        cwd=repository, env=environment, text=True, capture_output=True, timeout=120)
                output = result.stdout + result.stderr
                lines = result.stdout.splitlines()
                self.assertIn(f"touched packages: {packages}", lines, output)
                if tested is None:
                    self.assertEqual(result.returncode, 1, output)
                    self.assertEqual(lines[-1], f"VERDICT FAIL touched-packages-whole head {head} base {base} failed: "
                                                "packages", output)
                    # go's own error is named after the package, whether go list -e listed it or exited on it
                    named = [line for line in lines if line.startswith("FAIL packages: go list ./tools/nested: ")]
                    self.assertEqual(len(named), 1, output)
                    self.assertTrue(named[0].removeprefix("FAIL packages: go list ./tools/nested: ").strip(), output)
                    self.assertNotIn("not tested here", result.stdout, output)
                    self.assertEqual(trace.read_text(), "", output)
                    continue
                self.assertEqual(result.returncode, 0, output)
                self.assertEqual(lines[-len(dropped) - 1:],
                                 dropped + [f"VERDICT PASS touched-packages-whole head {head} base {base}"], output)
                self.assertEqual(trace.read_text().splitlines(), tested, output)
                if not tested:
                    self.assertIn("PASS no package this box can build holds a changed file, not tested here: "
                                  + packages, lines, output)

    def test_the_census_recipes_differ_by_their_pass_alone(self):
        # One pass a job, since both no longer fit one ceiling (#hj3ajhz): the two recipes are one text but for their
        # gate's name and the pass they set, so neither drifts from the other, and each caps its census inside its ask
        entry = (Cloud / "gates" / "unit-census-entry.sh").read_text()
        directory = (Cloud / "gates" / "unit-census-directory.sh").read_text()
        first, rest = entry.split("\n", 1)
        self.assertEqual(rest.count("\ncensusPass=entry\n"), 1)
        self.assertEqual(first.replace("gate_begin unit-census-entry ", "gate_begin unit-census-directory ") + "\n"
                         + rest.replace("\ncensusPass=entry\n", "\ncensusPass=directory\n"), directory)
        self.assertEqual(gates.ask_flags(entry), ["--size", "F64", "--ceiling", "120m", "--needs", "History"])
        caps = re.findall(r"timeout --signal=KILL (\d+)m ", entry)
        self.assertEqual(caps, ["50"], "one census cap, run once on each side")
        self.assertLess(2 * int(caps[0]), 120, "both sides' census inside the ceiling, with room for the installs")
        self.assertNotIn("for pass in", entry)

    def test_the_wave_recipes_are_asked_as_written(self):
        # Loom writes its git-laying step, naming the probe commit's sha, into a sealed probe's command unless the command
        # names sandboxed_git itself (ahra's loomJobProbeSealedCommand): the wave's first run, J-87x3s1p, asked the wave
        # README's bare command and ran 524 bytes. So each wave recipe names it in its guard, and its sha256 is the map's
        # at every probe commit. The two are one text but for their pass.
        recipes = self.map["waveRecipes"]
        self.assertEqual(set(recipes), set(gates.WaveGates))
        for gate, command in recipes.items():
            with self.subTest(gate=gate):
                self.assertTrue(command.startswith("source /opt/adamic-block/environment.sh && "), command)
                self.assertRegex(command, r"\b(?:sandboxed|sealed)_git\b")
                self.assertTrue(command.endswith(f" && bash probe/wave.sh {gates.WaveGates[gate]}"), command)
                parsed = subprocess.run(["bash", "-n", "-c", command], capture_output=True, text=True)
                self.assertEqual(parsed.returncode, 0, parsed.stderr)
                self.assertNotIn("\u2014", command)
                self.assertNotIn("\u2013", command)
        self.assertEqual(recipes["unit-census-entry"].removesuffix("entry"),
                         recipes["unit-census-directory"].removesuffix("directory"))

    def test_new_whole_recipes_settle_and_test_their_packages(self):
        for gate, package in (("stage1-gaps-whole", "./stage1/cohere/estree"),
                              ("stage3-fixtures-whole", "./stage3/fixtures"),
                              ("projects-whole", "./internal/load/projects")):
            with self.subTest(gate=gate):
                lines = (Cloud / "gates" / (gate + ".sh")).read_text().splitlines()
                self.assertIn(f"gate_products {package}", lines)
                self.assertIn(f"gate_go_test {gate} {package}/", lines)

    def test_the_verdict_line_reads_as_the_script_reads_it(self):
        line = "VERDICT PASS unit-census-entry head " + "a" * 40 + " base " + "b" * 40
        self.assertEqual(gates.final_verdict("PASS a step\n" + line + "\n"), ("PASS", "unit-census-entry", "a" * 40, "b" * 40))
        self.assertIsNone(gates.final_verdict(line + "\nmore output\n"))
        self.assertIsNone(gates.final_verdict(line + " and more"))
        self.assertIn("VERDICT PASS %s head %s base %s", (Cloud / "gates" / "steps.sh").read_text())

    def test_a_changed_definition_is_refused(self):
        for name, before, after in (("compilerProduction", "outside", "inside"),
                                    ("exposure", "only", "also"),
                                    ("green", "tip", "head")):
            with self.subTest(definition=name):
                changed = json.loads((Cloud / "gates" / "diff-to-gates.json").read_text())
                changed["definitions"][name] = changed["definitions"][name].replace(before, after, 1)
                with self.assertRaisesRegex(gates.Unreadable, name):
                    gates.read_map(json.dumps(changed))
        changed = json.loads((Cloud / "gates" / "diff-to-gates.json").read_text())
        changed["version"] = 5
        with self.assertRaisesRegex(gates.Unreadable, "version 5"):
            gates.read_map(json.dumps(changed))
        changed = json.loads((Cloud / "gates" / "diff-to-gates.json").read_text())
        changed["rules"][0]["triggers"].append({"goInterfaceChanged": "internal/ir"})
        with self.assertRaises(gates.Unreadable):
            gates.read_map(json.dumps(changed))


class CensusRecipeTests(unittest.TestCase):
    """Each census recipe run whole in bash with its laying, builds and census replaced (review-w read 9 on #hj3ajhz):
    it measures its own pass, and a stream of the other pass, a line that doesn't read or a failed archive fails it.
    Nothing is built or measured, and nothing is written outside the test's scratch."""

    # The recipe's tools as shell functions, in place of the image's environment and sandboxed-job.sh: git answers from
    # fixed shas, the apply lays a tree of three sources, and go records the overlay it builds with. The census is
    # censusFake, first on the PATH as `timeout`.
    stubs = """
git() {
    case "$1" in
    rev-parse)
        case "${@: -1}" in
        HEAD) printf '%040d\\n' 2 ;;
        'HEAD^') printf '%040d\\n' 1 ;;
        *:cohere) printf '%040d\\n' 3 ;;
        *) return 9 ;;
        esac ;;
    archive)
        if [ "$CENSUS_FAKE" = archive ]; then return 9; fi
        mkdir -p "$scratch/source/stage3/api" ;;
    log) printf 'cloud: a census recipe test\\n' ;;
    *) return 9 ;;
    esac
}
tar() { return 0; }
sandboxed_npm() { :; }
sandboxed_typescript_source() { :; }
bash() {
    [ "$1" = stage3/apply.sh ] || return 8
    mkdir -p "$2/src/compiler" "$2/src/tsc" && touch "$2/src/compiler/a.ts" "$2/src/compiler/b.ts" "$2/src/tsc/tsc.ts"
}
python3() {
    case "$1" in
    stage3/census/latent/make_overlay.py | stage3/meter/entry_overlay.py) mkdir -p "$3" && echo '{}' > "$3/overlay.json" ;;
    *) command python3 "$@" ;;
    esac
}
gofmt() { :; }
go() { printf 'build %s\\n' "$3" >> "$CENSUS_TRACE"; }
source cloud/gates/steps.sh
"""

    # `timeout --signal=KILL <cap> <census> <target> <stream>`: the stream the latent tool writes for its target, the
    # entry pass's (its root and the sources its program loaded) for a file and the compiler directory's for a
    # directory, or the other pass's when CENSUS_FAKE is `other`, with a line after its end that doesn't read when it is
    # `unread`.
    censusFake = """#!/usr/bin/env python3
import json, os, sys
from pathlib import Path
cap, target, stream = sys.argv[2], Path(sys.argv[4]), Path(sys.argv[5])
with open(os.environ["CENSUS_TRACE"], "a") as trace:
    print("census", cap, target, file=trace)
source = target.parents[1] if target.is_file() else target.parent
compiler = sorted(str(path) for path in (source / "compiler").glob("*.ts"))
header = {"status": "measurement", "latent_mode": "first-error", "module_format": "CommonJSBundle",
          "checker_rejected": False, "diagnostics": []}
files = compiler
if target.is_file() != (os.environ["CENSUS_FAKE"] == "other"):
    files = [str(source / "tsc" / "tsc.ts")] + compiler
    header.update(roots=files[:1], sources=files)
rows = [header] + [{"file": file, "units": [{"where": file + ":1:1", "name": "unit", "kind": "function"}], "findings": []}
                   for file in files]
rows.append({"status": "relation_report", "relation_overflow": {}, "findings": []})
text = "".join(json.dumps(row) + "\\n" for row in rows)
stream.write_text(text + ("{a line that doesn't read\\n" if os.environ["CENSUS_FAKE"] == "unread" else ""))
"""

    def run_recipe(self, gate, fake):
        """The recipe's output, and each build and census it ran as (overlay, cap, target under the adapted tree)."""
        opening, body = (Cloud / "gates" / (gate + ".sh")).read_text().split("\n", 1)
        self.assertTrue(opening.endswith(f" && gate_begin {gate} || exit 1"), opening)
        with tempfile.TemporaryDirectory(prefix="census-recipe-") as scratch:
            scratch = Path(scratch)
            (scratch / "bin").mkdir()
            census = scratch / "bin" / "timeout"
            census.write_text(self.censusFake)
            census.chmod(0o755)
            trace = scratch / "trace"
            trace.touch()
            environment = {"PATH": f"{scratch / 'bin'}{os.pathsep}{os.environ['PATH']}", "LOOM_JOB_SCRATCH": str(scratch),
                           "TMPDIR": str(scratch), "CENSUS_FAKE": fake, "CENSUS_TRACE": str(trace),
                           "UNITS_COMPARE_MINIMUM": "1", "LC_ALL": "C"}
            result = subprocess.run(["bash", "-c", self.stubs + f"gate_begin {gate} || exit 1\n" + body], cwd=Cloud.parent,
                                    env=environment, text=True, capture_output=True, timeout=120)
            lines = trace.read_text().splitlines()
        overlays = [Path(line.split("=", 1)[1]).parent.name for line in lines if line.startswith("build ")]
        censuses = [line.split()[1:] for line in lines if line.startswith("census ")]
        return result, [(overlay, cap, target.split("/adapted/", 1)[1]) for overlay, (cap, target) in zip(overlays, censuses)]

    def test_each_census_recipe_measures_its_own_pass(self):
        for gate, overlay, target in (("unit-census-entry", "entry-overlay", "src/tsc/tsc.ts"),
                                      ("unit-census-directory", "latent-overlay", "src/compiler")):
            with self.subTest(gate=gate):
                result, routes = self.run_recipe(gate, "own")
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertTrue(result.stdout.endswith(f"\nVERDICT PASS {gate} head {'0' * 39}2 base {'0' * 39}1\n"),
                                result.stdout)
                self.assertEqual(routes, [(overlay, "50m", target)] * 2)

    def test_a_census_recipe_refuses_the_other_pass_an_unread_line_and_a_failed_archive(self):
        for gate in ("unit-census-entry", "unit-census-directory"):
            for fake in ("other", "unread", "archive"):
                with self.subTest(gate=gate, fake=fake):
                    result, _ = self.run_recipe(gate, fake)
                    self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
                    self.assertTrue(result.stdout.endswith(f" base {'0' * 39}1 failed: base-census\n"), result.stdout)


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
        result = unitsCompare.compare(self.units("/base", ["kept"], {}), self.units("/head", ["kept", "added"], {"added": "lowering"}),
                                      "/base", "/head")
        self.assertEqual([unit[1] for unit in result["newly"]], ["added"])
        self.assertEqual(result["head_only_quiet"], [])

    def test_a_head_only_unit_with_no_stop_fails_nothing(self):
        result = unitsCompare.compare(self.units("/base", ["kept"], {}), self.units("/head", ["kept", "added"], {}),
                                      "/base", "/head")
        self.assertEqual(result["newly"], [])
        self.assertEqual([unit[1] for unit in result["head_only_quiet"]], ["added"])

    def test_a_base_only_unit_fails_nothing(self):
        result = unitsCompare.compare(self.units("/base", ["kept", "gone"], {"gone": "lowering"}), self.units("/head", ["kept"], {}),
                                      "/base", "/head")
        self.assertEqual(result["newly"], [])
        self.assertEqual([unit[1] for unit in result["base_only"]], ["gone"])

    def test_newly_stopping_is_read_by_unit_and_phase(self):
        base = self.census("/base", [(1, "lowering"), (2, "refusal_scan")])
        head = self.census("/head", [(2, "deferred"), (3, "prepass")])
        result = unitsCompare.compare(base, head, "/base", "/head")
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
                result = unitsCompare.compare(side("/base", "30:5", "a reason"), head, "/base", "/head")
                self.assertEqual([unit[1] for unit in result["moved"]], moved)
                self.assertEqual([unit[1] for unit in result["moved_site"]], movedSite)
                self.assertEqual(result["newly"], [])
                self.assertEqual(result["cleared"], [])

    def test_a_newly_stopping_unit_is_allowed_by_its_line(self):
        unit, unique = ("src/a.ts", "third", "function", 1), {("src/a.ts", "third")}
        self.assertIsNone(unitsCompare.allowed(unit, "adapt: a change\n\nnothing named", unique))
        self.assertEqual(unitsCompare.allowed(unit, "x\n\n  allowed: src/a.ts third #abc1234\n", unique),
                         "allowed: src/a.ts third #abc1234")
        self.assertIsNone(unitsCompare.allowed(unit, "allowed: src/a.ts thirdly #abc1234", unique))
        self.assertIsNone(unitsCompare.allowed(unit, "allowed: src/a.ts third #abc1234, though not really", unique))

    def test_a_bare_mention_allows_nothing(self):
        unit, unique = ("src/a.ts", "third", "function", 1), {("src/a.ts", "third")}
        self.assertIsNone(unitsCompare.allowed(unit, "adapt: src/a.ts third now stops\n", unique))
        self.assertIsNone(unitsCompare.allowed(unit, "src/a.ts third stops, ruled on #abc1234\n", unique))
        self.assertIsNone(unitsCompare.allowed(unit, "allowed: src/a.ts third stops\n", unique))

    def test_a_denial_allows_nothing(self):
        unit = ("src/a.ts", "added", "function", 1)
        self.assertIsNone(unitsCompare.allowed(unit, "src/a.ts added stops and is not allowed by #abc1234\n",
                                               {("src/a.ts", "added")}))

    def test_a_ruling_covers_a_name_only_when_it_is_one_unit_on_each_side(self):
        # Seats' default for census instance identity (#v3q9ayd round 4): a line names a file and a name, never an
        # instance, so it covers a unit only when that name is one unit in its file at the base and at the head
        ruling = "allowed: src/a.ts f #abc1234\n"
        result = unitsCompare.compare(self.units("/base", ["f", "g"], {}), self.units("/head", ["f", "f", "g"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertEqual([unit[1] for unit in result["newly"]], ["f", "f"])
        for unit in result["newly"]:
            self.assertIsNone(unitsCompare.allowed(unit, ruling, result["unique"]), unit)
        result = unitsCompare.compare(self.units("/base", ["g"], {}), self.units("/head", ["g", "f"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertIsNone(unitsCompare.allowed(result["newly"][0], ruling, result["unique"]), "a name only the head holds")
        result = unitsCompare.compare(self.units("/base", ["f", "g"], {}), self.units("/head", ["f", "g"], {"f": "lowering"}),
                                      "/base", "/head")
        self.assertEqual(unitsCompare.allowed(result["newly"][0], ruling, result["unique"]), ruling.strip())

    def test_a_name_held_a_different_number_of_times_fails_closed(self):
        # review-r round 2: two base functions named f, the first stopping, against one head f, stopping
        base = self.units("/base", ["f", "f"], {})
        base[0]["findings"] = [{"unit": "/base/src/a.ts:1:1", "phase": "lowering", "kind": "NotYet",
                                "where": "/base/src/a.ts:1:5", "reason": "a reason"}]
        result = unitsCompare.compare(base, self.units("/head", ["f"], {"f": "lowering"}), "/base", "/head")
        self.assertEqual(result["newly"], [("src/a.ts", "f", "function", 1)])
        self.assertEqual(result["ambiguous"], [("src/a.ts", "f", "function")])


if __name__ == "__main__":
    unittest.main()
