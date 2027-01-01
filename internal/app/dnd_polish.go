package app

import (
	"fmt"
	"slices"

	"gotero/internal/i18n"
)

func dndAddStatus(n int, collName string) string {
	if i18n.Current() == i18n.EnUS {
		if n == 1 {
			return fmt.Sprintf("Added 1 item to %q", collName)
		}
		return fmt.Sprintf("Added %d items to %q", n, collName)
	}
	return fmt.Sprintf("已将 %d 个条目添加到“%s”", n, collName)
}

func dndMoveStatus(n int, collName string) string {
	if i18n.Current() == i18n.EnUS {
		if n == 1 {
			return fmt.Sprintf("Moved 1 item to %q", collName)
		}
		return fmt.Sprintf("Moved %d items to %q", n, collName)
	}
	return fmt.Sprintf("已移动 %d 个条目到“%s”", n, collName)
}

func uniqueTopIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id != 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func (a *App) setDropStatus(msg string) {
	a.setStatus(msg)
	a.sig().status.Set(msg)
}

func (a *App) dropItemsOnCollection(ids []int64, targetColl int64, move bool) {
	top := uniqueTopIDs(a.topIDs(ids))
	if len(top) == 0 || targetColl == 0 {
		return
	}
	cur := a.sig().cur.Peek()
	if a.allInside(top, targetColl) && !(move && a.movesFrom(top, targetColl)) {
		return
	}
	if move && cur.kind == "coll" && cur.id != 0 {
		srcColl := cur.id
		if _, err := a.st.AddToCollection(targetColl, top); err != nil {
			a.setDropStatus(err.Error())
			return
		}
		if err := a.removeFromHomes(top, srcColl, targetColl); err != nil {
			a.setDropStatus(err.Error())
			a.refreshLibrary(a.sig().selID.Peek())
			return
		}
		keep := a.sig().selID.Peek()
		if slices.Contains(top, keep) {
			keep = a.neighborAfter(top)
		}
		a.setDropStatus(dndMoveStatus(len(top), a.collName(targetColl)))
		a.refreshLibrary(keep)
		return
	}
	n, err := a.st.AddToCollection(targetColl, top)
	if err != nil {
		a.setDropStatus(err.Error())
		a.refreshLibrary(a.sig().selID.Peek())
		return
	}
	a.setDropStatus(dndAddStatus(n, a.collName(targetColl)))
	a.refreshLibrary(a.sig().selID.Peek())
}
