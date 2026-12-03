package app

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestStartTranslatorsBackgroundRepo(t *testing.T) {
	if os.Getenv("GOTERO_DATA") == "" {
		t.Skip("GOTERO_DATA not set")
	}
	a := perfApp(t, newPerfLap(t))
	if a.translatorRepo() != nil {
		t.Fatal("repo should be empty before startTranslators")
	}
	start := time.Now()
	a.startTranslators()
	took := time.Since(start)
	if took > 5*time.Millisecond {
		t.Fatalf("startTranslators blocked for %s", took)
	}
	if a.translatorRepo() != nil {
		t.Fatal("startTranslators should return before the repo is loaded")
	}
	select {
	case <-a.repoReady:
	case <-time.After(3 * time.Second):
		t.Fatal("translator repo never became ready")
	}
	repo := a.translatorRepo()
	if repo == nil {
		t.Fatal("repo is still nil after the background load")
	}
	if repo.Len() == 0 {
		t.Fatal("repo has no translators")
	}
	all, err := translatorRegistry{repo: a.translatorRepo}.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("registry is empty after the repo arrived")
	}
}
