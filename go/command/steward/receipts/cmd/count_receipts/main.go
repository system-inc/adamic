// Command count_receipts says which runs of a recorded job would get a receipt, and which rule refuses each that
// wouldn't, one JSON line a run. It decides nothing: it writes to no store and no test is skipped by it.
//
//	go run ./go/command/steward/receipts/cmd/count_receipts -root <tree> -commit <commit> -cache <build cache> \
//	    -gocache <folder> -untracked <file> -machine <folder,...> -temporary <folder,...> <trace.zst>...
//
// The tree at -root is the one the job ran on, still laid: git is asked what it held at -commit, and the products in
// -cache are keyed on it, to read back what each declares. -untracked holds the paths of the tree git didn't hold, one
// a line. Every trace of the job is given, the ones that built its products too, since what one run wrote spoils
// another's.
package main

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/receipts"
)

// A line is what is said of one run: its trace and its folder, how long its questions are, as they are and packed, the
// receipt's two names, and what refuses it.
type line struct {
	Trace     string             `json:"trace"`
	Folder    string             `json:"folder"`
	Program   string             `json:"program"`
	Asked     int                `json:"asked"`
	Bytes     int                `json:"bytes"`
	Packed    int                `json:"packed"`
	Questions string             `json:"questions"`
	Answers   string             `json:"answers"`
	Refusals  []receipts.Refusal `json:"refusals"`
}

// A heard is one trace read by both readers.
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
	every := flag.String("every", "", "a file for each path refused, one a line")
	workers := flag.Int("workers", runtime.NumCPU(), "how many traces are read at once")
	flag.Parse()
	job := &receipts.Job{
		Root:      *root,
		Machine:   strings.Split(*machine, ","),
		Temporary: strings.Split(*temporary, ","),
		Cache:     *cache,
		GoCache:   *goCache,
		Wrote:     map[string]string{},
	}
	if *every != "" {
		file, createError := os.Create(*every)
		if createError != nil {
			fmt.Fprintln(os.Stderr, "count_receipts:", createError)
			os.Exit(1)
		}
		listed := bufio.NewWriter(file)
		defer file.Close()
		defer listed.Flush()
		job.Every = func(run *receipts.Run, rule receipts.Rule, name string, by string, seen string) {
			folder, _ := filepath.Rel(job.Root, run.Folder)
			fmt.Fprintf(listed, "%s\t%s\t%s\t%s\t%s\n", folder, rule, by, seen, strings.ReplaceAll(name, "\t", " "))
		}
	}
	if countError := count(job, *commit, *untracked, *workers, flag.Args()); countError != nil {
		// Ignored: exit 1 already reports the failure, and stderr is the only place left to say why.
		fmt.Fprintln(os.Stderr, "count_receipts:", countError)
		os.Exit(1)
	}
}

// count reads traces, the recordings of job's every test, and prints a line for each run in them, judged beside all the
// rest.
//
// Mutates: job gains its tree's table, its products and all its recordings wrote.
func count(job *receipts.Job, commit string, untracked string, workers int, traces []string) error {
	var openError error
	if job.Table, openError = receipts.OpenTable(job.Root, commit, closure.RunCommand); openError != nil {
		return openError
	}
	if job.Products, openError = receipts.ReadProducts(job.Cache, job.Root); openError != nil {
		return openError
	}
	paths, readError := os.ReadFile(untracked)
	if readError != nil {
		return readError
	}
	job.Untracked = strings.Fields(string(paths))
	// Ignored: it only says how far this is.
	fmt.Fprintf(os.Stderr, "%d products read back, %d untracked paths, %d traces\n", len(job.Products),
		len(job.Untracked), len(traces))
	read := make([]heard, len(traces))
	failures := make([]error, len(traces))
	var group sync.WaitGroup
	slots := make(chan struct{}, workers)
	for index, trace := range traces {
		group.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; group.Done() }()
			read[index], failures[index] = hear(trace)
		}()
	}
	group.Wait()
	if anyError := errors.Join(failures...); anyError != nil {
		return anyError
	}
	for _, each := range read {
		for name, program := range each.recording.Wrote {
			job.Wrote[name] = cmp.Or(job.Wrote[name], program)
		}
	}
	encoder := json.NewEncoder(os.Stdout)
	for index, each := range read {
		notWhole, isBroken := receipts.NotWhole(each.trace, job.Root)
		for _, run := range each.recording.Runs {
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
				Trace:     filepath.Base(traces[index]),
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
	}
	return nil
}

// hear reads the trace at name twice: once for what its runs saw, and once by audit_reads, for whether it's whole.
func hear(name string) (heard, error) {
	var said heard
	for _, isSecond := range []bool{false, true} {
		unpack := exec.Command("zstd", "-dc", name)
		text, pipeError := unpack.StdoutPipe()
		if pipeError != nil {
			return said, pipeError
		}
		if startError := unpack.Start(); startError != nil {
			return said, startError
		}
		var readError error
		if isSecond {
			said.trace, readError = audit_reads.ReadTrace(text)
			// The audit's own list of reads isn't used, and is let go: a long trace holds millions.
			said.trace.Runs = nil
		} else {
			said.recording, readError = receipts.ReadRecording(text)
		}
		if anyError := errors.Join(readError, unpack.Wait()); anyError != nil {
			return said, fmt.Errorf("%s: %w", name, anyError)
		}
	}
	lost, openError := os.Open(strings.TrimSuffix(name, ".trace.zst") + ".lost")
	if errors.Is(openError, fs.ErrNotExist) {
		return said, nil
	}
	if openError != nil {
		return said, openError
	}
	losses, lostError := audit_reads.ReadLost(lost)
	said.trace.Losses = slices.Concat(said.trace.Losses, losses)
	return said, errors.Join(lostError, lost.Close())
}

func packedSize(text string) (int, error) {
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	_, writeError := writer.Write([]byte(text))
	closeError := writer.Close()
	return packed.Len(), errors.Join(writeError, closeError)
}
