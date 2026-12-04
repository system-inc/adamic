package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCheckpointKeysIncludeAllExecutionInputs(test *testing.T) {
	test.Parallel()
	base := resumeState{PlanDigest: "commit-and-plan", Context: "environment-tools-external-inputs", Index: 0}
	pattern := []string{"^TestPass$"}
	key := checkpointKey(base, "p", pattern)
	cases := []struct {
		state       resumeState
		packagePath string
		patterns    []string
	}{
		{resumeState{PlanDigest: "different-commit", Context: base.Context, Index: 0}, "p", pattern},
		{resumeState{PlanDigest: base.PlanDigest, Context: "different-flags-or-inputs", Index: 0}, "p", pattern},
		{resumeState{PlanDigest: base.PlanDigest, Context: base.Context, Index: 1}, "p", pattern},
		{base, "different-package", pattern}, {base, "p", []string{"^TestPass.*$"}},
	}
	for _, testCase := range cases {
		if checkpointKey(testCase.state, testCase.packagePath, testCase.patterns) == key {
			test.Fatal("checkpoint key lost an execution input", testCase)
		}
	}
	dir := test.TempDir()
	path := filepath.Join(dir, "input")
	if writeError := os.WriteFile(path, []byte("first"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	first, pathDigestError := pathDigest(dir)
	if pathDigestError != nil {
		test.Fatal(pathDigestError)
	}
	if writeError := os.WriteFile(path, []byte("second"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	second, pathDigestError := pathDigest(dir)
	if pathDigestError != nil {
		test.Fatal(pathDigestError)
	}
	if first == second {
		test.Fatal("external input bytes absent from key")
	}
	if changeModeError := os.Chmod(path, 0o644); changeModeError != nil {
		test.Fatal(changeModeError)
	}
	third, pathDigestError := pathDigest(dir)
	if pathDigestError != nil {
		test.Fatal(pathDigestError)
	}
	if second == third {
		test.Fatal("external input permissions absent from key")
	}
	env := []string{"FLAG=one"}
	tools := map[string]string{"go": "binary-one"}
	external := map[string]string{"corpus": "bytes-one"}
	baseline := executionKey(env, tools, external)
	if executionKey([]string{"FLAG=two"}, tools, external) == baseline {
		test.Fatal("environment absent from execution key")
	}
	if executionKey(env, map[string]string{"go": "binary-two"}, external) == baseline {
		test.Fatal("tools absent from execution key")
	}
	if executionKey(env, tools, map[string]string{"corpus": "bytes-two"}) == baseline {
		test.Fatal("external files absent from execution key")
	}

	oneBuild := map[string]string{"GOGCCFLAGS": "-m64 -ffile-prefix-map=/scratch/go-build123=/tmp/go-build"}
	otherBuild := map[string]string{"GOGCCFLAGS": "-m64 -ffile-prefix-map=/scratch/go-build456=/tmp/go-build"}
	if stableGoEnvironment(oneBuild) != stableGoEnvironment(otherBuild) {
		test.Fatal("random go-env work directory changed key")
	}
	otherBuild["GOGCCFLAGS"] = "-m32 -ffile-prefix-map=/scratch/go-build456=/tmp/go-build"
	if stableGoEnvironment(oneBuild) == stableGoEnvironment(otherBuild) {
		test.Fatal("compiler flags absent from key")
	}

}

func TestPackageCheckpointRequiresIntactCompleteEvidence(test *testing.T) {
	test.Parallel()
	dir := test.TempDir()
	plan := plan{Count: 1, Units: []unit{{Package: "p", Test: "TestPass", Shard: 0}}}
	log := `{"Action":"run","Package":"p","Test":"TestPass"}
{"Action":"pass","Package":"p","Test":"TestPass"}
{"Action":"pass","Package":"p"}
`
	path := filepath.Join(dir, "test.jsonl")
	stderr := filepath.Join(dir, "test.stderr")
	evidence := packageEvidence{
		Key:     "key",
		Package: "p",
		Invocations: []invocation{
			{Package: "p", Arguments: testArguments("p", patterns(plan.Units)[0]), Uncached: true},
		},
	}
	save := func(text string) {
		test.Helper()
		if writeError := os.WriteFile(path, []byte(text), 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		if writeError := os.WriteFile(stderr, nil, 0o600); writeError != nil {
			test.Fatal(writeError)
		}
		var fileDigestError error
		evidence.LogDigest, fileDigestError = fileDigest(path)
		if fileDigestError != nil {
			test.Fatal(fileDigestError)
		}
		evidence.StderrDigest, fileDigestError = fileDigest(stderr)
		if fileDigestError != nil {
			test.Fatal(fileDigestError)
		}
		if atomicJsonError := atomicJson(filepath.Join(dir, "complete.json"), evidence); atomicJsonError != nil {
			test.Fatal(atomicJsonError)
		}
	}
	save(log)
	if _, found, loadPackageError := loadPackage(dir, "key", plan, 0, "p"); loadPackageError != nil || !found {
		test.Fatalf("complete control rejected: %v", loadPackageError)
	}
	if _, _, loadPackageError := loadPackage(dir, "different-plan", plan, 0, "p"); loadPackageError == nil {
		test.Fatal("stale key accepted")
	}
	changed := log + "{\"Action\":\"output\",\"Package\":\"p\",\"Output\":\"changed bytes\"}\n"
	if writeError := os.WriteFile(path, []byte(changed), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if _, _, loadPackageError := loadPackage(
		dir,
		"key",
		plan,
		0,
		"p",
	); loadPackageError == nil || !strings.Contains(loadPackageError.Error(), "checksum") {
		test.Fatal("changed log accepted", loadPackageError)
	}
	save(log)
	if writeError := os.WriteFile(stderr, []byte("changed stderr"), 0o600); writeError != nil {
		test.Fatal(writeError)
	}
	if _, _, loadPackageError := loadPackage(
		dir,
		"key",
		plan,
		0,
		"p",
	); loadPackageError == nil || !strings.Contains(loadPackageError.Error(), "checksum") {
		test.Fatal("changed stderr accepted", loadPackageError)
	}
	save(strings.Replace(log, "{\"Action\":\"pass\",\"Package\":\"p\"}\n", "", 1))
	if _, _, loadPackageError := loadPackage(
		dir,
		"key",
		plan,
		0,
		"p",
	); loadPackageError == nil || !strings.Contains(loadPackageError.Error(), "terminal") {
		test.Fatal("package without terminal accepted", loadPackageError)
	}
	save(strings.Replace(log, "{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPass\"}\n", "", 1))
	if _, _, loadPackageError := loadPackage(dir, "key", plan, 0, "p"); loadPackageError == nil {
		test.Fatal("test without terminal accepted")
	}
	save(strings.Replace(
		log,
		"\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPass\"",
		"\"Action\":\"fail\",\"Package\":\"p\",\"Test\":\"TestPass\"",
		1,
	))
	if _, found, loadPackageError := loadPackage(dir, "key", plan, 0, "p"); loadPackageError != nil || !found {
		test.Fatalf("complete failed evidence should stay reusable and red: %v", loadPackageError)
	}
	if removeError := os.Remove(filepath.Join(dir, "complete.json")); removeError != nil {
		test.Fatal(removeError)
	}
	if _, found, loadPackageError := loadPackage(dir, "key", plan, 0, "p"); loadPackageError != nil || found {
		test.Fatal("partial package considered complete")
	}
}

func TestLiteralChildrenAndParentCost(test *testing.T) {
	test.Parallel()
	// A table of the test's own, not another package's: type_aware split TestVolumeAgreementAndMutants into
	// independent units (113707a8, Oct 9), and reading its file made this test red on main for every gate after.
	file := filepath.Join(test.TempDir(), "volume_test.go")
	source := `package p

func TestVolume(t *testing.T) {
	changes := []struct {
		name string
		edit func(string) string
	}{
		{"assignable-types", nil},
		{"base shapes", nil},
	}
	for _, change := range changes {
		_ = change
	}
}
`
	if writeError := os.WriteFile(file, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	names, literalChildrenError := literalChildren(file, "TestVolume", "changes")
	if literalChildrenError != nil {
		test.Fatal(literalChildrenError)
	}
	if !slices.Equal(names, []string{"assignable-types", "base_shapes"}) {
		test.Fatalf("wrong rows from a named table: %v", names)
	}
	if _, literalChildrenError := literalChildren(file, "TestAbsent", "changes"); literalChildrenError == nil {
		test.Fatal("an absent parent enumerated")
	}
	parentPlan := plan{Count: 2, Units: []unit{
		{Package: "p", Test: "TestParent/one", Shard: 0, Seconds: 3},
		{Package: "p", Test: "TestParent/two", Shard: 1, Seconds: 5},
	}}
	weights := map[string]float64{"p::TestParent": 10, "p::TestParent/one": 3, "p::TestParent/two": 5}
	prediction := predictions(parentPlan, weights)
	if prediction[0].Seconds != 5 || prediction[1].Seconds != 7 || prediction[1].Largest.Test != "TestParent/two" {
		test.Fatal("lost repeated parent cost", prediction)
	}
	if planDigest(parentPlan) == planDigest(plan{Count: 3, Units: parentPlan.Units}) {
		test.Fatal("plan digest lost shard count")
	}
}

func TestResumeCleanupPreservesForeignPaths(test *testing.T) {
	test.Parallel()
	root := test.TempDir()
	checkpoint := filepath.Join(root, "checkpoint")
	if createDirectoryError := os.Mkdir(checkpoint, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	foreign := filepath.Join(root, "foreign")
	if createDirectoryError := os.Mkdir(foreign, 0o700); createDirectoryError != nil {
		test.Fatal(createDirectoryError)
	}
	if atomicJsonError := atomicJson(
		filepath.Join(checkpoint, "scratch.json"),
		scratchRecord{Key: "key", Path: foreign},
	); atomicJsonError != nil {
		test.Fatal(atomicJsonError)
	}
	if cleanupPackageScratchError := cleanupPackageScratch(checkpoint, "key", root); cleanupPackageScratchError == nil {
		test.Fatal("foreign scratch path accepted")
	}
	if _, statError := os.Stat(foreign); statError != nil {
		test.Fatal("foreign path deleted", statError)
	}
	owned, temporaryDirectoryError := os.MkdirTemp(root, "package-")
	if temporaryDirectoryError != nil {
		test.Fatal(temporaryDirectoryError)
	}
	if atomicJsonError := atomicJson(
		filepath.Join(checkpoint, "scratch.json"),
		scratchRecord{Key: "key", Path: owned},
	); atomicJsonError != nil {
		test.Fatal(atomicJsonError)
	}
	if cleanupPackageScratchError := cleanupPackageScratch(checkpoint, "key", root); cleanupPackageScratchError != nil {
		test.Fatal(cleanupPackageScratchError)
	}
	if _, statError := os.Stat(owned); !os.IsNotExist(statError) {
		test.Fatal("orphan package scratch retained")
	}
}
