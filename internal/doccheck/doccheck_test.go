package doccheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathsOverlap(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"internal/app/foo.go", "internal/app/foo.go", true},
		{"internal/app/foo.go", "internal/app/bar.go", false},
		{"internal/app/", "internal/app/foo.go", true},
		{"internal/app/", "internal/app/sub/foo.go", true},
		{"internal/app/xpi_*.go", "internal/app/xpi_menus.go", true},
		{"internal/app/xpi_*.go", "internal/app/reader_*.go", false},
		{"internal/app/*_test.go", "internal/app/xpi_*.go", true},
		{"internal/**/*.go", "internal/app/foo.go", true},
		{"internal/citekey/", "internal/bibtex/", false},
		{"docs/adr/000?.md", "docs/adr/0001.md", true},
		{"docs/adr/000?.md", "docs/adr/00010.md", false},
	}
	for _, tc := range cases {
		if got := PathsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("PathsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := PathsOverlap(tc.b, tc.a); got != tc.want {
			t.Errorf("PathsOverlap(%q, %q) symmetric = %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}

func TestCheckRepoDetectsErrors(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "pkg", "a.go"), "package pkg\n")
	mustWrite(t, filepath.Join(root, "docs", "adr", "0001-old.md"), `---
id: ADR-0001
title: Old Decision
status: superseded
superseded_by: ADR-9999
date: 2026-12-02
owners: [gabi]
---
## 背景
x
## 决策
y
## 后果
z
`)
	mustWrite(t, filepath.Join(root, "docs", "prd", "0001-demo", "README.md"), `---
id: PRD-0001
title: Demo
status: in_progress
date: 2026-12-02
adrs: [ADR-0001]
---
# Demo
`)
	mustWrite(t, filepath.Join(root, "docs", "prd", "0001-demo", "tasks.json"), `{
  "prd": "PRD-0001",
  "work_packages": [
    {
      "id": "WP-1",
      "title": "A",
      "wave": 1,
      "status": "in_progress",
      "owner_role": "Opus5.5",
      "allowed_paths": ["pkg/a*.go"],
      "existing_refs": ["pkg/missing.go"],
      "acceptance": ["ok"]
    },
    {
      "id": "WP-2",
      "title": "B",
      "wave": 1,
      "status": "pending",
      "owner_role": "Sonnet5.5",
      "allowed_paths": ["pkg/alpha.go"],
      "acceptance": ["ok"]
    }
  ]
}`)

	rep := CheckRepo(root)
	joined := strings.Join(rep.Errors, "\n")
	for _, want := range []string{
		"superseded_by \"ADR-9999\" does not exist",
		"active PRD references superseded ADR ADR-0001",
		"existing_ref \"pkg/missing.go\" does not exist",
		"wave 1 (repo .) path collision between WP-1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
}

func TestCheckRepoCrossPRDOverlap(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "docs", "adr", "0001-base.md"), `---
id: ADR-0001
title: Base
status: accepted
date: 2026-12-02
owners: [gabi]
---
## Context
c
## Decision
d
## Consequences
q
`)
	for _, id := range []string{"0001-first", "0002-second"} {
		num := id[:4]
		mustWrite(t, filepath.Join(root, "docs", "prd", id, "README.md"), "---\nid: PRD-"+num+"\ntitle: T\nstatus: in_progress\ndate: 2026-12-02\nadrs: [ADR-0001]\n---\n")
		mustWrite(t, filepath.Join(root, "docs", "prd", id, "tasks.json"), `{
  "prd": "PRD-`+num+`",
  "work_packages": [{
    "id": "WP-1",
    "title": "shared",
    "wave": 1,
    "status": "in_progress",
    "owner_role": "Hydrogen",
    "allowed_paths": ["internal/app/settings.go"],
    "acceptance": ["ok"]
  }]
}`)
	}
	rep := CheckRepo(root)
	joined := strings.Join(rep.Errors, "\n")
	if !strings.Contains(joined, "cross-PRD collision") {
		t.Fatalf("expected cross-PRD collision error, got:\n%s", joined)
	}
}

func TestCheckRepoCycleAndWaveOrder(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "docs", "adr", "0001-base.md"), `---
id: ADR-0001
title: Base
status: accepted
date: 2026-12-02
owners: [gabi]
---
## 背景
c
## 决策
d
## 后果
q
`)
	mustWrite(t, filepath.Join(root, "docs", "prd", "0001-cyc", "README.md"), `---
id: PRD-0001
title: Cyc
status: draft
date: 2026-12-02
adrs: [ADR-0001]
---
`)
	mustWrite(t, filepath.Join(root, "docs", "prd", "0001-cyc", "tasks.json"), `{
  "prd": "PRD-0001",
  "work_packages": [
    {
      "id": "WP-1",
      "title": "One",
      "wave": 1,
      "status": "pending",
      "owner_role": "Opus5.5",
      "depends_on": ["WP-2"],
      "allowed_paths": ["a.go"],
      "acceptance": ["ok"]
    },
    {
      "id": "WP-2",
      "title": "Two",
      "wave": 2,
      "status": "pending",
      "owner_role": "Sonnet5.5",
      "depends_on": ["WP-1"],
      "allowed_paths": ["b.go"],
      "acceptance": ["ok"]
    }
  ]
}`)
	rep := CheckRepo(root)
	joined := strings.Join(rep.Errors, "\n")
	for _, want := range []string{
		"which is later than wave 1",
		"dependency cycle detected",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected error containing %q, got:\n%s", want, joined)
		}
	}
}

func TestRepoDocs(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(wd, "..", ".."))
	rep := CheckRepo(repoRoot)
	if len(rep.ADRs) == 0 {
		t.Fatalf("expected at least 1 ADR in %s/docs/adr", repoRoot)
	}
	if len(rep.PRDs) == 0 {
		t.Fatalf("expected at least 1 PRD in %s/docs/prd", repoRoot)
	}
	if len(rep.Errors) > 0 {
		t.Fatalf("doccheck failed with %d error(s):\n- %s", len(rep.Errors), strings.Join(rep.Errors, "\n- "))
	}
}

func mustWrite(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
