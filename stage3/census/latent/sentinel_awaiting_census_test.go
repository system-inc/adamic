//go:build census_overlay

package latent_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/system-inc/adamic/internal/load"
	"github.com/system-inc/adamic/internal/lower"
)

// sentinelCensusSource is internal/lower/sentinel_writes_test.go's sentinelPrelude + sentinelHolders + sentinelRead:
// a shared empty array seen as AuditSymbol[] at 4:32 and as AuditType[] at 5:28, which a whole-program lowering
// admits only once checkSentinelWrites finds no write reaching it.
const sentinelCensusSource = `interface AuditSymbol { symbol: string }
interface AuditType { type: number }
const shared: never[] = [] as never[];
const symbols: AuditSymbol[] = shared;
const types: AuditType[] = shared;
` + "console.log(`${symbols === shared}:${types === shared}:${symbols.length}:${types.length}`);\n"

const sentinelAwaitingReason = "awaiting the whole-program sentinel write check"

// Each obligated site counts as a NotYet under its own reason, never cleared and never refused, in the first-error
// census and in the full one the meter runs, with the scoped tail off (Adamic's ruling of Nov 30, #k8ed1f2). The
// unit holding a site still lowers, and its pass ledger names checkSentinelWrites not run. Each mode runs in a child
// of its own, since the census reads its mode from the environment and a parallel test can't set it.
func TestLatentSentinelSitesAwaitWholeProgramCheck(t *testing.T) {
	t.Parallel()
	if mode := os.Getenv("LATENT_SENTINEL_AWAITING_CHILD"); mode == "" {
		for _, full := range []string{"0", "1"} {
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLatentSentinelSitesAwaitWholeProgramCheck$", "-test.timeout=59s", "-test.v")
			for _, value := range os.Environ() {
				if !strings.HasPrefix(value, "LATENT_TAIL=") && !strings.HasPrefix(value, "LATENT_FULL=") && !strings.HasPrefix(value, "LATENT_SPECULATIVE=") && !strings.HasPrefix(value, "LATENT_TAIL_TEST_STOP=") && !strings.HasPrefix(value, "LATENT_SENTINEL_AWAITING_CHILD=") {
					child.Env = append(child.Env, value)
				}
			}
			child.Env = append(child.Env, "LATENT_FULL="+full, "LATENT_SPECULATIVE=0", "LATENT_SENTINEL_AWAITING_CHILD="+full)
			output, err := child.CombinedOutput()
			cancel()
			if err != nil {
				t.Fatalf("LATENT_FULL=%s child exit: %v\n%s", full, err, output)
			}
			t.Logf("LATENT_FULL=%s child:\n%s", full, output)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "main.ts")
	if err := os.WriteFile(path, []byte(sentinelCensusSource), 0600); err != nil {
		t.Fatal(err)
	}
	program, err := load.LatentLoad([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if diagnostics := program.LatentDiagnostics(); len(diagnostics) != 0 {
		t.Fatal(diagnostics)
	}
	var records []lower.LatentFile
	lower.Latent(context.Background(), program, func(record lower.LatentFile) { records = append(records, record) })
	if len(records) != 1 {
		t.Fatalf("records: %+v", records)
	}
	record := records[0]
	sites := []string{"/main.ts:4:32", "/main.ts:5:28"}
	// The meter counts a site by (kind, where, reason, text) from every finding outside the scoped tail
	// (stage3/meter/report.py's lowering_summary), so an awaiting row there is the site counted as not yet.
	counted := map[string]bool{}
	for _, finding := range record.Findings {
		t.Logf("finding: %+v", finding)
		if finding.Kind == "Refused" {
			t.Errorf("a refusal where nothing was judged: %+v", finding)
		}
		if finding.Reason != sentinelAwaitingReason {
			for _, site := range sites {
				if strings.HasSuffix(finding.Where, site) {
					t.Errorf("the obligated site %s holds another finding: %+v", site, finding)
				}
			}
			continue
		}
		if finding.Kind != "NotYet" || finding.Text != sentinelAwaitingReason || finding.Phase != "awaiting_whole_program" || finding.Pass != "checkSentinelWrites" {
			t.Errorf("awaiting finding: %+v", finding)
			continue
		}
		counted[finding.Where[strings.LastIndex(finding.Where, "/"):]] = true
	}
	for _, site := range sites {
		if !counted[site] {
			t.Errorf("%s isn't counted as awaiting the whole-program sentinel write check", site)
		}
	}
	if len(counted) != len(sites) {
		t.Errorf("awaiting sites %v, want exactly %v", counted, sites)
	}
	holders := 0
	for _, unit := range record.Units {
		if !strings.HasSuffix(unit.Where, "/main.ts:4:1") && !strings.HasSuffix(unit.Where, "/main.ts:5:1") {
			continue
		}
		holders++
		if unit.Status != "attempted" || len(unit.PassLedger) == 0 {
			t.Errorf("a holder's unit wasn't attempted with a pass ledger: %+v", unit)
		}
		for _, step := range unit.PassLedger {
			if step.Name == "checkSentinelWrites" && step.Status != "not_run_scoped" || step.Status == "not_reached_lowering_stop" {
				t.Errorf("a holder's unit %s: %+v, want its body lowered and checkSentinelWrites not run", unit.Where, step)
			}
		}
	}
	if holders != 2 {
		t.Errorf("%d holder units, want 2: %+v", holders, record.Units)
	}
}
