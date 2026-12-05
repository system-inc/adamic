package lower

import (
	"slices"
	"sync"
)

type enumTagSwingRecord struct {
	mutex sync.Mutex
	sites map[string][]string
}

func (record *enumTagSwingRecord) record(directory, where string) {
	record.mutex.Lock()
	defer record.mutex.Unlock()
	if record.sites == nil {
		record.sites = map[string][]string{}
	}
	if !slices.Contains(record.sites[directory], where) {
		record.sites[directory] = append(record.sites[directory], where)
	}
}
