// 网页快照采集模块（AGPL-3.0）
// 优先适配 vendored single-file-core（globalThis.singlefile?.getPageData），
// 未加载外部库时使用内置纯 DOM + 同源样式 + Canvas 内联序列化降级实现。

(function (root) {
function resolveAbsoluteUrl(rawUrl, baseHref) {
  if (!rawUrl || typeof rawUrl !== "string") return rawUrl;
  const trimmed = rawUrl.trim();
  if (
    !trimmed ||
    trimmed.startsWith("#") ||
    trimmed.startsWith("data:") ||
    trimmed.startsWith("blob:") ||
    /^javascript:/i.test(trimmed)
  ) {
    return trimmed;
  }
  try {
    return new URL(trimmed, baseHref).href;
  } catch {
    return trimmed;
  }
}

function collectAccessibleStylesheets(doc) {
  const sheets = [];
  if (!doc || !doc.styleSheets) return sheets;
  for (const sheet of Array.from(doc.styleSheets)) {
    try {
      const rules = sheet.cssRules;
      if (!rules || rules.length === 0) continue;
      const cssText = Array.from(rules)
        .map((r) => r.cssText)
        .join("\n");
      if (cssText.trim()) {
        sheets.push({
          href: sheet.href || "",
          cssText,
        });
      }
    } catch {
      // 跨域样式表无法读取 cssRules，保留原绝对链接
    }
  }
  return sheets;
}

function sanitizeAndInlineClone(doc, baseHref) {
  const root = doc.documentElement.cloneNode(true);

  // 移除脚本标签与潜在可执行内联事件处理器，确保快照为纯静态存档
  const scripts = root.querySelectorAll("script, link[rel='preload'][as='script']");
  for (const node of Array.from(scripts)) {
    node.remove();
  }

  const allElements = [root, ...Array.from(root.querySelectorAll("*"))];
  for (const el of allElements) {
    if (el.attributes) {
      for (const attr of Array.from(el.attributes)) {
        if (/^on/i.test(attr.name)) {
          el.removeAttribute(attr.name);
        }
      }
    }
    if (el.hasAttribute("href")) {
      const val = el.getAttribute("href");
      if (/^javascript:/i.test(String(val || "").trim())) {
        el.removeAttribute("href");
      } else {
        el.setAttribute("href", resolveAbsoluteUrl(val, baseHref));
      }
    }
    if (el.hasAttribute("src")) {
      el.setAttribute("src", resolveAbsoluteUrl(el.getAttribute("src"), baseHref));
    }
    if (el.hasAttribute("poster")) {
      el.setAttribute("poster", resolveAbsoluteUrl(el.getAttribute("poster"), baseHref));
    }
  }

  // 同步表单当前值
  const origInputs = Array.from(doc.querySelectorAll("input, textarea, select"));
  const clonedInputs = Array.from(root.querySelectorAll("input, textarea, select"));
  for (let i = 0; i < Math.min(origInputs.length, clonedInputs.length); i++) {
    const orig = origInputs[i];
    const clone = clonedInputs[i];
    const tag = orig.tagName?.toUpperCase();
    if (tag === "INPUT") {
      if (orig.type === "checkbox" || orig.type === "radio") {
        if (orig.checked) clone.setAttribute("checked", "");
        else clone.removeAttribute("checked");
      } else if (orig.type !== "password") {
        clone.setAttribute("value", orig.value || "");
      }
    } else if (tag === "TEXTAREA") {
      clone.textContent = orig.value || "";
    } else if (tag === "SELECT") {
      const origOpts = Array.from(orig.options || []);
      const cloneOpts = Array.from(clone.options || []);
      for (let j = 0; j < Math.min(origOpts.length, cloneOpts.length); j++) {
        if (origOpts[j].selected) cloneOpts[j].setAttribute("selected", "");
        else cloneOpts[j].removeAttribute("selected");
      }
    }
  }

  // 将 Canvas 转成静态图片
  const origCanvases = Array.from(doc.querySelectorAll("canvas"));
  const clonedCanvases = Array.from(root.querySelectorAll("canvas"));
  for (let i = 0; i < Math.min(origCanvases.length, clonedCanvases.length); i++) {
    try {
      const dataUrl = origCanvases[i].toDataURL("image/png");
      if (dataUrl && dataUrl.startsWith("data:image/")) {
        const img = doc.createElement("img");
        img.setAttribute("src", dataUrl);
        if (origCanvases[i].width) img.setAttribute("width", String(origCanvases[i].width));
        if (origCanvases[i].height) img.setAttribute("height", String(origCanvases[i].height));
        const cls = clonedCanvases[i].getAttribute("class");
        if (cls) img.setAttribute("class", cls);
        clonedCanvases[i].replaceWith(img);
      }
    } catch {
      // 跨域污染 Canvas 跳过
    }
  }

  // 内联可访问的样式表
  const head = root.querySelector("head") || root;
  const inlinedSheets = collectAccessibleStylesheets(doc);
  if (inlinedSheets.length > 0) {
    const inlinedHrefs = new Set(inlinedSheets.map((s) => s.href).filter(Boolean));
    for (const link of Array.from(root.querySelectorAll("link[rel~='stylesheet']"))) {
      const href = link.getAttribute("href");
      if (href && inlinedHrefs.has(href)) {
        link.remove();
      }
    }
    for (const sheet of inlinedSheets) {
      if (!sheet.href) continue; // 原本已经是内联 <style>
      const styleEl = doc.createElement("style");
      styleEl.setAttribute("data-gotero-snapshot-src", sheet.href);
      styleEl.textContent = sheet.cssText;
      head.appendChild(styleEl);
    }
  }

  // 确保 UTF-8 声明与快照标记
  if (!root.querySelector("meta[charset]")) {
    const meta = doc.createElement("meta");
    meta.setAttribute("charset", "utf-8");
    head.insertBefore(meta, head.firstChild);
  }
  const sourceMeta = doc.createElement("meta");
  sourceMeta.setAttribute("name", "gotero-snapshot-url");
  sourceMeta.setAttribute("content", baseHref);
  head.appendChild(sourceMeta);

  return `<!DOCTYPE html>\n${root.outerHTML}`;
}

async function capturePageSnapshot(doc, options = {}) {
  if (!doc || !doc.documentElement) {
    throw new Error("无效的页面文档对象");
  }
  const url = options.url || doc.location?.href || doc.baseURI || "";
  const title = options.title || doc.title || url;

  // 若已集成 single-file-core（AGPL-3.0），优先调用 single-file-core
  if (globalThis.singlefile && typeof globalThis.singlefile.getPageData === "function") {
    const data = await globalThis.singlefile.getPageData({
      removeHiddenElements: false,
      removeUnusedStyles: false,
      removeScripts: true,
      compressHTML: false,
      ...options.singleFileOptions,
    });
    const html = data?.content || "";
    if (html) {
      return {
        html,
        title: data.title || title,
        url,
        mimeType: "text/html",
        byteLength: new TextEncoder().encode(html).length,
        engine: "single-file-core",
      };
    }
  }

  const html = sanitizeAndInlineClone(doc, url || "about:blank");
  return {
    html,
    title,
    url,
    mimeType: "text/html",
    byteLength: new TextEncoder().encode(html).length,
    engine: "inline-dom",
  };
}

root.__GOTERO_SNAPSHOT__ = {
  capturePageSnapshot,
};
})(globalThis);
