package connector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"
)

const DefaultPairingTTL = 3 * time.Minute

var (
	ErrPairingNotFound = errors.New("connector: pairing request not found")
	ErrPairingExpired  = errors.New("connector: pairing request expired")
	ErrPairingResolved = errors.New("connector: pairing request already resolved")
)

type PairingStatus string

const (
	PairingPending  PairingStatus = "pending"
	PairingApproved PairingStatus = "approved"
	PairingRejected PairingStatus = "rejected"
	PairingExpired  PairingStatus = "expired"
)

type PairedClient struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Browser    string    `json:"browser,omitempty"`
	TokenHash  string    `json:"-"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitempty"`
}

// CaptureTokenStore persists paired browser extension clients (storing token hashes only).
type CaptureTokenStore interface {
	ListTokens(ctx context.Context) ([]PairedClient, error)
	SaveToken(ctx context.Context, client PairedClient) error
	DeleteToken(ctx context.Context, clientID string) error
}

type MemoryCaptureTokenStore struct {
	mu      sync.Mutex
	clients map[string]PairedClient
}

func NewMemoryCaptureTokenStore() *MemoryCaptureTokenStore {
	return &MemoryCaptureTokenStore{
		clients: map[string]PairedClient{},
	}
}

func (s *MemoryCaptureTokenStore) ListTokens(context.Context) ([]PairedClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PairedClient, 0, len(s.clients))
	for _, c := range s.clients {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *MemoryCaptureTokenStore) SaveToken(_ context.Context, client PairedClient) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[client.ID] = client
	return nil
}

func (s *MemoryCaptureTokenStore) DeleteToken(_ context.Context, clientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.clients[clientID]; !ok {
		return ErrNotFound
	}
	delete(s.clients, clientID)
	return nil
}

type PairingChallenge struct {
	PairID    string        `json:"pairID"`
	Code      string        `json:"code"`
	Name      string        `json:"clientName"`
	Browser   string        `json:"browser,omitempty"`
	Status    PairingStatus `json:"status"`
	CreatedAt time.Time     `json:"createdAt"`
	ExpiresAt time.Time     `json:"expiresAt"`
}

type PairingStatusResult struct {
	PairID     string        `json:"pairID"`
	Status     PairingStatus `json:"status"`
	Token      string        `json:"token,omitempty"`
	ClientID   string        `json:"clientID,omitempty"`
	ClientName string        `json:"clientName,omitempty"`
	Browser    string        `json:"browser,omitempty"`
	ExpiresIn  int           `json:"expiresIn,omitempty"`
}

type pairingEntry struct {
	challenge PairingChallenge
	rawToken  string
	clientID  string
}

type PairingManager struct {
	mu         sync.Mutex
	entries    map[string]*pairingEntry
	tokenStore CaptureTokenStore
	ttl        time.Duration
	now        func() time.Time
}

func NewPairingManager(tokenStore CaptureTokenStore, ttl time.Duration) *PairingManager {
	if tokenStore == nil {
		tokenStore = NewMemoryCaptureTokenStore()
	}
	if ttl <= 0 {
		ttl = DefaultPairingTTL
	}
	return &PairingManager{
		entries:    map[string]*pairingEntry{},
		tokenStore: tokenStore,
		ttl:        ttl,
		now:        time.Now,
	}
}

func (m *PairingManager) StartPairing(clientName, browser string) (PairingChallenge, error) {
	clientName = strings.TrimSpace(clientName)
	if clientName == "" {
		clientName = "Gotero Browser Extension"
	}
	browser = strings.TrimSpace(browser)

	pairID, err := randomHex(16)
	if err != nil {
		return PairingChallenge{}, err
	}
	code, err := randomFourDigits()
	if err != nil {
		return PairingChallenge{}, err
	}

	now := m.currentTime()
	ch := PairingChallenge{
		PairID:    pairID,
		Code:      code,
		Name:      clientName,
		Browser:   browser,
		Status:    PairingPending,
		CreatedAt: now,
		ExpiresAt: now.Add(m.ttl),
	}

	m.mu.Lock()
	m.gcLocked(now)
	m.entries[pairID] = &pairingEntry{challenge: ch}
	m.mu.Unlock()
	return ch, nil
}

func (m *PairingManager) PendingPairings() []PairingChallenge {
	now := m.currentTime()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gcLocked(now)
	var out []PairingChallenge
	for _, e := range m.entries {
		if e.challenge.Status == PairingPending && !now.After(e.challenge.ExpiresAt) {
			out = append(out, e.challenge)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (m *PairingManager) ApprovePairing(ctx context.Context, pairID string) (PairedClient, error) {
	now := m.currentTime()
	m.mu.Lock()
	e, ok := m.entries[pairID]
	if !ok {
		m.mu.Unlock()
		return PairedClient{}, ErrPairingNotFound
	}
	if now.After(e.challenge.ExpiresAt) {
		e.challenge.Status = PairingExpired
		m.mu.Unlock()
		return PairedClient{}, ErrPairingExpired
	}
	if e.challenge.Status != PairingPending {
		m.mu.Unlock()
		return PairedClient{}, ErrPairingResolved
	}

	rawToken, err := randomToken()
	if err != nil {
		m.mu.Unlock()
		return PairedClient{}, err
	}
	clientID, err := randomHex(8)
	if err != nil {
		m.mu.Unlock()
		return PairedClient{}, err
	}
	client := PairedClient{
		ID:        clientID,
		Name:      e.challenge.Name,
		Browser:   e.challenge.Browser,
		TokenHash: hashToken(rawToken),
		CreatedAt: now,
	}
	e.challenge.Status = PairingApproved
	e.rawToken = rawToken
	e.clientID = clientID
	m.mu.Unlock()

	if err := m.tokenStore.SaveToken(ctx, client); err != nil {
		return PairedClient{}, err
	}
	return client, nil
}

func (m *PairingManager) RejectPairing(pairID string) error {
	now := m.currentTime()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[pairID]
	if !ok {
		return ErrPairingNotFound
	}
	if now.After(e.challenge.ExpiresAt) {
		e.challenge.Status = PairingExpired
		return ErrPairingExpired
	}
	if e.challenge.Status != PairingPending {
		return ErrPairingResolved
	}
	e.challenge.Status = PairingRejected
	e.rawToken = ""
	return nil
}

func (m *PairingManager) GetStatus(pairID string) (PairingStatusResult, error) {
	now := m.currentTime()
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[pairID]
	if !ok {
		return PairingStatusResult{}, ErrPairingNotFound
	}
	if e.challenge.Status == PairingPending && now.After(e.challenge.ExpiresAt) {
		e.challenge.Status = PairingExpired
	}
	res := PairingStatusResult{
		PairID:     e.challenge.PairID,
		Status:     e.challenge.Status,
		ClientName: e.challenge.Name,
		Browser:    e.challenge.Browser,
	}
	switch e.challenge.Status {
	case PairingPending:
		rem := int(e.challenge.ExpiresAt.Sub(now).Seconds())
		if rem < 0 {
			rem = 0
		}
		res.ExpiresIn = rem
	case PairingApproved:
		if now.After(e.challenge.ExpiresAt) {
			e.rawToken = ""
			res.Status = PairingExpired
			return res, nil
		}
		res.Token = e.rawToken
		res.ClientID = e.clientID
	}
	return res, nil
}

func (m *PairingManager) Authenticate(ctx context.Context, rawToken string) (PairedClient, bool) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return PairedClient{}, false
	}
	wantHash := hashToken(rawToken)
	clients, err := m.tokenStore.ListTokens(ctx)
	if err != nil {
		return PairedClient{}, false
	}
	for _, c := range clients {
		if len(c.TokenHash) == len(wantHash) &&
			subtle.ConstantTimeCompare([]byte(c.TokenHash), []byte(wantHash)) == 1 {
			c.LastUsedAt = m.currentTime()
			_ = m.tokenStore.SaveToken(ctx, c)
			return c, true
		}
	}
	return PairedClient{}, false
}

func (m *PairingManager) ListClients(ctx context.Context) ([]PairedClient, error) {
	return m.tokenStore.ListTokens(ctx)
}

func (m *PairingManager) RevokeToken(ctx context.Context, clientID string) error {
	return m.tokenStore.DeleteToken(ctx, clientID)
}

func (m *PairingManager) currentTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m *PairingManager) gcLocked(now time.Time) {
	// Keep resolved/expired entries for a short grace window after ExpiresAt so polling sees final status,
	// then delete them (along with any rawToken).
	cutoff := now.Add(-m.ttl)
	for id, e := range m.entries {
		if e.challenge.ExpiresAt.Before(cutoff) {
			e.rawToken = ""
			delete(m.entries, id)
		}
	}
}

func hashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "gtr_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func randomFourDigits() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%04d", n.Int64()), nil
}
