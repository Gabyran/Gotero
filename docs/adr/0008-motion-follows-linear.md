---
id: ADR-0008
title: 界面动效照 Linear 的做法：悬停移出才淡、浮层用一组 spring、其余瞬切
status: accepted
date: 2026-12-04
owners:
  - gabyran
---

# ADR-0008: 界面动效照 Linear 的做法：悬停移出才淡、浮层用一组 spring、其余瞬切

## 背景与问题

Gotero 主界面此前没有任何动效调用，`ui.Modal`、`ui.AlertDialog`、`ui.Popover` 都是硬切出现和消失。同一种「安静按钮」在十几个文件里各写一份，悬停底色瞬间切换。用户要的是一眼能看出的一体感和高级感，但第一轮画板里我自己定的数值被否，要求照成熟产品来。

第二轮画板（ryugi `html/gotero-motion`）把 Linear、Vercel Geist、Folo、Amp 的线上数值并排对比，每个数值都标了出处。结论是越成熟的产品动效越少：悬停和选中几乎都是瞬切，只有浮层出入场有动画。owner 选定以 Linear 为底。AI 流式输出另走 egoist 状态机（PR #46，`internal/app/reader_ai*.go`），不在本 ADR 范围内。

## 决策

1. **数值只取 Linear 生产包**（2026-12-04 抓取，出处见 PRD-0009 README）。不另造数值，查不到的交互一律瞬切。
2. **悬停**：移入时瞬切，移出时 150ms 淡出（Linear `--speed-highlightFadeIn:0s; --speed-highlightFadeOut:.15s`）。统一用 `internal/app/motion.go` 的 `hoverFade(e, hovered)`，它对应 `ElementTransition{Colors: true}`，移入时 Duration 取 -1，移出时取 150ms。
3. **按压与选中**：不加动画。按压只换底色，选中态瞬切，侧栏和列表都没有滑块。
4. **浮层**：包括弹窗、提示框、Popover 和自绘 PopoverBase。统一用一组 spring，刚度 2500、阻尼 100、质量 1，从 opacity 0、scale 0.98 进场，退场方向相反（Linear `getContextualMenuSpringConfig` 中 `tension:2500, friction:100`，`initial:{opacity:0,scale:.98}`）。
   - 弹窗的变暗层单独放一个 `ui.Overlay` 元素，只做淡入淡出。缩放挂在 DialogBase 的透明遮罩上。原因是实测 mygo v0.11.1 里，遮罩和面板在同一帧建出来，挂在面板上的 Enter 不会播放。
   - 提示框不走 DialogBase，照 mygo `coreAlertDialogWith` 的结构自己搭，保留「点遮罩不关，Escape 返回 `ui.AlertDismissed`」的原生行为，以及 `RoleAlertDialog` 和默认按钮焦点。
5. **入口**：`internal/app` 里不再直接调用 `ui.Modal`、`ui.AlertDialog`、`ui.AlertDialogWith`、`ui.Popover`、`ui.PopoverBase`、`ui.DialogBase`、`ui.Select`，一律改用 `marginModal`、`marginAlert`、`marginAlertWith`、`marginPopover`、`marginPopoverBase`、`marginDialog`、`marginSelect`（放在 `ui.Toolbar` 里的用 `marginToolbarSelect`）。外观与 mygo 内置版本逐项一致，只多了动效。`marginDialog` 由调用处传入变暗深浅，遮罩本身不再上色，否则缩放时窗口边缘会露出没变暗的一圈。
6. **减弱动态效果**：交给 mygo 默认处理。缩放直接跳到终点，淡入淡出保留，不另写分支。

## 备选方案与否决理由

- 方案 A，照 Vercel Geist：菜单打开瞬切，弹窗 300ms 回弹曲线。弹窗退场数值查不到，体系不完整，否决。
- 方案 B，照 Folo：悬停 150ms 双向淡变，按压缩到 0.97，桌面宽度下菜单不做动画。悬停双向淡变在长列表里拖沓，按压缩放属于高频交互上的动画，违背 HIG「频繁交互少动画」，否决。
- 方案 C，照 Amp：菜单 200ms，从 0.72 展开，前 15% 停住。弹窗和提示框都查不到，而且两段式展开要用 Timeline 拼，否决。
- 方案 D，用第一轮画板的自定数值：owner 已否决（视觉被否 1/2）。

## 后果与边界

- **收益**：浮层出入场统一，悬停离开不再生硬闪断。数值全部有出处，后续新浮层只需调用 `margin*` 入口。
- **代价 / 限制**：
  - Linear 菜单把 opacity 目标设成 2，好让面板提早显形；mygo 的 Opacity 上限是 1，这里用同一条 spring 近似，50ms 时约 0.7 不透明。
  - Linear 关闭时用的刚度是 2000，mygo 的 ElementTransition 只有一个 Animation，这里沿用 2500。
  - `marginSelect` 用 `ui.SelectBase` 重搭。mygo 不公开让弹出面板本身滚动的接口，所以选项放在面板里的 `ui.Scroll` 中，滚动条用 `ScrollbarInsets(-1)` 对回面板外框；长列表时滑块末端有 3 个像素差 6/255 的抗锯齿，肉眼不可见。
  - mygo 以后改 `ui.Select` 的外观，`marginSelect` 不会跟着变，升级 mygo 时 `motion_select_test.go` 的逐像素对照会先变红。
  - mygo 的 Colors 过渡只管底色和边框色，不管文字颜色。悬停时文字从 TextMuted 变 Text 的按钮，移出时底色淡出、文字瞬切。
  - 底色同时受悬停和选中态影响的元素不接 `hoverFade`，否则取消选中也会淡 150ms，违背第 3 条。
  - mygo 自带的 Toast 有它自己的 200ms 淡入淡出，Gotero 目前没有使用。
- **机械门禁 / 回滚点**：
  - `internal/app/motion_select_test.go` 把 `marginSelect` 和 `ui.Select` 逐像素对照，并覆盖弹出层进出场、键盘选择、长列表和减弱动态效果。
  - `internal/app/motion_test.go` 覆盖弹窗进场缩放、退场副本、停稳后不再要帧、提示框语义、Popover 出入场、悬停不对称、减弱动态效果，并用变异测试确认拿掉动画会变红。
  - 回滚时把 `margin*` 调用换回 `ui.*` 即可，数据、偏好键、菜单 ID 都没有改动。
