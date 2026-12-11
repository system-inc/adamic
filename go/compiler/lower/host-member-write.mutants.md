# Mutants for a host member written on a program object literal (#fj0vqtf, wave 1)

Each is one edit to go/compiler/lower/host_member_write.go, run, then put back, with
`ADAMIC_GATE_UNCACHED=1 go test ./go/tests/oracle -count=1 -run '^TestHostMemberWriteAgreesOrStops$' -v`.

## (a) The reach rule dropped

In checkHostMemberWrites, old:

```go
		if hostMemberReachError := lowering.hostMemberReach(
			write.stop,
			reaches,
			graph.projectionIndex(),
		); hostMemberReachError != nil {
```

New:

```go
		if hostMemberReachError := lowering.hostMemberReach(write.stop, reaches, graph.projectionIndex()); false && hostMemberReachError != nil {
```

Red: s3_class_instance, s4_exported_parameter and s5_arrow_parameter, .a and .ts, each `lowered, want ...`: a
class's instance and a receiver whose reach is unknown are then stores with no rule left to stop them. s6 and
s6b stay green: a literal with an accessor stops before the writes are judged, at main's refusal
(hostMemberPending), so the accessor arm is defense no row reaches.

## (b) The holder rule judging the write site's type alone

In hostMemberLiterals, old:

```go
		holders := lowering.entriesRecordHandles(node)
```

New:

```go
		holders := []*checker.Type{lowering.checker.GetTypeAtLocation(write.target.AsPropertyAccessExpression().Expression)}
```

Red: s1_narrow_wide (Language's h1) and s2_narrow_wide_object, .a and .ts, each `lowered, want ...`: the write
through Wide fits Wide's read, and only the Narrow the literal is held as says it doesn't.
