package lower

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestParseIntMapUsesIndexRadix(t *testing.T) {
	t.Parallel()
	lowersAndAgreesWithNodeAs(t, "console.log(['10','10','10'].map(Number.parseInt).join(','));", ".ts")
}

// Absolute paths isolate parallel rows while both Node runs use the same path.
// Each successful row removes its files before the next execution.
func fsAgreementSource(t *testing.T, source string) string {
	t.Helper()
	for _, name := range []string{"x", "missing"} {
		source = strings.ReplaceAll(source, "'"+name+"'", strconv.Quote(filepath.Join(t.TempDir(), name)))
	}
	return source
}

func TestFSOpenStringFlagsLower(t *testing.T) {
	t.Parallel()
	lowersAndAgreesWithNodeAs(t, fsAgreementSource(t, `import {writeFileSync,openSync,closeSync,readFileSync,unlinkSync} from 'node:fs';
 writeFileSync('x','opened bytes'); const fd=openSync('x','r'); closeSync(fd);
 console.log(readFileSync('x','utf8')); unlinkSync('x');`), ".ts")
}

func TestFSRemoveDefaultRetryDelayLowers(t *testing.T) {
	t.Parallel()
	lowersAndAgreesWithNodeAs(t, fsAgreementSource(t, `import {writeFileSync,existsSync,rmSync} from 'node:fs';
 writeFileSync('x','remove me'); console.log(existsSync('x')?'present':'absent');
 rmSync('x',{retryDelay:100}); console.log(existsSync('x')?'present':'absent');`), ".ts")
}

func TestFSExistsOperation(t *testing.T) {
	t.Parallel()
	lowersAndAgreesWithNodeAs(t, fsAgreementSource(t, `import {existsSync,writeFileSync,unlinkSync} from 'node:fs';
 console.log(existsSync('x')?'present':'absent'); writeFileSync('x','exists');
 console.log(existsSync('x')?'present':'absent'); unlinkSync('x');
 console.log(existsSync('x')?'present':'absent');`), ".ts")
}

func TestFSStatThrowsByDefault(t *testing.T) {
	t.Parallel()
	// Missing-file behavior distinguishes throwIfNoEntry's default: Node exits
	// before the final print; returning undefined instead continues and exits zero.
	lowersAndAgreesWithNodeExitAs(t, fsAgreementSource(t, `import {existsSync,statSync} from 'node:fs';
 console.log(existsSync('missing')?'present':'absent'); statSync('missing');
 console.log('stat returned instead of throwing');`), 70, ".ts")
}
