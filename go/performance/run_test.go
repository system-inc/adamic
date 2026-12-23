package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hangLimit ends a program that never ends. No reading here is judged against it: a machine running every package at
// once can take many seconds to start Node.
const hangLimit = 5 * time.Minute

// benchFixture writes a program to run with Node, which the harness times as a whole process.
func benchFixture(test *testing.T, name, source string) []string {
	test.Helper()
	path := filepath.Join(test.TempDir(), name)
	if writeError := os.WriteFile(path, []byte(source), 0o644); writeError != nil {
		test.Fatal(writeError)
	}
	return []string{"node", path}
}

// A benchmark whose work vanished, the way a loop the optimizer deleted does, runs no slower than
// its runtime starting with nothing to do. The harness must refuse its number, and still report one
// for a program that does real work. The rounds time the floor, the empty loop and the busy loop in
// turn, so load on a shared machine falls on all three alike.
//
// The floor and the empty loop do the same work, so which run is slower is chance: the best of five
// empty loops beats the slowest of five floors 1 time in 252, and a test of five each failed that
// often. floorRuns of each makes it 1 in 155 million. The busy loop takes fifty times as long as the
// floor, so five runs of it are plenty.
// Not parallel: it times whole processes against a floor, which a sibling test beside it would load.
func TestRefusesARunThatOnlyMeasuredItsRuntimeStarting(test *testing.T) {
	floorProgram := benchFixture(test, "floor.mjs", "console.log(0);\n")
	empty := benchFixture(test, "empty.mjs", "for (let index = 0; index < 1000; index++) {}\nconsole.log(0);\n")
	busy := benchFixture(
		test,
		"busy.mjs",
		"let sum = 0;\nfor (let index = 0; index < 300000000; index++) { sum = (sum + index) % 1000003; }\nconsole.log(sum);\n",
	)
	var floors []measurement
	var empties []measurement
	var busies []measurement
	for round := range floorRuns {
		floors = append(floors, run(floorProgram, hangLimit))
		empties = append(empties, run(empty, hangLimit))
		if round%3 == 0 {
			busies = append(busies, run(busy, hangLimit))
		}
	}
	floor := slowestOf(floors)
	if floor.failure != "" {
		test.Fatalf("the floor must run: %s", floor.failure)
	}
	resolution := clockResolution()
	if judged := judge(bestOf(empties), floor, resolution); !strings.HasPrefix(judged.failure, "measured nothing: ") {
		test.Fatalf(
			"an empty loop was reported as %s against a floor of up to %s; want it refused",
			short(judged),
			seconds(floor.elapsed),
		)
	}
	if judged := judge(bestOf(busies), floor, resolution); judged.failure != "" {
		test.Fatalf("real work was refused against a floor of up to %s: %s", seconds(floor.elapsed), judged.failure)
	}
}

// The default mode times its floor at least fifteen times, however few rounds are asked for. From about
// five rounds that makes luck passing a program with no work rare; floorRuns says the odds below that.
func TestTheFloorIsTimedFifteenTimesAtAnyRounds(test *testing.T) {
	test.Parallel()
	for rounds := 1; rounds <= 40; rounds++ {
		if timed := rounds * floorsPerRound(rounds); timed < 15 {
			test.Errorf("%d rounds time the floor %d times; want at least 15", rounds, timed)
		}
	}
}

// Perry's report gave 0.0 ms in every cell: a reading at or below the clock's resolution measured
// nothing, whatever the floor says.
func TestRefusesAReadingAtTheClocksResolution(test *testing.T) {
	test.Parallel()
	resolution := clockResolution()
	if resolution <= 0 {
		test.Fatalf("clock resolution %s", resolution)
	}
	for _, elapsed := range []time.Duration{0, resolution} {
		judged := judge(measurement{elapsed: elapsed, stdout: "0\n"}, measurement{}, resolution)
		if !strings.HasPrefix(judged.failure, "measured nothing: ") {
			test.Fatalf(
				"a reading of %s at a resolution of %s was reported as %s; want it refused",
				elapsed,
				resolution,
				short(judged),
			)
		}
	}
}

// Every program prints a checksum, so a run that printed nothing did no work anyone can check.
func TestRefusesARunThatPrintedNothing(test *testing.T) {
	test.Parallel()
	result := run(benchFixture(
		test,
		"silent.mjs",
		"let sum = 0;\nfor (let index = 0; index < 1000; index++) { sum += index; }\n",
	), hangLimit)
	if result.failure != "printed nothing" {
		test.Fatalf("a silent program was reported as %s; want it refused", short(result))
	}
}

// A run that exited nonzero failed, whatever it printed first.
func TestRefusesARunThatExitedNonzero(test *testing.T) {
	test.Parallel()
	result := run(benchFixture(test, "exits.mjs", "console.log(0);\nprocess.exit(3);\n"), hangLimit)
	if !strings.HasPrefix(result.failure, "failed: ") {
		test.Fatalf("a program exiting 3 was reported as %s; want it refused", short(result))
	}
}
