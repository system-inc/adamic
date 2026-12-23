package audit_reads

import "strings"

// A MachineRead is a path outside the tree that a unit's run reached and the audit counts as the kernel's or the
// system's, with each way it was reached. A report holds one for each it counts in those places, so the paths and the
// counts are of the same reads.
type MachineRead struct {
	Unit  string
	Place Place
	Path  string
	Ways  []string
}

// machineReadOf is the read of name by unit's run, and whether place is the kernel's or the system's.
func machineReadOf(unit string, place Place, name string, access Access) (MachineRead, bool) {
	if place != PlaceKernel && place != PlaceSystem {
		return MachineRead{}, false
	}
	read := MachineRead{Unit: unit, Place: place, Path: name}
	for _, each := range []struct {
		way    string
		reader Reader
	}{
		{wayContent, access.Content},
		{wayListing, access.Listing},
		{"directory", access.Directory},
		{wayLookup, access.Lookup},
		{"write", access.Write},
	} {
		if each.reader.Pid != 0 {
			read.Ways = append(read.Ways, each.way)
		}
	}
	return read, true
}

// FoldedPath is a /proc path with each process, thread and descriptor number as <n>, since those name one run of one
// process and never a thing of the machine, and any other path as it is.
func FoldedPath(name string) string {
	if !strings.HasPrefix(name, "/proc/") {
		return name
	}
	segments := strings.Split(name, "/")
	for index, segment := range segments {
		if segment != "" && strings.Trim(segment, "0123456789") == "" {
			segments[index] = "<n>"
		}
	}
	return strings.Join(segments, "/")
}
