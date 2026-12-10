// Census runs the real stage-0 gate. It never lowers a checker-rejected program.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/system-inc/adamic/measure/typescript/census/module_format"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/system-inc/adamic/compiler/load"
	"github.com/system-inc/adamic/compiler/lower"
)

type run struct {
	ModuleFormat string   `json:"module_format"`
	Roots        []string `json:"roots"`
	Diagnostics  []string `json:"diagnostics,omitempty"`
	Kind         string   `json:"kind"`
	Where        string   `json:"where,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Fix          string   `json:"fix,omitempty"`
	Seconds      float64  `json:"seconds"`
}

func inspect(paths []string) run {
	started := time.Now()
	result := run{Roots: paths, ModuleFormat: module_format.Name()}
	program, stageError := load.Load(paths)
	if stageError == nil {
		_, stageError = lower.LowerWithOptions(context.Background(), program, lower.Options{
			ModuleFormat:   module_format.Resolve(lower.ModuleFormatCommonJsBundle, lower.ModuleFormatEcmaScript),
			ProgramRegion:  os.Getenv("ADAMIC_PROGRAM_REGION") == "1",
			OwnershipQuery: os.Getenv("ADAMIC_OWNERSHIP_QUERY") == "1",
		})
		result.Kind = "accepted"
	}
	if stageError != nil {
		var checked *load.CheckError
		var refused *lower.Refused
		var notYet *lower.NotYet
		switch {
		case errors.As(stageError, &checked):
			result.Kind = "checker"
			result.Diagnostics = checked.Diagnostics
		case errors.As(stageError, &refused):
			result.Kind = "Refused"
			result.Where = refused.Where
			result.Reason = refused.What
			result.Fix = refused.Fix
		case errors.As(stageError, &notYet):
			result.Kind = "NotYet"
			result.Where = notYet.Where
			result.Reason = notYet.What
		default:
			result.Kind = "error"
			result.Reason = stageError.Error()
		}
	}
	result.Seconds = time.Since(started).Seconds()
	return result
}

func main() {
	if censusError := census(os.Args); censusError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "census: "+censusError.Error())
		os.Exit(1)
	}
}

// census inspects every program under the source directory at arguments[1], one at a time and then whole, writing a
// record of each to arguments[2]. arguments is the command line as os.Args holds it, its program name first. It
// returns an unknown module format's error before it reads anything else.
func census(arguments []string) error {
	// An unknown CENSUS_MODULE_FORMAT stops the census here, before it writes a record or lowers a program.
	if formatError := module_format.Check(); formatError != nil {
		return formatError
	}
	if len(arguments) != 3 && len(arguments) != 4 {
		return fmt.Errorf("usage: census source-directory output.jsonl [--non-source-only]")
	}
	if len(arguments) == 4 && arguments[3] != "--non-source-only" {
		return fmt.Errorf("unknown census option %s", arguments[3])
	}
	var paths []string
	var entries []string
	nonSourceOnly := len(arguments) == 4 && arguments[3] == "--non-source-only"
	walkError := filepath.WalkDir(arguments[1], func(path string, entry os.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		// These programs are dedicated runtime-failure pins, not census inputs.
		if entry.IsDir() && strings.HasSuffix(filepath.ToSlash(path), "/oracle/testdata/bind_runtime") {
			return filepath.SkipDir
		}
		if !entry.IsDir() && (filepath.Ext(path) == ".ts" || filepath.Ext(path) == ".a") {
			paths = append(paths, path)
		}
		if !entry.IsDir() &&
			(nonSourceOnly && filepath.Ext(path) != ".ts" && filepath.Ext(path) != ".a" || !nonSourceOnly) {
			entries = append(entries, path)
		}
		return nil
	})
	if walkError != nil {
		return fmt.Errorf("walking %s: %w", arguments[1], walkError)
	}
	sort.Strings(paths)
	sort.Strings(entries)
	output, createError := os.Create(arguments[2])
	if createError != nil {
		return fmt.Errorf("creating %s: %w", arguments[2], createError)
	}
	if writeError := writeRecords(output, paths, entries, nonSourceOnly); writeError != nil {
		// Ignored: the failed write is returned, which is the outcome, and the half-written file is never read.
		output.Close()
		return fmt.Errorf("writing %s: %w", arguments[2], writeError)
	}
	if closeError := output.Close(); closeError != nil {
		return fmt.Errorf("closing %s: %w", arguments[2], closeError)
	}
	return nil
}

// writeRecords writes each entry's record to output, then the whole program's unless nonSourceOnly, noting its
// progress on stderr as it goes.
func writeRecords(output *os.File, paths []string, entries []string, nonSourceOnly bool) error {
	encoder := json.NewEncoder(output)
	for index, path := range entries {
		result := inspect([]string{path})
		if encodeError := encoder.Encode(result); encodeError != nil {
			return encodeError
		}
		// Ignored: progress is for whoever watches the run, and the records file is the census's output.
		fmt.Fprintf(os.Stderr, "%d/%d %s %s %.3fs\n", index+1, len(entries), path, result.Kind, result.Seconds)
	}
	if nonSourceOnly {
		return nil
	}
	result := inspect(paths)
	if encodeError := encoder.Encode(result); encodeError != nil {
		return encodeError
	}
	// Ignored: progress is for whoever watches the run, and the records file is the census's output.
	fmt.Fprintf(os.Stderr, "whole program: %d roots %s %.3fs\n", len(paths), result.Kind, result.Seconds)
	return nil
}
