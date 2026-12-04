// Gotero 抓取 — 后台协调脚本（Chrome/Edge MV3 Service Worker & Firefox Background）

import {
  createGoteroClient,
  getStoredAuth,
  setStoredAuth,
  clearStoredAuth,
  GoteroOfflineError,
  GoteroUnauthorizedError,
} from "../common/api.js";
import {
  getExtApi,
  detectBrowserKind,
  getActiveTab,
  executeScriptFiles,
  getExtensionURL,
} from "../common/browser.js";
import {
  buildRefererDomains,
  enrichItemsWithAttachments,
} from "../common/attachments.js";
import { matchTranslatorsForUrl } from "../common/matcher.js";

let cachedIndex = null;
let nextDnrRuleId = 20001;
const client = createGoteroClient();

async function loadTranslatorIndex() {
  if (cachedIndex) return cachedIndex;
  const url = getExtensionURL("translators/index.json");
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error("无法加载识别规则索引");
  }
  cachedIndex = await res.json();
  return cachedIndex;
}

function parseCharset(contentType, overrideCharset) {
  if (overrideCharset) return overrideCharset;
  if (!contentType) return "utf-8";
  const m = String(contentType).match(/charset\s*=\s*["']?([^;"'\s]+)/i);
  return m ? m[1].trim() : "utf-8";
}

function decodeBuffer(buffer, contentType, overrideCharset) {
  const charset = parseCharset(contentType, overrideCharset);
  try {
    return new TextDecoder(charset).decode(buffer);
  } catch {
    return new TextDecoder("utf-8").decode(buffer);
  }
}

function headersToObject(headers) {
  const out = {};
  if (!headers) return out;
  for (const [k, v] of headers.entries()) {
    out[k.toLowerCase()] = v;
  }
  return out;
}

function base64ToUint8Array(b64) {
  const binary = atob(b64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

async function withRefererRule(targetUrl, refererUrl, fn) {
  const api = getExtApi();
  const dnr = api?.declarativeNetRequest;
  if (!dnr?.updateSessionRules || !refererUrl || !/^https?:\/\//i.test(refererUrl)) {
    return fn();
  }
  const domains = buildRefererDomains(targetUrl, refererUrl);
  if (domains.length === 0) {
    return fn();
  }

  const ruleId = nextDnrRuleId;
  nextDnrRuleId = nextDnrRuleId >= 29999 ? 20001 : nextDnrRuleId + 1;

  const baseRule = {
    id: ruleId,
    priority: 1,
    action: {
      type: "modifyHeaders",
      requestHeaders: [
        { header: "Referer", operation: "set", value: refererUrl },
      ],
    },
    condition: {
      requestDomains: domains,
      resourceTypes: ["xmlhttprequest", "other"],
      tabIds: [-1],
    },
  };

  let installed = false;
  try {
    await dnr.updateSessionRules({ addRules: [baseRule], removeRuleIds: [ruleId] });
    installed = true;
  } catch {
    // 兼容部分浏览器不支持 tabIds: [-1]
    try {
      const fallbackRule = {
        ...baseRule,
        condition: {
          requestDomains: domains,
          resourceTypes: ["xmlhttprequest", "other"],
        },
      };
      await dnr.updateSessionRules({ addRules: [fallbackRule], removeRuleIds: [ruleId] });
      installed = true;
    } catch {
      installed = false;
    }
  }

  try {
    return await fn();
  } finally {
    if (installed) {
      try {
        await dnr.updateSessionRules({ removeRuleIds: [ruleId] });
      } catch {
        // ignore cleanup error
      }
    }
  }
}

async function fetchAttachmentInTab(tabId, url) {
  const api = getExtApi();
  if (!tabId || !api?.scripting?.executeScript) return null;
  try {
    const results = await api.scripting.executeScript({
      target: { tabId },
      func: async (downloadUrl) => {
        try {
          const res = await fetch(downloadUrl, {
            method: "GET",
            credentials: "include",
            redirect: "follow",
          });
          if (!res.ok) return null;
          const buf = await res.arrayBuffer();
          if (!buf || buf.byteLength === 0) return null;
          const bytes = new Uint8Array(buf);
          const chunkSize = 0x8000;
          let binary = "";
          for (let i = 0; i < bytes.length; i += chunkSize) {
            binary += String.fromCharCode.apply(null, bytes.subarray(i, i + chunkSize));
          }
          return {
            ok: true,
            status: res.status,
            url: res.url || downloadUrl,
            contentType: res.headers.get("content-type") || "",
            contentDisposition: res.headers.get("content-disposition") || "",
            dataBase64: btoa(binary),
          };
        } catch {
          return null;
        }
      },
      args: [url],
    });
    const payload = results?.[0]?.result;
    if (!payload?.ok || !payload.dataBase64) return null;
    return {
      ok: true,
      status: payload.status || 200,
      url: payload.url || url,
      contentType: payload.contentType || "",
      contentDisposition: payload.contentDisposition || "",
      bytes: base64ToUint8Array(payload.dataBase64),
    };
  } catch {
    return null;
  }
}

async function runExecTaskInTab(tabId, task) {
  const api = getExtApi();
  const results = await api.scripting.executeScript({
    target: { tabId },
    func: (payload) => {
      if (typeof globalThis.__GOTERO_EXEC_TASK__ !== "function") {
        throw new Error("页面采集运行时尚未就绪");
      }
      return globalThis.__GOTERO_EXEC_TASK__(payload);
    },
    args: [task],
  });
  return results?.[0]?.result;
}

async function ensureTabScripts(tabId, translatorFiles) {
  const files = [
    "runtime/zotero-shim.js",
    "runtime/snapshot.js",
    ...translatorFiles,
    "runtime/content-runner.js",
  ];
  await executeScriptFiles(tabId, files);
}

async function handleGetStatus() {
  const auth = await getStoredAuth();
  const token = auth?.token || "";

  try {
    await client.ping(token);
  } catch (err) {
    if (err instanceof GoteroOfflineError) {
      return { state: "offline" };
    }
    if (err instanceof GoteroUnauthorizedError) {
      if (token) {
        await clearStoredAuth();
        return { state: "unpaired", reason: "unauthorized" };
      }
      return { state: "unpaired" };
    }
    return { state: "offline", error: err?.message };
  }

  if (!token) {
    return { state: "unpaired" };
  }

  try {
    const res = await client.getTargets(token);
    return {
      state: "ready",
      targets: Array.isArray(res?.targets) ? res.targets : [],
      selectedTargetId: res?.selected?.id || "",
      pairedAt: auth.pairedAt || "",
    };
  } catch (err) {
    if (err instanceof GoteroUnauthorizedError) {
      await clearStoredAuth();
      return { state: "unpaired", reason: "unauthorized" };
    }
    if (err instanceof GoteroOfflineError) {
      return { state: "offline" };
    }
    return { state: "ready", targets: [], selectedTargetId: "", warning: err?.message };
  }
}

async function handlePairStart() {
  const browser = detectBrowserKind();
  return client.startPairing({ browser, clientName: "Gotero 抓取" });
}

async function handlePairPoll({ pairID, pairId }) {
  const id = pairID || pairId;
  const res = await client.getPairingStatus(id);
  if (res?.status === "approved" && res?.token) {
    await setStoredAuth({
      token: res.token,
      clientID: res.clientID || "",
      pairedAt: new Date().toISOString(),
      browser: detectBrowserKind(),
    });
  }
  return res;
}

async function handleDetectTab({ tabId, url }) {
  let targetTabId = tabId;
  let targetUrl = url;
  if (!targetTabId || !targetUrl) {
    const active = await getActiveTab();
    targetTabId = active?.id;
    targetUrl = active?.url;
  }
  if (!targetTabId || !targetUrl || !/^https?:\/\//i.test(targetUrl)) {
    return { unsupported: true, url: targetUrl || "" };
  }

  const index = await loadTranslatorIndex();
  const matched = matchTranslatorsForUrl(targetUrl, index, { includeFallbacks: true });
  const candidates = matched.slice(0, 12);
  const files = candidates.map((c) => `translators/${c.file}`);
  await ensureTabScripts(targetTabId, files);
  const result = await runExecTaskInTab(targetTabId, {
    action: "detect",
    candidateIds: candidates.map((c) => c.id),
  });
  return {
    tabId: targetTabId,
    ...result,
  };
}

async function handleSaveTab({ tabId, url, translatorId, selectedIds, targetId, saveSnapshot }) {
  const auth = await getStoredAuth();
  if (!auth?.token) {
    return { ok: false, unauthorized: true, error: "尚未与 Gotero 配对" };
  }

  let targetTabId = tabId;
  let targetUrl = url;
  if (!targetTabId) {
    const active = await getActiveTab();
    targetTabId = active?.id;
    targetUrl = targetUrl || active?.url;
  }
  if (!targetTabId) {
    return { ok: false, error: "未找到当前标签页" };
  }

  const files = [];
  if (translatorId) {
    const index = await loadTranslatorIndex();
    const entry = index.find((e) => e.id === translatorId);
    if (entry) files.push(`translators/${entry.file}`);
  }
  await ensureTabScripts(targetTabId, files);

  const captured = await runExecTaskInTab(targetTabId, {
    action: "execute",
    translatorId: translatorId || "",
    selectedIds: selectedIds || null,
    saveSnapshot: Boolean(saveSnapshot),
  });

  const snapshotHtml = captured?.snapshot?.html || "";

  try {
    if (captured?.mode === "items" && Array.isArray(captured.items) && captured.items.length > 0) {
      const pageUrl = captured?.url || targetUrl || "";
      const { items: enriched, stats } = await enrichItemsWithAttachments(captured.items, {
        pageUrl,
        fetchImpl: globalThis.fetch,
        fetchInTab: (attUrl) => fetchAttachmentInTab(targetTabId, attUrl),
        withRefererRule,
      });
      const res = await client.saveItems(auth.token, {
        target: targetId || "",
        items: enriched,
        snapshot: snapshotHtml,
      });
      return {
        ok: true,
        count: res?.items?.length || enriched.length,
        attachmentsRequested: stats.requested,
        attachmentsSaved: stats.saved,
        attachmentsFailed: stats.failed,
        result: res,
      };
    }

    const res = await client.capture(auth.token, {
      url: captured?.url || targetUrl,
      title: captured?.title || "",
      html: captured?.html || "",
      target: targetId || "",
      saveSnapshot: Boolean(saveSnapshot),
      snapshot: snapshotHtml,
    });
    return { ok: true, count: res?.items?.length || 1, result: res };
  } catch (err) {
    if (err instanceof GoteroUnauthorizedError) {
      await clearStoredAuth();
      return { ok: false, unauthorized: true, error: err.message };
    }
    return { ok: false, error: err?.message || "保存失败" };
  }
}

async function handleProxyFetch({ url, options = {} }) {
  const method = (options.method || "GET").toUpperCase();
  let referer = "";
  let cleanHeaders;
  if (options.headers && typeof options.headers === "object") {
    cleanHeaders = {};
    for (const [k, v] of Object.entries(options.headers)) {
      if (k.toLowerCase() === "referer") {
        referer = String(v || "");
      } else {
        cleanHeaders[k] = v;
      }
    }
    if (Object.keys(cleanHeaders).length === 0) {
      cleanHeaders = undefined;
    }
  }

  const doFetch = () =>
    fetch(url, {
      method,
      headers: cleanHeaders,
      body: method === "GET" || method === "HEAD" ? undefined : options.body,
      credentials: "include",
    });

  const res = referer ? await withRefererRule(url, referer, doFetch) : await doFetch();
  const buf = await res.arrayBuffer();
  const contentType = res.headers.get("content-type") || "";
  const text = decodeBuffer(buf, contentType, options.responseCharset);
  return {
    status: res.status,
    responseURL: res.url || url,
    headers: headersToObject(res.headers),
    body: text,
    responseText: text,
  };
}

async function handleImportBridge({ payload }, sender) {
  const auth = await getStoredAuth();
  if (!auth?.token) {
    throw new GoteroUnauthorizedError();
  }
  return client.importData(auth.token, {
    data: payload?.data || "",
    url: sender?.tab?.url || "",
    dryRun: true,
  });
}

async function handleEnsureTranslator({ translatorID }, sender) {
  const tabId = sender?.tab?.id;
  if (!tabId || !translatorID) return false;
  const index = await loadTranslatorIndex();
  const entry = index.find((e) => e.id === translatorID);
  if (!entry) return false;
  await executeScriptFiles(tabId, [`translators/${entry.file}`]);
  return true;
}

const api = getExtApi();
if (api?.runtime?.onMessage) {
  api.runtime.onMessage.addListener((msg, sender, sendResponse) => {
    const run = async () => {
      switch (msg?.type) {
        case "GOTERO_GET_STATUS":
          return handleGetStatus();
        case "GOTERO_PAIR_START":
          return handlePairStart();
        case "GOTERO_PAIR_POLL":
          return handlePairPoll(msg);
        case "GOTERO_DISCONNECT":
          await clearStoredAuth();
          return { ok: true };
        case "GOTERO_DETECT_TAB":
          return handleDetectTab(msg);
        case "GOTERO_SAVE_TAB":
          return handleSaveTab(msg);
        case "GOTERO_PROXY_FETCH":
          return handleProxyFetch(msg);
        case "GOTERO_IMPORT_BRIDGE":
          return handleImportBridge(msg, sender);
        case "GOTERO_ENSURE_TRANSLATOR":
          return handleEnsureTranslator(msg, sender);
        default:
          return { error: `未知消息类型: ${msg?.type}` };
      }
    };

    run()
      .then((res) => sendResponse(res))
      .catch((err) => sendResponse({ ok: false, error: err?.message || String(err) }));
    return true;
  });
}
