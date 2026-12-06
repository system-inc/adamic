package json

import (
	"sync"
	"testing"

	"github.com/system-inc/adamic/internal/build_cache"
)

// Fixed hash buckets have headroom. Keys are repository-relative case paths,
// including generated indices/modes, never enumeration positions.
const testPortMatchesGoCohereShards = 2048

// ADAMIC_TEST_SHARD=i/n selects ordinals modulo n locally; unset runs every
// generated top-level leaf. Isolated gate leaves use go test -timeout 90s.
// Products and enumeration are shared once per process, before any comparisons.
// Setup (portMatchesPrepareProducts) writes oracle, the Go oracle's binary, and clangTools once; a leaf reads them
// only after portMatchesPrepare.
var jsonTopState struct {
	corpus     sync.Once
	cases      []textCase
	shards     []nativeChunk
	oracle     string
	clangTools []string
	products   sync.Map
}

type jsonTopBuild struct {
	once sync.Once
	dir  string
}

func jsonTopCorpus(test *testing.T) ([]textCase, []nativeChunk) {
	test.Helper()
	jsonTopState.corpus.Do(func() {
		if tracked, _ := pinnedCorpusProduct(test); len(tracked) == 0 {
			test.Fatal("repository JSON corpus is empty")
		}
		jsonTopState.cases = corpusCases(test)
		jsonTopState.shards = jsonHashShards(jsonTopState.cases, testPortMatchesGoCohereShards)
	})
	if len(jsonTopState.cases) == 0 {
		test.Fatal("live JSON corpus is empty or preparation failed")
	}
	return jsonTopState.cases, jsonTopState.shards
}
func jsonTopProduct(test *testing.T, key string, in build_cache.Inputs, build func(string) error) string {
	test.Helper()
	portMatchesPrepare(test)
	stored, ready := jsonTopState.products.Load(key)
	product, isBuild := stored.(*jsonTopBuild)
	if !ready || !isBuild || product.dir == "" {
		test.Fatal("shared setup did not prepare product: " + key)
	}
	return product.dir
}

// jsonTopOracle is the Go oracle's binary, as shared setup prepared it.
func jsonTopOracle(test *testing.T) string {
	test.Helper()
	portMatchesPrepare(test)
	if jsonTopState.oracle == "" {
		test.Fatal("shared setup did not prepare the Go oracle")
	}
	return jsonTopState.oracle
}
