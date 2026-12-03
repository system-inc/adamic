package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/system-inc/adamic/internal/appleimports"
	"github.com/system-inc/adamic/internal/platform"
)

// A platform stop has two independent keys: our parse of the revision's modules,
// and the compiler's typed stop. Neither a diagnostic's words nor a path grants it.
type platformJudge struct {
	root, base, head string
	revisions        map[string]*revisionImports
}

type revisionImports struct {
	root, revision string
	files          map[string]bool
	graph          *appleimports.Graph
}

func (judge *platformJudge) revision(sha string) (*revisionImports, error) {
	if revision := judge.revisions[sha]; revision != nil {
		return revision, nil
	}
	listing := execute(judge.root, time.Minute, "git", "ls-tree", "-r", "--name-only", "-z", sha)
	if listing.Exit != 0 || listing.Error != "" {
		return nil, fmt.Errorf("darwin revision %s: %s %s", sha, listing.Error, listing.Stderr)
	}
	imports := &revisionImports{root: judge.root, revision: sha, files: map[string]bool{}}
	for _, file := range strings.Split(listing.Stdout, "\x00") {
		imports.files[file] = true
	}
	imports.graph = appleimports.New(func(
		file string,
	) bool {
		return imports.files[file]
	}, func(file string) (string, error) {
		source := execute(imports.root, time.Minute, "git", "show", imports.revision+":"+file)
		if source.Exit != 0 || source.Error != "" {
			return "", fmt.Errorf("darwin source %s:%s: %s %s", imports.revision, file, source.Error, source.Stderr)
		}
		return source.Stdout, nil
	})
	judge.revisions[sha] = imports
	return imports, nil
}

// apple says whether file's import graph at this revision reaches an apple/ module (internal/appleimports).
func (imports *revisionImports) apple(file string) (bool, error) {
	return imports.graph.Reaches(file)
}

func platformStopped(observation observation) bool {
	return observation.Exit == platform.MissingExitCode && observation.Error == ""
}

// stop makes the whole row unjudged, including observations already recorded.
// Only a judged base can move into darwin. The lazy native build is needed
// only when head stopped natively and the base file already reaches apple/.
//
// Mutates: record the program's entry in the run's report, whose class and reason are this judgment's to write.
func (judge *platformJudge) stop(record *entry, observation observation, baseBuild func() observation) (bool, error) {
	if !platformStopped(observation) {
		return false, nil
	}
	head, revisionError := judge.revision(judge.head)
	if revisionError != nil {
		return false, revisionError
	}
	apple, appleError := head.apple(record.Path)
	if appleError != nil {
		return false, appleError
	}
	record.AppleImport = apple
	if !apple {
		record.Class = "platform-stop-without-apple"
		record.PlatformReason = "exit 5 without a reachable apple/ import at head"
		return true, nil
	}
	base, revisionError := judge.revision(judge.base)
	if revisionError != nil {
		return false, revisionError
	}
	if base.files[record.Path] {
		apple, appleError := base.apple(record.Path)
		if appleError != nil {
			return false, appleError
		}
		if apple {
			baseStopped := platformStopped(record.Base)
			if baseBuild != nil {
				observed := baseBuild()
				record.BaseNativeCompile = &observed
				baseStopped = platformStopped(observed)
			}
			if !baseStopped {
				record.Class = "moved-into-darwin"
				record.PlatformReason = "a reachable apple/ import was judged at base"
				return true, nil
			}
		}
	}
	record.Class = "darwin"
	record.VoidReason = "darwin: unjudged here; judged by the darwin witnesses"
	return true, nil
}

// A program leaving the platform stop is judged normally. Its recorded base
// observation stays intact; a typed base stop with the first key is not a crash.
//
// Mutates: record the program's entry in the run's report, whose class this judgment corrects.
func (judge *platformJudge) leaving(record *entry) error {
	if !platformStopped(record.Base) {
		return nil
	}
	base, revisionError := judge.revision(judge.base)
	if revisionError != nil {
		return revisionError
	}
	apple, appleError := base.apple(record.Path)
	if appleError != nil {
		return appleError
	}
	if apple {
		switch compileClass(record.Head) {
		case "accepted":
			record.Class = "newly-accepted"
		case "refused":
			record.Class = "refused-by-both"
		}
	}
	return nil
}
