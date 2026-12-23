package app

import (
	"runtime/debug"
	gosync "sync"
)

type readerMemLimitLease struct {
	id    uint64
	limit int64
}

var readerMemLimitState struct {
	mu     gosync.Mutex
	nextID uint64
	base   int64
	leases []readerMemLimitLease
}

func acquireReaderMemLimit(limit int64) func() {
	st := &readerMemLimitState
	st.mu.Lock()
	if len(st.leases) == 0 {
		st.base = debug.SetMemoryLimit(-1)
	}
	st.nextID++
	id := st.nextID
	st.leases = append(st.leases, readerMemLimitLease{id: id, limit: limit})
	applyReaderMemLimitLocked()
	st.mu.Unlock()

	var once gosync.Once
	return func() {
		once.Do(func() {
			st.mu.Lock()
			for i, l := range st.leases {
				if l.id == id {
					st.leases = append(st.leases[:i], st.leases[i+1:]...)
					break
				}
			}
			applyReaderMemLimitLocked()
			st.mu.Unlock()
		})
	}
}

func applyReaderMemLimitLocked() {
	st := &readerMemLimitState
	if len(st.leases) == 0 {
		debug.SetMemoryLimit(st.base)
		return
	}
	best := st.leases[0].limit
	for _, l := range st.leases[1:] {
		if l.limit < best {
			best = l.limit
		}
	}
	debug.SetMemoryLimit(best)
}
