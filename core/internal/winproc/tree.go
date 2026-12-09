package winproc

func children(parents map[uint32]uint32) map[uint32][]uint32 {
	out := map[uint32][]uint32{}
	for pid, parent := range parents {
		if pid != parent {
			out[parent] = append(out[parent], pid)
		}
	}
	return out
}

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
