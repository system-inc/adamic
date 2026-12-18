package module_graph

import "strings"

// RefusedFlags is why the go flags given, `GOFLAGS` and a command's own, build with something the module graph's files
// don't hold, "" when none does (#xywf356, plan 3.9 and 3.10):
//   - -modfile, which builds with a go.mod the graph doesn't hold;
//   - -mod=mod, under which go may change the requirements it builds with;
//   - -mod=vendor, which builds from vendored copies.
//
// A caller that gets a reason keys the module files whole instead.
func RefusedFlags(flags []string) string {
	for index, flag := range flags {
		mode := ""
		switch {
		case flag == "-modfile" || strings.HasPrefix(flag, "-modfile=") ||
			flag == "--modfile" || strings.HasPrefix(flag, "--modfile="):
			return "-modfile builds with a go.mod the module graph doesn't hold"
		case strings.HasPrefix(flag, "-mod="), strings.HasPrefix(flag, "--mod="):
			_, mode, _ = strings.Cut(flag, "=")
		case (flag == "-mod" || flag == "--mod") && index+1 < len(flags):
			mode = flags[index+1]
		}
		switch mode {
		case "mod":
			return "-mod=mod lets go change the requirements it builds with"
		case "vendor":
			return "-mod=vendor builds from vendored copies"
		}
	}
	return ""
}
