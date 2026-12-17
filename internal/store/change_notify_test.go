package store

import (
	"testing"
	"time"
)

func TestStoreSubscribeChangesNotifiesAndUnsubscribes(t *testing.T) {
	st, _ := libStore(t)
	ch, unsub := st.SubscribeChanges()
	defer unsub()

	select {
	case <-ch:
		t.Fatal("unexpected notification before any write")
	default:
	}

	if err := st.Exec(`INSERT INTO collections(id, key, library, name, parent, version, synced) VALUES(91, 'SUBCOLL1', 1, 'Alpha', 0, 1, 1)`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("missing notification after Exec")
	}

	if err := st.Batch([]Stmt{{SQL: `UPDATE collections SET name='Beta' WHERE id=91`}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("missing notification after Batch")
	}

	if err := st.SetPref("test.sub.pref", "1"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("missing notification after SetPref")
	}

	for i := 0; i < 8; i++ {
		if err := st.SetPref("test.sub.burst", "v"); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("missing coalesced burst notification")
	}
	select {
	case <-ch:
		t.Fatal("burst notifications were not coalesced")
	default:
	}

	unsub()
	if err := st.SetPref("test.sub.after", "2"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
		t.Fatal("received notification after unsubscribe")
	case <-time.After(30 * time.Millisecond):
	}
}

func TestStoreChangeCounterMonotonicAndClosedError(t *testing.T) {
	st, _ := libStore(t)
	_ = libItem(t, st, "CNTMON01", "book", "First", 0, 1)
	c0, err := st.ChangeCounter()
	if err != nil || c0 <= 0 {
		t.Fatalf("initial ChangeCounter = %d, %v", c0, err)
	}
	if err := st.SetPref("test.cnt.pref", "a"); err != nil {
		t.Fatal(err)
	}
	c1, err := st.ChangeCounter()
	if err != nil || c1 <= c0 {
		t.Fatalf("ChangeCounter after SetPref = %d -> %d, %v", c0, c1, err)
	}
	if err := st.Batch([]Stmt{{SQL: `UPDATE prefs SET v='b' WHERE k='test.cnt.pref'`}}); err != nil {
		t.Fatal(err)
	}
	c2, err := st.ChangeCounter()
	if err != nil || c2 <= c1 {
		t.Fatalf("ChangeCounter after Batch = %d -> %d, %v", c1, c2, err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeCounter(); err == nil {
		t.Fatal("expected error from ChangeCounter on closed store")
	}
}
