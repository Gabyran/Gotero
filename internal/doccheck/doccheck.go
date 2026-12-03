// Package doccheck enforces repository-level PRD and ADR invariants:
// frontmatter completeness, ID uniqueness, ADR supersession integrity,
// existing_refs file existence, DAG dependencies, and same-wave / cross-PRD
// allowed_paths non-overlap for safe multi-agent Swarm execution.
package doccheck

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	adrFileRe = regexp.MustCompile(`^(\d{4})-[a-z0-9][a-z0-9-]*\.md$`)
	prdDirRe  = regexp.MustCompile(`^(\d{4})-[a-z0-9][a-z0-9-]*$`)
	adrIDRe   = regexp.MustCompile(`^ADR-(\d{4})$`)
	prdIDRe   = regexp.MustCompile(`^PRD-(\d{4})$`)
	wpIDRe    = regexp.MustCompile(`^WP-\d+[a-z]?$`)
	dateRe    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

var (
	validADRStatus = map[string]bool{
		"proposed":   true,
		"accepted":   true,
		"deprecated": true,
		"superseded": true,
	}
	validPRDStatus = map[string]bool{
		"draft":       true,
		"ready":       true,
		"in_progress": true,
		"done":        true,
		"deferred":    true,
	}
	validWPStatus = map[string]bool{
		"pending":     true,
		"in_progress": true,
		"done":        true,
		"deferred":    true,
		"blocked":     true,
	}
)

// ADR represents a parsed ADR document header and path.
type ADR struct {
	Path         string
	ID           string
	Title        string
	Status       string
	Date         string
	Owners       []string
	SupersededBy string
}

// PRD represents a parsed PRD directory (README.md + tasks.json).
type PRD struct {
	Dir    string
	ID     string
	Title  string
	Status string
	Date   string
	ADRs   []string
	Tasks  TasksFile
}

// TasksFile is the machine-checked Swarm work-package manifest for a PRD.
type TasksFile struct {
	PRD          string        `json:"prd"`
	Repo         string        `json:"repo,omitempty"`
	WorkPackages []WorkPackage `json:"work_packages"`
}

// WorkPackage defines a single agent-executable unit of work.
type WorkPackage struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Wave         int      `json:"wave"`
	Status       string   `json:"status"`
	Repo         string   `json:"repo,omitempty"`
	OwnerRole    string   `json:"owner_role"`
	DependsOn    []string `json:"depends_on,omitempty"`
	AllowedPaths []string `json:"allowed_paths"`
	ExistingRefs []string `json:"existing_refs,omitempty"`
	Acceptance   []string `json:"acceptance"`
	VerifyCmds   []string `json:"verify_cmds,omitempty"`
	Rollback     string   `json:"rollback,omitempty"`
}

// Report contains all findings from checking a repository's docs tree.
type Report struct {
	ADRs   []ADR
	PRDs   []PRD
	Errors []string
}

func (r *Report) addErr(format string, args ...any) {
	r.Errors = append(r.Errors, fmt.Sprintf(format, args...))
}

// CheckRepo validates docs/adr and docs/prd rooted at repoRoot.
func CheckRepo(repoRoot string) *Report {
	rep := &Report{}
	adrMap := rep.loadADRs(repoRoot)
	rep.checkADRSupersession(adrMap)
	rep.loadAndCheckPRDs(repoRoot, adrMap)
	rep.checkCrossPRDOverlap()
	return rep
}

func (r *Report) loadADRs(repoRoot string) map[string]ADR {
	adrDir := filepath.Join(repoRoot, "docs", "adr")
	entries, err := os.ReadDir(adrDir)
	if err != nil {
		r.addErr("read docs/adr: %v", err)
		return nil
	}
	byID := map[string]ADR{}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if name == "0000-template.md" || name == "README.md" {
			continue
		}
		m := adrFileRe.FindStringSubmatch(name)
		if m == nil {
			r.addErr("docs/adr/%s: filename must match NNNN-slug.md (lowercase kebab-case)", name)
			continue
		}
		fileNum := m[1]
		full := filepath.Join(adrDir, name)
		raw, err := os.ReadFile(full)
		if err != nil {
			r.addErr("docs/adr/%s: read failed: %v", name, err)
			continue
		}
		fm, body, err := parseFrontmatter(string(raw))
		if err != nil {
			r.addErr("docs/adr/%s: %v", name, err)
			continue
		}
		adr := ADR{
			Path:         filepath.ToSlash(filepath.Join("docs", "adr", name)),
			ID:           fm.scalar("id"),
			Title:        fm.scalar("title"),
			Status:       fm.scalar("status"),
			Date:         fm.scalar("date"),
			Owners:       fm.list("owners"),
			SupersededBy: fm.scalar("superseded_by"),
		}
		expectedID := "ADR-" + fileNum
		if adr.ID != expectedID {
			r.addErr("%s: frontmatter id %q must match filename (%q)", adr.Path, adr.ID, expectedID)
		}
		if adr.Title == "" {
			r.addErr("%s: missing required frontmatter field 'title'", adr.Path)
		}
		if !validADRStatus[adr.Status] {
			r.addErr("%s: invalid status %q (want proposed|accepted|deprecated|superseded)", adr.Path, adr.Status)
		}
		if !dateRe.MatchString(adr.Date) {
			r.addErr("%s: invalid or missing date %q (want YYYY-MM-DD)", adr.Path, adr.Date)
		}
		if len(adr.Owners) == 0 {
			r.addErr("%s: missing required non-empty frontmatter list 'owners'", adr.Path)
		}
		if adr.Status == "superseded" && adr.SupersededBy == "" {
			r.addErr("%s: status is superseded but 'superseded_by' is empty", adr.Path)
		}
		if adr.Status != "superseded" && adr.SupersededBy != "" {
			r.addErr("%s: 'superseded_by' is set but status is %q (not superseded)", adr.Path, adr.Status)
		}
		if !hasHeading(body, "背景", "Context") {
			r.addErr("%s: body must contain a Context / 背景 section heading", adr.Path)
		}
		if !hasHeading(body, "决策", "Decision") {
			r.addErr("%s: body must contain a Decision / 决策 section heading", adr.Path)
		}
		if !hasHeading(body, "后果", "边界", "Consequences") {
			r.addErr("%s: body must contain a Consequences / 后果 / 边界 section heading", adr.Path)
		}
		if prev, dup := byID[adr.ID]; dup {
			r.addErr("%s: duplicate ADR id %s (already defined in %s)", adr.Path, adr.ID, prev.Path)
			continue
		}
		byID[adr.ID] = adr
		r.ADRs = append(r.ADRs, adr)
	}
	return byID
}

func (r *Report) checkADRSupersession(byID map[string]ADR) {
	for _, adr := range r.ADRs {
		if adr.SupersededBy == "" {
			continue
		}
		if !adrIDRe.MatchString(adr.SupersededBy) {
			r.addErr("%s: superseded_by %q must match ADR-NNNN", adr.Path, adr.SupersededBy)
			continue
		}
		if adr.SupersededBy == adr.ID {
			r.addErr("%s: superseded_by cannot reference itself", adr.Path)
			continue
		}
		if _, ok := byID[adr.SupersededBy]; !ok {
			r.addErr("%s: superseded_by %q does not exist in docs/adr", adr.Path, adr.SupersededBy)
		}
	}
}

func (r *Report) loadAndCheckPRDs(repoRoot string, adrMap map[string]ADR) {
	prdRoot := filepath.Join(repoRoot, "docs", "prd")
	entries, err := os.ReadDir(prdRoot)
	if err != nil {
		r.addErr("read docs/prd: %v", err)
		return
	}
	seenID := map[string]string{}
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		name := ent.Name()
		if name == "_template" {
			continue
		}
		m := prdDirRe.FindStringSubmatch(name)
		if m == nil {
			r.addErr("docs/prd/%s: directory must match NNNN-slug (lowercase kebab-case)", name)
			continue
		}
		dirNum := m[1]
		relDir := filepath.ToSlash(filepath.Join("docs", "prd", name))
		readmePath := filepath.Join(prdRoot, name, "README.md")
		rawReadme, err := os.ReadFile(readmePath)
		if err != nil {
			r.addErr("%s/README.md: missing or unreadable: %v", relDir, err)
			continue
		}
		fm, _, err := parseFrontmatter(string(rawReadme))
		if err != nil {
			r.addErr("%s/README.md: %v", relDir, err)
			continue
		}
		prd := PRD{
			Dir:    relDir,
			ID:     fm.scalar("id"),
			Title:  fm.scalar("title"),
			Status: fm.scalar("status"),
			Date:   fm.scalar("date"),
			ADRs:   fm.list("adrs"),
		}
		expectedID := "PRD-" + dirNum
		if prd.ID != expectedID {
			r.addErr("%s/README.md: frontmatter id %q must match directory (%q)", relDir, prd.ID, expectedID)
		}
		if prev, dup := seenID[prd.ID]; dup {
			r.addErr("%s: duplicate PRD id %s (already in %s)", relDir, prd.ID, prev)
		}
		seenID[prd.ID] = relDir
		if prd.Title == "" {
			r.addErr("%s/README.md: missing required frontmatter field 'title'", relDir)
		}
		if !validPRDStatus[prd.Status] {
			r.addErr("%s/README.md: invalid status %q (want draft|ready|in_progress|done|deferred)", relDir, prd.Status)
		}
		if !dateRe.MatchString(prd.Date) {
			r.addErr("%s/README.md: invalid or missing date %q (want YYYY-MM-DD)", relDir, prd.Date)
		}
		if len(prd.ADRs) == 0 {
			r.addErr("%s/README.md: 'adrs' must reference at least one ADR", relDir)
		}
		for _, aid := range prd.ADRs {
			adr, ok := adrMap[aid]
			if !ok {
				r.addErr("%s/README.md: referenced ADR %q does not exist", relDir, aid)
				continue
			}
			if (prd.Status == "ready" || prd.Status == "in_progress") && adr.Status == "superseded" {
				r.addErr("%s/README.md: active PRD references superseded ADR %s (superseded by %s)", relDir, aid, adr.SupersededBy)
			}
		}

		tasksPath := filepath.Join(prdRoot, name, "tasks.json")
		rawTasks, err := os.ReadFile(tasksPath)
		if err != nil {
			r.addErr("%s/tasks.json: missing or unreadable: %v", relDir, err)
			continue
		}
		var tf TasksFile
		if err := json.Unmarshal(rawTasks, &tf); err != nil {
			r.addErr("%s/tasks.json: invalid JSON: %v", relDir, err)
			continue
		}
		prd.Tasks = tf
		r.checkTasksFile(repoRoot, prd)
		r.PRDs = append(r.PRDs, prd)
	}
}

func (r *Report) checkTasksFile(repoRoot string, prd PRD) {
	prefix := prd.Dir + "/tasks.json"
	if prd.Tasks.PRD != prd.ID {
		r.addErr("%s: 'prd' field %q must match %q", prefix, prd.Tasks.PRD, prd.ID)
	}
	if len(prd.Tasks.WorkPackages) == 0 {
		r.addErr("%s: 'work_packages' must not be empty", prefix)
		return
	}
	defaultRepo := prd.Tasks.Repo
	if defaultRepo == "" {
		defaultRepo = "."
	}

	wpByID := map[string]WorkPackage{}
	for _, wp := range prd.Tasks.WorkPackages {
		if !wpIDRe.MatchString(wp.ID) {
			r.addErr("%s: invalid work package id %q (want WP-1, WP-2a, ...)", prefix, wp.ID)
		}
		if _, dup := wpByID[wp.ID]; dup {
			r.addErr("%s: duplicate work package id %q", prefix, wp.ID)
		}
		wpByID[wp.ID] = wp
		if wp.Title == "" {
			r.addErr("%s [%s]: missing title", prefix, wp.ID)
		}
		if wp.Wave < 1 {
			r.addErr("%s [%s]: wave must be >= 1, got %d", prefix, wp.ID, wp.Wave)
		}
		if !validWPStatus[wp.Status] {
			r.addErr("%s [%s]: invalid status %q", prefix, wp.ID, wp.Status)
		}
		if wp.OwnerRole == "" {
			r.addErr("%s [%s]: missing owner_role", prefix, wp.ID)
		}
		if len(wp.AllowedPaths) == 0 {
			r.addErr("%s [%s]: allowed_paths must not be empty", prefix, wp.ID)
		}
		for _, p := range wp.AllowedPaths {
			if err := validateRelPath(p); err != nil {
				r.addErr("%s [%s]: invalid allowed_path %q: %v", prefix, wp.ID, p, err)
			}
		}
		if len(wp.Acceptance) == 0 {
			r.addErr("%s [%s]: acceptance criteria must not be empty", prefix, wp.ID)
		}
		wpRepo := wp.Repo
		if wpRepo == "" {
			wpRepo = defaultRepo
		}
		for _, ref := range wp.ExistingRefs {
			if strings.Contains(ref, ":") {
				// External repo ref like "owner/repo:path/to/file"
				continue
			}
			if wpRepo != "." {
				continue
			}
			if err := validateRelPath(ref); err != nil {
				r.addErr("%s [%s]: invalid existing_ref %q: %v", prefix, wp.ID, ref, err)
				continue
			}
			full := filepath.Join(repoRoot, filepath.FromSlash(ref))
			if _, err := os.Stat(full); err != nil {
				r.addErr("%s [%s]: existing_ref %q does not exist in repo", prefix, wp.ID, ref)
			}
		}
	}

	// Validate depends_on existence, wave ordering, and acyclicity.
	for _, wp := range prd.Tasks.WorkPackages {
		for _, depID := range wp.DependsOn {
			dep, ok := wpByID[depID]
			if !ok {
				r.addErr("%s [%s]: depends_on unknown work package %q", prefix, wp.ID, depID)
				continue
			}
			if dep.Wave > wp.Wave {
				r.addErr("%s [%s]: depends_on %s (wave %d) which is later than wave %d", prefix, wp.ID, depID, dep.Wave, wp.Wave)
			}
		}
	}
	if cycle := findCycle(prd.Tasks.WorkPackages); len(cycle) > 0 {
		r.addErr("%s: dependency cycle detected: %s", prefix, strings.Join(cycle, " -> "))
	}

	// Same-(repo, wave) path collision check among active (pending/in_progress) WPs.
	type waveKey struct {
		repo string
		wave int
	}
	groups := map[waveKey][]WorkPackage{}
	for _, wp := range prd.Tasks.WorkPackages {
		if wp.Status == "done" || wp.Status == "deferred" {
			continue
		}
		repo := wp.Repo
		if repo == "" {
			repo = defaultRepo
		}
		k := waveKey{repo: repo, wave: wp.Wave}
		groups[k] = append(groups[k], wp)
	}
	var keys []waveKey
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].repo != keys[j].repo {
			return keys[i].repo < keys[j].repo
		}
		return keys[i].wave < keys[j].wave
	})
	for _, k := range keys {
		wps := groups[k]
		for i := 0; i < len(wps); i++ {
			for j := i + 1; j < len(wps); j++ {
				if pa, pb, ok := firstOverlap(wps[i].AllowedPaths, wps[j].AllowedPaths); ok {
					r.addErr("%s: wave %d (repo %s) path collision between %s (%q) and %s (%q)",
						prefix, k.wave, k.repo, wps[i].ID, pa, wps[j].ID, pb)
				}
			}
		}
	}
}

func (r *Report) checkCrossPRDOverlap() {
	type activeWP struct {
		prdID string
		repo  string
		wp    WorkPackage
	}
	var active []activeWP
	for _, prd := range r.PRDs {
		if prd.Status != "in_progress" {
			continue
		}
		defaultRepo := prd.Tasks.Repo
		if defaultRepo == "" {
			defaultRepo = "."
		}
		for _, wp := range prd.Tasks.WorkPackages {
			if wp.Status != "in_progress" {
				continue
			}
			repo := wp.Repo
			if repo == "" {
				repo = defaultRepo
			}
			active = append(active, activeWP{prdID: prd.ID, repo: repo, wp: wp})
		}
	}
	for i := 0; i < len(active); i++ {
		for j := i + 1; j < len(active); j++ {
			a, b := active[i], active[j]
			if a.prdID == b.prdID || a.repo != b.repo {
				continue
			}
			if pa, pb, ok := firstOverlap(a.wp.AllowedPaths, b.wp.AllowedPaths); ok {
				r.addErr("cross-PRD collision (repo %s): %s/%s (%q) overlaps %s/%s (%q)",
					a.repo, a.prdID, a.wp.ID, pa, b.prdID, b.wp.ID, pb)
			}
		}
	}
}

func validateRelPath(p string) error {
	if p == "" {
		return fmt.Errorf("empty path")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return fmt.Errorf("must be a slash-separated relative path")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return fmt.Errorf("cannot contain '..'")
		}
	}
	return nil
}

func findCycle(wps []WorkPackage) []string {
	adj := map[string][]string{}
	for _, wp := range wps {
		adj[wp.ID] = wp.DependsOn
	}
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := map[string]int{}
	var stack []string
	var dfs func(u string) []string
	dfs = func(u string) []string {
		state[u] = visiting
		stack = append(stack, u)
		for _, v := range adj[u] {
			switch state[v] {
			case visiting:
				idx := 0
				for i, s := range stack {
					if s == v {
						idx = i
						break
					}
				}
				return append(append([]string{}, stack[idx:]...), v)
			case unvisited:
				if cyc := dfs(v); len(cyc) > 0 {
					return cyc
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[u] = visited
		return nil
	}
	for _, wp := range wps {
		if state[wp.ID] == unvisited {
			if cyc := dfs(wp.ID); len(cyc) > 0 {
				return cyc
			}
		}
	}
	return nil
}

func firstOverlap(as, bs []string) (string, string, bool) {
	for _, a := range as {
		for _, b := range bs {
			if PathsOverlap(a, b) {
				return a, b, true
			}
		}
	}
	return "", "", false
}

// PathsOverlap reports whether two allowed_paths patterns can match a common
// repository path. Patterns may be exact file paths, directory prefixes
// (ending with "/"), or globs containing '*', '**', and '?'.
func PathsOverlap(a, b string) bool {
	sa := normalizePattern(a)
	sb := normalizePattern(b)
	memo := map[[2]int]bool{}
	var match func(i, j int) bool
	match = func(i, j int) bool {
		key := [2]int{i, j}
		if res, ok := memo[key]; ok {
			return res
		}
		var res bool
		switch {
		case i == len(sa) && j == len(sb):
			res = true
		case i < len(sa) && sa[i] == "**":
			// '**' matches zero or more segments.
			res = match(i+1, j) || (j < len(sb) && match(i, j+1))
		case j < len(sb) && sb[j] == "**":
			res = match(i, j+1) || (i < len(sa) && match(i+1, j))
		case i == len(sa) || j == len(sb):
			res = false
		default:
			res = segmentsOverlap(sa[i], sb[j]) && match(i+1, j+1)
		}
		memo[key] = res
		return res
	}
	return match(0, 0)
}

func normalizePattern(p string) []string {
	isDir := strings.HasSuffix(p, "/")
	cleaned := path.Clean(strings.TrimSuffix(p, "/"))
	if cleaned == "." || cleaned == "" {
		return []string{"**"}
	}
	segs := strings.Split(cleaned, "/")
	if isDir {
		segs = append(segs, "**")
	}
	return segs
}

// segmentsOverlap checks whether two single path-segment glob patterns
// (supporting '*' and '?') have a non-empty intersection.
func segmentsOverlap(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	memo := map[[2]int]bool{}
	var dp func(i, j int) bool
	dp = func(i, j int) bool {
		k := [2]int{i, j}
		if v, ok := memo[k]; ok {
			return v
		}
		var res bool
		switch {
		case i == len(ra) && j == len(rb):
			res = true
		case i < len(ra) && ra[i] == '*':
			res = dp(i+1, j) || (j < len(rb) && dp(i, j+1))
		case j < len(rb) && rb[j] == '*':
			res = dp(i, j+1) || (i < len(ra) && dp(i+1, j))
		case i == len(ra) || j == len(rb):
			res = false
		case ra[i] == '?' || rb[j] == '?' || ra[i] == rb[j]:
			res = dp(i+1, j+1)
		default:
			res = false
		}
		memo[k] = res
		return res
	}
	return dp(0, 0)
}

// frontmatter is a minimal zero-dependency YAML frontmatter subset parser.
type frontmatter struct {
	scalars map[string]string
	lists   map[string][]string
}

func (f frontmatter) scalar(k string) string { return f.scalars[k] }
func (f frontmatter) list(k string) []string { return f.lists[k] }

func parseFrontmatter(content string) (frontmatter, string, error) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasPrefix(content, "---\n") {
		return frontmatter{}, "", fmt.Errorf("missing YAML frontmatter opening '---'")
	}
	rest := content[4:]
	end := strings.Index(rest, "\n---\n")
	bodyOffset := 5
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			end = len(rest) - 4
			bodyOffset = 4
		} else {
			return frontmatter{}, "", fmt.Errorf("missing YAML frontmatter closing '---'")
		}
	}
	block := rest[:end]
	body := rest[end+bodyOffset:]

	fm := frontmatter{
		scalars: map[string]string{},
		lists:   map[string][]string{},
	}
	var currentListKey string
	for _, rawLine := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && currentListKey != "" {
			item := unquote(strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			if item != "" {
				fm.lists[currentListKey] = append(fm.lists[currentListKey], item)
			}
			continue
		}
		colon := strings.Index(rawLine, ":")
		if colon < 0 {
			return frontmatter{}, "", fmt.Errorf("malformed frontmatter line: %q", rawLine)
		}
		key := strings.TrimSpace(rawLine[:colon])
		val := strings.TrimSpace(rawLine[colon+1:])
		if val == "" {
			currentListKey = key
			continue
		}
		currentListKey = ""
		if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
			inner := strings.TrimSpace(val[1 : len(val)-1])
			if inner != "" {
				for _, part := range strings.Split(inner, ",") {
					item := unquote(strings.TrimSpace(part))
					if item != "" {
						fm.lists[key] = append(fm.lists[key], item)
					}
				}
			}
			continue
		}
		fm.scalars[key] = unquote(val)
	}
	return fm, body, nil
}

func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func hasHeading(body string, keywords ...string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "#") {
			continue
		}
		lower := strings.ToLower(trimmed)
		for _, kw := range keywords {
			if strings.Contains(lower, strings.ToLower(kw)) {
				return true
			}
		}
	}
	return false
}
