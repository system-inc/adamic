package plan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/system-inc/steward-go/source/report"

	"github.com/system-inc/adamic/go/internal/compiler_census"
)

// compilerMapWrite is the command that writes the compiler map compiler_census.Map derives.
const compilerMapWrite = "go run ./go/internal/compiler_census/cmd/dependencies -write"

// checkCompilerMap holds the committed compiler map at root to the one compiler_census.Map derives there, each entry
// compiler_census.Differences finds a red: a package the census derives that the map doesn't name, which is how
// go/progress/drivers/scanner ran the compiler with no unit keyed on it; an entry the census no longer derives, which
// keys a unit on nothing; an entry whose list differs; and a launcher that differs from its declaration. A map whose
// entries agree and whose bytes don't is one red, since the gate's readers hash the file. A committed map that isn't
// there reads as one naming nothing. The census itself failing (a declaration that doesn't read, go list failing) is
// the check not running.
func checkCompilerMap(root string) (outcome, error) {
	generated, mapError := compiler_census.Map(root)
	if mapError != nil {
		return outcome{}, mapError
	}
	found := outcome{
		message: "the committed " + compiler_census.MapPath + " isn't what the census derives; run " +
			compilerMapWrite + " and commit it",
	}
	committedBytes, readError := os.ReadFile(filepath.Join(root, filepath.FromSlash(compiler_census.MapPath)))
	if readError != nil && !errors.Is(readError, os.ErrNotExist) {
		return outcome{}, readError
	}
	var committed compiler_census.CompilerMap
	if len(committedBytes) > 0 {
		if decodeError := json.Unmarshal(committedBytes, &committed); decodeError != nil {
			found.reds = append(found.reds, report.Finding{
				File:    new(compiler_census.MapPath),
				Rule:    "CompilerMapUnreadable",
				Message: "isn't the compiler map's JSON: " + decodeError.Error() + "; run " + compilerMapWrite,
			})
			return found, nil
		}
	}
	differences, differencesError := compiler_census.Differences(committed, generated)
	if differencesError != nil {
		return outcome{}, differencesError
	}
	for _, difference := range differences {
		finding := report.Finding{
			File:    new(compiler_census.MapPath),
			Rule:    "Compiler" + string(difference.Kind),
			Message: difference.String() + "; run " + compilerMapWrite,
		}
		if line, held := entryLine(string(committedBytes), difference); held {
			finding.Line = new(line)
		}
		found.reds = append(found.reds, finding)
	}
	if len(found.reds) > 0 {
		return found, nil
	}
	encoded, encodeError := generated.Encoded()
	if encodeError != nil {
		return outcome{}, encodeError
	}
	if !bytes.Equal(encoded, committedBytes) {
		found.reds = append(found.reds, report.Finding{
			File:    new(compiler_census.MapPath),
			Rule:    "CompilerMapBytes",
			Message: "holds the entries the census derives, in other bytes than it writes; run " + compilerMapWrite,
		})
	}
	return found, nil
}

// entryLine is the line of the committed map's text that opens the difference's entry, counting from 1, when the map
// holds one: a package's under "packages", a launcher's under "launchers", since a launcher (go/progress/lane)
// can be a package's key too.
func entryLine(text string, difference compiler_census.Difference) (uint64, bool) {
	section := `"packages":`
	switch difference.Kind {
	case compiler_census.LauncherMissing, compiler_census.LauncherUngenerated, compiler_census.LauncherDiffers:
		section = `"launchers":`
	}
	sectionLine, holdsSection := lineOf(text, section, 1)
	if !holdsSection {
		return 0, false
	}
	return lineOf(text, fmt.Sprintf("%q:", difference.Directory), sectionLine)
}
