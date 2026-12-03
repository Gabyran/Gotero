package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/cockroachdb/pebble"
	"gotero/tokenize"
)

type pebbleStore struct {
	dir string
	db  *pebble.DB
}

func newPebble() *pebbleStore { return &pebbleStore{} }

func (p *pebbleStore) Name() string { return "pebble-kv" }

func (p *pebbleStore) Open(dir string) error {
	p.dir = filepath.Join(dir, "pebble")
	db, err := pebble.Open(p.dir, &pebble.Options{})
	if err != nil {
		return err
	}
	p.db = db
	return nil
}

func idKey(prefix byte, id int64) []byte {
	k := make([]byte, 9)
	k[0] = prefix
	binary.BigEndian.PutUint64(k[1:], uint64(id))
	return k
}

func postKey(tok string, id int64) []byte {
	k := make([]byte, 0, len(tok)+10)
	k = append(k, 't')
	k = append(k, tok...)
	k = append(k, 0)
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(id))
	return append(k, b[:]...)
}

func collKey(id int64) []byte { return idKey('c', id) }

func (p *pebbleStore) Import(c *Corpus) error {
	batch := p.db.NewBatch()
	n := 0
	flush := func() error {
		if err := batch.Commit(pebble.Sync); err != nil {
			return err
		}
		batch = p.db.NewBatch()
		n = 0
		return nil
	}
	for _, d := range c.Docs {
		val := strings.Join([]string{d.Title, d.Creators, d.Date, d.Type, d.Key}, "\x00")
		if err := batch.Set(idKey('m', d.ID), []byte(val), nil); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, f := range []string{d.Title, d.Creators, d.Text} {
			for _, t := range tokenize.Tokens(f) {
				if seen[t] {
					continue
				}
				seen[t] = true
				if err := batch.Set(postKey(t, d.ID), nil, nil); err != nil {
					return err
				}
			}
		}
		n++
		if n >= 2000 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	for _, cl := range c.Colls {
		val := strings.Join([]string{cl.Name, string(rune('0' + cl.Parent))}, "\x00")
		if err := p.db.Set(collKey(cl.ID), []byte(val), pebble.Sync); err != nil {
			return err
		}
	}
	for cid, ids := range c.Mem {
		for _, id := range ids {
			k := make([]byte, 9)
			k[0] = 'i'
			binary.BigEndian.PutUint64(k[1:], uint64(cid))
			var b [8]byte
			binary.BigEndian.PutUint64(b[:], uint64(id))
			if err := p.db.Set(append(k, b[:]...), nil, nil); err != nil {
				return err
			}
		}
	}
	return p.db.Flush()
}

func (p *pebbleStore) Search(q string, limit int) ([]Hit, error) {
	toks := tokenize.Tokens(q)
	if len(toks) == 0 {
		return nil, nil
	}
	score := map[int64]int{}
	for i, t := range toks {
		prefix := postKey(t, 0)[:len(t)+2]
		last := i == len(toks)-1
		it, err := p.db.NewIter(&pebble.IterOptions{LowerBound: prefix, UpperBound: append(append([]byte{}, prefix...), 0xff)})
		if err != nil {
			return nil, err
		}
		count := 0
		for it.First(); it.Valid(); it.Next() {
			k := it.Key()
			if len(k) != len(prefix)+8 {
				continue
			}
			id := int64(binary.BigEndian.Uint64(k[len(prefix):]))
			score[id]++
			count++
			if count > 20000 {
				break
			}
		}
		it.Close()
		_ = last
	}
	ids := make([]int64, 0, len(score))
	for id, s := range score {
		if s == len(toks) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(a, b int) bool { return score[ids[a]] > score[ids[b]] })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]Hit, 0, len(ids))
	for _, id := range ids {
		v, closer, err := p.db.Get(idKey('m', id))
		if err != nil {
			continue
		}
		parts := bytes.SplitN(v, []byte{0}, 3)
		if len(parts) == 3 {
			out = append(out, Hit{ID: id, Title: string(parts[0]), Creators: string(parts[1])})
		}
		closer.Close()
	}
	return out, nil
}

func (p *pebbleStore) Collections() ([]CollRow, error) {
	it, err := p.db.NewIter(&pebble.IterOptions{LowerBound: []byte{'c'}, UpperBound: []byte{'d'}})
	if err != nil {
		return nil, err
	}
	defer it.Close()
	var out []CollRow
	for it.First(); it.Valid(); it.Next() {
		k := it.Key()
		if len(k) != 9 {
			continue
		}
		id := int64(binary.BigEndian.Uint64(k[1:]))
		name := string(bytes.SplitN(it.Value(), []byte{0}, 2)[0])
		out = append(out, CollRow{ID: id, Name: name, Count: p.countMembers(id)})
	}
	return out, nil
}

func (p *pebbleStore) countMembers(coll int64) int {
	k := make([]byte, 9)
	k[0] = 'i'
	binary.BigEndian.PutUint64(k[1:], uint64(coll))
	it, err := p.db.NewIter(&pebble.IterOptions{LowerBound: k, UpperBound: append(append([]byte{}, k...), 0xff)})
	if err != nil {
		return 0
	}
	defer it.Close()
	n := 0
	for it.First(); it.Valid(); it.Next() {
		n++
	}
	return n
}

func (p *pebbleStore) ItemList(coll int64, sortBy string) ([]Row, error) {
	k := make([]byte, 9)
	k[0] = 'i'
	binary.BigEndian.PutUint64(k[1:], uint64(coll))
	it, err := p.db.NewIter(&pebble.IterOptions{LowerBound: k, UpperBound: append(append([]byte{}, k...), 0xff)})
	if err != nil {
		return nil, err
	}
	var out []Row
	for it.First(); it.Valid(); it.Next() {
		key := it.Key()
		if len(key) != 17 {
			continue
		}
		id := int64(binary.BigEndian.Uint64(key[9:]))
		v, closer, err := p.db.Get(idKey('m', id))
		if err != nil {
			continue
		}
		parts := bytes.SplitN(v, []byte{0}, 4)
		if len(parts) == 4 {
			out = append(out, Row{ID: id, Title: string(parts[0]), Creators: string(parts[1]), Date: string(parts[2])})
		}
		closer.Close()
	}
	it.Close()
	sort.Slice(out, func(a, b int) bool { return out[a].Title < out[b].Title })
	return out, nil
}

func (p *pebbleStore) Close() error { return p.db.Close() }

func (p *pebbleStore) SizeBytes() int64 {
	var n int64
	filepath.Walk(p.dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n
}
