package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func spacingBox(t *testing.T, tt *ui.Tester, isText bool, name string) ui.Rect {
	t.Helper()
	for _, n := range tt.AccessAll() {
		if n.Name == name && (n.Role == ui.RoleText) == isText && n.Bounds.W > 0 && n.Bounds.H > 0 {
			return n.Bounds
		}
	}
	t.Fatalf("界面上没有「%s」（文字=%v）", name, isText)
	return ui.Rect{}
}

func wantSpacing(t *testing.T, what string, got, want float32) {
	t.Helper()
	if d := got - want; d > 0.6 || d < -0.6 {
		t.Errorf("%s = %.1f，应为 %.0f", what, got, want)
	}
}

func TestSpacingHubFilterKeepsLabelWithItsControl(t *testing.T) {
	a := hubFixture(t)
	tt := newV1Tester(t, a.notesHubView, 1020, 680)
	frames(tt, 3)
	names := []string{"范围", "类型", "颜色", "标签", "时间"}
	for i, name := range names {
		label := spacingBox(t, tt, true, name)
		control := spacingBox(t, tt, false, name)
		wantSpacing(t, name+"：标签到自己的控件", control.X-(label.X+label.W), 8)
		if i+1 < len(names) {
			next := spacingBox(t, tt, true, names[i+1])
			wantSpacing(t, name+"：控件到下一组标签", next.X-(control.X+control.W), 16)
		}
	}
}

func TestSpacingBatchEditOptionsStartWhereFieldsStart(t *testing.T) {
	a, _ := noteTestApp(t)
	a.openBatchEdit([]int64{itemIDByKey(t, a, "BOOK0001")})
	tt := newV1Tester(t, a.batchEditView, 640, 520)
	frames(tt, 3)
	if err := tt.Click("查找并替换"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	label := spacingBox(t, tt, true, "替换为")
	field := spacingBox(t, tt, false, "替换为")
	option := spacingBox(t, tt, false, "正则表达式")
	wantSpacing(t, "标签列到输入框", field.X-(label.X+label.W), 8)
	wantSpacing(t, "勾选框和输入框左边的差", option.X-field.X, 0)
}

func TestSpacingSettingsNavGroupsReadAsGroups(t *testing.T) {
	a, _ := noteTestApp(t)
	a.set.pane = paneSync
	tt := newV1Tester(t, a.settingsView, 920, 1400)
	frames(tt, 3)
	general := spacingBox(t, tt, false, "常规")
	looks := spacingBox(t, tt, false, "外观")
	advanced := spacingBox(t, tt, false, "高级")
	library := spacingBox(t, tt, true, "文库")
	wantSpacing(t, "侧栏同组两行之间", looks.Y-(general.Y+general.H), 4)
	wantSpacing(t, "侧栏上一组到下一组标题", library.Y-(advanced.Y+advanced.H), 16)
}

func TestSpacingSettingsPageSharesOneLeftEdge(t *testing.T) {
	a, _ := noteTestApp(t)
	a.set.pane = paneSync
	tt := newV1Tester(t, a.settingsView, 920, 1400)
	frames(tt, 3)
	const navWidth = 180
	var title ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleText && n.Name == "同步" && n.Bounds.X > navWidth {
			title = n.Bounds
			break
		}
	}
	caption := spacingBox(t, tt, true, "网盘")
	wantSpacing(t, "页标题到侧栏", title.X-navWidth, 24)
	wantSpacing(t, "页标题到顶边", title.Y, 24)
	wantSpacing(t, "分组标题和页标题左边的差", caption.X-title.X, 0)
}

func TestSpacingMainWindowSharesOneLeftEdge(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := newV1Tester(t, a.mainTestView, 1440, 900)
	frames(tt, 3)
	wantSpacing(t, "顶栏标题左边", spacingBox(t, tt, true, "我的文库").X, 16)
	wantSpacing(t, "侧栏分组标题左边", spacingBox(t, tt, true, "文库").X, 16)
	var status, last ui.Rect
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleText && n.Bounds.Y > 860 {
			switch n.Name {
			case "3 个条目":
				status = n.Bounds
			case "高级搜索":
				last = n.Bounds
			}
		}
	}
	if status.W == 0 || last.W == 0 {
		t.Fatalf("状态栏两端的文字没找到：%+v %+v", status, last)
	}
	wantSpacing(t, "状态栏左边", status.X, 16)
	wantSpacing(t, "状态栏右边", 1440-(last.X+last.W), 16)
}
