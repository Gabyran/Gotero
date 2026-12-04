import test from "node:test";
import assert from "node:assert/strict";
import {
  buildRefererDomains,
  detectAttachmentMimeFromBytes,
  downloadAttachmentWithCookies,
  enrichItemsWithAttachments,
  extractHtmlRedirectUrl,
  guessFilename,
  parseContentDispositionFilename,
} from "../src/common/attachments.js";

function bytesFromAscii(str) {
  return new Uint8Array(Array.from(str, (ch) => ch.charCodeAt(0)));
}

function makeResponse({ ok = true, status = 200, url = "", headers = {}, body = new Uint8Array() }) {
  const lower = new Map(Object.entries(headers).map(([k, v]) => [k.toLowerCase(), v]));
  const arr = body instanceof Uint8Array ? body : new TextEncoder().encode(String(body));
  return {
    ok,
    status,
    url,
    headers: {
      get: (name) => lower.get(String(name).toLowerCase()) || null,
    },
    async arrayBuffer() {
      return arr.buffer.slice(arr.byteOffset, arr.byteOffset + arr.byteLength);
    },
  };
}

test("parseContentDispositionFilename 解析 RFC5987 中文与普通文件名", () => {
  assert.equal(
    parseContentDispositionFilename("attachment; filename*=UTF-8''%E5%9F%BA%E4%BA%8E%E7%9F%A5%E7%BD%91.pdf"),
    "基于知网.pdf"
  );
  assert.equal(
    parseContentDispositionFilename('attachment; filename="paper_2026.caj"'),
    "paper_2026.caj"
  );
  assert.equal(parseContentDispositionFilename(""), "");
});

test("guessFilename 忽略 download.aspx 等动态路径并优先使用 Content-Disposition 或文章标题", () => {
  assert.equal(
    guessFilename({
      url: "https://kns.cnki.net/kcms/download.aspx?filename=TEST001",
      itemTitle: "大语言模型文献计量分析",
      attTitle: "Full Text PDF",
      mimeType: "application/pdf",
    }),
    "大语言模型文献计量分析.pdf"
  );
  assert.equal(
    guessFilename({
      url: "https://bar.cnki.net/bar/download/order?id=abc",
      contentDisposition: "attachment; filename*=UTF-8''%E6%B5%8B%E8%AF%95%E8%AE%BA%E6%96%87.pdf",
      itemTitle: "备用标题",
      mimeType: "application/pdf",
    }),
    "测试论文.pdf"
  );
  assert.equal(
    guessFilename({
      url: "https://bar.cnki.net/bar/download/order?id=abc",
      itemTitle: "博士学位论文",
      mimeType: "application/caj",
    }),
    "博士学位论文.caj"
  );
});

test("detectAttachmentMimeFromBytes 识别 PDF、CAJ/HN/KDH/C8 与 HTML 登录页", () => {
  assert.equal(detectAttachmentMimeFromBytes(bytesFromAscii("%PDF-1.7\n...")), "application/pdf");
  assert.equal(
    detectAttachmentMimeFromBytes(new Uint8Array([0xef, 0xbb, 0xbf, 0x25, 0x50, 0x44, 0x46, 0x2d])),
    "application/pdf"
  );
  assert.equal(detectAttachmentMimeFromBytes(new Uint8Array([0x43, 0x41, 0x4a, 0x00, 0x01])), "application/caj");
  assert.equal(detectAttachmentMimeFromBytes(bytesFromAscii("HN\x00\x01")), "application/caj");
  assert.equal(detectAttachmentMimeFromBytes(new Uint8Array([0xc8, 0x00, 0x01, 0x02])), "application/caj");
  assert.equal(detectAttachmentMimeFromBytes(bytesFromAscii("KDH \x01\x02")), "application/caj");
  assert.equal(detectAttachmentMimeFromBytes(bytesFromAscii("<!DOCTYPE html><html><body>登录</body></html>")), "text/html");
});

test("buildRefererDomains 为知网跨子域重定向包含 cnki.net", () => {
  const domains = buildRefererDomains(
    "https://bar.cnki.net/bar/download/order?id=1",
    "https://kns.cnki.net/kcms2/article/abstract?v=abc"
  );
  assert.ok(domains.includes("bar.cnki.net"));
  assert.ok(domains.includes("kns.cnki.net"));
  assert.ok(domains.includes("cnki.net"));
});

test("extractHtmlRedirectUrl 提取下载中转跳转并忽略登录页", () => {
  assert.equal(
    extractHtmlRedirectUrl(
      '<meta http-equiv="refresh" content="0;url=https://ch.cnki.net/file/paper.pdf">',
      "https://bar.cnki.net/bar/download/order?id=1"
    ),
    "https://ch.cnki.net/file/paper.pdf"
  );
  assert.equal(
    extractHtmlRedirectUrl(
      '<script>window.location.href="https://login.cnki.net/login?back=1";</script>',
      "https://bar.cnki.net/bar/download/order?id=1"
    ),
    ""
  );
});

test("downloadAttachmentWithCookies：知网跨子域 PDF 下载携带 Referer、按魔数识别并解析中文文件名", async () => {
  const pdfBytes = bytesFromAscii("%PDF-1.7\n%CNKI PDF content\n");
  let refererApplied = null;

  const file = await downloadAttachmentWithCookies(
    {
      title: "Full Text PDF",
      mimeType: "application/pdf",
      url: "https://bar.cnki.net/bar/download/order?id=xyz",
    },
    {
      pageUrl: "https://kns.cnki.net/kcms2/article/abstract?v=12-QoRTU8",
      itemTitle: "测试知网文章",
      async withRefererRule(targetUrl, pageUrl, fn) {
        refererApplied = { targetUrl, pageUrl };
        return fn();
      },
      async fetchImpl(reqUrl, init) {
        assert.equal(reqUrl, "https://bar.cnki.net/bar/download/order?id=xyz");
        assert.equal(init.credentials, "include");
        return makeResponse({
          url: "https://ch.cnki.net/download/stream",
          headers: {
            "content-type": "application/octet-stream",
            "content-disposition": "attachment; filename*=UTF-8''%E6%B5%8B%E8%AF%95%E7%9F%A5%E7%BD%91%E6%96%87%E7%AB%A0.pdf",
          },
          body: pdfBytes,
        });
      },
    }
  );

  assert.ok(refererApplied);
  assert.equal(refererApplied.pageUrl, "https://kns.cnki.net/kcms2/article/abstract?v=12-QoRTU8");
  assert.ok(file);
  assert.equal(file.contentType, "application/pdf");
  assert.equal(file.filename, "测试知网文章.pdf");
  assert.equal(Buffer.from(file.dataBase64, "base64").toString("utf8"), "%PDF-1.7\n%CNKI PDF content\n");
});

test("downloadAttachmentWithCookies：同源优先走标签页上下文下载，跨域重定向失败时平滑回退后台下载", async () => {
  const pdfBytes = bytesFromAscii("%PDF-1.5\nbody");
  let tabTried = 0;
  let bgTried = 0;

  const file = await downloadAttachmentWithCookies(
    {
      title: "Full Text PDF",
      mimeType: "application/pdf",
      url: "https://kns.cnki.net/kcms2/article/download?filename=TEST",
    },
    {
      pageUrl: "https://kns.cnki.net/kcms2/article/abstract?v=abc",
      itemTitle: "同源论文",
      async fetchInTab() {
        tabTried++;
        return null; // 模拟 302 跨域触发 CORS 失败
      },
      async fetchImpl() {
        bgTried++;
        return makeResponse({
          url: "https://bar.cnki.net/bar/download/order?id=1",
          headers: { "content-type": "application/pdf" },
          body: pdfBytes,
        });
      },
    }
  );

  assert.equal(tabTried, 1);
  assert.equal(bgTried, 1);
  assert.ok(file);
  assert.equal(file.filename, "同源论文.pdf");
});

test("downloadAttachmentWithCookies：拦截 HTML 验证码页并自动回退到 CAJ 附件链接", async () => {
  const cajBytes = new Uint8Array([0x43, 0x41, 0x4a, 0x00, 0x10, 0x20, 0x30]);

  const file = await downloadAttachmentWithCookies(
    {
      title: "Full Text PDF",
      mimeType: "application/pdf",
      url: "https://bar.cnki.net/bar/download/order?type=pdf",
      fallbackUrl: "https://bar.cnki.net/bar/download/order?type=caj",
      fallbackMimeType: "application/caj",
      fallbackTitle: "Full Text CAJ",
    },
    {
      pageUrl: "https://kns.cnki.net/kcms2/article/abstract?v=abc",
      itemTitle: "知网硕博论文",
      async fetchImpl(reqUrl) {
        if (reqUrl.includes("type=pdf")) {
          return makeResponse({
            url: reqUrl,
            headers: { "content-type": "text/html; charset=utf-8" },
            body: "<!DOCTYPE html><html><body>请完成安全验证</body></html>",
          });
        }
        return makeResponse({
          url: reqUrl,
          headers: { "content-type": "application/octet-stream" },
          body: cajBytes,
        });
      },
    }
  );

  assert.ok(file);
  assert.equal(file.contentType, "application/caj");
  assert.equal(file.filename, "知网硕博论文.caj");
  assert.equal(file.title, "Full Text CAJ");
});

test("downloadAttachmentWithCookies：HTML 拦截同样保护 CAJ 附件不存成伪造文件", async () => {
  const file = await downloadAttachmentWithCookies(
    {
      title: "Full Text CAJ",
      mimeType: "application/caj",
      url: "https://bar.cnki.net/bar/download/order?type=caj",
    },
    {
      pageUrl: "https://kns.cnki.net/kcms2/article/abstract?v=abc",
      async fetchImpl(reqUrl) {
        return makeResponse({
          url: reqUrl,
          headers: { "content-type": "application/octet-stream" },
          body: "<html><body>请先登录知网账号</body></html>",
        });
      },
    }
  );

  assert.equal(file, null);
});

test("downloadAttachmentWithCookies：跟随单跳下载中转 HTML 获取真实 PDF", async () => {
  const pdfBytes = bytesFromAscii("%PDF-1.6\nredirected");
  const visited = [];

  const file = await downloadAttachmentWithCookies(
    {
      title: "Full Text PDF",
      mimeType: "application/pdf",
      url: "https://bar.cnki.net/bar/download/order?step=1",
    },
    {
      pageUrl: "https://kns.cnki.net/kcms2/article/abstract?v=abc",
      itemTitle: "中转PDF",
      async fetchImpl(reqUrl) {
        visited.push(reqUrl);
        if (reqUrl.includes("step=1")) {
          return makeResponse({
            url: reqUrl,
            headers: { "content-type": "text/html" },
            body: '<meta http-equiv="refresh" content="0;url=https://ch.cnki.net/files/real.pdf">',
          });
        }
        return makeResponse({
          url: reqUrl,
          headers: { "content-type": "application/pdf" },
          body: pdfBytes,
        });
      },
    }
  );

  assert.deepEqual(visited, [
    "https://bar.cnki.net/bar/download/order?step=1",
    "https://ch.cnki.net/files/real.pdf",
  ]);
  assert.ok(file);
  assert.equal(file.filename, "real.pdf");
});

test("enrichItemsWithAttachments 统计成功与失败附件数量且不回传空附件占位", async () => {
  const pdfBytes = bytesFromAscii("%PDF-1.7\nreal");
  const { items, stats } = await enrichItemsWithAttachments(
    [
      {
        title: "论文 A",
        url: "https://kns.cnki.net/kcms2/article/abstract?v=a",
        attachments: [
          { title: "Full Text PDF", mimeType: "application/pdf", url: "https://bar.cnki.net/ok.pdf" },
          { title: "Snapshot", snapshot: true, mimeType: "text/html" },
        ],
      },
      {
        title: "论文 B",
        url: "https://kns.cnki.net/kcms2/article/abstract?v=b",
        attachments: [
          { title: "Full Text PDF", mimeType: "application/pdf", url: "https://bar.cnki.net/fail.pdf" },
        ],
      },
    ],
    {
      async fetchImpl(reqUrl) {
        if (reqUrl.includes("ok.pdf")) {
          return makeResponse({ url: reqUrl, headers: { "content-type": "application/pdf" }, body: pdfBytes });
        }
        return makeResponse({ ok: false, status: 403, url: reqUrl });
      },
    }
  );

  assert.deepEqual(stats, { requested: 2, saved: 1, failed: 1 });
  assert.equal(items[0].attachments.length, 1);
  assert.ok(items[0].attachments[0].dataBase64);
  assert.equal(items[1].attachments.length, 0);
});
