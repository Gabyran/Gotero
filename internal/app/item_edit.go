package app

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gotero/internal/cite"
	"gotero/internal/store"
	"gotero/internal/zschema"
	"gotero/model"
)

const (
	editNone = iota
	editCommit
	editCancel
)

type wp2bNavSec struct {
	sec   int
	icon  string
	title string
	el    ui.Element
}

type itemEditSignals struct {
	key          *ui.Signal[string]
	draft        *ui.Signal[string]
	creators     *ui.Signal[[]model.Creator]
	typeSel      *ui.Signal[string]
	typeAsk      *ui.Signal[bool]
	typeLost     *ui.Signal[string]
	tagsAsk      *ui.Signal[bool]
	suggIdx      *ui.Signal[int]
	suggClosed   *ui.Signal[bool]
	suggItems    *ui.Signal[[]suggItem]
	valW         *ui.Signal[float32]
	hoverCreator *ui.Signal[int]
	menuCreator  *ui.Signal[int]
	blRev        *ui.Signal[int]
	paneOpen     [9]*ui.Signal[bool]
	navSecs      []wp2bNavSec
	navRev       *ui.Signal[int]
}

type itemEdit struct {
	item       int64
	target     *store.Detail
	key        string
	draft      string
	focused    bool
	pending    int
	creators   []model.Creator
	typeSel    string
	typeAsk    bool
	typeNext   string
	typeLost   string
	tagsAsk    bool
	tagsClear  int64
	menu       int
	menuNow    int
	valW       float32
	suggQ      string
	suggIdx    int
	suggClosed bool
	suggFor    string
	suggList   []suggItem
	fresh      bool
	sigs       *itemEditSignals
}

func (e *itemEdit) sig() *itemEditSignals {
	if e.sigs == nil {
		s := &itemEditSignals{
			key:          ui.NewSignal(e.key),
			draft:        ui.NewSignal(e.draft),
			creators:     ui.NewSignalFunc[[]model.Creator](slices.Clone(e.creators), nil),
			typeSel:      ui.NewSignal(e.typeSel),
			typeAsk:      ui.NewSignal(e.typeAsk),
			typeLost:     ui.NewSignal(e.typeLost),
			tagsAsk:      ui.NewSignal(e.tagsAsk),
			suggIdx:      ui.NewSignal(-1),
			suggClosed:   ui.NewSignal(false),
			suggItems:    ui.NewSignalFunc[[]suggItem](nil, nil),
			valW:         ui.NewSignal[float32](240),
			hoverCreator: ui.NewSignal(-1),
			menuCreator:  ui.NewSignal(0),
			blRev:        ui.NewSignal(0),
			navRev:       ui.NewSignal(0),
		}
		for i := range s.paneOpen {
			s.paneOpen[i] = ui.NewSignal(true)
		}
		e.sigs = s
	}
	return e.sigs
}

func (a *App) paneOpenSig(section int) *ui.Signal[bool] {
	es := a.ed.sig()
	if section < 0 || section >= len(es.paneOpen) {
		return ui.NewSignal(true)
	}
	return es.paneOpen[section]
}

func (a *App) canEdit() bool {
	return a.canEditItem(a.sig().detail.Peek())
}

func (a *App) canEditReactive() bool {
	d := a.sig().detail.Get()
	if d == nil || a.st == nil || d.Deleted {
		return false
	}
	return a.sig().cur.Get().id != store.CollTrash
}

func (a *App) canEditItem(d *store.Detail) bool {
	if d == nil || a.st == nil || d.Deleted {
		return false
	}
	return d != a.sig().detail.Peek() || a.sig().cur.Peek().id != store.CollTrash
}

func (a *App) editTarget() *store.Detail {
	if a.ed.target != nil {
		return a.ed.target
	}
	return a.sig().detail.Peek()
}

func (a *App) editTargetReactive() *store.Detail {
	if a.ed.target != nil {
		return a.ed.target
	}
	return a.sig().detail.Get()
}

func (a *App) canEditTarget() bool {
	return a.canEditItem(a.editTarget())
}

func (a *App) canEditTargetReactive() bool {
	if a.ed.target != nil {
		return a.canEditItem(a.ed.target)
	}
	return a.canEditReactive()
}

func (a *App) syncEdit() {
	es := a.ed.sig()
	switch a.ed.pending {
	case editCommit:
		a.ed.pending = editNone
		a.commitEdit(true)
	case editCancel:
		a.ed.pending = editNone
		a.cancelEdit()
	}
	d := a.editTarget()
	if d == nil {
		if a.ed.key != "" {
			a.commitEdit(false)
		}
		return
	}
	if a.ed.item != d.ID {
		if a.ed.key != "" {
			a.commitEdit(false)
		}
		cs := draftCreators(d)
		a.ed.item = d.ID
		a.ed.creators = cs
		a.ed.typeSel = d.Type
		a.ed.typeAsk = false
		a.ed.typeNext = ""
		a.ed.typeLost = ""
		a.ed.suggQ = ""
		a.ed.suggIdx = -1
		a.ed.suggClosed = false
		a.ed.suggFor = ""
		a.ed.suggList = nil
		a.ed.fresh = false
		es.creators.Set(slices.Clone(cs))
		es.typeSel.Set(d.Type)
		es.typeAsk.Set(false)
		es.suggIdx.Set(-1)
		es.suggClosed.Set(false)
		es.suggItems.Set(nil)
		es.hoverCreator.Set(-1)
		es.menuCreator.Set(0)
	}
}

func draftCreators(d *store.Detail) []model.Creator {
	out := slices.Clone(d.Creators)
	if len(out) == 0 {
		role := "author"
		if sc, err := zschema.Load(); err == nil {
			role = sc.PrimaryCreatorType(d.Type)
		}
		out = append(out, model.Creator{Role: role})
	}
	return out
}

func (a *App) beginEdit(key, value string) {
	if a.ed.item == 0 {
		a.syncEdit()
	}
	if a.ed.key != "" && a.ed.key != key {
		a.commitEdit(false)
	}
	es := a.ed.sig()
	a.ed.key, a.ed.draft, a.ed.focused = key, value, false
	a.ed.suggQ, a.ed.suggIdx, a.ed.suggClosed = "", -1, false
	a.ed.suggFor, a.ed.suggList = "", nil
	a.ed.fresh = true
	es.draft.Set(value)
	es.suggIdx.Set(-1)
	es.suggClosed.Set(false)
	es.suggItems.Set(nil)
	es.key.Set(key)
}

func (a *App) cancelEdit() {
	es := a.ed.sig()
	a.ed.key, a.ed.draft, a.ed.focused = "", "", false
	a.ed.suggQ, a.ed.suggIdx, a.ed.suggClosed = "", -1, false
	a.ed.suggFor, a.ed.suggList = "", nil
	a.ed.fresh = false
	es.key.Set("")
	es.draft.Set("")
	es.suggIdx.Set(-1)
	es.suggClosed.Set(false)
	es.suggItems.Set(nil)
}

func (a *App) commitEdit(enter bool) {
	es := a.ed.sig()
	key, draft, id := a.ed.key, es.draft.Peek(), a.ed.item
	if draft == "" && a.ed.draft != "" {
		draft = a.ed.draft
	}
	a.cancelEdit()
	if key == "" || id == 0 {
		return
	}
	switch {
	case key == "head":
		a.saveField(id, titleField(a.typeOf(id)), draft)
	case strings.HasPrefix(key, "f:"):
		a.saveField(id, key[2:], draft)
	case strings.HasPrefix(key, "c:"):
		parts := strings.Split(key, ":")
		i, err := strconv.Atoi(parts[1])
		if err != nil || i < 0 || i >= len(a.ed.creators) {
			return
		}
		v := strings.TrimSpace(draft)
		if parts[2] == "first" {
			a.ed.creators[i].First = v
		} else {
			a.ed.creators[i].Last = v
		}
		es.creators.Set(slices.Clone(a.ed.creators))
		a.saveCreators()
	case key == "fn":
		a.renameAttachmentFile(id, draft)
	case key == "an":
		a.saveAttachmentNote(id, draft)
	case key == "t:+":
		tag := strings.TrimSpace(draft)
		if tag == "" {
			return
		}
		a.addTag(tag)
		if enter {
			a.beginEdit("t:+", "")
		}
	case strings.HasPrefix(key, "t:"):
		a.renameTag(key[2:], draft)
	}
}

func (a *App) typeOf(id int64) string {
	if d := a.sig().detail.Peek(); d != nil && d.ID == id {
		return d.Type
	}
	if a.st == nil {
		return ""
	}
	if r, err := a.st.ItemRow(id); err == nil {
		return r.Type
	}
	return ""
}

func titleField(typ string) string {
	if sc, err := zschema.Load(); err == nil {
		if f := sc.FieldForBase(typ, "title"); f != "" {
			return f
		}
	}
	return "title"
}

func isDateField(typ, field string) bool {
	sc, err := zschema.Load()
	return err == nil && sc.BaseField(typ, field) == "date"
}

func fieldText(d *store.Detail, name string) string {
	if d == nil {
		return ""
	}
	for _, f := range d.Fields {
		if f.Name == name {
			if isDateField(d.Type, name) {
				return cite.MultipartToStr(f.Value)
			}
			return f.Value
		}
	}
	return ""
}

func (a *App) currentDetail(id int64) *store.Detail {
	if d := a.sig().detail.Peek(); d != nil && d.ID == id {
		return d
	}
	if a.st == nil {
		return nil
	}
	d, err := a.st.Detail(id)
	if err != nil {
		return nil
	}
	return d
}

func (a *App) saveField(id int64, name, value string) {
	value = strings.TrimSpace(value)
	d := a.currentDetail(id)
	if d == nil || fieldText(d, name) == value {
		return
	}
	if err := a.st.SetField(id, name, value); err != nil {
		a.setStatus("保存失败：" + err.Error())
		return
	}
	a.jrankVenueChanged(id, name)
	a.refreshItem(id)
}

func realCreators(cs []model.Creator) []model.Creator {
	out := make([]model.Creator, 0, len(cs))
	for _, c := range cs {
		if strings.TrimSpace(c.First) == "" && strings.TrimSpace(c.Last) == "" {
			continue
		}
		if c.Mode == 1 {
			c.First = ""
		}
		out = append(out, c)
	}
	return out
}

func (a *App) saveCreators() {
	id := a.ed.item
	d := a.currentDetail(id)
	if d == nil {
		return
	}
	cs := realCreators(a.ed.creators)
	if slices.Equal(cs, realCreators(d.Creators)) {
		return
	}
	if err := a.st.SetCreators(id, cs); err != nil {
		a.setStatus("保存失败：" + err.Error())
		return
	}
	a.refreshItem(id)
}

func (a *App) creatorOp(i int, op string) {
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	es := a.ed.sig()
	cs := slices.Clone(a.ed.creators)
	if i < 0 || i >= len(cs) {
		return
	}
	switch op {
	case "mode":
		c := &cs[i]
		if c.Mode == 1 {
			name := strings.TrimSpace(c.Last)
			if j := strings.LastIndex(name, " "); j >= 0 {
				c.First, c.Last = strings.TrimSpace(name[:j]), strings.TrimSpace(name[j+1:])
			} else {
				c.First, c.Last = "", name
			}
			c.Mode = 0
		} else {
			c.Last = strings.TrimSpace(strings.TrimSpace(c.First) + " " + strings.TrimSpace(c.Last))
			c.First, c.Mode = "", 1
		}
	case "swap":
		cs[i].First, cs[i].Last = cs[i].Last, cs[i].First
	case "remove":
		cs = slices.Delete(cs, i, i+1)
		if len(cs) == 0 {
			if d := a.currentDetail(a.ed.item); d != nil {
				cs = draftCreators(&store.Detail{Row: store.Row{Type: d.Type}})
			}
		}
	case "add":
		cs = slices.Insert(cs, i+1, model.Creator{Role: cs[i].Role, Mode: cs[i].Mode})
		a.ed.creators = cs
		es.creators.Set(slices.Clone(cs))
		a.beginEdit(fmt.Sprintf("c:%d:last", i+1), "")
		return
	case "up":
		if i > 0 {
			cs[i-1], cs[i] = cs[i], cs[i-1]
		}
	case "down":
		if i+1 < len(cs) {
			cs[i+1], cs[i] = cs[i], cs[i+1]
		}
	case "top":
		c := cs[i]
		cs = slices.Insert(slices.Delete(cs, i, i+1), 0, c)
	default:
		if strings.HasPrefix(op, "role:") {
			cs[i].Role = op[5:]
		}
	}
	a.ed.creators = cs
	es.creators.Set(slices.Clone(cs))
	a.saveCreators()
}

func (a *App) requestType(typ string) {
	es := a.ed.sig()
	id := a.ed.item
	d := a.currentDetail(id)
	if d == nil || typ == d.Type {
		return
	}
	lost, err := a.st.TypeChangeLoss(id, typ)
	if err != nil {
		a.setStatus(err.Error())
		a.ed.typeSel = d.Type
		es.typeSel.Set(d.Type)
		return
	}
	if len(lost) == 0 {
		a.applyType(typ)
		return
	}
	names := make([]string, len(lost))
	for i, f := range lost {
		names[i] = fieldName(f)
	}
	a.ed.typeAsk, a.ed.typeNext, a.ed.typeLost = true, typ, strings.Join(names, "\n")
	es.typeLost.Set(a.ed.typeLost)
	es.typeAsk.Set(true)
}

func (a *App) applyType(typ string) {
	es := a.ed.sig()
	id := a.ed.item
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	if err := a.st.SetItemType(id, typ); err != nil {
		a.setStatus("保存失败：" + err.Error())
		return
	}
	a.refreshItem(id)
	if d := a.currentDetail(id); d != nil {
		a.ed.creators = draftCreators(d)
		a.ed.typeSel = d.Type
		es.creators.Set(slices.Clone(a.ed.creators))
		es.typeSel.Set(d.Type)
	}
}

func (a *App) itemTags(id int64) []string {
	if d := a.currentDetail(id); d != nil {
		return slices.Clone(d.Tags)
	}
	return nil
}

func (a *App) saveTags(id int64, tags []string) {
	if err := a.st.SetTags(id, tags); err != nil {
		a.setStatus("保存失败：" + err.Error())
		return
	}
	a.wp2bLoadItemTags()
	a.refreshItem(id)
	a.refreshTags()
	a.tagPanelRefresh()
}

func (a *App) addTag(tag string) {
	tag = strings.TrimSpace(tag)
	id := a.ed.item
	tags := a.itemTags(id)
	if tag == "" || slices.Contains(tags, tag) {
		return
	}
	a.saveTags(id, append(tags, tag))
}

func (a *App) removeTag(tag string) {
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	id := a.ed.item
	tags := a.itemTags(id)
	if i := slices.Index(tags, tag); i >= 0 {
		a.saveTags(id, slices.Delete(tags, i, i+1))
	}
}

func (a *App) renameTag(old, name string) {
	name = strings.TrimSpace(name)
	if name == old {
		return
	}
	id := a.ed.item
	tags := a.itemTags(id)
	i := slices.Index(tags, old)
	if i < 0 {
		return
	}
	if name == "" || slices.Contains(tags, name) {
		tags = slices.Delete(tags, i, i+1)
	} else {
		tags[i] = name
	}
	a.saveTags(id, tags)
}

func (a *App) refreshItem(id int64) {
	sg := a.sig()
	row, err := a.st.ItemRow(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if d, err := a.st.Detail(id); err == nil {
		if curD := sg.detail.Peek(); curD != nil && curD.ID == id {
			sg.detail.Set(d)
		}
		if a.ed.target != nil && a.ed.target.ID == id {
			a.ed.target = d
		}
		if a.who != nil {
			a.who[id] = wp2bCreatorSummary(d.Creators)
		}
		if a.ed.item == id {
			cs := draftCreators(d)
			a.ed.creators = cs
			a.ed.sig().creators.Set(slices.Clone(cs))
		}
	}
	tags, _ := a.st.ListTags()
	sg.tags.Set(tags)
	a.tagsSorted = nil
	if i := slices.IndexFunc(a.all, func(r store.Row) bool { return r.ID == id }); i >= 0 {
		if a.rowExtra != nil {
			a.loadRowExtras(a.all)
		}
		a.all = slices.Delete(a.all, i, i+1)
		pos := i
		if a.sortKeyFor(a.sort) != "notes" {
			if len(sectionIcons) > 0 {
				pos = a.positionRowInList(row)
			} else {
				pos = a.wp2bPositionRow(row)
			}
		}
		a.all = slices.Insert(a.all, pos, row)
	}
	a.refilter()
	a.itemChanged(id)
}

func (a *App) wp2bPositionRow(row store.Row) int {
	keyOf := func(r store.Row) string {
		switch a.sort {
		case "date":
			return r.Date
		case "creators":
			return r.Creators
		default:
			return strings.ToLower(r.Title)
		}
	}
	target := keyOf(row)
	for i, r := range a.all {
		cur := keyOf(r)
		if a.desc {
			if target > cur {
				return i
			}
		} else {
			if target < cur {
				return i
			}
		}
	}
	return len(a.all)
}

func (a *App) itemChanged(id int64) {
	_ = id
	// Reader tabs observe detail / store updates on their own in 1.0.
}

func (a *App) refilter() {
	sg := a.sig()
	q := strings.ToLower(strings.TrimSpace(sg.query.Peek()))
	var out []store.Row
	if q == "" {
		out = a.all
	} else {
		out = make([]store.Row, 0, len(a.all))
		for _, r := range a.all {
			if strings.Contains(strings.ToLower(r.Title), q) || strings.Contains(strings.ToLower(r.Creators), q) {
				out = append(out, r)
			}
		}
	}
	a.index = make(map[int64]int, len(out))
	for i, r := range out {
		a.index[r.ID] = i
	}
	a.setItems(out)
	selID := sg.selID.Peek()
	if i, ok := a.index[selID]; ok {
		a.sel = i
		a.selDirty = true
	} else if _, ok := a.kid[selID]; !ok {
		a.sel = -1
	}
}

var editTypes struct {
	once  sync.Once
	names []string
}

func editableTypes() []string {
	editTypes.once.Do(func() {
		sc, err := zschema.Load()
		if err != nil {
			return
		}
		for _, n := range sc.TypeNames() {
			switch n {
			case "note", "attachment", "annotation":
				continue
			}
			editTypes.names = append(editTypes.names, n)
		}
		col := collate.New(language.SimplifiedChinese)
		sort.SliceStable(editTypes.names, func(i, j int) bool {
			return col.CompareString(typeName(editTypes.names[i]), typeName(editTypes.names[j])) < 0
		})
	})
	return editTypes.names
}

func dateHintParts(s string) (year, month, day bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return false, false, false
	}
	p, err := cite.NewDateParser("zh-CN")
	if err != nil {
		return false, false, false
	}
	d := p.StrToDate(s)
	return d.Year != "", d.HasMonth, d.HasDay
}

func localTime(v string) string {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05Z", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, v, time.UTC); err == nil {
			return t.Local().Format("2006/1/2 15:04:05")
		}
	}
	return v
}
