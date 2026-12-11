package lower

import (
	"fmt"
	"github.com/system-inc/adamic/go/compiler/ir"
)

// Discover concrete identities, then construct allocation flags without copying IR.
type programMembership struct {
	types                     ir.SortedMap[int, bool]
	cells, functions, classes map[int]bool
	identities                []string
	refusal                   error
}

func programAllocationIdentities(program *ir.Program) []string {
	result := []string{}
	for index, local := range program.Locals {
		result = append(
			result,
			fmt.Sprint("local", index, local.Name, local.Type, local.Function, local.Captured, local.EnvironmentCell),
		)
	}
	for index, function := range program.Functions {
		result = append(result, fmt.Sprint(
			"function",
			index,
			function.Name,
			function.Parameters,
			function.Environment,
			function.FrameEnvironment,
		))
	}
	for index, class := range program.Classes {
		result = append(result, fmt.Sprint("class", index, class.Name, class.Constructor, class.Definition))
	}
	return result
}
