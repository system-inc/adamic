package lower

import "os"

// Measurement only, never merged (Performance, #db79g62): the census reads the scout's pass list from the
// environment, a comma-separated list of field names whose kind-union write judgment is skipped.
func init() {
	kindWriteScoutPass = os.Getenv("ADAMIC_KIND_WRITE_SCOUT_PASS")
}
