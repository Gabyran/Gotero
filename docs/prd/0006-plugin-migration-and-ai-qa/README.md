---
id: PRD-0006
title: 插件迁移适配与单篇 AI 问答
status: done
date: 2026-12-04
adrs:
  - ADR-0001
  - ADR-0002
  - ADR-0003
---

# PRD-0006: 插件迁移适配与单篇 AI 问答

## 1. 目标与非目标

- **目标**：从 Zotero 迁移时，把用户装过的插件按 ADR-0003 双轨处理完，并给出一张看得懂的回执；xpi 运行时跑不了的 AI 类插件（LLM for Zotero、Awesome GPT、ARIA、PapersGPT、AI Butler、AI Sidebar、Zotero ChatGPT，以及 Translate 的 ChatGPT/Claude/Gemini 接口）合并成内置的单篇 AI 问答。界面照 owner 确认过的 AI 问答画板（ryugi `artboard/gotero-design-language`，`pages/ai/*`，round-eight：c8-a-picker、c8-a-search、c8-a-done、ai-set、ai-set-add、ai-set-edit、导入弹窗、回执）。
- **非目标**：不做跨文献/整库问答；不做向量索引；不改 Zotero 原数据目录、CC Switch 和 magpie 的数据（只读）；不引入 WebView（ADR-0002）。

## 2. 已裁决的产品规则

- 问答范围是当前这一篇：全文总是带上，「带上批注」可以单独关；回答里的 [p.页码] 可点回原文。
- 阅读器右栏宽 440、正文 14px（owner 选的 A 版）；回答头部从模型名开始，不放头像或星星图标。
- 错误显示标题加一句带主机名的下一步提示。
- 旧插件的对话原样搬进来，不加出处标记。
- 其他 AI 插件的服务合成一张服务列表；CC Switch 和 magpie 的配置默认不勾，勾了才并。入口有两处：设置「AI 问答」页的导入弹窗，迁移完成前一步可跳过的导入页。
- 迁移回执固定显示三条路线图例（Gotero 自带 / 原插件照跑 / 用不上），用不上的按原因合成灰色行。
- 服务有名字：手动添加时按接口地址主域名自动填（api.siliconflow.cn → Siliconflow），可改；导入的保留原名。选择器分组和默认模型下拉都用服务名，接口地址只出现在设置行的灰色第二行。
- 厂商图标照 magpie / LobeHub：先按接口地址主机认，再按模型名前缀认，认不出就不画；magpie 网关用 magpie 图标。自定义服务可以从接口地址的网站抓 favicon（只访问公网 https，图片不超过 1 MB，拨号时再验一次地址），抓不到就让用户上传；图片存在数据目录 `ai-icons/`，不进仓库。
- 模型选择器照 magpie：352 宽、固定高度；左侧 36px 竖栏（全部、收藏、各服务），右侧按服务名分组，悬停出星标可收藏，搜索时不分组、结果后面灰字标服务名；上下文 ≥1M 的模型带灰色「1M」标签（读 models.dev 本地缓存）。

## 3. 现有代码入口

迁移：`internal/importer/migrate.go`、`profile.go`、`receipt.go`、`bbt.go`；AI 数据层：`internal/aichat/`、`internal/store/aichat.go`；界面：`internal/app/reader_ai*.go`、`ai_settings.go`、`ai_icon.go`、`migrate_view.go`、`migrate_receipt.go`、`settings.go`；图标：`internal/aiicons/`。

## 4. 分包

本 PRD 在 `ui/ai-qa` 分支上由单个会话按顺序做完，事后补登记，三个包都已完成。

## 5. 验收

- [x] 迁移回执列出每个插件走哪条路线，AI 插件的服务和对话都并进 AI 问答，CC Switch / magpie 只并勾选的。
- [x] 阅读器右栏能问当前文献，引用页码可点，错误有提示，批注可关。
- [x] 设置「AI 问答」页能增删改服务、测试连接、设默认模型、导入其他工具的配置、抓取或上传服务图标；密钥不显示。
- [x] 模型选择器有竖栏、分组、收藏、搜索和 1M 标签。
- [x] `go vet`、`./internal/app ./internal/xpi ./internal/store ./internal/importer ./internal/i18n ./internal/aichat ./internal/aiicons ./internal/doccheck` 全过。
