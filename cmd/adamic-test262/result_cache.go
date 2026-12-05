package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Cache observations, never verdicts: decide still compares both executions on every hit.
type resultCache struct {
	directory   string
	bypass      bool // Set per runner before observations; workers share this policy.
	locks       sync.Map
	nodeContext string
}

func (cache *resultCache) observe(key string, execute func() (execution, bool)) execution {
	if cache == nil || cache.bypass {
		value, _ := execute()
		return value
	}
	return cache.reuse(key, execute)
}

// Tests exercise disk reuse independently of the integration gate's environment bypass.
func (cache *resultCache) reuse(key string, execute func() (execution, bool)) execution {
	value, _ := cache.locks.LoadOrStore(key, &sync.Mutex{})
	lock, isMutex := value.(*sync.Mutex)
	if !isMutex {
		// Invariant: locks holds only what the LoadOrStore above stores, a *sync.Mutex for every key.
		panic(fmt.Sprintf("cache lock for %s is a %T", key, value))
	}
	lock.Lock()
	defer lock.Unlock()
	path := filepath.Join(cache.directory, key+".json")
	if contents, readError := os.ReadFile(path); readError == nil {
		var envelope cacheEnvelope
		var recorded recordedExecution
		if json.Unmarshal(contents, &envelope) == nil &&
			envelope.Key == key &&
			envelope.Digest == cacheKey(string(envelope.Value)) &&
			json.Unmarshal(envelope.Value, &recorded) == nil {
			return recorded.execution()
		}
	}
	result, reusable := execute()
	// Deadlines and failed starts are host observations, not reproducible program answers.
	if !reusable || result.TimedOut || (result.Exit == -1 && result.Signal == "") {
		return result
	}
	encoded, encodeError := json.Marshal(recordExecution(result))
	if encodeError != nil {
		return result
	}
	contents, encodeError := json.Marshal(cacheEnvelope{key, cacheKey(string(encoded)), encoded})
	if encodeError != nil || os.MkdirAll(cache.directory, 0o700) != nil {
		return result
	}
	temporary, temporaryFileError := os.CreateTemp(cache.directory, ".result-")
	if temporaryFileError != nil {
		return result
	}
	// Ignored: after the rename the temporary name is gone, so this fails by design; otherwise a failed remove leaves
	// only a stray dot file that no lookup reads.
	defer os.Remove(temporary.Name())
	_, writeError := temporary.Write(contents)
	closeError := temporary.Close()
	if writeError == nil && closeError == nil {
		// Ignored: the cache is best effort, so a failed rename costs only a miss on the next run, which observes
		// again.
		os.Rename(temporary.Name(), path)
	}
	return result
}
