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

// ErrClockDrift is returned by Clock.Observe when a remote HLC's physical wall
// clock exceeds the configured maximum forward drift relative to local time.
var ErrClockDrift = errors.New("sync: remote HLC exceeds maximum clock drift")

// HLC represents a Hybrid Logical Clock timestamp consisting of a physical
// millisecond timestamp (Wall), a monotonic logical counter (Logical), and a
// stable DeviceID tie-breaker to guarantee a strict total order across devices.
type HLC struct {
	Wall     int64  `json:"wall"`
	Logical  uint32 `json:"logical"`
	DeviceID string `json:"deviceId"`
}

// IsZero reports whether the HLC is the zero value.
func (h HLC) IsZero() bool {
	return h.Wall == 0 && h.Logical == 0 && h.DeviceID == ""
}

// Compare imposes a strict total order on HLC values:
// Wall -> Logical -> DeviceID.
// Returns -1 if h < other, 0 if equal, +1 if h > other.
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

// Before reports whether h is strictly before other.
func (h HLC) Before(other HLC) bool { return h.Compare(other) < 0 }

// After reports whether h is strictly after other.
func (h HLC) After(other HLC) bool { return h.Compare(other) > 0 }

// Equal reports whether h equals other.
func (h HLC) Equal(other HLC) bool { return h.Compare(other) == 0 }

// String formats the HLC in a canonical, fixed-width lexicographically sortable
// representation: "<15-digit-wall-ms>-<10-digit-logical>-<deviceId>".
func (h HLC) String() string {
	wall := h.Wall
	if wall < 0 {
		wall = 0
	}
	return fmt.Sprintf("%015d-%010d-%s", wall, h.Logical, h.DeviceID)
}

// ParseHLC parses the canonical HLC string representation produced by String().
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

// MarshalText implements encoding.TextMarshaler.
func (h HLC) MarshalText() ([]byte, error) {
	return []byte(h.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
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

// MarshalJSON serializes the HLC as a JSON object.
func (h HLC) MarshalJSON() ([]byte, error) {
	type rawHLC struct {
		Wall     int64  `json:"wall"`
		Logical  uint32 `json:"logical"`
		DeviceID string `json:"deviceId"`
	}
	return json.Marshal(rawHLC(h))
}

// UnmarshalJSON deserializes either a JSON object or a canonical HLC string.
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

// ClockOption configures a Clock instance.
type ClockOption func(*Clock)

// WithNow overrides the physical time source used by Clock.
func WithNow(now func() time.Time) ClockOption {
	return func(c *Clock) {
		if now != nil {
			c.now = now
		}
	}
}

// WithInitialHLC seeds the clock with a previously persisted HLC so timestamps
// remain strictly monotonic across restarts.
func WithInitialHLC(initial HLC) ClockOption {
	return func(c *Clock) {
		if initial.Compare(c.last) > 0 {
			c.last = initial
		}
	}
}

// WithMaxDrift configures the maximum forward physical clock skew allowed when
// observing remote HLCs. A non-positive duration disables drift rejection.
func WithMaxDrift(d time.Duration) ClockOption {
	return func(c *Clock) {
		c.maxDrift = d
	}
}

// Clock generates strictly monotonically increasing Hybrid Logical Clock
// timestamps for a single local device.
type Clock struct {
	mu       gosync.Mutex
	deviceID string
	last     HLC
	now      func() time.Time
	maxDrift time.Duration
}

// NewClock constructs an HLC Clock bound to deviceID.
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

// DeviceID returns the clock's bound device identifier.
func (c *Clock) DeviceID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.deviceID
}

// SetDeviceID updates the clock's device identifier (e.g. after fingerprint rotation)
// while preserving its monotonic watermark.
func (c *Clock) SetDeviceID(deviceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deviceID = deviceID
}

// Last returns the most recently generated or observed HLC watermark.
func (c *Clock) Last() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Restore advances the internal watermark if h is newer than the current watermark.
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

// Now generates the next local HLC timestamp, guaranteed strictly greater than
// any previously issued or observed HLC on this clock.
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
		// uint32 wraparound fallback
		wall++
	}
	c.last = HLC{
		Wall:     wall,
		Logical:  logical,
		DeviceID: c.deviceID,
	}
	return c.last
}

// Observe advances the clock upon receiving a remote HLC and returns a new
// local HLC strictly greater than both the previous watermark and remote.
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
