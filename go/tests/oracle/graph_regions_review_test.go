package oracle

import "testing"

var graphReviewFixtures = []string{
	"go/tests/oracle/testdata/review/agree/cwd.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_fill.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_mapset.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_reverse.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_setadd.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_sort.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_clobber_link_loop.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_escaped_before.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_map_entries_pattern.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_spread_outside.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_throw_keeps_old.a",
	"go/tests/oracle/testdata/review/agree/fxspptb_devirt_fresh_method_keeps_argument.a",
}

func init() {
	for _, path := range graphReviewFixtures {
		fixtures = append(fixtures, struct {
			path            string
			lowers, checked bool
		}{path, true, false})
	}
}

func TestGraphReviewWorkingDirectory(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/cwd.a")
}

func TestGraphReviewFxspptbAee89B2AliasFill(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_fill.a")
}

func TestGraphReviewFxspptbAee89B2AliasMapset(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_mapset.a")
}

func TestGraphReviewFxspptbAee89B2AliasReverse(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_reverse.a")
}

func TestGraphReviewFxspptbAee89B2AliasSetadd(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_setadd.a")
}

func TestGraphReviewFxspptbAee89B2AliasSort(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_alias_sort.a")
}

func TestGraphReviewFxspptbAee89B2ClobberLinkLoop(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_clobber_link_loop.a")
}

func TestGraphReviewFxspptbAee89B2EscapedBefore(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_escaped_before.a")
}

func TestGraphReviewFxspptbAee89B2MapEntriesPattern(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_map_entries_pattern.a")
}

func TestGraphReviewFxspptbAee89B2SpreadOutside(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_spread_outside.a")
}

func TestGraphReviewFxspptbAee89B2ThrowKeepsOld(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_aee89b2_throw_keeps_old.a")
}

func TestGraphReviewFxspptbDevirtFreshMethodKeepsArgument(test *testing.T) {
	test.Parallel()
	graphOracleWitness(test, "go/tests/oracle/testdata/review/agree/fxspptb_devirt_fresh_method_keeps_argument.a")
}
