package app

import (
	"gotero/internal/store"
)

const dupName = "重复条目"

func (a *App) isDuplicates() bool {
	return a.sig().cur.Peek().kind == "lib" && a.sig().cur.Peek().id == store.CollDuplicates
}

func (a *App) setDupCount(n int) {
	a.mu.Lock()
	a.lib.dupN = n
	a.mu.Unlock()
	a.syncDupCount()
}

func (a *App) syncDupCount() {
	sg := a.sig()
	c := sg.counts.Peek()
	if n := a.dupCount(); c.dup != n {
		c.dup = n
		sg.counts.Set(c)
	}
}

func (a *App) dupCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lib.dupN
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
	a.mu.Lock()
	a.dupSeq++
	a.lib.dupN = n
	a.mu.Unlock()
	a.syncDupCount()
}

func (a *App) refreshDupCount() <-chan struct{} {
	st := a.st
	a.mu.Lock()
	a.dupSeq++
	seq := a.dupSeq
	find := a.dupFindFn
	a.mu.Unlock()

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
		a.mu.Lock()
		latest := seq == a.dupSeq
		if latest {
			a.lib.dupN = n
		}
		a.mu.Unlock()
		if !latest {
			return
		}
		a.onUI(a.syncDupCount)
	}()
	return done
}

func (a *App) dupGroupOf(id int64) []int64 {
	if !a.isDuplicates() {
		return nil
	}
	return a.dupOf[id]
}
