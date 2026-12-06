package app

import (
	"sync"

	"gotero/internal/store"
)

const dupName = "重复条目"

type dupState struct {
	mu     sync.Mutex
	seq    uint64
	findFn func(int) ([][]int64, error)
}

var (
	dupStatesMu sync.Mutex
	dupStates   = map[*App]*dupState{}
)

func (a *App) dupState() *dupState {
	dupStatesMu.Lock()
	defer dupStatesMu.Unlock()
	ds := dupStates[a]
	if ds == nil {
		ds = &dupState{}
		dupStates[a] = ds
	}
	return ds
}

func (a *App) isDuplicates() bool {
	return a.cur.kind == "lib" && a.cur.id == store.CollDuplicates
}

func (a *App) setDupCount(n int) {
	a.mu.Lock()
	a.cDup = n
	a.mu.Unlock()
}

func (a *App) dupCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cDup
}

func (a *App) loadDupGroups() {
	groups, err := a.st.FindDuplicates(0)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	n := 0
	a.dupOf = map[int64][]int64{}
	for _, g := range groups {
		n += len(g)
		for _, id := range g {
			a.dupOf[id] = g
		}
	}
	ds := a.dupState()
	ds.mu.Lock()
	ds.seq++
	a.setDupCount(n)
	ds.mu.Unlock()
}

func (a *App) refreshDupCount() <-chan struct{} {
	st := a.st
	ds := a.dupState()
	ds.mu.Lock()
	ds.seq++
	seq := ds.seq
	find := ds.findFn
	ds.mu.Unlock()

	done := make(chan struct{})
	if find == nil {
		if st == nil {
			close(done)
			return done
		}
		find = st.FindDuplicates
	}
	go func() {
		defer close(done)
		groups, err := find(0)
		if err != nil {
			return
		}
		n := 0
		for _, g := range groups {
			n += len(g)
		}
		ds.mu.Lock()
		latest := seq == ds.seq
		if latest {
			a.setDupCount(n)
		}
		ds.mu.Unlock()
		if !latest {
			return
		}
		if win := a.win; win != nil {
			win.Update(func() {})
		}
	}()
	return done
}

func (a *App) dupGroupOf(id int64) []int64 {
	if !a.isDuplicates() {
		return nil
	}
	return a.dupOf[id]
}
