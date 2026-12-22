// Command products is a scaffold, never landed: `products <product cache> <out> <workers> <traces>` reads a whole traced
// run for the products each test package reached. A product is a directory of the cache named by a key, and is named by
// the traced product test that made it. For each test binary's run, children and all, it writes the products it reached
// and how, and every program it ran with what wrote that program. For each product it writes what its files are, and
// which programs hold the compiler's code. It keeps no judgement: who belongs to which group is read from these lines.
package main

import (
	"bytes"
	"debug/buildinfo"
	"debug/elf"
	"debug/gosym"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/system-inc/adamic/go/command/steward/audit_reads"
)

// keyed is a product's key as a directory's name.
var keyed = regexp.MustCompile(`^[0-9a-f]{64}$`)

// numbers are what differs from one run to the next in a scratch path.
var numbers = regexp.MustCompile(`[0-9]{3,}`)

// compilerParts are the packages of the compiler a Go program is asked for.
var compilerParts = map[string]string{
	"lower":  "github.com/system-inc/adamic/go/compiler/lower",
	"native": "github.com/system-inc/adamic/go/compiler/native",
	"adamic": "github.com/system-inc/adamic/go/command/adamic",
}

// linkedParts are the compiler's parts a Go program links, by its function table, and by its build record for the
// package it is the program of, whose functions the table names main's. A program with no such table links none that can
// be told, and says so.
func linkedParts(name string) ([]string, error) {
	program, openError := elf.Open(name)
	if openError != nil {
		return nil, openError
	}
	defer program.Close()
	section, text := program.Section(".gopclntab"), program.Section(".text")
	if section == nil || text == nil {
		return []string{"no function table"}, nil
	}
	data, dataError := section.Data()
	if dataError != nil {
		return nil, dataError
	}
	table, tableError := gosym.NewTable(nil, gosym.NewLineTable(data, text.Addr))
	if tableError != nil {
		return nil, tableError
	}
	links := map[string]bool{}
	for _, function := range table.Funcs {
		for part, path := range compilerParts {
			if strings.HasPrefix(function.Name, path+".") {
				links[part] = true
			}
		}
	}
	if record, recordError := buildinfo.ReadFile(name); recordError == nil {
		for part, path := range compilerParts {
			if record.Path == path || record.Path == path+".test" {
				links[part] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(links)), nil
}

// A reached is how one run reached one product.
type reached struct {
	Ways     []string `json:"ways"`
	Files    int      `json:"files"`
	Programs []string `json:"programs"`
	Ran      []string `json:"ran,omitempty"`
}

// A ran is a program a run executed: how often its path was new once its numbers are folded, and what wrote it.
type ran struct {
	Paths  int      `json:"paths"`
	Writer []string `json:"writer,omitempty"`
}

// A runLine is one test binary's run.
type runLine struct {
	Trace    string              `json:"trace"`
	Unit     string              `json:"unit"`
	Binary   string              `json:"binary"`
	Losses   int                 `json:"losses"`
	Doubts   int                 `json:"doubts"`
	Products map[string]*reached `json:"products"`
	Made     []string            `json:"made,omitempty"`
	Ran      map[string]*ran     `json:"ran"`
}

// productOf is the key of the product name lies in, and its path there.
func productOf(cache, name string) (string, string, bool) {
	rest, inside := strings.CutPrefix(name, cache+"/")
	if !inside {
		return "", "", false
	}
	parts := strings.Split(rest, "/")
	for index, part := range parts {
		if keyed.MatchString(part) {
			return part, strings.Join(parts[index+1:], "/"), true
		}
		if index > 1 {
			break
		}
	}
	return "", "", false
}

func insertSorted(list []string, each string) []string {
	if at, found := slices.BinarySearch(list, each); !found {
		return slices.Insert(list, at, each)
	}
	return list
}

func readTrace(file string) audit_reads.Trace {
	command := exec.Command("zstd", "-dc", file)
	command.Stderr = os.Stderr
	text, pipeError := command.StdoutPipe()
	must(pipeError)
	must(command.Start())
	trace, traceError := audit_reads.ReadTrace(text)
	must(traceError)
	must(command.Wait())
	if lost, openError := os.Open(strings.TrimSuffix(file, ".trace.zst") + ".lost"); openError == nil {
		losses, lostError := audit_reads.ReadLost(lost)
		must(lostError)
		must(lost.Close())
		trace.Losses = append(trace.Losses, losses...)
	}
	return trace
}

func must(failure error) {
	if failure != nil {
		panic(failure)
	}
}

func linesOf(cache, file string) []runLine {
	trace := readTrace(file)
	var lines []runLine
	for _, run := range trace.Runs {
		line := runLine{
			Trace: filepath.Base(file), Unit: run.Directory, Binary: filepath.Base(run.Program), Losses: len(trace.Losses),
			Doubts: len(trace.Doubts) + len(trace.Unplaced) + len(trace.Unread), Products: map[string]*reached{}, Ran: map[string]*ran{},
		}
		for name, access := range run.Accesses {
			key, inside, isProduct := productOf(cache, name)
			if !isProduct {
				continue
			}
			if access.Write.Pid != 0 && inside == "" {
				line.Made = insertSorted(line.Made, key)
			}
			held := line.Products[key]
			if held == nil {
				held = &reached{}
				line.Products[key] = held
			}
			held.Files++
			for _, each := range []struct {
				way    string
				reader audit_reads.Reader
			}{
				{"content", access.Content}, {"listing", access.Listing}, {"directory", access.Directory},
				{"lookup", access.Lookup}, {"write", access.Write},
			} {
				if each.reader.Pid != 0 {
					held.Ways = insertSorted(held.Ways, each.way)
					held.Programs = insertSorted(held.Programs, each.way+" "+each.reader.Program)
				}
			}
		}
		for program := range run.Executed {
			folded := numbers.ReplaceAllString(program, "N")
			if key, inside, isProduct := productOf(cache, program); isProduct {
				folded = "product " + key + "/" + inside
				if line.Products[key] == nil {
					line.Products[key] = &reached{}
				}
				line.Products[key].Ran = insertSorted(line.Products[key].Ran, inside)
			}
			held := line.Ran[folded]
			if held == nil {
				held = &ran{}
				line.Ran[folded] = held
			}
			held.Paths++
			if writer := run.Accesses[program].Write; writer.Pid != 0 {
				held.Writer = insertSorted(held.Writer, writer.Program)
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// A product is what one product's directory holds.
type product struct {
	Key    string         `json:"key"`
	Names  []string       `json:"names,omitempty"`
	Files  int            `json:"files"`
	Bytes  int64          `json:"bytes"`
	Kinds  map[string]int `json:"kinds"`
	Some   []string       `json:"some"`
	Links  []string       `json:"links,omitempty"`
	Broken string         `json:"broken,omitempty"`
}

// kindOf is what a file is, by its first bytes and its name, and for a program the compiler's parts it links.
func kindOf(name string) (string, []string, error) {
	file, openError := os.Open(name)
	if openError != nil {
		return "", nil, openError
	}
	defer file.Close()
	head := make([]byte, 8)
	count, headError := io.ReadFull(file, head)
	if headError != nil && headError != io.ErrUnexpectedEOF && headError != io.EOF {
		return "", nil, headError
	}
	head = head[:count]
	switch {
	case bytes.HasPrefix(head, []byte("!<arch>")):
		return "archive", nil, nil
	case bytes.HasPrefix(head, []byte("\x00asm")):
		return "wasm", nil, nil
	case !bytes.HasPrefix(head, []byte("\x7fELF")):
		return "file " + filepath.Ext(name), nil, nil
	}
	information, statError := file.Stat()
	if statError != nil {
		return "", nil, statError
	}
	kind := "native object"
	if information.Mode()&0o111 != 0 {
		kind = "native program"
	}
	if _, recordError := buildinfo.ReadFile(name); recordError != nil {
		return kind, nil, nil
	}
	links, linksError := linkedParts(name)
	return "Go program", links, linksError
}

func productAt(directory string) product {
	said := product{Key: filepath.Base(directory), Kinds: map[string]int{}}
	walkError := filepath.WalkDir(directory, func(name string, entry fs.DirEntry, pathError error) error {
		if pathError != nil {
			return pathError
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		information, infoError := entry.Info()
		if infoError != nil {
			return infoError
		}
		kind, links, kindError := kindOf(name)
		if kindError != nil {
			return kindError
		}
		said.Files++
		said.Bytes += information.Size()
		said.Kinds[kind]++
		for _, link := range links {
			said.Links = insertSorted(said.Links, link)
		}
		if len(said.Some) < 6 {
			said.Some = append(said.Some, strings.TrimPrefix(name, directory+"/"))
		}
		return nil
	})
	if walkError != nil {
		said.Broken = walkError.Error()
	}
	return said
}

func main() {
	cache, workersText := strings.TrimSuffix(os.Args[1], "/"), os.Args[3]
	workers, workersError := strconv.Atoi(workersText)
	must(workersError)
	out, createError := os.Create(os.Args[2])
	must(createError)
	encoder := json.NewEncoder(out)
	traces := os.Args[4:]
	queue := make(chan string)
	var mutex sync.Mutex
	var group sync.WaitGroup
	names := map[string][]string{}
	done, runs := 0, 0
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for file := range queue {
				lines := linesOf(cache, file)
				mutex.Lock()
				for _, line := range lines {
					must(encoder.Encode(map[string]any{"run": line}))
					for _, key := range line.Made {
						names[key] = insertSorted(names[key], line.Trace)
					}
					runs++
				}
				done++
				if done%50 == 0 {
					fmt.Println("read", done, "of", len(traces))
				}
				mutex.Unlock()
			}
		}()
	}
	for _, file := range traces {
		queue <- file
	}
	close(queue)
	group.Wait()
	found := 0
	for _, place := range []string{cache, filepath.Join(cache, "local")} {
		entries, listError := os.ReadDir(place)
		if os.IsNotExist(listError) {
			continue
		}
		must(listError)
		for _, entry := range entries {
			if !entry.IsDir() || !keyed.MatchString(entry.Name()) {
				continue
			}
			said := productAt(filepath.Join(place, entry.Name()))
			said.Names = names[said.Key]
			must(encoder.Encode(map[string]any{"product": said}))
			found++
		}
	}
	must(out.Close())
	fmt.Println("read", done, "traces,", runs, "runs,", found, "products,", len(names), "of them seen being made")
}
