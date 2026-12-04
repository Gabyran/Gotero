package store

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestPrefCacheConcurrencyAndCaseInsensitiveInvalidation(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.SetPref("k1", "v1"); err != nil {
		t.Fatal(err)
	}
	if got := st.Pref("k1", ""); got != "v1" {
		t.Fatalf("Pref(k1) = %q, want v1", got)
	}

	// Uppercase SQL table name must still invalidate pref cache.
	if err := st.Exec(`DELETE FROM PREFS WHERE k=?`, "k1"); err != nil {
		t.Fatal(err)
	}
	if got := st.Pref("k1", "fallback"); got != "fallback" {
		t.Fatalf("after DELETE FROM PREFS, Pref(k1) = %q, want fallback", got)
	}

	// Concurrent SetPref + Pref + raw Exec invalidations must never leave stale values.
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		g := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 40; i++ {
				key := fmt.Sprintf("race.%d", g)
				val := fmt.Sprintf("val-%d", i)
				if err := st.SetPref(key, val); err != nil {
					t.Errorf("SetPref: %v", err)
					return
				}
				_ = st.Pref(key, "")
				if i%10 == 0 {
					st.invalidatePrefs()
				}
			}
		}()
	}
	wg.Wait()
	for g := 0; g < 4; g++ {
		key := fmt.Sprintf("race.%d", g)
		if got := st.Pref(key, ""); got != "val-39" {
			t.Fatalf("final Pref(%s) = %q, want val-39", key, got)
		}
	}
}
