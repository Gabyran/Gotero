package langtr

import "sync"

type cache struct {
	mu    sync.Mutex
	items map[string]Result
	order []string
	max   int
}

func (c *cache) init(max int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = map[string]Result{}
	c.order = nil
	c.max = max
}

func (c *cache) get(key string) (Result, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.items[key]
	return r, ok
}

func (c *cache) put(key string, r Result) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]Result{}
	}
	if c.max <= 0 {
		c.max = 200
	}
	if _, ok := c.items[key]; ok {
		c.items[key] = r
		return
	}
	for len(c.order) >= c.max {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.items, old)
	}
	c.items[key] = r
	c.order = append(c.order, key)
}

func (c *cache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

func cacheKey(service, from, to, text string) string {
	return service + "\x00" + from + "\x00" + to + "\x00" + text
}
