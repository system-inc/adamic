package worker

import "testing"

// One observation mutant is run separately against every L3 pin: removing the
// common NotYet cannot be hidden by a later lowering stop or another pin.
var environmentShapeMutants = []workerMutation{
	{
		"environment-shape-observed",
		"go/compiler/lower/worker_environment_rules.go",
		`return rules.lowering.notYet(node, "worker environment "+form+workerEnvironmentLift)`,
		`return nil`,
		"TestWorkerEnvironmentShapeStops/keys",
		"environment boundary keys",
	},
	{
		"environment-class-holder",
		"go/compiler/lower/worker_environment_rules.go",
		`if subjectType != nil && !allowed && rules.holds(subjectType, map[*checker.Type]bool{}, 0, false) {`,
		`if false && subjectType != nil && !allowed && rules.holds(subjectType, map[*checker.Type]bool{}, 0, false) {`,
		"TestWorkerEnvironmentShapeStops/class_field",
		"environment boundary class_field",
	},
	{
		"environment-parameter-write",
		"go/compiler/lower/worker_environment_rules.go",
		`if ast.IsAssignmentTarget(node) && rules.parameterField(node) {`,
		`if false && ast.IsAssignmentTarget(node) && rules.parameterField(node) {`,
		"TestWorkerEnvironmentShapeStops/parameter_write",
		"environment boundary parameter_write",
	},
	{
		"environment-local-destructure",
		"go/compiler/lower/worker_environment_rules.go",
		`if node.Name().Kind != ast.KindIdentifier {`,
		`if node.Name().Kind != ast.KindIdentifier { return rules.refused(node,"a const destructuring");`,
		"TestWorkerEnvironmentFieldReadRoads/const_destructure",
		"environment field read build:",
	},
	{
		"environment-parameter-destructure",
		"go/compiler/lower/worker_environment_rules.go",
		"case ast.KindParameter:\n\t\tsubjectType =",
		"case ast.KindParameter:\n if node.Name().Kind == ast.KindObjectBindingPattern {return rules.refused(node,\"a parameter destructuring\")};\n\t\tsubjectType =",
		"TestWorkerEnvironmentFieldReadRoads/parameter_destructure",
		"environment field read build:",
	},
	{
		"environment-optional-read",
		"go/compiler/lower/worker_environment_rules.go",
		`if rules.declared(parent) {`,
		`if rules.declared(parent) { if parent.Flags&ast.NodeFlagsOptionalChain!=0 {return rules.observation(node,"optional read")};`,
		"TestWorkerEnvironmentFieldReadRoads/optional_read",
		"environment field read build:",
	},
	{
		"environment-container-methods",
		"go/compiler/lower/worker_environment_rules.go",
		`if !rules.lowering.nodeLibraryContainer(subjectType) {`,
		`if true {`,
		"TestWorkerEnvironmentFieldReadRoads/async_field_read",
		"environment field read build:",
	},
	{
		"environment-temporary-slots",
		"go/compiler/lower/worker_environment_rules.go",
		`if rules.exact(source) && (name == "array element" || name == "object field") {`,
		`if false && rules.exact(source) && (name == "array element" || name == "object field") {`,
		"TestWorkerEnvironmentShapeStops/array_temp",
		"environment boundary array_temp",
	},
	{
		"environment-parenthesized-argument",
		"go/compiler/lower/worker_environment_rules.go",
		"return rules.refused(node, \"a write to a destructured parameter field\")\n\t}\n\tif node.Kind == ast.KindParenthesizedExpression ||\n\t\t!rules.lowering.isExpression(node)",
		"return rules.refused(node, \"a write to a destructured parameter field\")\n\t}\n\tif !rules.lowering.isExpression(node)",
		"TestWorkerEnvironmentFieldReadRoads/exact_argument",
		"environment field read build:",
	},
	{
		"environment-discovery-missing",
		"go/internal/worker/worker.go",
		`return fields, environmentType, workerEnvironmentFieldsError`,
		`return fields, nil, workerEnvironmentFieldsError`,
		"TestWorkerEnvironmentShapeStops/class_field",
		"environment boundary class_field",
	},
	{
		"environment-intersection-observation",
		"go/compiler/lower/worker_environment_rules.go",
		`if subjectType != nil && subjectType.Flags()&checker.TypeFlagsIntersection != 0 {`,
		`if false && subjectType != nil && subjectType.Flags()&checker.TypeFlagsIntersection != 0 {`,
		"TestWorkerEnvironmentShapeStops/e01",
		"environment boundary e01",
	},
	{
		"environment-empty-gate",
		"go/internal/worker/worker.go",
		`if environmentType != nil {`,
		`if len(environment) != 0 {`,
		"TestWorkerEnvironmentEmptyShapeStops",
		"empty environment observation",
	},
}

func TestProduct_WorkerEnvironmentShapeMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[0], false)
}
func TestProduct_WorkerEnvironmentHolderMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[1], false)
}
func TestProduct_WorkerEnvironmentWriteMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[2], false)
}
func TestWorkerEnvironmentShapeMutantsAreCaught(test *testing.T) {
	test.Parallel()
	for _, environmentShapeMutant := range environmentShapeMutants {
		test.Run(
			environmentShapeMutant.name,
			func(test *testing.T) { test.Parallel(); runWorkerMutant(test, environmentShapeMutant) },
		)
	}
	test.Run("object_temp", func(test *testing.T) {
		test.Parallel()
		environmentShapeMutant := environmentShapeMutants[7]
		environmentShapeMutant.check = "TestWorkerEnvironmentShapeStops/object_temp"
		environmentShapeMutant.witness = "environment boundary object_temp"
		runWorkerMutant(test, environmentShapeMutant)
	})

	for _, name := range []string{
		"let",
		"array",
		"module_binding",
		"return",
		"optional_parameter",
		"this_parameter",
		"promise_return",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			environmentShapeMutant := environmentShapeMutants[1]
			environmentShapeMutant.check = "TestWorkerEnvironmentShapeStops/" + name
			environmentShapeMutant.witness = "environment boundary " + name
			runWorkerMutant(test, environmentShapeMutant)
		})
	}

	for _, name := range []string{
		"in",
		"values",
		"entries",
		"for_in",
		"spread",
		"json",
		"has_own",
		"reflect",
		"object",
		"unknown",
		"record",
		"structural",
		"union",
		"alias_keys",
		"rest_destructure",
		"generic_argument",
		"generic_new",
		"generic_rest",
		"array_unknown",
	} {
		test.Run(name, func(test *testing.T) {
			test.Parallel()
			environmentShapeMutant := environmentShapeMutants[0]
			environmentShapeMutant.check = "TestWorkerEnvironmentShapeStops/" + name
			environmentShapeMutant.witness = "environment boundary " + name
			runWorkerMutant(test, environmentShapeMutant)
		})
	}
}

func TestProduct_WorkerEnvironmentLocalDestructureMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[3], false)
}
func TestProduct_WorkerEnvironmentParameterDestructureMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[4], false)
}
func TestProduct_WorkerEnvironmentOptionalReadMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[5], false)
}

func TestProduct_WorkerEnvironmentAsyncContainerMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[6], false)
}

func TestProduct_WorkerEnvironmentTemporarySlotsMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[7], false)
}

func TestProduct_WorkerEnvironmentParenthesizedMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[8], false)
}

func TestProduct_WorkerEnvironmentDiscoveryMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[9], false)
}

func TestProduct_WorkerEnvironmentIntersectionMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[10], false)
}

func TestProduct_WorkerEnvironmentEmptyMutant(test *testing.T) {
	test.Parallel()
	buildWorkerMutant(test, environmentShapeMutants[11], false)
}
