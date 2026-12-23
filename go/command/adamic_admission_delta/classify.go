package main

import (
	"strings"
	"sync"
	"time"
)

// Each worker owns its results slot; aggregation stays in stable corpus order. It returns what lowers one program
// again, limits asked for each compile's limit as it starts.
func classifyPrograms(
	tree, base, head string,
	programs []entry,
	workers int,
	limit time.Duration,
) func(record *entry, limits func() time.Duration) {
	lower := func(record *entry, limits func() time.Duration) {
		limit := limits()
		record.Base = execute(tree, limit, base, "admission-lower", record.Path)
		if base == head {
			record.Head = record.Base
		} else {
			limit = limits()
			record.Head = execute(tree, limit, head, "admission-lower", record.Path)
		}
		record.Base.Stdout, record.Head.Stdout = "", ""
		record.Class = classify(record.Base, record.Head)
		record.CrashFixed = crashFixed(record.Base, record.Head) && strings.HasPrefix(record.Class, "newly-")
	}
	jobs := make(chan int)
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := range jobs {
				lower(&programs[index], func() time.Duration { return limit })
			}
		}()
	}
	for index := range programs {
		jobs <- index
	}
	close(jobs)
	group.Wait()
	return lower
}
