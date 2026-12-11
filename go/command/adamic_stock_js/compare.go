package main

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
)

// absentObject is the object git diff --raw names for the side of a file that isn't there.
const absentObject = "0000000000000000000000000000000000000000"

// sourceDirectory holds tsc's own sources, the only files that emit the JavaScript tsc runs as.
const sourceDirectory = "src/"

// typeScriptExtensions are the extensions of a source tsc's build emits JavaScript from, a declaration file aside.
var typeScriptExtensions = []string{".ts", ".tsx", ".mts", ".cts"}

// javaScriptExtensions are the extensions of a source that is JavaScript already, compared as it is.
var javaScriptExtensions = []string{".js", ".cjs", ".mjs"}

// declarationSuffixes end a declaration file, which emits no JavaScript.
var declarationSuffixes = []string{".d.ts", ".d.mts", ".d.cts"}

// beforeReference is the snapshot adamic/language/apply.py records of the tree before one adapter runs.
func beforeReference(adapter string) string {
	return "refs/stage3/" + adapter + "-before"
}

// afterReference is the snapshot after the adapter runs.
func afterReference(adapter string) string {
	return "refs/stage3/" + adapter + "-after"
}

// judgeAdapters compares, for each adapter by its directory's name, the JavaScript tsc's sources emit before and
// after it, in the adapted tree git reads: every TypeScript source it changes under src/ transpiled on both sides and
// the two emits compared by meaning (compareMeaning), every place they differ named, a JavaScript source it changes
// there a difference as it stands, and every other file it changes counted as unread, since it emits none of tsc's
// JavaScript. Each source is transpiled once, however many adapters it stands before or after, since one adapter's
// after is the next one's before: transpiled counts the sources handed to the transpiler.
func judgeAdapters(
	git renames.Git,
	adapters []string,
	transpile transpiler,
	compareMeaning comparer,
) ([]adapterVerdict, int, error) {
	verdicts := make([]adapterVerdict, len(adapters))
	// Each TypeScript file to compare and the verdict it belongs to, at the same index.
	var compared []changedFile
	var owners []int
	// Each source to transpile once, and its index there by its path and object.
	var sources []fileSource
	sourceIndex := map[string]int{}
	for index, adapter := range adapters {
		verdicts[index].name = adapter
		changed, changedError := changedFiles(git, adapter)
		if changedError != nil {
			return nil, 0, changedError
		}
		var wanted []changedFile
		var objects []string
		for _, file := range changed {
			switch {
			case !strings.HasPrefix(file.path, sourceDirectory) || hasSuffix(file.path, declarationSuffixes) ||
				!hasSuffix(file.path, slices.Concat(typeScriptExtensions, javaScriptExtensions)):
				verdicts[index].unread = append(verdicts[index].unread, file.path)
			case hasSuffix(file.path, javaScriptExtensions):
				verdicts[index].compared++
				verdicts[index].different = append(verdicts[index].different, file.path+": a JavaScript source it "+
					"changes, which emits as it is")
			default:
				verdicts[index].compared++
				compared = append(compared, file)
				owners = append(owners, index)
				wanted = append(wanted, file)
				for _, object := range []string{file.before, file.after} {
					if _, seen := sourceIndex[sourceKey(file.path, object)]; !seen && object != absentObject {
						objects = append(objects, object)
					}
				}
			}
		}
		contents, readError := gate.ReadBlobs(git, objects)
		if readError != nil {
			return nil, 0, fmt.Errorf("%s's files can't be read: %w", adapter, readError)
		}
		for _, file := range wanted {
			for _, object := range []string{file.before, file.after} {
				key := sourceKey(file.path, object)
				if _, seen := sourceIndex[key]; seen || object == absentObject {
					continue
				}
				sourceIndex[key] = len(sources)
				sources = append(sources, fileSource{Path: file.path, Text: string(contents[object])})
			}
		}
	}
	if len(sources) == 0 {
		return verdicts, 0, nil
	}
	emitted, transpileError := transpile(sources)
	if transpileError != nil {
		return nil, 0, transpileError
	}
	if len(emitted) != len(sources) {
		return nil, 0, fmt.Errorf("the transpiler answered %d files of the %d it was handed", len(emitted),
			len(sources))
	}
	for index, source := range sources {
		if emitted[index].Path != source.Path {
			return nil, 0, fmt.Errorf("the transpiler answered %s where it was handed %s", emitted[index].Path,
				source.Path)
		}
	}
	emitOf := func(filePath string, object string) *string {
		if object == absentObject {
			return nil
		}
		return &emitted[sourceIndex[sourceKey(filePath, object)]].Text
	}
	// A file on one side alone differs as it stands, one whose two emits are the same bytes means the same, and any
	// other is compared by meaning, every place it differs the verdict's.
	var pairs []filePair
	var pairOwners []int
	for index, file := range compared {
		emittedBefore, emittedAfter := emitOf(file.path, file.before), emitOf(file.path, file.after)
		switch {
		case emittedBefore == nil && emittedAfter == nil:
		case emittedBefore == nil:
			verdicts[owners[index]].different = append(verdicts[owners[index]].different,
				file.path+": added, emitting JavaScript stock has none of")
		case emittedAfter == nil:
			verdicts[owners[index]].different = append(verdicts[owners[index]].different,
				file.path+": removed, taking away JavaScript stock emits")
		case *emittedBefore != *emittedAfter:
			pairs = append(pairs, filePair{Path: file.path, Before: *emittedBefore, After: *emittedAfter})
			pairOwners = append(pairOwners, owners[index])
		}
	}
	if len(pairs) == 0 {
		return verdicts, len(sources), nil
	}
	comparisons, compareError := compareMeaning(pairs)
	if compareError != nil {
		return nil, 0, compareError
	}
	if len(comparisons) != len(pairs) {
		return nil, 0, fmt.Errorf("the comparer answered %d files of the %d it was handed", len(comparisons),
			len(pairs))
	}
	for index, comparison := range comparisons {
		if comparison.Path != pairs[index].Path {
			return nil, 0, fmt.Errorf("the comparer answered %s where it was handed %s", comparison.Path,
				pairs[index].Path)
		}
		for _, found := range comparison.Differences {
			verdicts[pairOwners[index]].different = append(verdicts[pairOwners[index]].different,
				comparison.Path+": "+found)
		}
	}
	return verdicts, len(sources), nil
}

// sourceKey names one source by its path and its object, since the same text at another path is another module.
func sourceKey(filePath string, object string) string {
	return filePath + "\x00" + object
}

// changedFiles are the files an adapter changes, from its snapshot before it to its snapshot after, each with the
// object of each side, absentObject for a side that isn't there.
func changedFiles(git renames.Git, adapter string) ([]changedFile, error) {
	output, diffError := git(nil, "diff", "--raw", "-z", "--no-abbrev", "--no-renames", beforeReference(adapter),
		afterReference(adapter), "--")
	if diffError != nil {
		return nil, fmt.Errorf("the tree holds no snapshots of %s to compare (%s, %s): %w", adapter,
			beforeReference(adapter), afterReference(adapter), diffError)
	}
	fields := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	var changed []changedFile
	for index := 0; index+1 < len(fields); index += 2 {
		// `:<base mode> <candidate mode> <base object> <candidate object> <status>`, then the path.
		header := strings.Fields(strings.TrimPrefix(fields[index], ":"))
		if len(header) != 5 {
			return nil, fmt.Errorf("git diff printed %q, not a raw entry", fields[index])
		}
		changed = append(changed, changedFile{path: fields[index+1], before: header[2], after: header[3]})
	}
	return changed, nil
}

// hasSuffix says the path ends in one of suffixes.
func hasSuffix(slashPath string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(path.Base(slashPath), suffix) {
			return true
		}
	}
	return false
}
