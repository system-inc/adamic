package fuzz

import "sync"

type shrinker struct {
	current Reducible
	keep    func(Reducible) bool
	workers int
	// seen holds every source tried, so the same candidate never runs twice.
	seen   map[string]bool
	budget int
}

// first tries candidates in order, workers at a time, and makes the first one kept current. It
// says which, or -1 when none was.
func (shrinker *shrinker) first(candidates []Reducible) int {
	for start := 0; start < len(candidates) && shrinker.budget > 0; start += shrinker.workers {
		var batch []int
		for index := start; index < min(start+shrinker.workers, len(candidates)) &&
			len(batch) < shrinker.budget; index++ {
			source := candidates[index].Source()
			if shrinker.seen[source] {
				continue
			}
			shrinker.seen[source] = true
			batch = append(batch, index)
		}
		shrinker.budget -= len(batch)
		kept := make([]bool, len(batch))
		var group sync.WaitGroup
		for slot, index := range batch {
			group.Add(1)
			go func() {
				defer group.Done()
				kept[slot] = shrinker.keep(candidates[index])
			}()
		}
		group.Wait()
		for slot, index := range batch {
			if kept[slot] {
				shrinker.current = candidates[index]
				return index
			}
		}
	}
	return -1
}

// items removes as many of a list's items as it can, by ddmin: the list split in n chunks, each
// chunk's removal tried, n doubled when none can go.
func (shrinker *shrinker) items(list int) {
	chunks := 2
	for list < shrinker.current.Lists() && shrinker.current.Items(list) > 0 && shrinker.budget > 0 {
		count := shrinker.current.Items(list)
		size := (count + chunks - 1) / chunks
		var candidates []Reducible
		for start := 0; start < count; start += size {
			candidates = append(candidates, shrinker.current.Without(list, start, min(start+size, count)))
		}
		switch {
		case shrinker.first(candidates) >= 0:
			chunks = max(chunks-1, 2)
		case size == 1:
			return
		default:
			chunks = min(chunks*2, count)
		}
	}
}

// each tries the candidates for every index counted, in order, workers at a time across indexes, and
// goes on after the one kept: what it replaced is gone, and the indexes after it are counted again.
func (shrinker *shrinker) each(count func() int, candidates func(int) []Reducible) {
	for index := 0; index < count() && shrinker.budget > 0; {
		var batch []Reducible
		var owners []int
		next := index
		for ; next < count() && len(batch) < shrinker.workers; next++ {
			for _, candidate := range candidates(next) {
				batch = append(batch, candidate)
				owners = append(owners, next)
			}
		}
		kept := shrinker.first(batch)
		if kept < 0 {
			index = next
			continue
		}
		index = owners[kept] + 1
	}
}
