//go:build mygo_v0_pending

package app

const nodeDOMShim = `
(function () {
  function findTagEnd(s, i) {
    var q = null;
    for (var j = i + 1; j < s.length; j++) {
      var c = s[j];
      if (q) { if (c === q) q = null; }
      else if (c === '"' || c === "'") q = c;
      else if (c === ">") return j;
    }
    return s.length;
  }
  function decode(s) {
    return s.replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"')
      .replace(/&apos;/g, "'").replace(/&#(\d+);/g, function (m, d) { return String.fromCharCode(+d); })
      .replace(/&amp;/g, "&");
  }
  function makeElement(name, attrList, nsMap) {
    var prefix = name.indexOf(":") >= 0 ? name.split(":")[0] : "";
    var local = name.indexOf(":") >= 0 ? name.split(":")[1] : name;
    var attrs = [];
    for (var i = 0; i < attrList.length; i++) {
      var raw = attrList[i];
      if (raw.name === "xmlns" || raw.name.indexOf("xmlns:") === 0) continue;
      var ap = raw.name.indexOf(":") >= 0 ? raw.name.split(":")[0] : "";
      attrs.push({
        nodeType: 2,
        nodeName: raw.name,
        prefix: ap,
        localName: raw.name.indexOf(":") >= 0 ? raw.name.split(":")[1] : raw.name,
        namespaceURI: nsMap[ap] || null,
        nodeValue: decode(raw.value)
      });
    }
    var el = {
      nodeType: 1,
      nodeName: name,
      localName: local,
      namespaceURI: nsMap[prefix] || null,
      childNodes: [],
      attributes: attrs
    };
    el.getAttributeNode = function (n) {
      for (var i = 0; i < attrs.length; i++) if (attrs[i].nodeName === n) return attrs[i];
      return null;
    };
    el.removeAttributeNode = function (a) {
      for (var i = 0; i < attrs.length; i++) if (attrs[i] === a) { attrs.splice(i, 1); return a; }
      return null;
    };
    el.removeAttribute = function (n) {
      for (var i = 0; i < attrs.length; i++) if (attrs[i].nodeName === n) { attrs.splice(i, 1); return; }
    };
    return el;
  }
  function parse(text) {
    var doc = { nodeType: 9, childNodes: [] };
    doc.getElementsByTagName = function () { return []; };
    var stack = [doc];
    var nsStack = [{ xml: "http://www.w3.org/XML/1998/namespace" }];
    var i = 0;
    while (i < text.length) {
      var lt = text.indexOf("<", i);
      if (lt < 0) {
        if (i < text.length) stack[stack.length - 1].childNodes.push({ nodeType: 3, nodeValue: decode(text.slice(i)), childNodes: [] });
        break;
      }
      if (lt > i) stack[stack.length - 1].childNodes.push({ nodeType: 3, nodeValue: decode(text.slice(i, lt)), childNodes: [] });
      if (text.startsWith("<!--", lt)) { i = text.indexOf("-->", lt) + 3; continue; }
      if (text.startsWith("<?", lt)) { i = text.indexOf("?>", lt) + 2; continue; }
      if (text.startsWith("<!", lt)) { i = text.indexOf(">", lt) + 1; continue; }
      if (text[lt + 1] === "/") { stack.pop(); nsStack.pop(); i = text.indexOf(">", lt) + 1; continue; }
      var end = findTagEnd(text, lt);
      var raw = text.slice(lt + 1, end);
      i = end + 1;
      var selfClose = /\/\s*$/.test(raw);
      if (selfClose) raw = raw.replace(/\/\s*$/, "");
      var m = /^([^\s]+)/.exec(raw);
      var name = m[1];
      var rest = raw.slice(name.length);
      var list = [];
      var re = /([^\s=]+)\s*=\s*("([^"]*)"|'([^']*)')/g, am;
      while ((am = re.exec(rest))) list.push({ name: am[1], value: am[3] !== undefined ? am[3] : am[4] });
      var nsMap = Object.assign({}, nsStack[nsStack.length - 1]);
      for (var k = 0; k < list.length; k++) {
        if (list[k].name === "xmlns") nsMap[""] = list[k].value;
        else if (list[k].name.indexOf("xmlns:") === 0) nsMap[list[k].name.slice(6)] = list[k].value;
      }
      var el = makeElement(name, list, nsMap);
      stack[stack.length - 1].childNodes.push(el);
      if (!selfClose) { stack.push(el); nsStack.push(nsMap); }
    }
    return doc;
  }
  globalThis.DOMParser = function () {};
  globalThis.DOMParser.prototype.parseFromString = function (text) { return parse(text); };
})();
`
