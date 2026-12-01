package winproc

// The process tree as a snapshot gives it: each process's parent ID. Plain
// Go, so its rules are tested on every OS; EndDescendants (Windows) acts on
// them.

// children is each process's children, from parents (child → parent); a
// process its own parent (the idle process) is no one's child.
func children(parents map[uint32]uint32) map[uint32][]uint32 {
	out := map[uint32][]uint32{}
	for pid, parent := range parents {
		if pid != parent {
			out[parent] = append(out[parent], pid)
		}
	}
	return out
}

// lineage is pid and its ancestors, as far as parents knows them (a loop,
// from IDs reused, ends it).
func lineage(parents map[uint32]uint32, pid uint32) map[uint32]bool {
	out := map[uint32]bool{}
	for !out[pid] {
		out[pid] = true
		parent, ok := parents[pid]
		if !ok || parent == pid {
			break
		}
		pid = parent
	}
	return out
}
