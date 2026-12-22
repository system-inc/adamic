package main

import (
	"hash/fnv"
	"slices"
	"testing"
)

// placementShards is how many tests place the sources, each the shard shardOf gives them. Placing a source checks its
// program, and the whole corpus at once costs more than one test's budget on the line's eight CPUs, so each test
// places a shard and the generator alone places them all.
const placementShards = 8

// shardOf is the shard a source is placed in, from its path from the repository's root alone: its 32-bit FNV-1a hash,
// modulo placementShards. A source keeps its shard however the corpus around it grows, and the shards stay near equal.
func shardOf(source string) int {
	hash := fnv.New32a()
	// A hash's Write never returns an error.
	hash.Write([]byte(source))
	return int(hash.Sum32() % placementShards)
}

// sourcesOfShard is the sources of all that shardOf puts in shard, in their order.
func sourcesOfShard(all []string, shard int) []string {
	return slices.DeleteFunc(slices.Clone(all), func(source string) bool { return shardOf(source) != shard })
}

// committedPlacement is the placement the committed files hold, and expected_diagnostics.json as read: the Node
// project's sources, past the declaration files it names first, and the sources expected_diagnostics.json names
// refused, with their codes, or reaching Apple's bindings. Nothing is unbuilt in it, since the projects hold a source
// Load builds no program for as the root holds any other.
func committedPlacement(test *testing.T) (placement, expectations) {
	test.Helper()
	expected, readError := readExpectations(repository)
	if readError != nil {
		test.Fatal(readError)
	}
	_, nodeProject := committedProjects(test)
	committed := placement{
		node:    nodeProject.Files[min(len(nodeProject.Files), len(nodeDeclarationFiles)):],
		refused: map[string][]string{},
		apple:   []string{},
		unbuilt: []string{},
	}
	for _, row := range expected.Refused {
		committed.refused[row.File] = append(committed.refused[row.File], row.Code)
	}
	for _, row := range expected.Apple {
		committed.apple = append(committed.apple, row.File)
	}
	return committed, expected
}

// misplaced is each source of a shard the Node project holds otherwise than Load places it, a line each, sorted: one
// Load places under Node's declarations that the Node project doesn't name, and one the Node project names that Load
// doesn't place there.
func misplaced(placed placement, committed placement, inShard map[string]bool) []string {
	differences := []string{}
	placedNode := map[string]bool{}
	for _, source := range placed.node {
		placedNode[source] = true
	}
	committedNode := map[string]bool{}
	for _, source := range committed.node {
		committedNode[source] = true
		if inShard[source] && !placedNode[source] {
			differences = append(
				differences,
				nodeFile+" names "+source+", and Load doesn't place it under Node's declarations",
			)
		}
	}
	for _, source := range placed.node {
		if !committedNode[source] {
			differences = append(
				differences,
				"Load places "+source+" under Node's declarations, and "+nodeFile+" doesn't name it",
			)
		}
	}
	slices.Sort(differences)
	return differences
}

// rowsOfShard is the refused and apple rows of expected for the sources of a shard, as unnamed compares them with the
// shard's placement.
func rowsOfShard(expected expectations, inShard map[string]bool) expectations {
	return expectations{
		Refused: slices.DeleteFunc(
			slices.Clone(expected.Refused),
			func(row refusal) bool { return !inShard[row.File] },
		),
		Apple: slices.DeleteFunc(
			slices.Clone(expected.Apple),
			func(row appleSource) bool { return !inShard[row.File] },
		),
	}
}

// runPlacementShard places one shard of the sources as the generator places them all, and holds the committed files
// to that placement, source by source: a source Load places under Node's declarations is one the Node project names,
// and one the Node project names is placed there; each code Load's checker refuses a source with is a refused row of
// expected_diagnostics.json, and each refused row for a source of the shard a code it refuses it with; and each source
// whose program reaches Apple's bindings is an apple row, and each apple row for a source of the shard such a source.
// TestTheRootProjectsAreLoadsOwn holds the rest of the files to those lists, loading nothing.
func runPlacementShard(test *testing.T, shard int) {
	// sources walks each of the include directories projects.go names.
	// Reads imports: dedication/*
	// Reads imports: go/compiler/load/testdata/*
	// Reads imports: go/tests/oracle/testdata/*
	// Reads imports: go/performance/*
	all, sourcesError := sources(repository)
	if sourcesError != nil {
		test.Fatal(sourcesError)
	}
	shardSources := sourcesOfShard(all, shard)
	if len(shardSources) == 0 {
		test.Fatalf("shard %d of %d holds no source, of %d", shard, placementShards, len(all))
	}
	placed, placeError := place(repository, shardSources)
	if placeError != nil {
		test.Fatal(placeError)
	}
	committed, expected := committedPlacement(test)
	inShard := map[string]bool{}
	for _, source := range shardSources {
		inShard[source] = true
	}
	for _, difference := range misplaced(placed, committed, inShard) {
		test.Errorf(
			"%s: sources under the include directories were added, moved or given other imports since the Node "+
				"project was generated, %s",
			difference,
			regenerate,
		)
	}
	for _, difference := range unnamed(placed, rowsOfShard(expected, inShard)) {
		test.Errorf(
			"%s: %s names each source the projects leave out with why; name it, or remove it",
			difference,
			expectedFile,
		)
	}
	for _, reason := range placed.unbuilt {
		test.Logf("standalone, since Load builds it no program: %s", reason)
	}
	test.Logf(
		"%d sources: %d under Node's declarations, %d refused by Load's checker, %d reaching Apple's bindings",
		len(shardSources),
		len(placed.node),
		len(placed.refused),
		len(placed.apple),
	)
}

// The shards between them hold every source under the include directories, each once, and the committed lists name
// no source outside them, so the shards' tests judge every source the projects hold or name, and a list that names a
// source since deleted or moved fails here, loading nothing. Mutant: shardOf answers placementShards for
// go/tests/oracle/testdata/views_v3/console.ts, so no shard holds it, and this fails naming it.
func TestTheShardsHoldEachSourceOnce(test *testing.T) {
	test.Parallel()
	// sources walks each of the include directories projects.go names.
	// Reads imports: dedication/*
	// Reads imports: go/compiler/load/testdata/*
	// Reads imports: go/tests/oracle/testdata/*
	// Reads imports: go/performance/*
	all, sourcesError := sources(repository)
	if sourcesError != nil {
		test.Fatal(sourcesError)
	}
	held := map[string]int{}
	sizes := []int{}
	for shard := range placementShards {
		shardSources := sourcesOfShard(all, shard)
		sizes = append(sizes, len(shardSources))
		for _, source := range shardSources {
			held[source]++
		}
	}
	for _, source := range all {
		if held[source] != 1 {
			test.Errorf(
				"%s is in %d shards, and each source is in one: shardOf answers %d for it, of %d shards",
				source,
				held[source],
				shardOf(source),
				placementShards,
			)
		}
	}
	committed, _ := committedPlacement(test)
	for _, file := range append(slices.Clone(committed.node), committed.leftOut()...) {
		if held[file] == 0 {
			test.Errorf(
				"%s or %s names %s, which no shard holds: it isn't a source under the include directories, "+
					"deleted or moved since they were generated, %s",
				nodeFile,
				expectedFile,
				file,
				regenerate,
			)
		}
	}
	test.Logf("%d sources, in shards of %v", len(all), sizes)
}

// Each shard places the sources shardOf gives it and holds the committed files to Load's placement of each, as
// runPlacementShard says: a source added, moved, given an import that changes whether Load gives it Node's
// declarations, newly refused, or accepted again, with no rerun of the generator, fails the shard that holds it, naming
// it. A source's own program loads every import it reaches, so a refusal that shows only through an import fails the
// shard of the source that imports it. Mutants: go/tests/oracle/testdata/node_path_posix.a deleted from the Node
// project's files and the root's exclude, and _004 fails naming it; the refused row for
// go/tests/oracle/testdata/views_v3/console.ts deleted, or its code changed to TS2346, and _006 fails naming it, the
// only shard that does.
// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_000(test *testing.T) {
	runPlacementShard(test, 0)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_001(test *testing.T) {
	runPlacementShard(test, 1)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_002(test *testing.T) {
	runPlacementShard(test, 2)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_003(test *testing.T) {
	runPlacementShard(test, 3)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_004(test *testing.T) {
	runPlacementShard(test, 4)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_005(test *testing.T) {
	runPlacementShard(test, 5)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_006(test *testing.T) {
	runPlacementShard(test, 6)
}

// Not parallel: a shard spreads its sources over every CPU already, so shards side by side would only stretch each
// one's time to the package's.
func TestEachSourceIsWhereLoadPlacesIt_007(test *testing.T) {
	runPlacementShard(test, 7)
}
