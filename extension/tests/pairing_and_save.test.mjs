import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import {
  createGoteroClient,
  GoteroOfflineError,
  GoteroUnauthorizedError,
} from "../src/common/api.js";

function startMockGoteroServer() {
  let pairCounter = 0;
  let pollCounter = 0;
  const activePairs = new Map();
  const validToken = "tok_test_gotero_23129";
  const receivedSaves = [];
  const receivedCaptures = [];
  const receivedImports = [];

  const server = http.createServer(async (req, res) => {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const bodyText = Buffer.concat(chunks).toString("utf8");
    const body = bodyText ? JSON.parse(bodyText) : null;
    const reqUrl = new URL(req.url, "http://127.0.0.1:23129");

    const sendJson = (status, obj) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(obj));
    };

    if (req.method === "POST" && reqUrl.pathname === "/gotero/v1/pair/start") {
      pairCounter++;
      const pairID = `pair_${pairCounter}`;
      const code = "4829";
      activePairs.set(pairID, { code, browser: body?.browser || "chrome" });
      pollCounter = 0;
      return sendJson(201, { pairID, code, status: "pending", expiresIn: 300 });
    }

    if (req.method === "GET" && reqUrl.pathname === "/gotero/v1/pair/status") {
      const pairID = reqUrl.searchParams.get("id");
      if (!activePairs.has(pairID)) {
        return sendJson(404, { error: "PAIRING_NOT_FOUND" });
      }
      pollCounter++;
      if (pollCounter === 1) {
        return sendJson(200, { pairID, status: "pending", expiresIn: 298 });
      }
      return sendJson(200, { pairID, status: "approved", token: validToken, clientID: "c_01" });
    }

    // 其余路由严格按 WP-3a 要求校验 Bearer token
    const auth = req.headers.authorization || "";
    if (auth !== `Bearer ${validToken}`) {
      return sendJson(401, { error: "UNAUTHORIZED" });
    }

    if (req.method === "GET" && reqUrl.pathname === "/gotero/v1/ping") {
      return sendJson(200, { ok: true, version: "10.0.7", apiVersion: 1, paired: true });
    }

    if (req.method === "GET" && reqUrl.pathname === "/gotero/v1/targets") {
      return sendJson(200, {
        selected: { id: "C2", libraryID: 1, name: "论文精读" },
        targets: [
          { id: "L1", libraryID: 1, name: "我的文库", type: "library", level: 0, filesEditable: true },
          { id: "C1", libraryID: 1, name: "深度学习", type: "collection", level: 1, filesEditable: true },
          { id: "C2", libraryID: 1, name: "论文精读", type: "collection", level: 2, filesEditable: true },
        ],
      });
    }

    if (req.method === "POST" && reqUrl.pathname === "/gotero/v1/import") {
      receivedImports.push(body);
      return sendJson(200, {
        items: [
          {
            itemType: "journalArticle",
            title: "Attention Is All You Need",
            creators: [{ firstName: "Ashish", lastName: "Vaswani", creatorType: "author" }],
            date: "2017",
          },
        ],
      });
    }

    if (req.method === "POST" && reqUrl.pathname === "/gotero/v1/save") {
      receivedSaves.push(body);
      return sendJson(201, { items: body?.items || [], target: body?.target || "L1" });
    }

    if (req.method === "POST" && reqUrl.pathname === "/gotero/v1/capture") {
      receivedCaptures.push(body);
      return sendJson(201, { items: [{ key: "WEB001", data: { title: body?.title || body?.url } }], target: body?.target || "L1" });
    }

    return sendJson(404, { error: "NOT_FOUND" });
  });

  return new Promise((resolve) => {
    server.listen(0, "127.0.0.1", () => {
      const addr = server.address();
      resolve({
        endpoint: `http://127.0.0.1:${addr.port}`,
        validToken,
        receivedSaves,
        receivedCaptures,
        receivedImports,
        close: () => new Promise((r) => server.close(r)),
      });
    });
  });
}

test("23129 协议（对齐 WP-3a）：未连接报错、4 位码配对、/targets、/import dryRun、/save 与 /capture", async () => {
  const deadClient = createGoteroClient({ endpoint: "http://127.0.0.1:1" });
  await assert.rejects(() => deadClient.ping(), GoteroOfflineError);

  const mock = await startMockGoteroServer();
  try {
    const client = createGoteroClient({ endpoint: mock.endpoint });

    // 未带 token 调 ping 返回 401 -> 证明 Gotero 正在运行但未配对
    await assert.rejects(() => client.ping(""), GoteroUnauthorizedError);

    // 4 位配对码发起与轮询（?id=<pairID>）
    const start = await client.startPairing({ browser: "firefox" });
    assert.equal(start.code, "4829");
    assert.ok(start.pairID);

    const status1 = await client.getPairingStatus(start.pairID);
    assert.equal(status1.status, "pending");

    const status2 = await client.getPairingStatus(start.pairID);
    assert.equal(status2.status, "approved");
    assert.equal(status2.token, mock.validToken);

    // 携带 token 调 ping 成功
    const pingRes = await client.ping(status2.token);
    assert.equal(pingRes.ok, true);
    assert.equal(pingRes.paired, true);

    // 获取分类列表（/gotero/v1/targets）
    const targetsRes = await client.getTargets(status2.token);
    assert.equal(targetsRes.selected.id, "C2");
    assert.equal(targetsRes.targets.length, 3);

    // 二次格式 /gotero/v1/import (dryRun: true)
    const imported = await client.importData(status2.token, {
      data: "@inproceedings{vaswani2017, title={Attention Is All You Need}}",
      url: "https://arxiv.org/abs/1706.03762",
      dryRun: true,
    });
    assert.equal(imported.items.length, 1);
    assert.equal(imported.items[0].title, "Attention Is All You Need");

    // 单条与多条结构化文献走 /gotero/v1/save
    const saveSingle = await client.saveItems(status2.token, {
      target: "C2",
      snapshot: "<!DOCTYPE html><html><body>ok</body></html>",
      items: imported.items,
    });
    assert.equal(saveSingle.target, "C2");

    const saveMulti = await client.saveItems(status2.token, {
      target: "C1",
      items: [
        { itemType: "journalArticle", title: "Paper A" },
        { itemType: "journalArticle", title: "Paper B" },
      ],
    });
    assert.equal(saveMulti.items.length, 2);

    // 无匹配规则兜底走 /gotero/v1/capture
    const capFallback = await client.capture(status2.token, {
      url: "https://example.org/note",
      title: "Example Note",
      target: "L1",
      saveSnapshot: true,
      snapshot: "<!DOCTYPE html><html><body><h1>Example Note</h1></body></html>",
      html: "<html><body><h1>Example Note</h1></body></html>",
    });
    assert.equal(capFallback.target, "L1");

    assert.equal(mock.receivedImports.length, 1);
    assert.equal(mock.receivedImports[0].dryRun, true);
    assert.equal(mock.receivedSaves.length, 2);
    assert.equal(mock.receivedCaptures.length, 1);
  } finally {
    await mock.close();
  }
});
