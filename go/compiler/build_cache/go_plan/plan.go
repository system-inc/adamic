package go_plan

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
)

// A Plan is one go product's build, made whole by New, or by Failed when it couldn't be made.
type Plan struct {
	// failed is why the plan couldn't be made, which fails the build, never the lookup of a product already built. A
	// string, since an error the build is handed would reach every error type of the module (lean_census).
	failed  string
	command Command
	// replace is the request's own overlay's map, as it declares it.
	replace map[string]string
	headers []Header
	mutated []Mutation
}

// Run builds the plan's product into directory. Each mutated file's copy, each header and the overlay itself go into a
// temporary directory of its own, since the overlay names this checkout's paths, and it leaves with the build
// (#tqrqx60); then go runs, its output the product's only file.
func (plan Plan) Run(directory string) error {
	if plan.failed != "" {
		return errors.New(plan.failed)
	}
	arguments := slices.Clone(plan.command.Arguments)
	if len(plan.replace) > 0 || len(plan.headers) > 0 || len(plan.mutated) > 0 {
		scratch, temporaryDirectoryError := os.MkdirTemp("", "buildcache-overlay-")
		if temporaryDirectoryError != nil {
			return temporaryDirectoryError
		}
		// Ignored: the scratch directory holds only the overlay and its copies, which this build alone reads and is
		// done with once it returns, so one left behind in the temporary directory costs disk, never a product.
		defer os.RemoveAll(scratch)
		replace := map[string]string{}
		maps.Copy(replace, plan.replace)
		for _, mutation := range plan.mutated {
			copied := filepath.Join(scratch, "mutations", filepath.FromSlash(mutation.File))
			if createDirectoryError := os.MkdirAll(filepath.Dir(copied), 0o755); createDirectoryError != nil {
				return createDirectoryError
			}
			if writeError := os.WriteFile(copied, []byte(mutation.Text), 0o644); writeError != nil {
				return writeError
			}
			for _, pointer := range mutation.Pointers {
				replace[pointer] = copied
			}
			if len(mutation.Pointers) == 0 {
				replace[mutation.Original] = copied
			}
		}
		for index, header := range plan.headers {
			path := filepath.Join(scratch, fmt.Sprintf("%d.h", index))
			if writeError := os.WriteFile(path, header.Content, 0o644); writeError != nil {
				return writeError
			}
			replace[header.Target] = path
		}
		encoded, encodeError := json.Marshal(map[string]any{"Replace": replace})
		if encodeError != nil {
			return encodeError
		}
		if writeError := os.WriteFile(filepath.Join(scratch, "overlay.json"), encoded, 0o644); writeError != nil {
			return writeError
		}
		arguments = append(arguments, "-overlay="+filepath.Join(scratch, "overlay.json"))
	}
	command := exec.Command(
		plan.command.Program,
		append(append(arguments, "-o", filepath.Join(directory, plan.command.Output)), plan.command.Packages...)...,
	)
	command.Dir, command.Env = plan.command.Directory, plan.command.Environment
	if combined, combinedOutputError := command.CombinedOutput(); combinedOutputError != nil {
		return fmt.Errorf("go %s %s: %w\n%s", plan.command.Verb, plan.command.Package, combinedOutputError, combined)
	}
	return nil
}
