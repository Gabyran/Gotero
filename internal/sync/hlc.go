package sync

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	gosync "sync"
	"time"
)

var ErrClockDrift = errors.New("sync: remote HLC exceeds maximum clock drift")

type HLC struct {
	Wall     int64  `json:"wall"`
	Logical  uint32 `json:"logical"`
	DeviceID string `json:"deviceId"`
}

func (h HLC) IsZero() bool {
	return h.Wall == 0 && h.Logical == 0 && h.DeviceID == ""
}

func (h HLC) Compare(other HLC) int {
	if h.Wall < other.Wall {
		return -1
	}
	if h.Wall > other.Wall {
		return 1
	}
	if h.Logical < other.Logical {
		return -1
	}
	if h.Logical > other.Logical {
		return 1
	}
	return strings.Compare(h.DeviceID, other.DeviceID)
}

func (h HLC) Before(other HLC) bool { return h.Compare(other) < 0 }

func (h HLC) After(other HLC) bool { return h.Compare(other) > 0 }

func (h HLC) Equal(other HLC) bool { return h.Compare(other) == 0 }

func (h HLC) String() string {
	wall := h.Wall
	if wall < 0 {
		wall = 0
	}
	return fmt.Sprintf("%015d-%010d-%s", wall, h.Logical, h.DeviceID)
}

func ParseHLC(s string) (HLC, error) {
	parts := strings.SplitN(strings.TrimSpace(s), "-", 3)
	if len(parts) != 3 {
		return HLC{}, fmt.Errorf("sync: invalid HLC %q", s)
	}
	wall, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || wall < 0 {
		return HLC{}, fmt.Errorf("sync: invalid HLC wall %q", parts[0])
	}
	logical, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil {
		return HLC{}, fmt.Errorf("sync: invalid HLC logical %q", parts[1])
	}
	return HLC{
		Wall:     wall,
		Logical:  uint32(logical),
		DeviceID: parts[2],
	}, nil
}

func (h HLC) MarshalText() ([]byte, error) {
	return []byte(h.String()), nil
}

func (h *HLC) UnmarshalText(text []byte) error {
	if len(strings.TrimSpace(string(text))) == 0 {
		*h = HLC{}
		return nil
	}
	parsed, err := ParseHLC(string(text))
	if err != nil {
		return err
	}
	*h = parsed
	return nil
}

func (h HLC) MarshalJSON() ([]byte, error) {
	type rawHLC struct {
		Wall     int64  `json:"wall"`
		Logical  uint32 `json:"logical"`
		DeviceID string `json:"deviceId"`
	}
	return json.Marshal(rawHLC(h))
}

func (h *HLC) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*h = HLC{}
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		if s == "" {
			*h = HLC{}
			return nil
		}
		parsed, err := ParseHLC(s)
		if err != nil {
			return err
		}
		*h = parsed
		return nil
	}
	type rawHLC struct {
		Wall     int64  `json:"wall"`
		Logical  uint32 `json:"logical"`
		DeviceID string `json:"deviceId"`
	}
	var raw rawHLC
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*h = HLC(raw)
	return nil
}

type ClockOption func(*Clock)

func WithNow(now func() time.Time) ClockOption {
	return func(c *Clock) {
		if now != nil {
			c.now = now
		}
	}
}

func WithInitialHLC(initial HLC) ClockOption {
	return func(c *Clock) {
		if initial.Compare(c.last) > 0 {
			c.last = initial
		}
	}
}

func WithMaxDrift(d time.Duration) ClockOption {
	return func(c *Clock) {
		c.maxDrift = d
	}
}

type Clock struct {
	mu       gosync.Mutex
	deviceID string
	last     HLC
	now      func() time.Time
	maxDrift time.Duration
}

func NewClock(deviceID string, opts ...ClockOption) *Clock {
	c := &Clock{
		deviceID: deviceID,
		now:      time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

func (c *Clock) DeviceID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deviceID
}

func (c *Clock) SetDeviceID(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deviceID = deviceID
}

func (c *Clock) Last() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

func (c *Clock) Restore(h HLC) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if h.Compare(c.last) > 0 {
		c.last = h
	}
}

func (c *Clock) nowMillis() int64 {
	ms := c.now().UnixMilli()
	if ms < 0 {
		return 0
	}
	return ms
}

func (c *Clock) Now() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()

	pt := c.nowMillis()
	if pt > c.last.Wall {
		c.last = HLC{
			Wall:     pt,
			Logical:  0,
			DeviceID: c.deviceID,
		}
		return c.last
	}

	logical := c.last.Logical + 1
	wall := c.last.Wall
	if logical == 0 {

		wall++
	}
	c.last = HLC{
		Wall:     wall,
		Logical:  logical,
		DeviceID: c.deviceID,
	}
	return c.last
}

func (c *Clock) Observe(remote HLC) (HLC, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	pt := c.nowMillis()
	if c.maxDrift > 0 && remote.Wall-pt > c.maxDrift.Milliseconds() {
		return HLC{}, fmt.Errorf("%w: remote=%d local=%d maxDrift=%s", ErrClockDrift, remote.Wall, pt, c.maxDrift)
	}

	lOld := c.last.Wall
	lNew := max(lOld, pt, remote.Wall)

	var logical uint32
	switch {
	case lNew == lOld && lNew == remote.Wall:
		logical = max(c.last.Logical, remote.Logical) + 1
	case lNew == lOld:
		logical = c.last.Logical + 1
	case lNew == remote.Wall:
		logical = remote.Logical + 1
	default:
		logical = 0
	}

	if logical == 0 && (lNew == lOld || lNew == remote.Wall) {
		lNew++
	}

	c.last = HLC{
		Wall:     lNew,
		Logical:  logical,
		DeviceID: c.deviceID,
	}
	return c.last, nil
}
