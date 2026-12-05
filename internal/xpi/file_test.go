package xpi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func skipPosixPaths(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("这些断言写的是 POSIX 路径和权限语义，Windows 上分隔符、权限位和盘符都不同")
	}
}

type fileTestUI struct {
	shown []string
}

func (u *fileTestUI) Notify(string, string)                                {}
func (u *fileTestUI) Alert(string, string, string)                         {}
func (u *fileTestUI) Confirm(string, string, string) bool                  { return false }
func (u *fileTestUI) Prompt(string, string, string, string) (string, bool) { return "", false }
func (u *fileTestUI) OpenURL(string)                                       {}
func (u *fileTestUI) ShowFile(path string)                                 { u.shown = append(u.shown, path) }

func jsStr(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func wantEval(t *testing.T, p *Plugin, expr, want string) {
	t.Helper()
	code := `globalThis.__file_res = "PENDING"; Promise.resolve().then(function(){ return (` + expr +
		`); }).then(function(v){ globalThis.__file_res = "OK:" + String(v); },` +
		` function(e){ globalThis.__file_res = "ERR:" + String(e && e.name) + ":" + String(e && e.message); })`
	evalString(t, p, code)
	waitGlobal(t, p, "__file_res", want)
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s 不应存在", path)
	}
}

func TestIOUtilsBinaryRoundTrip(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "bin.dat")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var data = new Uint8Array(256);
		for (var i = 0; i < 256; i++) data[i] = i;
		return IOUtils.write(%s, data).then(function(){
			return IOUtils.read(%s);
		}).then(function(back){
			if (!(back instanceof Uint8Array)) return "不是 Uint8Array";
			if (back.length !== 256) return "长度 " + back.length;
			for (var i = 0; i < 256; i++) if (back[i] !== i) return "差异 " + i;
			return "same";
		});
	})()`, jsStr(path), jsStr(path)), "OK:same")

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取落盘文件：%v", err)
	}
	if len(raw) != 256 {
		t.Fatalf("落盘长度 = %d", len(raw))
	}
	for i := 0; i < 256; i++ {
		if raw[i] != byte(i) {
			t.Fatalf("落盘第 %d 字节 = %d", i, raw[i])
		}
	}

	wantEval(t, p, fmt.Sprintf(`IOUtils.read(%s, {offset: 10, maxBytes: 4}).then(function(part){
		return part.length + ":" + Array.prototype.join.call(part, ",");
	})`, jsStr(path)), "OK:4:10,11,12,13")

	wantEval(t, p, fmt.Sprintf(`IOUtils.read(%s, {offset: 250}).then(function(part){
		return Array.prototype.join.call(part, ",");
	})`, jsStr(path)), "OK:250,251,252,253,254,255")

	wantEval(t, p, fmt.Sprintf(`IOUtils.read(%s, {maxBytes: 0}).then(function(part){ return part.length; })`, jsStr(path)), "OK:0")

	wantEval(t, p, fmt.Sprintf(`IOUtils.exists(%s)`, jsStr(path)), "OK:true")
	wantEval(t, p, fmt.Sprintf(`IOUtils.exists(%s)`, jsStr(filepath.Join(dir, "nope"))), "OK:false")
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s).then(function(s){ return [s.type, s.size, s.path === %s].join("|"); })`, jsStr(path), jsStr(path)), "OK:regular|256|true")
	wantEval(t, p, fmt.Sprintf(`IOUtils.read(%s)`, jsStr(filepath.Join(dir, "nope"))), "ERR:NotFoundError:"+filepath.Join(dir, "nope"))
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s)`, jsStr(filepath.Join(dir, "nope"))), "ERR:NotFoundError:"+filepath.Join(dir, "nope"))
	wantEval(t, p, fmt.Sprintf(`IOUtils.getFile(%s)`, jsStr(filepath.Join(dir, "nope"))), "ERR:NotFoundError:"+filepath.Join(dir, "nope"))
	wantEval(t, p, fmt.Sprintf(`IOUtils.getFile(%s).then(function(f){ return f.path === %s && f instanceof Object; })`, jsStr(path), jsStr(path)), "OK:true")
}

func TestIOUtilsBinaryWriteFromArrayBuffer(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "ab.bin")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var buf = new ArrayBuffer(4);
		var view = new Uint8Array(buf);
		view[0] = 0; view[1] = 128; view[2] = 200; view[3] = 255;
		return IOUtils.write(%s, buf).then(function(){
			return IOUtils.read(%s);
		}).then(function(back){
			return Array.prototype.join.call(back, ",");
		});
	})()`, jsStr(path), jsStr(path)), "OK:0,128,200,255")
}

func TestIOUtilsTextAndJSON(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	cnDir := filepath.Join(dir, "中文 目录")
	path := filepath.Join(cnDir, "测试 文件.txt")
	if err := os.MkdirAll(cnDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "第一行\n第二行 émoji 😀").then(function(){ return "ok"; })`, jsStr(path)), "OK:ok")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取：%v", err)
	}
	if string(raw) != "第一行\n第二行 émoji 😀" {
		t.Fatalf("落盘内容 = %q", raw)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.readUTF8(%s)`, jsStr(path)), "OK:第一行\n第二行 émoji 😀")
	wantEval(t, p, fmt.Sprintf(`IOUtils.readUTF8(%s, {maxBytes: 9})`, jsStr(path)), "OK:第一行")
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s).then(function(s){ return s.path === %s; })`, jsStr(path), jsStr(path)), "OK:true")

	jsonPath := filepath.Join(cnDir, "数据.json")
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeJSON(%s, {名字: "书", count: 3, list: [1, 2]}, {indent: 2}).then(function(){ return "ok"; })`, jsStr(jsonPath)), "OK:ok")
	wantEval(t, p, fmt.Sprintf(`IOUtils.readJSON(%s).then(function(v){ return v.名字 + "|" + v.count + "|" + v.list.join(","); })`, jsStr(jsonPath)), "OK:书|3|1,2")
	raw, err = os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("读取 json：%v", err)
	}
	if !strings.Contains(string(raw), "\n  ") {
		t.Fatalf("writeJSON 未缩进：%q", raw)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.readJSON(%s)`, jsStr(jsonPath)), "OK:[object Object]")
}

func TestIOUtilsWriteModes(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "modes.txt")

	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "abc")`, jsStr(path)), "OK:undefined")
	data, _ := os.ReadFile(path)
	if string(data) != "abc" {
		t.Fatalf("overwrite 内容 = %q", data)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "de", {mode: "append"})`, jsStr(path)), "OK:undefined")
	data, _ = os.ReadFile(path)
	if string(data) != "abcde" {
		t.Fatalf("append 内容 = %q", data)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "X", {mode: "create"})`, jsStr(path)), "ERR:NoModificationAllowedError:"+path)
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "X", {noOverwrite: true})`, jsStr(path)), "ERR:NoModificationAllowedError:"+path)
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "!", {mode: "overwrite"})`, jsStr(path)), "OK:undefined")
	data, _ = os.ReadFile(path)
	if string(data) != "!" {
		t.Fatalf("overwrite 内容 = %q", data)
	}

	created := filepath.Join(dir, "created.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "新", {mode: "create"})`, jsStr(created)), "OK:undefined")
	data, _ = os.ReadFile(created)
	if string(data) != "新" {
		t.Fatalf("create 内容 = %q", data)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "续", {mode: "append"})`, jsStr(created)), "OK:undefined")
	data, _ = os.ReadFile(created)
	if string(data) != "新续" {
		t.Fatalf("appendOrCreate 内容 = %q", data)
	}
	missing := filepath.Join(dir, "missing.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "x", {mode: "append"})`, jsStr(missing)), "ERR:NotFoundError:"+missing)
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "y", {mode: "appendOrCreate"})`, jsStr(missing)), "OK:undefined")
	data, _ = os.ReadFile(missing)
	if string(data) != "y" {
		t.Fatalf("appendOrCreate 新建内容 = %q", data)
	}

	tmpPath := filepath.Join(dir, "atomic.tmp")
	atomic := filepath.Join(dir, "atomic.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "原子", {tmpPath: %s}).then(function(){ return "ok"; })`, jsStr(atomic), jsStr(tmpPath)), "OK:ok")
	data, _ = os.ReadFile(atomic)
	if string(data) != "原子" {
		t.Fatalf("tmpPath 写入内容 = %q", data)
	}
	mustNotExist(t, tmpPath)
}

func TestIOUtilsDirectoryOps(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	nested := filepath.Join(dir, "a", "b", "c")

	wantEval(t, p, fmt.Sprintf(`IOUtils.makeDirectory(%s).then(function(){ return "ok"; })`, jsStr(nested)), "OK:ok")
	if info, err := os.Stat(nested); err != nil || !info.IsDir() {
		t.Fatalf("makeDirectory 未建目录：%v", err)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.makeDirectory(%s)`, jsStr(nested)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`IOUtils.makeDirectory(%s, {ignoreExisting: false})`, jsStr(nested)), "ERR:NoModificationAllowedError:"+nested)
	wantEval(t, p, fmt.Sprintf(`IOUtils.makeDirectory(%s, {createAncestors: false})`, jsStr(filepath.Join(dir, "x", "y"))), "ERR:NotFoundError:"+filepath.Join(dir, "x", "y"))
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s).then(function(s){ return s.type; })`, jsStr(nested)), "OK:directory")

	one := filepath.Join(nested, "一.txt")
	two := filepath.Join(nested, "二.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.writeUTF8(%s, "1").then(function(){ return IOUtils.writeUTF8(%s, "2"); })`, jsStr(one), jsStr(two)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`IOUtils.getChildren(%s).then(function(list){
		return list.length + "|" + list.map(function(p){ return PathUtils.filename(p); }).sort().join(",");
	})`, jsStr(nested)), "OK:2|一.txt,二.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.getChildren(%s)`, jsStr(filepath.Join(dir, "nope"))), "ERR:NotFoundError:"+filepath.Join(dir, "nope"))

	moved := filepath.Join(dir, "moved.txt")
	wantEval(t, p, fmt.Sprintf(`IOUtils.move(%s, %s).then(function(){ return "ok"; })`, jsStr(one), jsStr(moved)), "OK:ok")
	mustNotExist(t, one)
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("move 目标不存在：%v", err)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.move(%s, %s, {noOverwrite: true})`, jsStr(two), jsStr(moved)), "ERR:NoModificationAllowedError:"+moved)

	copyDir := filepath.Join(dir, "copy")
	if err := os.MkdirAll(filepath.Join(copyDir, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir copy: %v", err)
	}
	if err := os.WriteFile(filepath.Join(copyDir, "sub", "deep.txt"), []byte("deep"), 0o644); err != nil {
		t.Fatalf("write deep: %v", err)
	}
	copyTarget := filepath.Join(dir, "copy2")
	wantEval(t, p, fmt.Sprintf(`IOUtils.copy(%s, %s, {recursive: true})`, jsStr(copyDir), jsStr(copyTarget)), "OK:undefined")
	deep, err := os.ReadFile(filepath.Join(copyTarget, "sub", "deep.txt"))
	if err != nil || string(deep) != "deep" {
		t.Fatalf("递归复制失败：%q %v", deep, err)
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.copy(%s, %s, {recursive: true, noOverwrite: true})`, jsStr(copyDir), jsStr(copyTarget)), "ERR:NoModificationAllowedError:"+copyTarget)
	wantEval(t, p, fmt.Sprintf(`IOUtils.copy(%s, %s)`, jsStr(copyDir), jsStr(filepath.Join(dir, "copy3"))), "ERR:InvalidModificationError:需要递归复制目录："+copyDir)

	wantEval(t, p, fmt.Sprintf(`IOUtils.remove(%s, {recursive: true})`, jsStr(copyTarget)), "OK:undefined")
	mustNotExist(t, copyTarget)
	wantEval(t, p, fmt.Sprintf(`IOUtils.remove(%s, {recursive: true})`, jsStr(copyTarget)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`IOUtils.remove(%s)`, jsStr(copyTarget)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`IOUtils.remove(%s, {ignoreAbsent: false})`, jsStr(copyTarget)), "ERR:NotFoundError:"+copyTarget)
}

func TestIOUtilsPermissionsAndTimes(t *testing.T) {
	skipPosixPaths(t)
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "perm.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	wantEval(t, p, fmt.Sprintf(`IOUtils.setPermissions(%s, 384).then(function(){ return "ok"; })`, jsStr(path)), "OK:ok")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("权限 = %o", info.Mode().Perm())
	}

	ms := int64(1600000000000)
	wantEval(t, p, fmt.Sprintf(`IOUtils.setModificationTime(%s, %d)`, jsStr(path), ms), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s).then(function(s){ return s.lastModified; })`, jsStr(path)), fmt.Sprintf("OK:%d", ms))
	info, err = os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.ModTime().UnixMilli() != ms {
		t.Fatalf("mtime = %d", info.ModTime().UnixMilli())
	}
	wantEval(t, p, fmt.Sprintf(`IOUtils.stat(%s).then(function(s){ return typeof s.creationTime === "number" && s.creationTime > 0 && typeof s.permissions === "number"; })`, jsStr(path)), "OK:true")
}

func TestIOUtilsUniqueNames(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()

	wantEval(t, p, fmt.Sprintf(`IOUtils.createUniqueFile(%s, "前缀-", ".txt").then(function(f){
		return [PathUtils.filename(f.path).indexOf("前缀-") === 0, PathUtils.filename(f.path).slice(-4) === ".txt", f.exists(), f.isFile()].join("|");
	})`, jsStr(dir)), "OK:true|true|true|true")
	wantEval(t, p, fmt.Sprintf(`(function(){
		return IOUtils.createUniqueFile(%s, "u-", ".log").then(function(a){
			return IOUtils.createUniqueFile(%s, "u-", ".log").then(function(b){
				return a.path !== b.path && a.exists() && b.exists() ? "unique" : "same";
			});
		});
	})()`, jsStr(dir), jsStr(dir)), "OK:unique")
	wantEval(t, p, fmt.Sprintf(`IOUtils.createUniqueDirectory(%s, "d-").then(function(f){ return f.leafName.indexOf("d-") === 0 && f.isDirectory(); })`, jsStr(dir)), "OK:true")

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	var files, dirs int
	for _, entry := range entries {
		if entry.IsDir() {
			dirs++
			if !strings.HasPrefix(entry.Name(), "d-") || len(entry.Name()) != 8 {
				t.Fatalf("唯一目录名 = %q", entry.Name())
			}
			continue
		}
		files++
	}
	if files != 3 || dirs != 1 {
		t.Fatalf("创建数量 files=%d dirs=%d", files, dirs)
	}
}

func TestMoveToUnique(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	existing := filepath.Join(outDir, "a.txt")
	if err := os.WriteFile(existing, []byte("old"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}

	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("first"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.moveToUnique(%s, %s)`, jsStr(src), jsStr(existing)), "OK:"+filepath.Join(outDir, "a-1.txt"))
	if data, err := os.ReadFile(filepath.Join(outDir, "a-1.txt")); err != nil || string(data) != "first" {
		t.Fatalf("moveToUnique 内容 = %q %v", data, err)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != "old" {
		t.Fatalf("原文件被覆盖 = %q %v", data, err)
	}
	mustNotExist(t, src)

	if err := os.WriteFile(src, []byte("second"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.moveToUnique(%s, %s).then(function(f){
		return [f.path, f.leafName, f.isFile()].join("|");
	})`, jsStr(filepath.Join(dir, "a.txt")), jsStr(existing)), "OK:"+filepath.Join(outDir, "a-2.txt")+"|a-2.txt|true")

	src2 := filepath.Join(dir, "noext")
	if err := os.WriteFile(src2, []byte("noext"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	noextTarget := filepath.Join(dir, "out", "noext")
	if err := os.WriteFile(noextTarget, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.moveToUnique(Zotero.File.pathToFile(%s), Zotero.File.pathToFile(%s)).then(function(f){
		return [f instanceof Object, f.leafName].join("|");
	})`, jsStr(src2), jsStr(noextTarget)), "OK:true|noext-1")
	if data, err := os.ReadFile(filepath.Join(outDir, "noext-1")); err != nil || string(data) != "noext" {
		t.Fatalf("无扩展名 moveToUnique = %q %v", data, err)
	}
}

func TestNsIFileCreateUnique(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()

	free := filepath.Join(dir, "free.txt")
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(0, 420);
		return [f.path === %s, f.leafName, f.exists(), f.isFile()].join("|");
	})()`, jsStr(free), jsStr(free)), "OK:true|free.txt|true|true")

	if err := os.WriteFile(free, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(0, 420);
		return [f.path, f.leafName].join("|");
	})()`, jsStr(free)), "OK:"+filepath.Join(dir, "free-1.txt")+"|free-1.txt")
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(0, 420);
		return [f.path, f.leafName].join("|");
	})()`, jsStr(free)), "OK:"+filepath.Join(dir, "free-2.txt")+"|free-2.txt")
	for _, name := range []string{"free-1.txt", "free-2.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s 未创建：%v", name, err)
		}
	}

	noext := filepath.Join(dir, "noext")
	if err := os.WriteFile(noext, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(0, 420);
		return f.leafName;
	})()`, jsStr(noext)), "OK:noext-1")

	emptyDir := filepath.Join(dir, "dirs")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dirTarget := filepath.Join(emptyDir, "photos")
	if err := os.MkdirAll(dirTarget, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(1, 493);
		return [f.path, f.leafName, f.isDirectory()].join("|");
	})()`, jsStr(dirTarget)), "OK:"+filepath.Join(emptyDir, "photos-1")+"|photos-1|true")

	sparse := filepath.Join(dir, "sparse.txt")
	os.WriteFile(sparse, []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "sparse-1.txt"), []byte("x"), 0o644)
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.createUnique(0, 420);
		return f.leafName;
	})()`, jsStr(sparse)), "OK:sparse-2.txt")
}

func TestPathUtilsBasics(t *testing.T) {
	skipPosixPaths(t)
	p := startLoopPlugin(t)
	dir := t.TempDir()

	wantEval(t, p, fmt.Sprintf(`PathUtils.join(%s, "x", "y.txt")`, jsStr(dir)), "OK:"+filepath.Join(dir, "x", "y.txt"))
	wantEval(t, p, `PathUtils.join("/a", "b", "c")`, "OK:/a/b/c")
	wantEval(t, p, `PathUtils.joinRelative("/a/b", "c/d.txt")`, "OK:/a/b/c/d.txt")
	wantEval(t, p, `PathUtils.joinRelative("/a", "/b")`, "ERR:Error:相对路径不能是绝对路径：/b")
	wantEval(t, p, `PathUtils.parent("/a/b/c")`, "OK:/a/b")
	wantEval(t, p, `PathUtils.parent("/a/b/c", 2)`, "OK:/a")
	wantEval(t, p, `PathUtils.parent("/")`, "OK:")
	wantEval(t, p, `PathUtils.filename("/a/b/c.pdf")`, "OK:c.pdf")
	wantEval(t, p, `PathUtils.filename("/a/b/")`, "OK:b")
	wantEval(t, p, `PathUtils.normalize("/a/b/../c/./d")`, "OK:/a/c/d")
	wantEval(t, p, `PathUtils.isAbsolute("/a")`, "OK:true")
	wantEval(t, p, `PathUtils.isAbsolute("a")`, "OK:false")
	wantEval(t, p, `JSON.stringify(PathUtils.split("/a/b/c"))`, `OK:["","a","b","c"]`)
	wantEval(t, p, `PathUtils.split("/a/b/c").pop()`, "OK:c")
	wantEval(t, p, `JSON.stringify(PathUtils.splitRelative("/a/b/c", "/a"))`, `OK:["b","c"]`)
	wantEval(t, p, `PathUtils.toRelativePath("/a/b/c", "/a")`, "OK:b/c")
	wantEval(t, p, `PathUtils.toRelativePath("/x/b", "/a")`, "ERR:InvalidModificationError:/x/b 不在 /a 内")
	wantEval(t, p, `PathUtils.toFileURI("/a b/c.txt")`, "OK:file:///a%20b/c.txt")
	wantEval(t, p, `PathUtils.fromFileURI("file:///a%20b/c.txt")`, "OK:/a b/c.txt")
}

func TestPathUtilsDirs(t *testing.T) {
	p := startLoopPlugin(t)
	dataDir := filepath.Dir(filepath.Dir(filepath.Dir(p.DataDir())))

	wantEval(t, p, `PathUtils.profileDir`, "OK:"+p.DataDir())
	wantEval(t, p, `PathUtils.localProfileDir`, "OK:"+p.DataDir())
	wantEval(t, p, `PathUtils.getProfileDir()`, "OK:"+p.DataDir())
	wantEval(t, p, `PathUtils.getLocalProfileDir()`, "OK:"+p.DataDir())
	wantEval(t, p, `PathUtils.getTempDir()`, "OK:"+os.TempDir())
	wantEval(t, p, `PathUtils.tempDir`, "OK:"+os.TempDir())
	wantEval(t, p, `PathUtils.profileDir === PathUtils.tempDir`, "OK:false")
	wantEval(t, p, `PathUtils.isAbsolute(PathUtils.xulLibraryPath)`, "OK:true")
	wantEval(t, p, `PathUtils.isAbsolute(PathUtils.homeDir)`, "OK:true")
	wantEval(t, p, `Zotero.DataDirectory.dir`, "OK:"+dataDir)
}

func TestLegacyOSPath(t *testing.T) {
	skipPosixPaths(t)
	p := startLoopPlugin(t)

	wantEval(t, p, `OS.Path.sep`, "OK:/")
	wantEval(t, p, `OS.Path.join("/a", "b", "c")`, "OK:/a/b/c")
	wantEval(t, p, `OS.Path.basename("/a/b/c.tar.gz")`, "OK:c.tar.gz")
	wantEval(t, p, `OS.Path.basename("/a/b/c.tar.gz", ".gz")`, "OK:c.tar")
	wantEval(t, p, `OS.Path.dirname("/a/b/c")`, "OK:/a/b")
	wantEval(t, p, `OS.Path.normalize("/a/./b/../c")`, "OK:/a/c")
	wantEval(t, p, `JSON.stringify(OS.Path.split("/a/b/c"))`, `OK:["","a","b","c"]`)
	wantEval(t, p, `OS.Path.toFileURI("/a b")`, "OK:file:///a%20b")
	wantEval(t, p, `OS.Path.fromFileURI("file:///a%20b")`, "OK:/a b")
}

func TestLegacyOSFile(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.txt")

	wantEval(t, p, fmt.Sprintf(`OS.File.exists(%s)`, jsStr(path)), "OK:false")
	wantEval(t, p, fmt.Sprintf(`OS.File.writeAtomic(%s, "旧接口").then(function(){ return "ok"; })`, jsStr(path)), "OK:ok")
	wantEval(t, p, fmt.Sprintf(`OS.File.exists(%s)`, jsStr(path)), "OK:true")
	wantEval(t, p, fmt.Sprintf(`OS.File.read(%s, {encoding: "utf-8"})`, jsStr(path)), "OK:旧接口")
	os.WriteFile(path, []byte{1, 2, 3}, 0o644)
	wantEval(t, p, fmt.Sprintf(`OS.File.read(%s).then(function(b){ return b.length + ":" + Array.prototype.join.call(b, "-"); })`, jsStr(path)), "OK:3:1-2-3")

	wantEval(t, p, fmt.Sprintf(`OS.File.stat(%s).then(function(s){ return [s.isDir, s.size, s.lastModified instanceof Date].join("|"); })`, jsStr(path)), "OK:false|3|true")
	wantEval(t, p, fmt.Sprintf(`OS.File.makeDir(%s).then(function(){ return "ok"; })`, jsStr(filepath.Join(dir, "d1", "d2"))), "OK:ok")
	if info, err := os.Stat(filepath.Join(dir, "d1", "d2")); err != nil || !info.IsDir() {
		t.Fatalf("makeDir 失败：%v", err)
	}
	wantEval(t, p, fmt.Sprintf(`OS.File.makeDir(%s)`, jsStr(filepath.Join(dir, "d1", "d2"))), "OK:undefined")

	iter := filepath.Join(dir, "iter")
	os.MkdirAll(iter, 0o755)
	os.WriteFile(filepath.Join(iter, "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(iter, "b.txt"), []byte("b"), 0o644)
	wantEval(t, p, fmt.Sprintf(`(function(){
		var it = new OS.File.DirectoryIterator(%s);
		var names = [];
		return it.forEach(function(entry){ names.push(entry.name); }).then(function(){
			it.close();
			return names.sort().join(",");
		});
	})()`, jsStr(iter)), "OK:a.txt,b.txt")
	wantEval(t, p, fmt.Sprintf(`(function(){
		var it = new OS.File.DirectoryIterator(%s);
		var out = [];
		var entry;
		while ((entry = it.next())) out.push(entry.name);
		it.close();
		return out.sort().join(",");
	})()`, jsStr(iter)), "OK:a.txt,b.txt")

	copied := filepath.Join(dir, "legacy-copy.txt")
	wantEval(t, p, fmt.Sprintf(`OS.File.copy(%s, %s).then(function(){ return "ok"; })`, jsStr(path), jsStr(copied)), "OK:ok")
	if data, err := os.ReadFile(copied); err != nil || len(data) != 3 {
		t.Fatalf("copy 失败：%v %v", data, err)
	}
	moved := filepath.Join(dir, "moved-legacy.txt")
	wantEval(t, p, fmt.Sprintf(`OS.File.move(%s, %s).then(function(){ return "ok"; })`, jsStr(copied), jsStr(moved)), "OK:ok")
	mustNotExist(t, copied)
	wantEval(t, p, fmt.Sprintf(`OS.File.remove(%s)`, jsStr(moved)), "OK:undefined")
	mustNotExist(t, moved)
	wantEval(t, p, fmt.Sprintf(`OS.File.remove(%s)`, jsStr(moved)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`OS.File.removeDir(%s)`, jsStr(iter)), "OK:undefined")
	mustNotExist(t, iter)

	wantEval(t, p, `OS.Constants.Path.tmpDir`, "OK:"+os.TempDir())
	wantEval(t, p, `OS.Constants.Path.profileDir`, "OK:"+p.DataDir())
	wantEval(t, p, `PathUtils.isAbsolute(OS.Constants.Path.homeDir) && PathUtils.isAbsolute(OS.Constants.Path.desktopDir) && PathUtils.isAbsolute(OS.Constants.Path.userApplicationDataDir) && PathUtils.isAbsolute(OS.Constants.Path.libDir)`, "OK:true")
}

func TestZoteroFileBasics(t *testing.T) {
	skipPosixPaths(t)
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "z.txt")

	wantEval(t, p, fmt.Sprintf(`Zotero.File.putContentsAsync(%s, "内容").then(function(){ return "ok"; })`, jsStr(path)), "OK:ok")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getContentsAsync(%s)`, jsStr(path)), "OK:内容")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.putContents(%s, "同步")`, jsStr(path)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getContents(%s).length`, jsStr(path)), "OK:6")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getBinaryContentsAsync(%s).then(function(s){
		return s.length + ":" + s.charCodeAt(0) + "," + s.charCodeAt(1);
	})`, jsStr(path)), "OK:6:229,144")

	binPath := filepath.Join(dir, "bin.txt")
	os.WriteFile(binPath, []byte{0, 1, 250, 255}, 0o644)
	wantEval(t, p, fmt.Sprintf(`(function(){
		var s = Zotero.File.getContents(%s);
		var out = [];
		for (var i = 0; i < s.length; i++) out.push(s.charCodeAt(i));
		return out.join(",");
	})()`, jsStr(binPath)), "OK:0,1,250,255")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getBinaryContentsAsync(%s).then(function(s){
		var out = [];
		for (var i = 0; i < s.length; i++) out.push(s.charCodeAt(i));
		return out.join(",");
	})`, jsStr(binPath)), "OK:0,1,250,255")

	wantEval(t, p, fmt.Sprintf(`Zotero.File.pathToFileURI(%s)`, jsStr(path)), "OK:"+fileURI(path))
	wantEval(t, p, fmt.Sprintf(`Zotero.File.fileURIToPath(%s)`, jsStr(fileURI(path))), "OK:"+path)

	missingDir := filepath.Join(dir, "made", "deep")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.createDirectoryIfMissingAsync(%s).then(function(){ return "ok"; })`, jsStr(missingDir)), "OK:ok")
	if info, err := os.Stat(missingDir); err != nil || !info.IsDir() {
		t.Fatalf("createDirectoryIfMissingAsync 失败：%v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.createDirectoryIfMissing(%s + "/x")`, jsStr(missingDir)), "OK:undefined")
	if info, err := os.Stat(filepath.Join(missingDir, "x")); err != nil || !info.IsDir() {
		t.Fatalf("createDirectoryIfMissing 失败：%v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.removeIfExists(%s)`, jsStr(path)), "OK:undefined")
	mustNotExist(t, path)
	wantEval(t, p, fmt.Sprintf(`Zotero.File.removeIfExists(%s)`, jsStr(path)), "OK:undefined")
}

func fileURI(path string) string {
	return "file://" + strings.ReplaceAll(strings.ReplaceAll(path, "%", "%25"), " ", "%20")
}

func TestZoteroFileNames(t *testing.T) {
	skipPosixPaths(t)
	p := startLoopPlugin(t)

	wantEval(t, p, `Zotero.File.getValidFileName('a/b\\c:d*e?f"g<h>i.pdf')`, "OK:abcdefghi.pdf")
	wantEval(t, p, `Zotero.File.getValidFileName("  .名字.  ")`, "OK:名字")
	wantEval(t, p, `Zotero.File.getValidFileName("con")`, "OK:con_")
	wantEval(t, p, `Zotero.File.getExtension("/a/b/c.PDF")`, "OK:PDF")
	wantEval(t, p, `Zotero.File.getExtension("/a/b/c")`, "OK:")
	wantEval(t, p, `Zotero.File.getExtension("/a/b/c.tar.gz")`, "OK:gz")
	wantEval(t, p, `Zotero.File.truncateFileName("abcdefghij.tar.gz", 12)`, "OK:abcdefghi.gz")
	wantEval(t, p, `Zotero.File.truncateFileName("short.pdf", 100)`, "OK:short.pdf")
	wantEval(t, p, `Zotero.File.normalizeToUnix("a\\b\\c.txt")`, "OK:a/b/c.txt")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getClosestDirectory(%s)`, jsStr("/tmp/不存在-"+t.Name()+"/x/y")), "OK:/tmp")
}

func TestZoteroFileDirectories(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	from := filepath.Join(dir, "from")
	to := filepath.Join(dir, "to")
	if err := os.MkdirAll(from, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(from, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	wantEval(t, p, fmt.Sprintf(`Zotero.File.copyDirectory(%s, %s).then(function(){ return "ok"; })`, jsStr(from), jsStr(to)), "OK:ok")
	if data, err := os.ReadFile(filepath.Join(to, "a.txt")); err != nil || string(data) != "a" {
		t.Fatalf("copyDirectory 失败：%v %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(from, "a.txt")); err != nil {
		t.Fatalf("copyDirectory 不应删除源：%v", err)
	}

	movedTo := filepath.Join(dir, "moved")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.moveDirectory(%s, %s).then(function(){ return "ok"; })`, jsStr(from), jsStr(movedTo)), "OK:ok")
	mustNotExist(t, from)
	if data, err := os.ReadFile(filepath.Join(movedTo, "a.txt")); err != nil || string(data) != "a" {
		t.Fatalf("moveDirectory 失败：%v %v", data, err)
	}
}

func TestIterateDirectoryBothForms(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "子目录"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{"b.txt", "a.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	wantEval(t, p, fmt.Sprintf(`(function(){
		var seen = [];
		return Zotero.File.iterateDirectory(%s, function(entry){
			seen.push(entry.name + ":" + entry.isDir);
		}).then(function(){
			return seen.sort().join("|");
		});
	})()`, jsStr(dir)), "OK:a.txt:false|b.txt:false|子目录:true")

	wantEval(t, p, fmt.Sprintf(`(async function(){
		var seen = [];
		for await (var entry of Zotero.File.iterateDirectory(%s)) {
			seen.push(entry.name);
		}
		return seen.sort().join(",");
	})()`, jsStr(dir)), "OK:a.txt,b.txt,子目录")

	wantEval(t, p, fmt.Sprintf(`(async function(){
		var seen = [];
		for await (var entry of Zotero.File.iterateDirectory(%s)) seen.push(entry.name);
		return seen.length;
	})()`, jsStr(dir)), "OK:3")

	wantEval(t, p, `Zotero.File.iterateDirectory("/不存在-iterate")`, "ERR:NotFoundError:/不存在-iterate")
}

func TestRevealCallsUI(t *testing.T) {
	p := startLoopPlugin(t)
	ui := &fileTestUI{}
	p.uiFn = func() UI { return ui }
	dir := t.TempDir()
	path := filepath.Join(dir, "r.txt")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	wantEval(t, p, fmt.Sprintf(`Zotero.File.reveal(%s)`, jsStr(path)), "OK:undefined")
	wantEval(t, p, fmt.Sprintf(`Zotero.File.pathToFile(%s).reveal()`, jsStr(path)), "OK:undefined")
	if len(ui.shown) != 2 || ui.shown[0] != path || ui.shown[1] != path {
		t.Fatalf("ShowFile 调用 = %v", ui.shown)
	}
}

func TestNsIFileAPI(t *testing.T) {
	p := startLoopPlugin(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "ns.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	sub := filepath.Join(dir, "nsdir")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sub, "child.txt"), []byte("c"), 0o644); err != nil {
		t.Fatalf("write child: %v", err)
	}

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		return [f.path === %s, f.leafName, f.parent.path === %s, f.exists(), f.isFile(), f.isDirectory(), f.fileSize].join("|");
	})()`, jsStr(path), jsStr(path), jsStr(dir)), "OK:true|ns.txt|true|true|true|false|5")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Components.classes["@mozilla.org/file/local;1"].createInstance(Components.interfaces.nsIFile);
		f.initWithPath(%s);
		return [f.path === %s, f.isDirectory(), f.lastModifiedTime > 0, typeof f.lastModifiedTime].join("|");
	})()`, jsStr(sub), jsStr(sub)), "OK:true|true|true|number")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = new FileUtils.File(%s);
		return f.exists() && f.isDirectory();
	})()`, jsStr(sub)), "OK:true")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		var names = [];
		var entries = f.directoryEntries;
		while (entries.hasMoreElements()) {
			var child = entries.getNext().QueryInterface(Components.interfaces.nsIFile);
			names.push(child.leafName + ":" + child.isFile());
		}
		return names.sort().join(",");
	})()`, jsStr(sub)), "OK:child.txt:true")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		var names = [];
		var entries = f.directoryEntries;
		for (var child of entries) names.push(child.leafName);
		return names.length;
	})()`, jsStr(sub)), "OK:1")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var base = Zotero.File.pathToFile(%s);
		var created = base.clone();
		created.append("new.txt");
		created.create(0, 420);
		return [created.exists(), created.isFile(), created.fileSize].join("|");
	})()`, jsStr(dir)), "OK:true|true|0")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.create(0, 420);
		return "created";
	})()`, jsStr(filepath.Join(dir, "new.txt"))), "ERR:NS_ERROR_FILE_ALREADY_EXISTS:"+filepath.Join(dir, "new.txt"))

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.remove(false);
		return f.exists();
	})()`, jsStr(filepath.Join(dir, "new.txt"))), "OK:false")

	moveDir := filepath.Join(dir, "moved")
	os.MkdirAll(moveDir, 0o755)
	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.moveTo(Zotero.File.pathToFile(%s), "renamed.txt");
		return [f.path === %s, f.exists()].join("|");
	})()`, jsStr(path), jsStr(moveDir), jsStr(filepath.Join(moveDir, "renamed.txt"))), "OK:true|true")
	mustNotExist(t, path)

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.copyTo(Zotero.File.pathToFile(%s), "copied.txt");
		return Zotero.File.pathToFile(%s).exists();
	})()`, jsStr(filepath.Join(moveDir, "renamed.txt")), jsStr(dir), jsStr(filepath.Join(dir, "copied.txt"))), "OK:true")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		f.leafName = "leaf.txt";
		return [f.leafName, PathUtils.filename(f.path)].join("|");
	})()`, jsStr(filepath.Join(dir, "copied.txt"))), "OK:leaf.txt|leaf.txt")

	wantEval(t, p, fmt.Sprintf(`(function(){
		var f = Zotero.File.pathToFile(%s);
		return [f.normalize().path, f.isWritable(), f.isHidden(), f.isSymlink()].join("|");
	})()`, jsStr(filepath.Join(dir, "copied.txt"))), "OK:"+filepath.Join(dir, "copied.txt")+"|true|false|false")

	wantEval(t, p, fmt.Sprintf(`Zotero.File.pathToFile(%s).toString()`, jsStr(sub)), "OK:"+sub)
}

func TestServicesDirsvcAndZoteroDirs(t *testing.T) {
	p := startLoopPlugin(t)
	dataDir := filepath.Dir(filepath.Dir(filepath.Dir(p.DataDir())))

	wantEval(t, p, `Services.dirsvc.get("TmpD", Components.interfaces.nsIFile).path`, "OK:"+os.TempDir())
	wantEval(t, p, `Services.dirsvc.get("ProfD").path`, "OK:"+p.DataDir())
	wantEval(t, p, `Services.dirsvc.get("Home").path === PathUtils.homeDir`, "OK:true")
	wantEval(t, p, `Services.dirsvc.get("Home").isDirectory()`, "OK:true")
	wantEval(t, p, `Services.dirsvc.get("TmpD").isDirectory()`, "OK:true")
	wantEval(t, p, `PathUtils.isAbsolute(Services.dirsvc.get("Desk").path)`, "OK:true")
	wantEval(t, p, `Services.dirsvc.get("Desk").path === PathUtils.join(PathUtils.homeDir, "Desktop")`, "OK:true")
	wantEval(t, p, `PathUtils.isAbsolute(Services.dirsvc.get("DfltDwnld").path)`, "OK:true")
	wantEval(t, p, `Zotero.getTempDirectory().path`, "OK:"+os.TempDir())
	wantEval(t, p, `Zotero.getTempDirectory() instanceof Object`, "OK:true")
	wantEval(t, p, `Zotero.getZoteroDirectory().path`, "OK:"+dataDir)
	wantEval(t, p, `Zotero.DataDirectory.dir`, "OK:"+dataDir)
	wantEval(t, p, `Zotero.DataDirectory.getSubdirectory("附件").path`, "OK:"+filepath.Join(dataDir, "附件"))
	wantEval(t, p, `Zotero.DataDirectory.getSubdirectory("附件").isDirectory()`, "OK:true")
	wantEval(t, p, `Zotero.getStorageDirectory().path`, "OK:"+filepath.Join(dataDir, "storage"))
	wantEval(t, p, `Zotero.Profile.dir`, "OK:"+p.DataDir())
	wantEval(t, p, `Zotero.getProfileDirectory().path`, "OK:"+p.DataDir())
	wantEval(t, p, `Zotero.Profile.dir === PathUtils.profileDir`, "OK:true")
}

func TestZoteroFileURL(t *testing.T) {
	p := startLoopPlugin(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("远程 内容"))
	}))
	defer server.Close()

	wantEval(t, p, fmt.Sprintf(`Zotero.File.getContentsFromURLAsync(%s)`, jsStr(server.URL+"/a.txt")), "OK:远程 内容")

	dir := t.TempDir()
	path := filepath.Join(dir, "local.txt")
	if err := os.WriteFile(path, []byte("本地"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	wantEval(t, p, fmt.Sprintf(`Zotero.File.getResourceAsync(%s)`, jsStr(path)), "OK:本地")
}
