// ADR-0005 中文术语表与文献类型映射（无技术黑话）

export const ITEM_TYPE_LABELS = {
  journalArticle: "期刊文章",
  book: "图书",
  bookSection: "图书章节",
  thesis: "学位论文",
  conferencePaper: "会议论文",
  webpage: "网页",
  preprint: "预印本",
  report: "报告",
  patent: "专利",
  newspaperArticle: "报纸文章",
  magazineArticle: "杂志文章",
  document: "文档",
  manuscript: "手稿",
  map: "地图",
  videoRecording: "视频",
  audioRecording: "音频",
  software: "软件",
  computerProgram: "计算机程序",
  dataset: "数据集",
  case: "案例",
  statute: "法规",
  encyclopediaArticle: "百科全书条目",
  dictionaryEntry: "词典条目",
  blogPost: "博客文章",
  forumPost: "论坛帖子",
  presentation: "演示文稿",
  standard: "标准",
  multiple: "多条文献",
};

export function formatItemType(itemType) {
  if (!itemType) return "网页";
  return ITEM_TYPE_LABELS[itemType] || itemType;
}

export const UI_TEXT = {
  appTitle: "Gotero 抓取",
  notRunningTitle: "未连接到 Gotero 桌面端",
  notRunningDesc: "请先打开 Gotero 桌面应用，再点击下方按钮重新检测。",
  retryConnect: "重新检测",
  unpairedTitle: "尚未与 Gotero 配对",
  unpairedDesc: "首次使用需在两边核对 4 位配对码，确认后即可保存文献与网页快照。",
  startPair: "开始配对",
  pairingTitle: "请在 Gotero 中核对配对码",
  pairingDesc: "在 Gotero 弹出的配对确认窗口中核对上方 4 位数字并点击「允许」。",
  pairingWaiting: "等待 Gotero 确认中…",
  pairingExpired: "配对码已过期，请重新获取。",
  pairingRejected: "配对请求已被拒绝，请重新获取配对码。",
  rePair: "重新获取配对码",
  detecting: "正在识别当前页面…",
  unsupportedPage: "当前页面无法抓取（仅支持 http / https 网页）。",
  genericRuleLabel: "通用网页识别",
  rulePrefix: "识别规则：",
  targetLabel: "保存到分类",
  defaultLibraryName: "我的文库",
  saveSnapshotLabel: "保存网页快照",
  saveSingleBtn: "保存到文库",
  saveMultipleBtn: (count) => `保存选中条目 (${count})`,
  selectAll: "全选",
  invertSelection: "反选",
  multipleHeading: (count) => `检测到 ${count} 条文献`,
  savingProgress: "正在保存文献与附件…",
  savingItemProgress: (i, total) => `正在保存第 ${i} / ${total} 条…`,
  saveSuccessSingle: (targetName) => `已保存到「${targetName}」`,
  saveSuccessSingleWithAttachments: (targetName, attCount) =>
    `已保存到「${targetName}」（含 ${attCount} 个附件）`,
  saveSuccessSingleAttachmentMissing: (targetName) =>
    `已保存题录到「${targetName}」，但未能自动获取全文附件（可能需要先登录、通过网站验证或手动下载）`,
  saveSuccessMultiple: (count, targetName) => `已保存 ${count} 条文献到「${targetName}」`,
  saveSuccessMultipleWithAttachments: (count, targetName, attCount) =>
    `已保存 ${count} 条文献到「${targetName}」（含 ${attCount} 个附件）`,
  saveEmptySelection: "请至少勾选 1 条文献。",
  pairedStatus: "已配对",
  disconnectPair: "断开配对",
  pairConfirmDisconnect: "已断开与 Gotero 的配对，可随时重新配对。",
};
