package app

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/bibmerge"
	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/translate"
)

const (
	bibMergeReview = "review"
	bibMergeBusy   = "busy"
	bibMergeDone   = "done"
	bibMergeUndone = "undone"
)

type bibMergeJob struct {
	name     string
	baseDir  string
	lib      int
	target   int64
	collName string
	res      translate.ImportResult
}

type bibMergeOutcome struct {
	changes store.ItemChangeResult
	saved   savedImport
	added   int
	kept    int
}

type bibMergeSession struct {
	job     *bibMergeJob
	plan    bibmerge.Plan
	picks   [][]*ui.Signal[bool]
	phase   *ui.Signal[string]
	failure *ui.Signal[string]
	outcome bibMergeOutcome
}

func isBibFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".bib", ".bibtex":
		return true
	}
	return false
}

func (a *App) planBibMerge(ctx context.Context, job *bibMergeJob) (bibmerge.Plan, error) {
	incoming, err := toConnectorItems(job.res.Items)
	if err != nil {
		return bibmerge.Plan{}, err
	}
	items, err := a.st.Items(ctx, job.lib)
	if err != nil {
		return bibmerge.Plan{}, err
	}
	library := make([]connector.ItemData, len(items))
	for i, item := range items {
		library[i] = item.Data
	}
	keys, err := a.st.CitationKeys()
	if err != nil {
		return bibmerge.Plan{}, err
	}
	return bibmerge.Build(library, incoming, keys[int64(job.lib)])
}

func (a *App) bibMergeNeeded(ctx context.Context, path string, job *bibMergeJob) (bool, error) {
	if !isBibFile(path) {
		return false, nil
	}
	plan, err := a.planBibMerge(ctx, job)
	return plan.Matched() > 0, err
}

func (a *App) queueBibMerges(jobs []*bibMergeJob) {
	if len(jobs) == 0 {
		return
	}
	a.onUI(func() {
		a.imp.merges = append(a.imp.merges, jobs...)
		a.openNextBibMerge()
	})
}

func (a *App) openNextBibMerge() {
	if a.imp.merge != nil || a.imp.mergePlanning || len(a.imp.merges) == 0 {
		return
	}
	job := a.imp.merges[0]
	a.imp.merges = a.imp.merges[1:]
	a.imp.mergePlanning = true
	a.bg(func() {
		plan, err := a.planBibMerge(context.Background(), job)
		a.onUI(func() {
			a.imp.mergePlanning = false
			if err != nil {
				a.setStatus(tr("导入出错：") + err.Error())
				a.openNextBibMerge()
				return
			}
			a.showBibMerge(newBibMergeSession(job, plan))
		})
	})
}

func newBibMergeSession(job *bibMergeJob, plan bibmerge.Plan) *bibMergeSession {
	m := &bibMergeSession{job: job, plan: plan, phase: ui.NewSignal(bibMergeReview), failure: ui.NewSignal("")}
	for _, update := range plan.Updates {
		picks := make([]*ui.Signal[bool], len(update.Changes))
		for i, change := range update.Changes {
			picks[i] = ui.NewSignal(change.FillsEmpty())
		}
		m.picks = append(m.picks, picks)
	}
	return m
}

func (m *bibMergeSession) pickAll(on bool) {
	for _, picks := range m.picks {
		for _, pick := range picks {
			pick.Set(on)
		}
	}
}

func (m *bibMergeSession) hasWork() bool {
	found := m.plan.NewTop > 0
	for _, picks := range m.picks {
		for _, pick := range picks {
			if pick.Get() {
				found = true
			}
		}
	}
	return found
}

func (m *bibMergeSession) wasApplied(u, c int) bool {
	for _, item := range m.outcome.changes.Applied {
		if item.Key != m.plan.Updates[u].Key {
			continue
		}
		for _, f := range item.Fields {
			if f.Field == m.plan.Updates[u].Changes[c].Field {
				return true
			}
		}
	}
	return false
}

func (m *bibMergeSession) newItems() translate.ImportResult {
	res := translate.ImportResult{Translator: m.job.res.Translator}
	keys := map[string]bool{}
	for _, i := range m.plan.New {
		item := m.job.res.Items[i]
		res.Items = append(res.Items, item)
		if key, _ := item["key"].(string); key != "" {
			keys[key] = true
		}
	}
	for _, att := range m.job.res.Attachments {
		if keys[att.ParentKey] {
			res.Attachments = append(res.Attachments, att)
		}
	}
	return res
}

func (a *App) applyBibMerge(m *bibMergeSession) {
	if m.phase.Peek() != bibMergeReview {
		return
	}
	patch := m.plan.Patch(func(u, c int) bool { return m.picks[u][c].Peek() })
	fresh := m.newItems()
	m.failure.Set("")
	m.phase.Set(bibMergeBusy)
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		out, err := a.writeBibMerge(ctx, m.job, patch, fresh)
		out.added = m.plan.NewTop
		a.logAttachmentProblems(out.saved.attach)
		a.onUI(func() {
			a.refreshLibrary(a.sig().selID.Peek())
			if err != nil {
				m.failure.Set(tr("合并失败，文库未更改：") + err.Error())
				m.phase.Set(bibMergeReview)
				return
			}
			m.outcome = out
			m.phase.Set(bibMergeDone)
			a.setStatus(trf("合并完成：%s", bibMergeResultText(out)) + attachSummary(out.saved.attach))
		})
	})
}

func (a *App) writeBibMerge(ctx context.Context, job *bibMergeJob, patch []store.ItemChange, fresh translate.ImportResult) (bibMergeOutcome, error) {
	var out bibMergeOutcome
	changes, err := a.st.ApplyItemChanges(ctx, job.lib, patch)
	if err != nil {
		return out, err
	}
	out.changes = changes
	if len(fresh.Items) == 0 {
		return out, nil
	}
	out.saved, err = a.saveImport(ctx, job.lib, job.target, fresh, job.collName, job.baseDir, false)
	if err == nil {
		return out, nil
	}
	if _, undoErr := a.revertBibMerge(ctx, job.lib, out); undoErr != nil {
		a.logf("import: roll back merge: %v", undoErr)
	}
	return out, err
}

func (a *App) revertBibMerge(ctx context.Context, lib int, out bibMergeOutcome) (int, error) {
	back, err := a.st.ApplyItemChanges(ctx, lib, out.changes.Reversed())
	if err != nil {
		return 0, err
	}
	var ids []int64
	for _, key := range out.saved.keys {
		if id, err := a.st.ItemIDByKey(lib, key); err == nil && id != 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		if err := a.st.TrashItems(ids); err != nil {
			return back.Skipped, err
		}
	}
	if out.saved.collection != 0 {
		return back.Skipped, a.st.DeleteCollection(out.saved.collection, false)
	}
	return back.Skipped, nil
}

func (a *App) undoBibMerge(m *bibMergeSession) {
	if m.phase.Peek() != bibMergeDone {
		return
	}
	m.failure.Set("")
	m.phase.Set(bibMergeBusy)
	a.bg(func() {
		kept, err := a.revertBibMerge(context.Background(), m.job.lib, m.outcome)
		a.onUI(func() {
			a.refreshLibrary(a.sig().selID.Peek())
			if err != nil {
				m.failure.Set(tr("撤销失败：") + err.Error())
				m.phase.Set(bibMergeDone)
				return
			}
			m.outcome.kept = kept
			m.phase.Set(bibMergeUndone)
			a.setStatus(tr("已撤销合并"))
		})
	})
}

func (a *App) closeBibMerge() {
	if w := a.imp.mergeWin; w != nil {
		w.Close()
		return
	}
	a.bibMergeClosed()
}

func (a *App) bibMergeClosed() {
	a.imp.merge = nil
	a.imp.mergeWin = nil
	bumpRev(a.imp.sig(a).mergeRev)
	a.openNextBibMerge()
}

func bibMergeWaitingText(jobs []*bibMergeJob) string {
	if len(jobs) == 1 {
		return trf("%s 中有条目已在文库，请在合并窗口确认", jobs[0].name)
	}
	return trf("%d 个文件中有条目已在文库，请在合并窗口确认", len(jobs))
}
