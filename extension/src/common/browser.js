// Cross-browser WebExtension API adapter (Chrome/Edge MV3 + Firefox WebExtension)

export function getExtApi() {
  return globalThis.browser || globalThis.chrome || null;
}

export function detectBrowserKind() {
  if (typeof navigator !== "undefined" && navigator.userAgent) {
    const ua = navigator.userAgent;
    if (ua.includes("Firefox/")) return "firefox";
    if (ua.includes("Edg/")) return "edge";
    if (ua.includes("Chrome/")) return "chrome";
  }
  return "browser";
}

export async function storageGet(keys) {
  const api = getExtApi();
  if (!api?.storage?.local) return {};
  return api.storage.local.get(keys);
}

export async function storageSet(items) {
  const api = getExtApi();
  if (!api?.storage?.local) return;
  return api.storage.local.set(items);
}

export async function storageRemove(keys) {
  const api = getExtApi();
  if (!api?.storage?.local) return;
  return api.storage.local.remove(keys);
}

export async function getActiveTab() {
  const api = getExtApi();
  if (!api?.tabs?.query) return null;
  const tabs = await api.tabs.query({ active: true, currentWindow: true });
  return tabs[0] || null;
}

export async function executeScriptFiles(tabId, files) {
  const api = getExtApi();
  if (!api?.scripting?.executeScript) {
    throw new Error("当前浏览器不支持脚本注入接口");
  }
  return api.scripting.executeScript({
    target: { tabId },
    files,
  });
}

export async function sendRuntimeMessage(message) {
  const api = getExtApi();
  if (!api?.runtime?.sendMessage) {
    throw new Error("扩展后台通道不可用");
  }
  return api.runtime.sendMessage(message);
}

export function getExtensionURL(relPath) {
  const api = getExtApi();
  if (api?.runtime?.getURL) {
    return api.runtime.getURL(relPath);
  }
  return relPath;
}
