// Command live_count makes step 0's count over one trace of a whole job by Loom's own tracer, handed as the runner's
// tar on standard input, and holds each package's run to go's own test log of a sibling run. Never landed.
package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
	"github.com/system-inc/adamic/go/command/steward/closure"
	"github.com/system-inc/adamic/go/command/steward/receipts"
)

func must(problem error) {
	if problem != nil {
		fmt.Fprintln(os.Stderr, "live_count:", problem)
		os.Exit(1)
	}
}

// placed copies lines to every writer, with a fork line put in for each process systemd started: its first line comes
// while no fork is under way, since the tracer writes a fork unfinished before its child's first line.
func placed(lines io.Reader, out io.Writer) (roots int, count int, problem error) {
	known, begun := map[string]bool{"1": true}, map[string]bool{}
	reader := bufio.NewReaderSize(lines, 1<<20)
	writer := bufio.NewWriterSize(out, 1<<20)
	fmt.Fprintln(writer, `1 execve("/sbin/init", 0x0, 0x0) = 0`)
	for {
		line, readError := reader.ReadString('\n')
		if line != "" {
			count++
			pid, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
			rest = strings.TrimLeft(rest, " ")
			if !known[pid] && len(begun) == 0 {
				known[pid] = true
				roots++
				if roots <= 40 {
					fmt.Printf("NO FORK line %d: %.200s\n", count, line)
				}
				fmt.Fprintf(writer, "1 clone(child_stack=NULL, flags=SIGCHLD) = %s\n", pid)
			}
			name, _, _ := strings.Cut(rest, "(")
			resumed := strings.HasPrefix(rest, "<... ")
			if resumed {
				name, _, _ = strings.Cut(strings.TrimPrefix(rest, "<... "), " ")
			}
			switch {
			case slices.Contains([]string{"clone", "clone3", "fork", "vfork"}, name):
				if strings.HasSuffix(rest, "<unfinished ...>") {
					begun[pid] = true
					break
				}
				delete(begun, pid)
				if at := strings.LastIndex(rest, " = "); at >= 0 {
					if child, parseError := strconv.Atoi(strings.TrimSpace(rest[at+3:])); parseError == nil && child > 0 {
						known[strconv.Itoa(child)] = true
					}
				}
			case strings.HasPrefix(rest, "+++ "):
				delete(known, pid)
				delete(begun, pid)
			}
			writer.WriteString(line)
		}
		if errors.Is(readError, io.EOF) {
			fmt.Fprintln(writer, "1 +++ exited with 0 +++")
			return roots, count, writer.Flush()
		}
		if readError != nil {
			return roots, count, readError
		}
	}
}

func main() {
	root := flag.String("root", "/run/loom-job", "the tree as the job saw it")
	repository := flag.String("repository", "", "a checkout whose git holds the commit and its submodules")
	commit := flag.String("commit", "", "the commit the job was at")
	cache := flag.String("cache", "", "the job's build cache")
	goCache := flag.String("gocache", "", "go's build cache")
	machine := flag.String("machine", "", "the folders the machine's match answers for, by commas")
	temporary := flag.String("temporary", "", "the job's temporary folders, by commas")
	products := flag.String("products", "", "the products by key, as JSON")
	untracked := flag.String("untracked", "", "a file of the paths git didn't hold, one a line")
	logs := flag.String("logs", "", "what go's test logs heard, gzipped: package, kind and path a line")
	out := flag.String("out", "", "the folder the answers go in")
	flag.Parse()

	job := &receipts.Job{Root: *root, Machine: strings.Split(*machine, ","), Temporary: strings.Split(*temporary, ","),
		Cache: *cache, GoCache: *goCache, Wrote: map[string]string{}, Products: receipts.Products{}}
	var problem error
	job.Table, problem = receipts.OpenTable(*repository, *commit, closure.RunCommand)
	must(problem)
	content, problem := os.ReadFile(*products)
	must(problem)
	must(json.Unmarshal(content, &job.Products))
	content, problem = os.ReadFile(*untracked)
	must(problem)
	job.Untracked = strings.Split(strings.TrimSpace(string(content)), "\n")

	var recording receipts.Recording
	var trace audit_reads.Trace
	files := tar.NewReader(bufio.NewReaderSize(os.Stdin, 1<<20))
	for {
		header, nextError := files.Next()
		if errors.Is(nextError, io.EOF) {
			break
		}
		must(nextError)
		switch filepath.Ext(header.Name) {
		case ".lost":
			losses, lostError := audit_reads.ReadLost(files)
			must(lostError)
			trace.Losses = append(trace.Losses, losses...)
			fmt.Println("LOST", len(losses))
		case ".flow":
			flow, flowError := io.ReadAll(files)
			must(flowError)
			fmt.Printf("FLOW %.400s\n", flow)
		case ".lines":
			first, firstIn := io.Pipe()
			second, secondIn := io.Pipe()
			var group sync.WaitGroup
			var readError, auditError error
			var audited audit_reads.Trace
			group.Add(2)
			go func() {
				defer group.Done()
				recording, readError = receipts.ReadRecording(bufio.NewReaderSize(first, 1<<20), job.LinkAt)
				first.CloseWithError(readError)
			}()
			go func() {
				defer group.Done()
				audited, auditError = audit_reads.ReadTrace(bufio.NewReaderSize(second, 1<<20))
				audited.Runs = nil
				second.CloseWithError(auditError)
			}()
			roots, count, placeError := placed(files, io.MultiWriter(firstIn, secondIn))
			firstIn.CloseWithError(placeError)
			secondIn.CloseWithError(placeError)
			group.Wait()
			must(errors.Join(placeError, readError, auditError))
			audited.Losses = append(audited.Losses, trace.Losses...)
			trace = audited
			fmt.Println("LINES", count, "processes with no fork", roots, "runs", len(recording.Runs))
		}
	}
	for name, program := range recording.Wrote {
		job.Wrote[name] = program
	}
	notWhole, isBroken := receipts.NotWhole(trace, *root)
	fmt.Printf("WHOLE %t %v; losses %d doubts %d unread %d unplaced %d\n", !isBroken, notWhole, len(trace.Losses),
		len(trace.Doubts), len(trace.Unread), len(trace.Unplaced))
	if isBroken {
		// A trace that isn't whole answers nothing, so nothing is counted over it.
		reasons := slices.Concat(trace.Losses, trace.Doubts)
		for _, reason := range reasons[:min(20, len(reasons))] {
			fmt.Printf("NOT WHOLE %.300s\n", reason)
		}
		for _, line := range trace.Unread[:min(20, len(trace.Unread))] {
			fmt.Printf("NOT READ line %d %.300s\n", line.Number, line.Text)
		}
		for _, read := range trace.Unplaced[:min(20, len(trace.Unplaced))] {
			fmt.Printf("NOT PLACED thread %d %s\n", read.Pid, read.Path)
		}
		os.Exit(3)
	}

	// A package's product tests ran before, to build what the tests use. Its tests are its last run.
	last := map[string]*receipts.Run{}
	for _, run := range recording.Runs {
		last[run.Folder] = run
	}
	heard := map[string]map[string]string{}
	logFile, problem := os.Open(*logs)
	must(problem)
	unpacked, problem := gzip.NewReader(logFile)
	must(problem)
	scanner := bufio.NewScanner(unpacked)
	scanner.Buffer(make([]byte, 1<<20), 1<<26)
	for scanner.Scan() {
		if fields := strings.SplitN(scanner.Text(), "\t", 3); len(fields) == 3 {
			if heard[fields[0]] == nil {
				heard[fields[0]] = map[string]string{}
			}
			heard[fields[0]][fields[2]] = fields[1]
		}
	}
	must(scanner.Err())

	runs, problem := os.Create(filepath.Join(*out, "runs.jsonl"))
	must(problem)
	every, problem := os.Create(filepath.Join(*out, "every.tsv"))
	must(problem)
	missed, problem := os.Create(filepath.Join(*out, "missed.tsv"))
	must(problem)
	listed := bufio.NewWriter(every)
	folder := ""
	job.Every = func(rule receipts.Rule, name string, by string, seen string) {
		wrote := ""
		if job.Wrote[name] != "" {
			wrote = "written by " + job.Wrote[name]
		}
		fmt.Fprintf(listed, "%s\t%s\t%s\t%s\t%s\t%s\n", folder, rule, by, seen, wrote, strings.ReplaceAll(name, "\t", " "))
	}
	encoder := json.NewEncoder(runs)
	names := []string{}
	for name := range heard {
		names = append(names, name)
	}
	slices.Sort(names)
	clean := 0
	for _, name := range names {
		run := last[path.Join(*root, name)]
		if run == nil {
			fmt.Println("NO RUN", name)
			continue
		}
		folder = name
		questions, refusals := job.Judge(run)
		receipt := receipts.ReceiptOf(questions, job.Table)
		matches, matchError := receipt.Matches(job.Table)
		must(matchError)
		if len(refusals) == 0 {
			clean++
		}
		must(encoder.Encode(map[string]any{"folder": name, "program": filepath.Base(run.Program), "asked": len(questions),
			"bytes": len(receipt.Questions), "matches": matches, "refusals": refusals}))
		compared, gone, temporaryNames := 0, 0, 0
		for file, kind := range heard[name] {
			if slices.ContainsFunc(job.Temporary, func(place string) bool { return strings.HasPrefix(file, place+"/") }) {
				temporaryNames++
				continue
			}
			compared++
			if !run.Heard(file) {
				gone++
				fmt.Fprintf(missed, "%s\t%s\t%s\n", name, kind, file)
			}
		}
		rules := []string{}
		for _, refusal := range refusals {
			rules = append(rules, fmt.Sprintf("%s %d", refusal.Rule, refusal.Paths))
		}
		fmt.Printf("PACKAGE %s asked %d; log %d compared, %d missing in the trace, %d temporary; %s\n", name,
			len(questions), compared, gone, temporaryNames, strings.Join(rules, ", "))
	}
	fmt.Println("COUNTED", len(names), "packages,", clean, "with no refusal")
	must(errors.Join(listed.Flush(), every.Close(), runs.Close(), missed.Close()))
}
