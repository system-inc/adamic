// Command count_receipts says which runs of a recorded job would get a receipt, and which rule refuses each that
// wouldn't, one JSON line a run. It decides nothing: it writes to no store and no test is skipped by it.
//
//	zstd -dc <trace> | go run ./go/command/steward/receipts/cmd/count_receipts -root <tree> -commit <commit> \
//	    -cache <build cache> -gocache <folder> -untracked <file> -lost <file> -machine <folder,...> \
//	    -temporary <folder,...>
//
// The tree at -root is the one the job ran on, still laid: git is asked what it held at -commit, and the products in
// -cache are keyed on it, to read back what each declares. -untracked holds the paths of the tree git didn't hold, one
// a line. The trace is read as plain text on standard input, and it is the whole job's, its products' builds too, since
// what one run wrote spoils another's. -lost is the file its tracer wrote beside it of what it lost, empty for nothing.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/receipts"
	"github.com/system-inc/adamic/go/compiler/build_cache"
)

// A line is what is said of one run: its folder and its program, how long its questions are, as they are and packed,
// the receipt's two names, and what refuses it.
type line struct {
	Folder    string             `json:"folder"`
	Program   string             `json:"program"`
	Asked     int                `json:"asked"`
	Bytes     int                `json:"bytes"`
	Packed    int                `json:"packed"`
	Questions string             `json:"questions"`
	Answers   string             `json:"answers"`
	Refusals  []receipts.Refusal `json:"refusals"`
}

// A heard is the trace read by both readers.
type heard struct {
	recording receipts.Recording
	trace     audit_reads.Trace
}

func main() {
	root := flag.String("root", "", "the tree the job ran on")
	commit := flag.String("commit", "HEAD", "the commit it was at")
	cache := flag.String("cache", "", "the build cache the job used")
	untracked := flag.String("untracked", "", "a file of the paths git didn't hold, one a line")
	machine := flag.String("machine", "", "the folders the key and the machine's match answer for, by commas")
	temporary := flag.String("temporary", "/tmp", "the temporary folders, by commas")
	goCache := flag.String("gocache", "", "go's build cache")
	lost := flag.String("lost", "", "the file of what the tracer lost, empty for nothing")
	flag.Parse()
	job := &receipts.Job{
		Root:      *root,
		Machine:   strings.Split(*machine, ","),
		Temporary: strings.Split(*temporary, ","),
		Cache:     *cache,
		GoCache:   *goCache,
	}
	if countError := count(job, *commit, *untracked, *lost, os.Stdin); countError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "count_receipts:", countError)
		os.Exit(1)
	}
}

// count reads trace, the recording of all job ran, and prints a line for each test's run in it, judged beside all the
// rest.
//
// Mutates: job gains its tree's table, its products and all its recording wrote.
func count(job *receipts.Job, commit string, untracked string, lost string, trace io.Reader) error {
	var openError error
	if job.Table, openError = receipts.OpenTable(job.Root, commit, closure.RunCommand); openError != nil {
		return openError
	}
	if job.Products, openError = receipts.ReadProducts(job.Cache, keyOn(job.Root)); openError != nil {
		return openError
	}
	paths, readError := os.ReadFile(untracked)
	if readError != nil {
		return readError
	}
	job.Untracked = slices.DeleteFunc(strings.Split(string(paths), "\n"), func(name string) bool { return name == "" })
	// Ignored: it only says how far this is.
	fmt.Fprintf(os.Stderr, "%d products read back, %d untracked paths\n", len(job.Products), len(job.Untracked))
	said, hearError := hear(job, trace, lost)
	if hearError != nil {
		return hearError
	}
	job.Wrote = said.recording.Wrote
	encoder := json.NewEncoder(os.Stdout)
	notWhole, isBroken := receipts.NotWhole(said.trace, job.Root)
	for _, run := range said.recording.Runs {
		questions, refusals := job.Judge(run)
		if isBroken {
			refusals = append(refusals, notWhole)
		}
		receipt := receipts.ReceiptOf(questions, job.Table)
		if matches, matchError := receipt.Matches(job.Table); matchError != nil || !matches {
			return fmt.Errorf("the receipt of %s doesn't match its own tree (%w)", run, matchError)
		}
		packed, packError := packedSize(receipt.Questions)
		if packError != nil {
			return packError
		}
		folder, relativeError := filepath.Rel(job.Root, run.Folder)
		if relativeError != nil {
			return relativeError
		}
		if encodeError := encoder.Encode(line{
			Folder:    folder,
			Program:   filepath.Base(run.Program),
			Asked:     len(questions),
			Bytes:     len(receipt.Questions),
			Packed:    packed,
			Questions: receipts.NameOf(receipt.Questions),
			Answers:   receipt.Answers,
			Refusals:  refusals,
		}); encodeError != nil {
			return encodeError
		}
	}
	return nil
}

// keyOn answers the key a cache's record of a product's inputs gives on the tree at root.
func keyOn(root string) func(record []byte) (string, error) {
	return func(record []byte) (string, error) {
		var inputs build_cache.Inputs
		if decodeError := json.Unmarshal(record, &inputs); decodeError != nil {
			return "", decodeError
		}
		return build_cache.Key(root, inputs)
	}
}

// hear reads trace, job's, by both readers at once: for what its runs saw, and by audit_reads for whether it's whole,
// with what the file at lost says the tracer lost.
func hear(job *receipts.Job, trace io.Reader, lost string) (heard, error) {
	var said heard
	lostFile, openError := os.Open(lost)
	if openError != nil {
		return said, fmt.Errorf("what the tracer lost: %w", openError)
	}
	losses, lostError := audit_reads.ReadLost(lostFile)
	if anyError := errors.Join(lostError, lostFile.Close()); anyError != nil {
		return said, anyError
	}
	audited, copied := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		var auditError error
		said.trace, auditError = audit_reads.ReadTrace(audited)
		ended <- errors.Join(auditError, audited.CloseWithError(auditError))
	}()
	var readError error
	said.recording, readError = receipts.ReadRecording(io.TeeReader(trace, copied), job.LinkAt)
	closeError := copied.CloseWithError(readError)
	if anyError := errors.Join(readError, closeError, <-ended); anyError != nil {
		return said, anyError
	}
	// The audit's own list of reads isn't used, and is let go: a long trace holds millions.
	said.trace.Runs = nil
	said.trace.Losses = slices.Concat(said.trace.Losses, losses)
	return said, nil
}

func packedSize(text string) (int, error) {
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	_, writeError := writer.Write([]byte(text))
	closeError := writer.Close()
	return packed.Len(), errors.Join(writeError, closeError)
}
