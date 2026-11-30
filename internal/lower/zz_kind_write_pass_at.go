package lower

import (
	"os"
	"strings"
)

// Measurement only, never merged (Performance, #db79g62): ADAMIC_KIND_WRITE_PASS_AT names one write site,
// as file:line:col, whose kind-union write judgment is skipped, so a census shows the stop behind that one write.
var kindWritePassAt = os.Getenv("ADAMIC_KIND_WRITE_PASS_AT")

func kindWritePassedAt(where string) bool {
	return kindWritePassAt != "" && strings.HasSuffix(where, kindWritePassAt)
}
