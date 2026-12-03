package xpi

import (
	"strings"
	"testing"
)

func evalJSON(t *testing.T, p *Plugin, code string) string {
	t.Helper()
	return evalString(t, p, "JSON.stringify("+code+")")
}

func TestDOMSelectors(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var root = document.createXULElement("vbox");
		root.id = "a";
		root.className = "box main";
		root.innerHTML =
			'<html:div class="x y" data-k="v1"><label for="q">t</label></html:div>' +
			'<checkbox id="c1" disabled="true" checked="true"/><checkbox id="c2"/>';
		return {
			tag: root.tagName,
			kids: root.children.length,
			htmlTag: root.children[0].tagName,
			byId: root.querySelector("#c1") !== null,
			byClass: root.querySelector(".x.y") !== null,
			descendant: root.querySelector("vbox label") !== null,
			childComb: root.querySelector("vbox > checkbox") !== null,
			attrPresent: root.querySelector("[disabled]") !== null,
			attrEq: root.querySelector('[data-k="v1"]') !== null,
			attrPrefix: root.querySelector('[data-k^="v"]') !== null,
			attrSuffix: root.querySelector('[for$="q"]') !== null,
			attrContains: root.querySelector('[data-k*="1"]') !== null,
			comma: root.querySelectorAll(".x, #c2").length,
			not: root.querySelectorAll("checkbox:not(#c1)").length,
			firstChild: root.children[0].matches(":first-child") && !root.children[1].matches(":first-child"),
			labelFirst: root.querySelector("label:first-child") !== null,
			lastChild: root.querySelector("checkbox:last-child").id,
			checked: root.querySelector("checkbox:checked").id,
			disabled: root.querySelector("checkbox:disabled").id,
			matches: root.children[1].matches("[disabled]"),
			closest: root.children[0].querySelector("label").closest("vbox").id,
			byTagName: root.getElementsByTagName("LABEL").length,
			byClassName: root.getElementsByClassName("y").length,
			forEach: typeof root.querySelectorAll("checkbox").forEach
		};
	})()`)
	for _, want := range []string{
		`"tag":"vbox"`,
		`"kids":3`,
		`"htmlTag":"DIV"`,
		`"byId":true`,
		`"byClass":true`,
		`"descendant":true`,
		`"childComb":true`,
		`"attrPresent":true`,
		`"attrEq":true`,
		`"attrPrefix":true`,
		`"attrSuffix":true`,
		`"attrContains":true`,
		`"comma":2`,
		`"not":1`,
		`"firstChild":true`,
		`"labelFirst":true`,
		`"lastChild":"c2"`,
		`"checked":"c1"`,
		`"disabled":"c1"`,
		`"matches":true`,
		`"closest":"a"`,
		`"byTagName":1`,
		`"byClassName":1`,
		`"forEach":"function"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestDOMTextAndHTML(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var d = document.createElement("div");
		d.innerHTML = "<vbox>hello <label>world</label><span>tail</span></vbox>";
		var root = d.firstChild;
		var before = root.textContent;
		root.textContent = "replaced";
		var after = {
			text: root.textContent,
			kids: root.childNodes.length,
			kind: root.firstChild.nodeType,
			inner: root.innerHTML,
			outer: root.outerHTML
		};
		root.innerHTML = '<label value="v">x</label><html:div>y</html:div>';
		after.rebuilt = root.children.length;
		after.htmlish = root.children[1].tagName;
		after.serialized = root.innerHTML;
		root.insertAdjacentHTML("beforeend", "<span>z</span>");
		after.adjacent = root.lastChild.localName;
		return { before: before, after: after };
	})()`)
	for _, want := range []string{
		`"before":"hello worldtail"`,
		`"text":"replaced"`,
		`"kids":1`,
		`"kind":3`,
		`"inner":"replaced"`,
		`"outer":"<vbox>replaced</vbox>"`,
		`"rebuilt":2`,
		`"htmlish":"DIV"`,
		`"serialized":"<label value=\"v\">x</label><html:div>y</html:div>"`,
		`"adjacent":"span"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestDOMEvents(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var d = document.createElement("div");
		d.innerHTML = '<vbox id="root"><button id="b" oncommand="globalThis.inlineRan=(globalThis.inlineRan||0)+1"/></vbox>';
		var root = d.firstChild;
		var b = root.children[0];
		var log = [];
		root.addEventListener("command", function (e) { log.push("root:" + e.type + ":" + (e.target === b)); });
		b.addEventListener("command", function (e) { log.push("b:" + e.type); });
		b.click();
		var once = 0;
		b.addEventListener("ping", function () { once++; }, { once: true });
		b.dispatchEvent(new Event("ping"));
		b.dispatchEvent(new Event("ping"));
		var stopped = [];
		var inner = d.ownerDocument.createElement("span");
		inner.addEventListener("custom", function (e) { stopped.push("inner"); e.stopPropagation(); });
		b.addEventListener("custom", function () { stopped.push("outer"); });
		var ev = new Event("custom", { bubbles: true, detail: 7 });
		inner.appendChild(inner.ownerDocument.createElement("em"));
		b.appendChild(inner);
		inner.firstChild.dispatchEvent(ev);
		var obj = { handleEvent: function (e) { log.push("handleEvent:" + e.type); } };
		b.addEventListener("handled", obj);
		b.dispatchEvent(new Event("handled"));
		var prevented = false;
		var c = b.ownerDocument.createElement("div");
		c.addEventListener("go", function (e) { e.preventDefault(); });
		var res = c.dispatchEvent(new Event("go", { cancelable: true }));
		prevented = res === false;
		return { log: log, once: once, stopped: stopped, prevented: prevented, inline: globalThis.inlineRan || 0, detail: ev.detail };
	})()`)
	for _, want := range []string{
		`"log":["b:command","root:command:true","handleEvent:handled"]`,
		`"once":1`,
		`"stopped":["inner"]`,
		`"prevented":true`,
		`"inline":1`,
		`"detail":7`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestDOMXULAttributeSync(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var box = document.createXULElement("vbox");
		box.hidden = true;
		box.disabled = true;
		box.checked = true;
		box.value = "v";
		box.label = "l";
		box.selected = true;
		var attrs = {
			hidden: box.getAttribute("hidden"),
			disabled: box.getAttribute("disabled"),
			checked: box.getAttribute("checked"),
			value: box.getAttribute("value"),
			label: box.getAttribute("label"),
			selected: box.getAttribute("selected")
		};
		box.setAttribute("hidden", "false");
		box.setAttribute("checked", "true");
		var props = { hidden: box.hidden, checked: box.checked };
		box.id = "ident";
		box.className = "a b";
		var list = box.classList;
		list.add("c");
		var cls = box.getAttribute("class");
		var synced = { id: box.getAttribute("id"), cls: cls, has: list.contains("c"), len: list.length, item: list.item(0), value: list.value };
		list.toggle("a", false);
		list.replace("b", "z");
		synced.replaced = box.className;
		box.dataset.foo = "bar";
		var ds = { attr: box.getAttribute("data-foo"), back: box.dataset.foo };
		box.setAttribute("data-other-thing", "1");
		ds.reverse = box.dataset.otherThing;
		var st = box.style;
		st.setProperty("display", "none");
		var stt = { inline: box.getAttribute("style"), got: st.getPropertyValue("display"), prop: st.display };
		st.display = "block";
		stt.again = box.getAttribute("style");
		st.removeProperty("display");
		stt.removed = box.getAttribute("style");
		return { attrs: attrs, props: props, synced: synced, ds: ds, style: stt };
	})()`)
	for _, want := range []string{
		`"hidden":"true"`,
		`"checked":"true"`,
		`"value":"v"`,
		`"label":"l"`,
		`"selected":"true"`,
		`"hidden":false`,
		`"checked":true`,
		`"id":"ident"`,
		`"cls":"a b c"`,
		`"has":true`,
		`"len":3`,
		`"item":"a"`,
		`"value":"a b c"`,
		`"replaced":"z c"`,
		`"attr":"bar"`,
		`"back":"bar"`,
		`"reverse":"1"`,
		`"got":"none"`,
		`"prop":"none"`,
		`"again":"display: block;"`,
		`"removed":null`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestDOMCloneAndTree(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var host = document.createXULElement("vbox");
		host.innerHTML = '<groupbox class="g"><label value="1"/><label value="2"/></groupbox>';
		var group = host.firstChild;
		var deep = group.cloneNode(true);
		var shallow = group.cloneNode(false);
		var replaced = host.replaceChild(document.createElement("hbox"), group);
		var frag = document.createDocumentFragment();
		frag.appendChild(document.createElement("a"));
		frag.appendChild(document.createElement("b"));
		host.appendChild(frag);
		var text = document.createTextNode("t");
		host.firstChild.appendChild(text);
		var info = {
			deepKids: deep.children.length,
			deepClass: deep.getAttribute("class"),
			shallowKids: shallow.children.length,
			replacedTag: replaced.localName,
			fragKids: frag.childNodes.length,
			hostKids: host.children.length,
			textNode: text.nodeType,
			textName: text.nodeName,
			connectedFalse: shallow.isConnected,
			connected: host.isConnected,
			rootKind: host.getRootNode() === host ? 1 : 0,
			contains: host.contains(host.firstChild),
			position: host.compareDocumentPosition(host.firstChild),
			next: host.children[0].nextElementSibling.localName,
			prev: host.children[2].previousElementSibling.localName,
			walked: (function () {
				var w = document.createTreeWalker(host);
				var out = [];
				var n;
				while ((n = w.nextNode())) out.push(n.nodeName);
				return out.join(",");
			})(),
			imported: (function () {
				var d2 = new DOMParser().parseFromString("<vbox><label value=\"i\"/></vbox>", "text/xml");
				var copy = document.importNode(d2.documentElement, true);
				return copy.ownerDocument === document && copy.children.length === 1 && copy.firstChild.getAttribute("value");
			})(),
			adopted: (function () {
				var box = document.createXULElement("vbox");
				var d3 = new DOMParser().parseFromString("<hbox/>", "text/xml");
				var adopt = document.adoptNode(d3.documentElement);
				box.appendChild(adopt);
				return adopt.ownerDocument === document;
			})(),
			comment: document.createComment("c").nodeType
		};
		return info;
	})()`)
	for _, want := range []string{
		`"deepKids":2`,
		`"deepClass":"g"`,
		`"shallowKids":0`,
		`"replacedTag":"groupbox"`,
		`"fragKids":0`,
		`"hostKids":3`,
		`"textNode":3`,
		`"textName":"#text"`,
		`"connectedFalse":false`,
		`"connected":false`,
		`"rootKind":1`,
		`"contains":true`,
		`"position":20`,
		`"next":"a"`,
		`"prev":"a"`,
		`"walked":"HBOX,#text,A,B"`,
		`"imported":"i"`,
		`"adopted":true`,
		`"comment":8`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestDOMDOMParserAndSerializer(t *testing.T) {
	p := startLoopPlugin(t)
	got := evalJSON(t, p, `(function () {
		var parser = new DOMParser();
		var doc = parser.parseFromString('<vbox xmlns:html="http://www.w3.org/1999/xhtml"><html:div id="x">hi</html:div></vbox>', "text/xml");
		var root = doc.documentElement;
		var text = parser.parseFromString("<vbox><label>a</label></vbox>", "text/html");
		var ser = new XMLSerializer();
		return {
			rootTag: root.tagName,
			childTag: root.firstChild.tagName,
			childText: root.firstChild.textContent,
			htmlRoot: text.documentElement.localName,
			htmlKid: text.documentElement.firstChild.tagName,
			serialized: ser.serializeToString(root),
			body: document.body.tagName,
			head: document.head.tagName,
			docEl: document.documentElement.tagName,
			title: document.title,
			missing: document.getElementById("some-unknown-id").tagName
		};
	})()`)
	for _, want := range []string{
		`"rootTag":"vbox"`,
		`"childTag":"DIV"`,
		`"childText":"hi"`,
		`"htmlRoot":"vbox"`,
		`"htmlKid":"LABEL"`,
		`"serialized":"<vbox><html:div id=\"x\">hi</html:div></vbox>"`,
		`"body":"body"`,
		`"head":"head"`,
		`"docEl":"window"`,
		`"title":""`,
		`"missing":"div"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if missing := p.Missing(); len(missing) == 0 || !strings.Contains(strings.Join(missing, ","), "document.getElementById:some-unknown-id") {
		t.Errorf("missing ids = %v", missing)
	}
}
