package main

import (
	"strings"
	"sync"
	"time"
)

// Each worker owns its results slot; aggregation stays in stable corpus order.
func classifyPrograms(tree, base, head string, programs []entry, workers int, limit time.Duration) {
	jobs := make(chan int)
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				classifyProgram(tree, base, head, &programs[index], func() time.Duration { return limit })
			}
		}()
	}
	for index := range programs {
		jobs <- index
	}
	close(jobs)
	group.Wait()
}

// classifyProgram lowers record's program with the base compiler and head's, each under the limit asked for as it
// starts, and classes it by the two.
//
// Mutates: record, its compiles and its class.
func classifyProgram(tree, base, head string, record *entry, limit func() time.Duration) {
	record.Base = execute(tree, limit(), base, "admission-lower", record.Path)
	if base == head {
		record.Head = record.Base
	} else {
		record.Head = execute(tree, limit(), head, "admission-lower", record.Path)
	}
	record.Base.Stdout, record.Head.Stdout = "", ""
	record.Class = classify(record.Base, record.Head)
	record.CrashFixed = crashFixed(record.Base, record.Head) && strings.HasPrefix(record.Class, "newly-")
}
