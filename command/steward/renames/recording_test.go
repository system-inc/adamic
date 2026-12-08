package renames

import (
	"strings"
	"testing"

	"golang.org/x/tools/txtar"
)

// replayRecording is the cut of zero's history TestReplayOfWaveOne reads when no repository is named.
const replayRecording = "testdata/wave_one.txtar"

// The recording's archive names each file by the trees it stands in: base/ or candidate/ for a file in one tree, or
// one whose content differs between them, and both/ for a file the same in both. message is wave 1's commit message,
// and removed/<file> the lines the text pass took out of a kept file, one a line.
const (
	recordedBase      = "base/"
	recordedCandidate = "candidate/"
	recordedBoth      = "both/"
	recordedRemoved   = "removed/"
	recordedMessage   = "message"
)

// recording is a cut of zero's history: wave 1's commit message, the files of wave 1's base and candidate the cut
// keeps, each whole, and the lines the text pass removed from each kept file it changed, under the candidate's path.
type recording struct {
	message   string
	base      map[string]string
	candidate map[string]string
	removals  map[string][]string
}

// readRecording reads the recording from testdata.
func readRecording(test *testing.T) recording {
	test.Helper()
	archive, readError := txtar.ParseFile(replayRecording)
	if readError != nil {
		test.Fatal(readError)
	}
	recorded := recording{base: map[string]string{}, candidate: map[string]string{}, removals: map[string][]string{}}
	for _, file := range archive.Files {
		text := string(file.Data)
		switch {
		case file.Name == recordedMessage:
			recorded.message = text
		case strings.HasPrefix(file.Name, recordedRemoved):
			recorded.removals[strings.TrimPrefix(file.Name, recordedRemoved)] = strings.Split(
				strings.TrimSuffix(text, "\n"),
				"\n",
			)
		case strings.HasPrefix(file.Name, recordedBoth):
			recorded.base[strings.TrimPrefix(file.Name, recordedBoth)] = text
			recorded.candidate[strings.TrimPrefix(file.Name, recordedBoth)] = text
		case strings.HasPrefix(file.Name, recordedBase):
			recorded.base[strings.TrimPrefix(file.Name, recordedBase)] = text
		case strings.HasPrefix(file.Name, recordedCandidate):
			recorded.candidate[strings.TrimPrefix(file.Name, recordedCandidate)] = text
		default:
			test.Fatalf("%s holds %s, which no reader of the recording reads", replayRecording, file.Name)
		}
	}
	return recorded
}
