// Gotero 本地抓取协议客户端（对齐 internal/connector/capture_*.go，默认端口 http://127.0.0.1:23129）

import { storageGet, storageSet, storageRemove } from "./browser.js";

export const DEFAULT_ENDPOINT = "http://127.0.0.1:23129";
export const STORAGE_KEY_AUTH = "gotero_capture_auth";

export class GoteroOfflineError extends Error {
  constructor(message = "未连接到 Gotero 桌面端") {
    super(message);
    this.name = "GoteroOfflineError";
  }
}

export class GoteroUnauthorizedError extends Error {
  constructor(message = "配对凭据已失效，请重新配对") {
    super(message);
    this.name = "GoteroUnauthorizedError";
  }
}

export class GoteroApiError extends Error {
  constructor(status, message) {
    super(message || `请求失败（${status}）`);
    this.name = "GoteroApiError";
    this.status = status;
  }
}

export async function getStoredAuth() {
  const data = await storageGet([STORAGE_KEY_AUTH]);
  return data?.[STORAGE_KEY_AUTH] || null;
}

export async function setStoredAuth(auth) {
  await storageSet({ [STORAGE_KEY_AUTH]: auth });
}

export async function clearStoredAuth() {
  await storageRemove([STORAGE_KEY_AUTH]);
}

export function createGoteroClient({ endpoint = DEFAULT_ENDPOINT, fetchImpl = globalThis.fetch } = {}) {
  async function requestJson(path, { method = "GET", token = "", body = undefined, timeoutMs = 8000 } = {}) {
    const controller = typeof AbortController !== "undefined" ? new AbortController() : null;
    const timer = controller ? setTimeout(() => controller.abort(), timeoutMs) : null;
    const headers = {
      Accept: "application/json",
    };
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
    let payload;
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      payload = JSON.stringify(body);
    }

    let res;
    try {
      res = await fetchImpl(`${endpoint}${path}`, {
        method,
        headers,
        body: payload,
        signal: controller ? controller.signal : undefined,
      });
    } catch (err) {
      throw new GoteroOfflineError(err?.message || "无法连接 Gotero 本地服务");
    } finally {
      if (timer) clearTimeout(timer);
    }

    const rawText = await res.text();
    let parsed = null;
    if (rawText) {
      try {
        parsed = JSON.parse(rawText);
      } catch {
        parsed = { raw: rawText };
      }
    }

    if (res.status === 401 || res.status === 403) {
      throw new GoteroUnauthorizedError(parsed?.error || parsed?.message);
    }
    if (!res.ok) {
      throw new GoteroApiError(res.status, parsed?.error || parsed?.message || rawText);
    }
    return parsed || {};
  }

  return {
    endpoint,

    async ping(token = "") {
      return requestJson("/gotero/v1/ping", { method: "GET", token, timeoutMs: 3000 });
    },

    async startPairing({ browser = "chrome", clientName = "Gotero 抓取" } = {}) {
      return requestJson("/gotero/v1/pair/start", {
        method: "POST",
        body: { browser, clientName },
      });
    },

    async getPairingStatus(pairID) {
      const qs = encodeURIComponent(pairID);
      return requestJson(`/gotero/v1/pair/status?id=${qs}`, { method: "GET" });
    },

    async getTargets(token) {
      return requestJson("/gotero/v1/targets", { method: "GET", token });
    },

    async importData(token, { data, url = "", dryRun = true }) {
      return requestJson("/gotero/v1/import", {
        method: "POST",
        token,
        body: { data, url, dryRun },
        timeoutMs: 30000,
      });
    },

    async saveItems(token, { target = "", items = [], attachments = [], snapshot = "", tags = [], note = "" }) {
      return requestJson("/gotero/v1/save", {
        method: "POST",
        token,
        body: { target, items, attachments, snapshot, tags, note },
        timeoutMs: 60000,
      });
    },

    async capture(token, { url, html = "", title = "", target = "", saveSnapshot = false, snapshot = "", tags = [], note = "", attachments = [] }) {
      return requestJson("/gotero/v1/capture", {
        method: "POST",
        token,
        body: { url, html, title, target, saveSnapshot, snapshot, tags, note, attachments },
        timeoutMs: 60000,
      });
    },
  };
}
