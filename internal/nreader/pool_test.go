package nreader

import (
	"testing"
)

func TestPoolTrimDropsReferences(t *testing.T) {
	p := NewPool(4, 32<<20)
	img1 := p.Get(1000, 1000)
	img2 := p.Get(1000, 1000)
	p.Put(img1)
	p.Put(img2)

	if st := p.Stats(); st.Idle != 2 || st.Live != 0 || st.Bytes == 0 {
		t.Fatalf("unexpected stats before Trim: %+v", st)
	}

	p.Trim()
	if st := p.Stats(); st.Idle != 0 || st.Live != 0 || st.Bytes != 0 {
		t.Fatalf("unexpected stats after Trim: %+v", st)
	}
	if len(p.free) != 0 {
		t.Fatalf("expected p.free to be empty after Trim, got %d keys", len(p.free))
	}

	img3 := p.Get(800, 600)
	p.Put(img3)
	reused := p.Get(800, 600)
	if reused != img3 {
		t.Fatalf("expected reused buffer")
	}
	if len(p.free) != 0 {
		t.Fatalf("expected p.free to delete empty bucket after Get, got %d keys", len(p.free))
	}

	k := bufferKey{W: 640, H: 480}
	a := p.Get(640, 480)
	b := p.Get(640, 480)
	p.Put(a)
	p.Put(b)
	fullBacking := p.free[k]
	if len(fullBacking) != 2 {
		t.Fatalf("expected 2 entries in bucket, got %d", len(fullBacking))
	}
	got := p.Get(640, 480)
	if got != b {
		t.Fatalf("expected LIFO reuse of b")
	}
	if fullBacking[1] != nil {
		t.Fatalf("expected popped tail slot [1] to be nil for GC, still holds pointer")
	}
	if len(p.free[k]) != 1 {
		t.Fatalf("expected 1 remaining entry in bucket, got %d", len(p.free[k]))
	}

	p.Put(got)
	fullBacking = p.free[k]
	p.mu.Lock()
	p.trimLocked(1)
	p.mu.Unlock()
	if fullBacking[1] != nil {
		t.Fatalf("expected trimmed tail slot [1] to be nil for GC, still holds pointer")
	}
	p.Trim()
}

func TestCachePutOverwriteReturnsOldImageToPool(t *testing.T) {
	p := NewPool(4, 16<<20)
	c := NewCache(p, 16<<20)
	k := TileKey{Page: 0, W: 64, H: 64, Scale: 1}
	img1 := p.Get(64, 64)
	img2 := p.Get(64, 64)
	c.Put(k, img1)
	c.Put(k, img2)
	c.Clear()
	if st := p.Stats(); st.Live != 0 {
		t.Fatalf("expected pool Live == 0 after overwrite + Clear, got %+v", st)
	}
}
