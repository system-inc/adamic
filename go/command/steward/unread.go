package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/steward-go/source/steward"

	"github.com/system-inc/adamic/go/command/steward/gate"
	"github.com/system-inc/adamic/go/command/steward/renames"
	"github.com/system-inc/adamic/go/compiler/toolchain"
	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// unreadCommand prints every tracked plain file of the checkout that no verify step reads when it alone is modified,
// as run.py's `--phase-unread` printed its phases' set for Loom's planner (adamic-loom planner/phases.go,
// phaseUnreadOf), which matches a change's paths against it to know the change moves no unit.
const unreadCommand = "unread"

// plainFileMode is the git mode of a file that can be unread: a plain file, as run.py's phaseUnreadMode held it. A
// planner keys a file by its mode and blob, and decides only a plain file modified as one.
const plainFileMode = "100644"

// moduleFiles are the files go reads beside every package it lists, a module's and a workspace's, which no package's
// directory holds unless it is the module's root.
var moduleFiles = []string{"go.mod", "go.sum", "go.work", "go.work.sum"}

// runUnread is the unread command: unreadFiles of the checkout over verify's steps as projectAt declares them, written
// as run.py's phaseUnreadMain printed its set (writeUnread). Nothing is written until the whole set is, so a refusal
// leaves standard output empty and a planner never takes a partial set.
func runUnread(arguments []string, environment steward.Environment, tools projectCommandTools) error {
	if len(arguments) > 0 {
		return fmt.Errorf("%s takes no arguments, and was given %s", unreadCommand, strings.Join(arguments, " "))
	}
	root := environment.WorkingDirectory
	project, projectError := projectAt(root)
	if projectError != nil {
		return projectError
	}
	var steps []string
	for _, step := range project.Verify.Steps {
		steps = append(steps, step.Name)
	}
	unread, unreadError := unreadFiles(root, steps, stepUnits, tools.listPackages)
	if unreadError != nil {
		return unreadError
	}
	return writeUnread(environment.StandardOutput, unread)
}

// unreadFiles is every tracked plain file of the repository at root that none of steps reads when it alone is
// modified, sorted, each step read by its units entry, or as undeclaredInputs when it has none, as the units command
// reads it. A file is read when a step's Paths name it, when it sits in the directory of a package listPackages finds
// for the steps' Packages or is a file one of them embeds, when it is a module file (moduleFiles) and a step declares
// packages, or when a change modifying it alone gives a conditional step work, as that step's asked question answers.
// A step keyed on the whole tree reads every file, so its answer is none, as run.py's was for a phase whose inputs
// were the whole tree. Anything that can't be read is an error, never a partial set.
func unreadFiles(
	root string,
	steps []string,
	units map[string]stepUnit,
	listPackages func(root string, patterns []string) (directories []string, embedded []string, listError error),
) ([]string, error) {
	var patterns []string
	var paths []string
	for _, step := range steps {
		inputs := undeclaredInputs
		if unit, declared := units[step]; declared {
			inputs = unit.inputs
		}
		if slices.Contains(inputs.Paths, ".") {
			return []string{}, nil
		}
		patterns = append(patterns, inputs.Packages...)
		paths = append(paths, inputs.Paths...)
	}
	git := renames.CommandGit(root, toolchain.GitEnvironment())
	read := map[string]bool{}
	if len(paths) > 0 {
		listing := append([]string{"ls-files", "-z", "--"}, slices.Sorted(slices.Values(paths))...)
		output, listError := git(nil, listing...)
		if listError != nil {
			return nil, fmt.Errorf("the files the steps' paths name can't be listed: %w", listError)
		}
		for named := range strings.SplitSeq(string(output), "\x00") {
			if named != "" {
				read[named] = true
			}
		}
	}
	owned := map[string]bool{}
	if len(patterns) > 0 {
		directories, embedded, listError := listPackages(root, slices.Compact(slices.Sorted(slices.Values(patterns))))
		if listError != nil {
			return nil, fmt.Errorf("the packages the steps declare can't be listed: %w", listError)
		}
		for _, directory := range directories {
			owned[directory] = true
		}
		for _, file := range embedded {
			read[file] = true
		}
	}
	head, headError := git(nil, "rev-parse", "--verify", "HEAD^{commit}")
	if headError != nil {
		return nil, fmt.Errorf("the checkout's HEAD names no commit: %w", headError)
	}
	// Each conditional step is asked of a change that modifies one file and nothing else, based on the checkout's own
	// commit, so a step reads its policy from this tree, the base such a change would be judged against.
	change := gate.Change{
		Base:       strings.TrimSpace(string(head)),
		Candidate:  strings.TrimSpace(string(head)),
		Repository: root,
	}
	entries, entriesError := git(nil, "ls-files", "-s", "-z")
	if entriesError != nil {
		return nil, fmt.Errorf("the tracked files can't be listed: %w", entriesError)
	}
	unread := []string{}
	for entry := range strings.SplitSeq(string(entries), "\x00") {
		if entry == "" {
			continue
		}
		// `<mode> <object> <stage>\t<path>`
		description, filePath, found := strings.Cut(entry, "\t")
		words := strings.Fields(description)
		if !found || len(words) != 3 {
			return nil, fmt.Errorf("git ls-files printed %q, not an index entry", entry)
		}
		if words[0] != plainFileMode || read[filePath] || owned[path.Dir(filePath)] ||
			len(patterns) > 0 && slices.Contains(moduleFiles, path.Base(filePath)) {
			continue
		}
		modified := []gate.ChangedPath{{
			Status:        gate.StatusModified,
			BasePath:      filePath,
			CandidatePath: filePath,
			CandidateMode: words[0],
			CandidateBlob: words[1],
		}}
		asked := false
		for _, step := range steps {
			unit, declared := units[step]
			if !declared || unit.asked == nil {
				continue
			}
			stepAsked, askedError := unit.asked(change, modified)
			if askedError != nil {
				return nil, fmt.Errorf("%s can't say whether a change to %s gives it work: %w", step, filePath,
					askedError)
			}
			if stepAsked {
				asked = true
				break
			}
		}
		if !asked {
			unread = append(unread, filePath)
		}
	}
	slices.Sort(unread)
	return unread, nil
}

// writeUnread writes the set as run.py's phaseUnreadMain printed it, Python's json.dumps of `{"unread": [...]}` and
// a newline, with its separators, `, ` and `: `, so the bytes are run.py's for every path that is ASCII. A path that
// isn't is written as UTF-8 where Python wrote `\u` escapes, which a JSON reader decodes to the same string. The list
// is never null, which Loom's planner refuses.
func writeUnread(output io.Writer, unread []string) error {
	quoted := make([]string, 0, len(unread))
	for _, file := range unread {
		var encoded bytes.Buffer
		encoder := json.NewEncoder(&encoded)
		// Python's json.dumps leaves <, > and & as they are.
		encoder.SetEscapeHTML(false)
		if encodeError := encoder.Encode(file); encodeError != nil {
			return encodeError
		}
		quoted = append(quoted, strings.TrimSuffix(encoded.String(), "\n"))
	}
	_, writeError := io.WriteString(output, `{"unread": [`+strings.Join(quoted, ", ")+"]}\n")
	return writeError
}

// listStepPackages is every package go list -deps -test finds for patterns in the checkout at root, on each of
// compiler_census.Platforms, since a package that builds on a Mac alone is still read there: each package's
// directory inside root and each file it or its tests embed, relative to root. A package outside root, the standard
// library's or a module's in the cache, is no file of the tree.
func listStepPackages(root string, patterns []string) (directories []string, embedded []string, listError error) {
	arguments := append([]string{
		"list", "-e", "-deps", "-test", "-json=Dir,EmbedFiles,TestEmbedFiles,XTestEmbedFiles",
	}, patterns...)
	for _, platform := range compiler_census.Platforms {
		command := toolchain.CommandIn(root, "go", arguments...)
		// Appended last, so they win over the caller's own `GOOS` and `GOARCH`, which the toolchain's environment
		// passes, as compiler_census lists each platform.
		command.Env = append(
			command.Env,
			"GOOS="+platform.OperatingSystem,
			"GOARCH="+platform.Architecture,
			"CGO_ENABLED=1",
		)
		var standardError bytes.Buffer
		command.Stderr = &standardError
		listing, runError := command.Output()
		if runError != nil {
			return nil, nil, fmt.Errorf("go list for %s/%s: %w: %s", platform.OperatingSystem, platform.Architecture,
				runError, strings.TrimSpace(standardError.String()))
		}
		platformDirectories, platformEmbedded, readError := readPackageListing(root, listing)
		if readError != nil {
			return nil, nil, readError
		}
		directories = append(directories, platformDirectories...)
		embedded = append(embedded, platformEmbedded...)
	}
	return slices.Compact(slices.Sorted(slices.Values(directories))),
		slices.Compact(slices.Sorted(slices.Values(embedded))), nil
}

// readPackageListing reads what go list -json printed for packages in the checkout at root: each package's
// directory inside root, and each file it or its tests embed, relative to root with forward slashes. A package whose
// directory lies outside root is left out.
func readPackageListing(root string, listing []byte) (directories []string, embedded []string, readError error) {
	absoluteRoot, resolveError := filepath.EvalSymlinks(root)
	if resolveError != nil {
		return nil, nil, resolveError
	}
	decoder := json.NewDecoder(bytes.NewReader(listing))
	for {
		var listed struct {
			Directory       string   `json:"Dir"`
			EmbedFiles      []string `json:"EmbedFiles"`
			TestEmbedFiles  []string `json:"TestEmbedFiles"`
			XTestEmbedFiles []string `json:"XTestEmbedFiles"`
		}
		decodeError := decoder.Decode(&listed)
		if errors.Is(decodeError, io.EOF) {
			break
		}
		if decodeError != nil {
			return nil, nil, fmt.Errorf("go list printed what isn't its JSON: %w", decodeError)
		}
		if listed.Directory == "" {
			continue
		}
		resolved, resolveError := filepath.EvalSymlinks(listed.Directory)
		if resolveError != nil {
			// A directory go names that isn't there holds no file of the tree.
			if errors.Is(resolveError, fs.ErrNotExist) {
				continue
			}
			return nil, nil, resolveError
		}
		relative, relativeError := filepath.Rel(absoluteRoot, resolved)
		if relativeError != nil {
			return nil, nil, relativeError
		}
		if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			continue
		}
		directory := filepath.ToSlash(relative)
		directories = append(directories, directory)
		for _, files := range [][]string{listed.EmbedFiles, listed.TestEmbedFiles, listed.XTestEmbedFiles} {
			for _, file := range files {
				embedded = append(embedded, path.Join(directory, file))
			}
		}
	}
	return directories, embedded, nil
}
