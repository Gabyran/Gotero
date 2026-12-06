---
id: PRD-0010
title: 交互连续性：刷新不重置、手势可取消、阅读位置记得住、后台任务不抢跑
status: in_progress
date: 2026-12-06
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0008
---

# PRD-0010: 交互连续性：刷新不重置、手势可取消、阅读位置记得住、后台任务不抢跑

## 1. 目标与非目标

- **目标**：用户已经完成的操作和所处的位置不被系统事件吃掉。后台任务完成时不重置界面。手势被系统打断时撤销，不提交半截结果。阅读模式和阅读位置在卸载、重启后能恢复。后台任务不重复写库，结果不互相覆盖。
- **非目标**：不改视觉外观（不需要画板）、不改数据库表结构、不改同步给 Zotero 的条目数据、不动 AI 流式状态机（`refactor/ai-state-machine` 管）、不改 ADR-0008 动效数值。

## 2. 现状与问题（2026-12-06 只读排查，均已读代码核实）

1. `internal/app/app.go` 的 `load()` 是启动流程（切到「我的文库」、清筛选、重建标签页），却被导入完成（`import_files.go:124,131`）、链接附件转换（`manage_attachments.go:80`）、PDF 翻译自动挂附件（`pdf2zh_job.go:351`）、Ethereal 阅读数据导入（`heat.go:598`）当刷新用。结果：当前收藏夹、搜索、标签页全部丢失；`restoreTabSession` 直接 `ts.list = nil`，旧阅读器从不 `closeReader()`，PDF 和内存一直占着。`load()` 里 `ListCollections` 失败直接 `log.Fatal`。已有不重置视图的刷新函数 `refreshLibrary(keep int64)`（`library.go:138`）。
2. mygo 在窗口失焦或系统抢走按压时发 `InputPointerUp{Canceled: true}`（mygo `ui/handler.go:99`：应撤销而不是提交）。`internal/app` 没有任何地方读 `ev.Canceled`。`reader_native.go:1178-1236` 在打断时会保存半截墨迹、橡皮擦、批注移动/缩放/旋转、图片框，开着高亮工具时把半截选区存成高亮，按在链接上还会打开浏览器。`flow_view.go:41-46` 同样在打断时触发 `onBodyRelease`。Esc（`reader_keys.go:111` `cancelAction`）不清 `r.erase`，橡皮擦继续擦并在松手时保存。批注拖动阈值按 PDF 点算（随缩放变化），图片缩放手柄没有阈值，点一下就写库。
3. 双语阅读器的阅读模式（`bilingual_reader.go` 的 `biDoc.mode`）与重排位置从不持久化：`view_state` 表按条目 ID 存，`key#reflow` 查不到条目，所以 flow 阅读器没传 `ViewState`。渐进抽取升级为全文时（`applyFullUpgrade`，约 `:702-718`）把视图拉回当前页第一个块。`unloadIdle`（`reader_tabs.go:724`）会卸载正在流式输出 AI 回答或输入框有草稿的标签页，回答被取消、草稿丢失。
4. 「按标识符添加」（`import.go:56`）没有进行中保护，连点两下生成两条相同条目，且 goroutine 直接写 `a.addMsg`（数据竞争）。搜索每敲一个字起一次全库查询（`search.go:194` `runFilter`）。`refreshDupCount`（`duplicates.go:40`）没有序号，旧结果可覆盖新结果。
5. 双语翻译缓存 `bilingual.Store.Save`（`internal/bilingual/cache.go:79`）整份覆盖写。PDF 全文翻译任务（`pdf2zh_job.go:243` 读、`:316` 写）与双语阅读器任务（`internal/bilingual/job.go:140` 读、`:760` 写）各持一份快照，后写者抹掉先写者，包括用户手改（`Edited`）的译文。
6. OCR 收尾 `ocrDone`（`ocr_job.go:351-363`）在界面线程上读整份 PDF、算 SHA-256、重写文件、重建全文索引。缩略图 goroutine（`reader_image_thumb.go:164`）不受管理，与 `releaseDocument`（`reader_pages.go:121`）抢 `r.doc`。改批注颜色/标签（`reader_native_annot.go:337-371`）先改内存、写库失败不回滚。
7. 一直在变的数字没开等宽数字（`FontFeatures("tnum")`）：`reader_native_chrome.go:255`、`flow_find.go:225`、`view_main.go:742-755`、`progress_cell.go:26`。评分/状态格按下即生效（`columns_es_cell.go:38`），从星星上开始拖条目会改评分，双击会先设再清零；备注双击自己算 400ms。中键关标签页不判断松手位置和取消（`reader_tabs_groups.go:483-489`）。关系图在取消时仍选中/打开节点（`graph.go:440-458`）。翻译卡片 `Draggable` 无 `Bounds`（`langtr_ui.go:203`）。

## 3. 共享契约（所有 WP 必须遵守，不得另起名字）

- 基线分支 `swarm/interaction-continuity`。每个 WP 从它切 `ic/wp<N>-<slug>`，只推自己的分支并向基线分支开 PR，不合并、不强推、不改 `master`。
- 只改本 WP `allowed_paths` 里的文件；需要越界先在报告里提出，不得自行改。
- mygo 带状态控件必须先 `c.Key(...)` 再构造（AGENTS.md 红线 2）。禁止 WebView（ADR-0002）。
- 不改表结构、不改偏好键已有含义。新偏好键只有一个：`reader.bi.<附件 key>`，值为 JSON `{"mode":"pdf|read|dual","block":<int>,"off":<int>}`，只由 WP-3 读写。
- 「屏幕像素阈值」统一常量 `gestureSlopPx = 4`，由 WP-2 定义在 `internal/app/reader_gesture.go`。换算到 PDF 点：`gestureSlopPx / r.layout.Zoom`。
- 提交作者必须是 `Gabyran <136976886+Gabyran@users.noreply.github.com>`（用 `git -c user.name=Gabyran -c user.email=136976886+Gabyran@users.noreply.github.com commit ...`），提交信息结尾加 `Co-Authored-By` 行照各自 harness 规则。
- 每个 WP 至少一条新测试，先红后绿：交卷时说明「去掉修复后哪条测试变红」。界面行为用 `ui.NewTester` 断言状态，不靠截图。

## 4. 分波次施工计划

详见同目录 `tasks.json`，由 `go test ./internal/doccheck` 机械校验路径隔离与依赖顺序。第一波 WP-1～WP-4，第二波 WP-5～WP-7；各 WP 文件互不相交，可任意顺序合并。

## 5. 整体验收标准

- [x] 导入、PDF 翻译挂附件、链接附件转换、Ethereal 导入完成后：当前收藏夹、搜索词、选中项、已打开标签页和各自阅读模式都不变。
- [x] 删除/移入回收站后自动选中相邻条目。
- [x] 任一阅读器手势被打断（失焦、Esc）后库里没有新批注、没有新撤销步。
- [x] 阅读/双语模式和重排位置在切标签卸载、重启后恢复；全文升级不跳回页首。
- [x] 正在出 AI 回答或有草稿的标签页不被自动卸载。
- [x] 两个翻译任务并发写缓存，手改译文不丢。
- [ ] AGENTS.md 第 4 节门禁全绿。
