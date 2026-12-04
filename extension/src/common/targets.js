// 目标分类（文库 -> 多级子分类）层级树整理与展示格式化

/**
 * 将后端返回的 targets 整理为带层级、祖先延续标记、子节点标记与完整路径的有序扁平节点列表。
 * 同时兼容带 parentId/parentKey 的新版接口，以及仅提供 level 的旧版接口。
 */
export function buildTargetEntries(targets, defaultLibraryName = "我的文库") {
  const rawList =
    Array.isArray(targets) && targets.length > 0
      ? targets
      : [{ id: "L1", name: defaultLibraryName, type: "library", level: 0 }];

  const hasExplicitParent = rawList.some(
    (t) =>
      t &&
      ((typeof t.parentId === "string" && t.parentId.length > 0) ||
        (typeof t.parentKey === "string" && t.parentKey.length > 0)),
  );

  const roots = hasExplicitParent
    ? buildForestFromParentLinks(rawList, defaultLibraryName)
    : buildForestFromLevels(rawList, defaultLibraryName);

  const entries = [];

  function walk(nodes, level, ancestorHasNext, libraryName, collectionPath, parentId) {
    for (let i = 0; i < nodes.length; i++) {
      const node = nodes[i];
      const isLastSibling = i === nodes.length - 1;
      const name = node.name || defaultLibraryName;
      const isLibrary = level === 0;
      const currentLibraryName = isLibrary ? name : libraryName;
      const currentCollectionPath = isLibrary ? [] : [...collectionPath, name];
      const fullPath = isLibrary
        ? [currentLibraryName]
        : [currentLibraryName, ...currentCollectionPath];
      const hasChildren = node.children.length > 0;

      const entry = {
        id: node.id || "",
        parentId: parentId || "",
        name,
        type: node.type || (isLibrary ? "library" : "collection"),
        level,
        hasChildren,
        isLastSibling,
        ancestorHasNext: level > 1 ? ancestorHasNext.slice() : [],
        collectionPath: currentCollectionPath,
        fullPath,
        pathText: fullPath.join(" / "),
        displayName:
          currentCollectionPath.length > 1
            ? currentCollectionPath.join(" / ")
            : name,
      };
      entry.optionLabel = formatTargetOptionLabel(entry);
      entries.push(entry);

      if (hasChildren) {
        const nextAncestors =
          level === 0 ? [] : [...ancestorHasNext, !isLastSibling];
        walk(
          node.children,
          level + 1,
          nextAncestors,
          currentLibraryName,
          currentCollectionPath,
          entry.id,
        );
      }
    }
  }

  walk(roots, 0, [], defaultLibraryName, [], "");
  return entries;
}

/**
 * 按关键词过滤层级条目，并保留匹配节点的完整祖先链以便看清归属关系。
 */
export function filterTargetEntries(entries, query) {
  const q = String(query || "").trim().toLowerCase();
  if (!q) return entries;

  const byId = new Map();
  for (const e of entries) {
    if (e.id) byId.set(e.id, e);
  }

  const keep = new Set();
  for (const e of entries) {
    const matchName = e.name.toLowerCase().includes(q);
    const matchPath = e.pathText.toLowerCase().includes(q);
    if (matchName || matchPath) {
      let cur = e;
      while (cur) {
        if (keep.has(cur.id)) break;
        keep.add(cur.id);
        cur = cur.parentId ? byId.get(cur.parentId) : null;
      }
    }
  }

  return entries.filter((e) => keep.has(e.id));
}

function buildForestFromParentLinks(rawList, defaultLibraryName) {
  const nodes = rawList.map((raw, idx) => ({
    idx,
    id: raw?.id || "",
    libraryID: raw?.libraryID,
    collectionKey: raw?.collectionKey || "",
    parentId: raw?.parentId || "",
    parentKey: raw?.parentKey || "",
    name: raw?.name || defaultLibraryName,
    type:
      raw?.type ||
      (Number(raw?.level || 0) === 0 && !raw?.parentId && !raw?.parentKey
        ? "library"
        : "collection"),
    children: [],
  }));

  const byId = new Map();
  const byKeyByLib = new Map();
  const libByLibraryID = new Map();

  for (const node of nodes) {
    if (node.id) byId.set(node.id, node);
    if (node.type === "library" && node.libraryID !== undefined) {
      libByLibraryID.set(node.libraryID, node);
    }
    if (node.collectionKey) {
      const libKey = `${node.libraryID ?? ""}:${node.collectionKey}`;
      byKeyByLib.set(libKey, node);
      if (!byKeyByLib.has(`*:${node.collectionKey}`)) {
        byKeyByLib.set(`*:${node.collectionKey}`, node);
      }
    }
  }

  const roots = [];
  let lastLibrary = null;

  for (const node of nodes) {
    if (node.type === "library") {
      roots.push(node);
      lastLibrary = node;
      continue;
    }

    let parent = null;
    if (node.parentId && byId.has(node.parentId) && byId.get(node.parentId) !== node) {
      parent = byId.get(node.parentId);
    } else if (node.parentKey) {
      const sameLib = byKeyByLib.get(`${node.libraryID ?? ""}:${node.parentKey}`);
      const anyLib = byKeyByLib.get(`*:${node.parentKey}`);
      const cand = sameLib || anyLib;
      if (cand && cand !== node) parent = cand;
    }

    if (!parent) {
      if (node.libraryID !== undefined && libByLibraryID.has(node.libraryID)) {
        parent = libByLibraryID.get(node.libraryID);
      } else if (lastLibrary) {
        parent = lastLibrary;
      }
    }

    if (parent && !wouldCreateCycle(parent, node)) {
      parent.children.push(node);
    } else {
      roots.push(node);
    }
  }

  return roots;
}

function wouldCreateCycle(parent, candidateChild) {
  const stack = [candidateChild];
  const seen = new Set();
  while (stack.length > 0) {
    const cur = stack.pop();
    if (cur === parent) return true;
    if (seen.has(cur)) continue;
    seen.add(cur);
    for (const child of cur.children) stack.push(child);
  }
  return false;
}

function buildForestFromLevels(rawList, defaultLibraryName) {
  const roots = [];
  // stack[d] holds the most recently seen node at normalized depth d.
  const stack = [];

  for (let i = 0; i < rawList.length; i++) {
    const raw = rawList[i] || {};
    const rawLevel = Math.max(0, Number(raw.level || 0));
    const node = {
      idx: i,
      id: raw.id || "",
      name: raw.name || defaultLibraryName,
      type: raw.type || (rawLevel === 0 ? "library" : "collection"),
      children: [],
    };

    if (rawLevel === 0 || stack.length === 0) {
      roots.push(node);
      stack.length = 1;
      stack[0] = node;
      continue;
    }

    const parentDepth = Math.min(rawLevel - 1, stack.length - 1);
    const parent = stack[parentDepth];
    parent.children.push(node);
    const actualDepth = parentDepth + 1;
    stack.length = actualDepth + 1;
    stack[actualDepth] = node;
  }

  return roots;
}

/**
 * 为纯文本下拉选项生成树形前缀。
 */
export function formatTargetOptionLabel(entry) {
  const level = Math.max(0, Number(entry?.level || 0));
  const name = entry?.name || "";
  if (level === 0) return name;

  const ancestors = Array.isArray(entry?.ancestorHasNext) ? entry.ancestorHasNext : [];
  let prefix = "　";
  for (const hasNext of ancestors) {
    prefix += hasNext ? "│　" : "　　";
  }
  const branch = entry?.isLastSibling ? "└ " : "├ ";
  return `${prefix}${branch}${name}`;
}
