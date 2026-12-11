package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// gameFile is go/performance/game/programs.json.
type gameFile struct {
	Source gameSource `json:"source"`
	Go     gameGo     `json:"go"`
	Rust   gameRust   `json:"rust"`
	// Crates is each crate a Rust entry links against, by its package name, to the exact version
	// go/performance/game/rust-deps/Cargo.toml pins it at.
	Crates   map[string]string `json:"crates"`
	Programs []gameProgram     `json:"programs"`
	// Absent is every program go/performance/ measures that the game has no entry for, and Refused every game
	// program Adamic refuses; both are listed among the gaps and never timed.
	Absent  []gameAbsence `json:"absent"`
	Refused []gameAbsence `json:"refused"`
	// Vendored is every file in go/performance/game that came from the game's archive, with its sha256 there.
	Vendored []vendoredFile `json:"vendored"`
}

// validate checks what the runner and the report rely on: every entry is a vendored file of its own
// program's, in Go or Rust, on at most one basis per language, and an entry on the one thread basis
// runs one thread, so the headline can never count one that runs several.
func (file gameFile) validate() error {
	if file.Go.Version == "" || file.Rust.Version == "" || len(file.Rust.Flags) == 0 {
		return errors.New("go and rust must name the game's versions, and rust its flags")
	}
	listed := map[string]bool{}
	for _, vendored := range file.Vendored {
		if listed[vendored.Path] || len(vendored.Sha256) != 64 {
			return fmt.Errorf("vendored %s is listed twice or has no sha256", vendored.Path)
		}
		listed[vendored.Path] = true
	}
	names := map[string]bool{}
	for _, benchmark := range file.Programs {
		if benchmark.Name == "" || names[benchmark.Name] {
			return fmt.Errorf("program %q has no name or is listed twice", benchmark.Name)
		}
		names[benchmark.Name] = true
		if benchmark.Adamic == "" {
			return fmt.Errorf("%s names no source for Adamic and Node", benchmark.Name)
		}
		if (benchmark.Input == nil) == (benchmark.Size == 0) {
			return fmt.Errorf("%s needs exactly one of a size and an input", benchmark.Name)
		}
		if benchmark.Size < 0 || benchmark.GameSize < 1 {
			return fmt.Errorf("%s: its size and the game's must be positive", benchmark.Name)
		}
		taken := map[string]string{}
		for _, entry := range benchmark.Entries {
			if !listed[entry.File] || !strings.HasPrefix(entry.File, benchmark.Name+"/") {
				return fmt.Errorf("%s names %s, which isn't one of its vendored files", benchmark.Name, entry.File)
			}
			if entry.Language != goLanguage && entry.Language != rustLanguage {
				return fmt.Errorf("%s is in %q; an entry is in go or rust", entry.File, entry.Language)
			}
			if entry.Threads != oneThread && entry.Threads != severalThreads {
				return fmt.Errorf("%s runs %q threads; an entry runs one or several", entry.File, entry.Threads)
			}
			if len(entry.Bases) == 0 {
				return fmt.Errorf("%s stands on no basis", entry.File)
			}
			for _, basis := range entry.Bases {
				if !slices.Contains(gameBases[:], basis) {
					return fmt.Errorf(
						"%s stands on %q; the bases are %s",
						entry.File,
						basis,
						strings.Join(gameBases[:], ", "),
					)
				}
				key := entry.Language + " " + basis
				if previous, isTaken := taken[key]; isTaken {
					return fmt.Errorf(
						"%s and %s are both %s's %s entry on the %s basis",
						previous,
						entry.File,
						benchmark.Name,
						entry.Language,
						basis,
					)
				}
				taken[key] = entry.File
				if basis == oneThreadBasis && entry.Threads != oneThread {
					return fmt.Errorf(
						"%s stands on the one thread basis and runs %s threads",
						entry.File,
						entry.Threads,
					)
				}
			}
			if entry.Language == goLanguage && len(entry.Crates) > 0 {
				return fmt.Errorf("%s is Go and names crates", entry.File)
			}
			for _, crate := range entry.Crates {
				if _, pinned := file.Crates[crate]; !pinned {
					return fmt.Errorf("%s links against %s, which crates doesn't pin", entry.File, crate)
				}
			}
			if entry.BuildLine == "" || entry.GameElapsed <= 0 || entry.GameCpu <= 0 {
				return fmt.Errorf("%s needs the game's build line and its figures", entry.File)
			}
		}
	}
	for _, absence := range append(slices.Clone(file.Absent), file.Refused...) {
		if names[absence.Name] || absence.Why == "" {
			return fmt.Errorf("%s is listed as absent or refused with no why, or has a row as well", absence.Name)
		}
	}
	return nil
}
