// URL 路由索引匹配器（按 target 正则与 priority 排序）

const compiledRegexCache = new Map();

function compileTargetRegex(pattern) {
  if (!pattern) return null;
  let re = compiledRegexCache.get(pattern);
  if (re === undefined) {
    try {
      re = new RegExp(pattern);
    } catch {
      re = null;
    }
    compiledRegexCache.set(pattern, re);
  }
  return re;
}

/**
 * 根据当前页面 URL 从编译后的路由索引中选出匹配的 Web 识别规则（按 priority 升序，站点规则优先于通用兜底规则）。
 * @param {string} url
 * @param {Array<{id: string, label: string, target: string, priority: number, translatorType: number, isFallback?: boolean}>} index
 * @param {{ includeFallbacks?: boolean }} [options]
 */
export function matchTranslatorsForUrl(url, index, options = {}) {
  const { includeFallbacks = true } = options;
  if (!url || !/^https?:\/\//i.test(url)) {
    return [];
  }

  const specific = [];
  const fallbacks = [];

  for (const entry of index) {
    if ((entry.translatorType & 4) === 0) continue;
    if (!entry.target || entry.isFallback) {
      if (includeFallbacks) {
        fallbacks.push(entry);
      }
      continue;
    }
    const re = compileTargetRegex(entry.target);
    if (re && re.test(url)) {
      specific.push(entry);
    }
  }

  const byPriority = (a, b) => {
    const pa = typeof a.priority === "number" ? a.priority : 100;
    const pb = typeof b.priority === "number" ? b.priority : 100;
    if (pa !== pb) return pa - pb;
    return String(a.label || "").localeCompare(String(b.label || ""));
  };

  specific.sort(byPriority);
  fallbacks.sort(byPriority);

  return [...specific, ...fallbacks];
}
