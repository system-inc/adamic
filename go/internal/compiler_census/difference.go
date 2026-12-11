package compiler_census

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
)

// DifferenceKind is how one entry of a committed compiler map differs from the one Map generates.
type DifferenceKind string

const (
	// PackageMissing is a package Map generates an entry for and the committed map names none for, as
	// go/progress/drivers/scanner ran the compiler with no unit keyed on it.
	PackageMissing DifferenceKind = "PackageMissing"
	// PackageUngenerated is a package the committed map names and Map no longer generates, which keys a unit on
	// nothing.
	PackageUngenerated DifferenceKind = "PackageUngenerated"
	// PackageDiffers is a package both name, with other directories.
	PackageDiffers DifferenceKind = "PackageDiffers"
	// LauncherMissing is a declared launcher the committed map lacks.
	LauncherMissing DifferenceKind = "LauncherMissing"
	// LauncherUngenerated is a launcher the committed map holds and no declaration names.
	LauncherUngenerated DifferenceKind = "LauncherUngenerated"
	// LauncherDiffers is a launcher the committed map holds otherwise than its declaration.
	LauncherDiffers DifferenceKind = "LauncherDiffers"
)

// Difference is one package or launcher whose entry differs between a committed map and the one Map generates: its
// kind, its directory, and for a package each side's directories, nil for a side that names none.
type Difference struct {
	Kind      DifferenceKind
	Directory string
	Committed []string
	Generated []string
}

// String is the difference as one line, naming which of packages and launchers it is in.
func (difference Difference) String() string {
	switch difference.Kind {
	case PackageMissing:
		return fmt.Sprintf("packages: %s is missing, generated %v", difference.Directory, difference.Generated)
	case PackageUngenerated:
		return fmt.Sprintf("packages: %s isn't generated, committed %v", difference.Directory, difference.Committed)
	case PackageDiffers:
		return fmt.Sprintf(
			"packages: %s is %v, generated %v",
			difference.Directory,
			difference.Committed,
			difference.Generated,
		)
	case LauncherMissing:
		return "launchers: " + difference.Directory + " is missing"
	case LauncherUngenerated:
		return "launchers: " + difference.Directory + " isn't generated"
	}
	return "launchers: " + difference.Directory + " differs from its declaration"
}

// Differences is each package and launcher whose entry differs between committed and generated, the packages first,
// each kind sorted by directory. A launcher is compared once compacted, so its spacing is no difference, and one
// that can't be compacted is an error.
func Differences(committed, generated CompilerMap) ([]Difference, error) {
	var differences []Difference
	for _, directory := range slices.Sorted(maps.Keys(unitedKeys(committed.Packages, generated.Packages))) {
		committedEntry, inCommitted := committed.Packages[directory]
		generatedEntry, inGenerated := generated.Packages[directory]
		difference := Difference{Directory: directory, Committed: committedEntry, Generated: generatedEntry}
		switch {
		case !inCommitted:
			difference.Kind = PackageMissing
		case !inGenerated:
			difference.Kind = PackageUngenerated
		case !slices.Equal(committedEntry, generatedEntry):
			difference.Kind = PackageDiffers
		default:
			continue
		}
		differences = append(differences, difference)
	}
	for _, directory := range slices.Sorted(maps.Keys(unitedKeys(committed.Launchers, generated.Launchers))) {
		committedLauncher, inCommitted := committed.Launchers[directory]
		generatedLauncher, inGenerated := generated.Launchers[directory]
		switch {
		case !inCommitted:
			differences = append(differences, Difference{Kind: LauncherMissing, Directory: directory})
			continue
		case !inGenerated:
			differences = append(differences, Difference{Kind: LauncherUngenerated, Directory: directory})
			continue
		}
		var committedCompact bytes.Buffer
		if compactError := json.Compact(&committedCompact, committedLauncher); compactError != nil {
			return nil, fmt.Errorf("the committed launcher %s: %w", directory, compactError)
		}
		var generatedCompact bytes.Buffer
		if compactError := json.Compact(&generatedCompact, generatedLauncher); compactError != nil {
			return nil, fmt.Errorf("the generated launcher %s: %w", directory, compactError)
		}
		if !bytes.Equal(committedCompact.Bytes(), generatedCompact.Bytes()) {
			differences = append(differences, Difference{Kind: LauncherDiffers, Directory: directory})
		}
	}
	return differences, nil
}
