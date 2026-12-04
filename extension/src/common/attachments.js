// 附件下载、文件头识别（PDF/CAJ/HTML 拦截）与安全文件名解析

const DOCUMENT_EXT_RE = /\.(pdf|caj|nh|kdh|epub|djvu|txt|md|rtf|doc|docx|ppt|pptx|xls|xlsx|zip|png|jpe?g|webp|gif|svg|html?)$/i;

const GENERIC_BINARY_MIMES = new Set([
  "",
  "application/octet-stream",
  "application/force-download",
  "application/download",
  "binary/octet-stream",
  "text/plain",
]);

const MIME_TO_EXT = {
  "application/pdf": ".pdf",
  "application/caj": ".caj",
  "application/x-caj": ".caj",
  "application/vnd.cnki.caj": ".caj",
  "application/epub+zip": ".epub",
  "text/html": ".html",
  "application/xhtml+xml": ".xhtml",
  "text/plain": ".txt",
  "image/png": ".png",
  "image/jpeg": ".jpg",
  "image/webp": ".webp",
  "image/gif": ".gif",
};

export function normalizeAttachmentMime(mime) {
  const clean = String(mime || "").split(";")[0].trim().toLowerCase();
  if (clean === "application/x-caj" || clean === "application/vnd.cnki.caj") {
    return "application/caj";
  }
  return clean;
}

export function arrayBufferToBase64(bufferOrBytes) {
  const bytes = bufferOrBytes instanceof Uint8Array ? bufferOrBytes : new Uint8Array(bufferOrBytes);
  const chunkSize = 0x8000;
  let binary = "";
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const chunk = bytes.subarray(i, i + chunkSize);
    binary += String.fromCharCode.apply(null, chunk);
  }
  return btoa(binary);
}

export function sanitizeFilenamePart(raw, maxLen = 80) {
  return String(raw || "")
    .replace(/[\\/:*?"<>|\x00-\x1f]+/g, "_")
    .replace(/\s+/g, " ")
    .replace(/^[.\s]+|[.\s]+$/g, "")
    .slice(0, maxLen)
    .trim();
}

export function parseContentDispositionFilename(header) {
  if (!header) return "";
  const raw = String(header);

  // RFC 5987: filename*=UTF-8''encoded%20name.pdf
  const extMatch = raw.match(/filename\*\s*=\s*(?:UTF-8|utf-8)?'[^']*'?([^;\r\n]+)/i);
  if (extMatch && extMatch[1]) {
    const val = extMatch[1].trim().replace(/^["']|["']$/g, "");
    try {
      const decoded = decodeURIComponent(val);
      const cleaned = sanitizeFilenamePart(decoded, 120);
      if (cleaned) return cleaned;
    } catch {
      const cleaned = sanitizeFilenamePart(val, 120);
      if (cleaned) return cleaned;
    }
  }

  // Standard: filename="name.pdf" or filename=name.pdf
  const stdMatch = raw.match(/filename\s*=\s*(?:"([^"]+)"|'([^']+)'|([^;\r\n]+))/i);
  const candidate = stdMatch && (stdMatch[1] || stdMatch[2] || stdMatch[3]);
  if (candidate) {
    let val = candidate.trim();
    if (/%[0-9A-Fa-f]{2}/.test(val)) {
      try {
        val = decodeURIComponent(val);
      } catch {
        // keep original
      }
    }
    const cleaned = sanitizeFilenamePart(val, 120);
    if (cleaned) return cleaned;
  }

  return "";
}

function asciiAt(bytes, offset, len) {
  let out = "";
  const end = Math.min(bytes.length, offset + len);
  for (let i = offset; i < end; i++) {
    out += String.fromCharCode(bytes[i]);
  }
  return out;
}

export function detectAttachmentMimeFromBytes(bufferOrBytes) {
  const bytes = bufferOrBytes instanceof Uint8Array ? bufferOrBytes : new Uint8Array(bufferOrBytes || 0);
  if (bytes.length < 4) return "";

  let start = 0;
  if (bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf) {
    start = 3;
  }

  // PDF: %PDF- within first 1024 bytes
  const headStr = asciiAt(bytes, start, Math.min(1024, bytes.length - start));
  if (headStr.includes("%PDF-")) {
    return "application/pdf";
  }

  // CNKI CAJ / NH / KDH / HN / C8 / TEB containers (aligned with internal/caj/format.go)
  if (bytes[0] === 0xc8) {
    return "application/caj";
  }
  if (bytes[0] === 0x48 && bytes[1] === 0x4e) {
    // "HN"
    return "application/caj";
  }
  const tag4 = asciiAt(bytes, 0, 4);
  if (tag4 === "KDH ") {
    return "application/caj";
  }
  const tagTrimmed = tag4.replace(/\0+$/, "");
  if (tagTrimmed === "CAJ" || tagTrimmed === "TEB") {
    return "application/caj";
  }

  // HTML / login / captcha page sniff
  const trimmedHead = headStr.replace(/^\s+/, "").toLowerCase();
  if (
    trimmedHead.startsWith("<!doctype html") ||
    trimmedHead.startsWith("<html") ||
    trimmedHead.startsWith("<head") ||
    trimmedHead.startsWith("<body") ||
    trimmedHead.startsWith("<script") ||
    trimmedHead.startsWith("<meta") ||
    trimmedHead.startsWith("<!--")
  ) {
    return "text/html";
  }

  return "";
}

export function extractHtmlRedirectUrl(html, baseUrl) {
  if (!html || html.length > 32768) return "";
  const patterns = [
    /<meta[^>]+http-equiv\s*=\s*["']?refresh["']?[^>]+content\s*=\s*["'][^"']*url\s*=\s*([^"'\s>]+)/i,
    /<meta[^>]+content\s*=\s*["'][^"']*url\s*=\s*([^"'\s>]+)[^>]+http-equiv\s*=\s*["']?refresh["']?/i,
    /(?:window\.)?location(?:\.href)?\s*=\s*["']([^"']+)["']/i,
    /(?:window\.)?location\.replace\(\s*["']([^"']+)["']\s*\)/i,
  ];
  for (const re of patterns) {
    const m = re.exec(html);
    if (!m || !m[1]) continue;
    const raw = m[1].trim().replace(/&amp;/g, "&");
    if (!raw || raw.startsWith("#") || /^javascript:/i.test(raw)) continue;
    try {
      const resolved = new URL(raw, baseUrl).href;
      if (!/^https?:\/\//i.test(resolved)) continue;
      if (resolved === baseUrl) continue;
      if (/\/(login|signin|passport|captcha|verify|oauth|sso)\b/i.test(resolved)) continue;
      return resolved;
    } catch {
      // ignore invalid URL
    }
  }
  return "";
}

export function guessFilename({ url = "", contentDisposition = "", itemTitle = "", attTitle = "", mimeType = "" } = {}) {
  const normMime = normalizeAttachmentMime(mimeType);
  const wantExt = MIME_TO_EXT[normMime] || "";

  const ensureExt = (name) => {
    if (!wantExt) return name;
    if (name.toLowerCase().endsWith(wantExt)) return name;
    if (normMime === "application/caj" && /\.(caj|nh|kdh)$/i.test(name)) return name;
    return `${name}${wantExt}`;
  };

  const cdName = parseContentDispositionFilename(contentDisposition);
  if (cdName) {
    return ensureExt(cdName);
  }

  if (url) {
    try {
      const pathname = new URL(url).pathname;
      const seg = pathname.split("/").filter(Boolean).pop() || "";
      if (seg && DOCUMENT_EXT_RE.test(seg)) {
        const decoded = sanitizeFilenamePart(decodeURIComponent(seg), 120);
        if (decoded) return ensureExt(decoded);
      }
    } catch {
      // ignore
    }
  }

  const base = sanitizeFilenamePart(itemTitle || attTitle || "attachment", 80) || "attachment";
  return ensureExt(base);
}

export function isSameOrigin(urlA, urlB) {
  if (!urlA || !urlB) return false;
  try {
    return new URL(urlA).origin === new URL(urlB).origin;
  } catch {
    return false;
  }
}

export function buildRefererDomains(targetUrl, pageUrl) {
  const domains = new Set();
  const addHost = (raw) => {
    try {
      const host = new URL(raw).hostname.toLowerCase();
      if (!host) return;
      domains.add(host);
      const parts = host.split(".");
      if (parts.length >= 3) {
        const tail2 = parts.slice(-2).join(".");
        // Share cookie/referer across CNKI subdomains (kns.cnki.net -> bar.cnki.net -> ch.cnki.net)
        if (tail2 === "cnki.net") {
          domains.add("cnki.net");
        }
      }
    } catch {
      // ignore
    }
  };
  if (targetUrl) addHost(targetUrl);
  if (pageUrl) addHost(pageUrl);
  return Array.from(domains);
}

function isExpectedDocumentMime(mime) {
  const m = normalizeAttachmentMime(mime);
  return m === "application/pdf" || m === "application/caj" || m === "application/epub+zip";
}

function decodeSnippet(bytes) {
  try {
    return new TextDecoder("utf-8").decode(bytes);
  } catch {
    return "";
  }
}

async function fetchCandidateResponse({ url, pageUrl, fetchImpl, fetchInTab, withRefererRule }) {
  // 1. Prefer in-tab fetch when same-origin: inherits exact Referer, Sec-Fetch-Site, and SameSite cookies
  if (typeof fetchInTab === "function" && isSameOrigin(url, pageUrl)) {
    try {
      const tabRes = await fetchInTab(url);
      if (tabRes && tabRes.ok && tabRes.bytes && tabRes.bytes.byteLength > 0) {
        return tabRes;
      }
    } catch {
      // fall through to background fetch (e.g., cross-origin 302 redirect)
    }
  }

  // 2. Background fetch with credentials + temporary Referer header rule
  const runFetch = async () => {
    const res = await fetchImpl(url, {
      method: "GET",
      credentials: "include",
      redirect: "follow",
    });
    if (!res || !res.ok) return null;
    const buffer = await res.arrayBuffer();
    if (!buffer || buffer.byteLength === 0) return null;
    return {
      ok: true,
      status: res.status || 200,
      url: res.url || url,
      contentType: res.headers?.get?.("content-type") || "",
      contentDisposition: res.headers?.get?.("content-disposition") || "",
      bytes: new Uint8Array(buffer),
    };
  };

  if (typeof withRefererRule === "function" && pageUrl && /^https?:\/\//i.test(pageUrl)) {
    return withRefererRule(url, pageUrl, runFetch);
  }
  return runFetch();
}

async function downloadSingleCandidate({
  url,
  mimeType = "",
  title = "",
  pageUrl = "",
  itemTitle = "",
  fetchImpl = globalThis.fetch,
  fetchInTab = null,
  withRefererRule = null,
  maxRedirects = 1,
}) {
  if (!url || !/^https?:\/\//i.test(url)) return null;
  try {
    const res = await fetchCandidateResponse({
      url,
      pageUrl,
      fetchImpl,
      fetchInTab,
      withRefererRule,
    });
    if (!res || !res.bytes || res.bytes.byteLength === 0) return null;

    const headerMime = normalizeAttachmentMime(res.contentType);
    const sniffedMime = detectAttachmentMimeFromBytes(res.bytes);
    const expectedDoc = isExpectedDocumentMime(mimeType);

    const isHtml =
      headerMime === "text/html" ||
      headerMime === "application/xhtml+xml" ||
      sniffedMime === "text/html";

    if (isHtml && expectedDoc) {
      if (maxRedirects > 0 && res.bytes.byteLength <= 32768) {
        const redirectUrl = extractHtmlRedirectUrl(decodeSnippet(res.bytes), res.url || url);
        if (redirectUrl) {
          return downloadSingleCandidate({
            url: redirectUrl,
            mimeType,
            title,
            pageUrl: res.url || pageUrl || url,
            itemTitle,
            fetchImpl,
            fetchInTab,
            withRefererRule,
            maxRedirects: maxRedirects - 1,
          });
        }
      }
      return null;
    }

    let resolvedCt = "";
    if (sniffedMime === "application/pdf" || sniffedMime === "application/caj") {
      resolvedCt = sniffedMime;
    } else if (!GENERIC_BINARY_MIMES.has(headerMime)) {
      resolvedCt = headerMime;
    } else {
      resolvedCt = normalizeAttachmentMime(mimeType) || "application/octet-stream";
    }

    const finalUrl = res.url || url;
    const filename = guessFilename({
      url: finalUrl,
      contentDisposition: res.contentDisposition,
      itemTitle,
      attTitle: title,
      mimeType: resolvedCt,
    });

    return {
      title: title || (resolvedCt === "application/caj" ? "Full Text CAJ" : "全文附件"),
      url: finalUrl,
      contentType: resolvedCt,
      filename,
      dataBase64: arrayBufferToBase64(res.bytes),
    };
  } catch {
    return null;
  }
}

export async function downloadAttachmentWithCookies(att, ctx = {}) {
  if (!att) return null;
  const primary = await downloadSingleCandidate({
    url: att.url,
    mimeType: att.mimeType || att.contentType || "",
    title: att.title || "",
    pageUrl: ctx.pageUrl || "",
    itemTitle: ctx.itemTitle || "",
    fetchImpl: ctx.fetchImpl || globalThis.fetch,
    fetchInTab: ctx.fetchInTab || null,
    withRefererRule: ctx.withRefererRule || null,
  });
  if (primary) return primary;

  if (att.fallbackUrl && att.fallbackUrl !== att.url) {
    return downloadSingleCandidate({
      url: att.fallbackUrl,
      mimeType: att.fallbackMimeType || "",
      title: att.fallbackTitle || att.title || "",
      pageUrl: ctx.pageUrl || "",
      itemTitle: ctx.itemTitle || "",
      fetchImpl: ctx.fetchImpl || globalThis.fetch,
      fetchInTab: ctx.fetchInTab || null,
      withRefererRule: ctx.withRefererRule || null,
    });
  }

  return null;
}

export async function enrichItemsWithAttachments(items, ctx = {}) {
  const out = [];
  const stats = { requested: 0, saved: 0, failed: 0 };

  for (const item of items || []) {
    const attachments = Array.isArray(item.attachments) ? item.attachments : [];
    const downloaded = [];
    for (const att of attachments) {
      if (att.snapshot || normalizeAttachmentMime(att.mimeType || att.contentType) === "text/html") {
        continue;
      }
      if (!att.url && !att.fallbackUrl) continue;
      stats.requested++;
      const file = await downloadAttachmentWithCookies(att, {
        ...ctx,
        pageUrl: ctx.pageUrl || item.url || "",
        itemTitle: item.title || "",
      });
      if (file) {
        stats.saved++;
        downloaded.push(file);
      } else {
        stats.failed++;
      }
    }
    out.push({
      ...item,
      attachments: downloaded,
    });
  }

  return { items: out, stats };
}
