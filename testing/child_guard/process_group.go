package child_guard

import (
	"os/exec"
	"sync"
)

// processGroup is a started command's process group, signalled only while its leader's pid is held. Kill(-pid)
// reaches whatever group has that id, and once the leader is reaped and no member of its group lives, the id is free
// for an unrelated process to take and lead a group of its own, so a kill after the reap can reach processes this
// package never started. A leader that has exited but isn't reaped yet still holds its pid and its group's id, so
// every kill here lands before the reap, and kill and reap share one lock so ctx ending as the leader exits can't
// slip a kill in after it.
type processGroup struct {
	leader int
	signal func(leader int)
	sync.Mutex
	reaped bool
}

// kill signals the group, unless its leader is already reaped.
func (group *processGroup) kill() {
	group.Lock()
	defer group.Unlock()
	if !group.reaped {
		group.signal(group.leader)
	}
}

// reap waits for the leader to exit, kills the processes it left behind in its group, then reaps it with cmd.Wait.
// The kill reaches exactly what the leader left in its group, and nothing when it left nothing, because the unreaped
// leader keeps the group's id from being reused.
//
// Where the leader's exit can't be seen without reaping it (awaitExit reports false), cmd.Wait reaps it and the
// group is marked reaped after. That gives up two things: the processes the leader left behind aren't killed, so one
// that holds an output pipe keeps the reads open until ctx ends; and a kill from ctx that starts between the reap
// inside cmd.Wait and the mark can still reach a group that reused the id.
func (group *processGroup) reap(command *exec.Cmd) error {
	if !awaitExit(group.leader) {
		waitError := command.Wait()
		group.Lock()
		group.reaped = true
		group.Unlock()
		return waitError
	}
	group.Lock()
	group.signal(group.leader)
	group.reaped = true
	group.Unlock()
	return command.Wait()
}
