package operator

import (
	"context"
	"slices"
	"sync"
)

// MemStore keeps everything in memory: for tests, and the fake behind
// the admin API's tests.
type MemStore struct {
	mu       sync.Mutex
	accounts map[string]Account
	recovery map[string][]string
	invites  map[string]Invite
	sessions map[string]Session // by secret hash
	tokens   map[string]Token   // by secret hash
}

func NewMemStore() *MemStore {
	return &MemStore{accounts: map[string]Account{}, recovery: map[string][]string{},
		invites: map[string]Invite{}, sessions: map[string]Session{}, tokens: map[string]Token{}}
}

func (m *MemStore) CreateAccount(_ context.Context, a Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[a.ID] = a
	return nil
}

func (m *MemStore) UpdateAccount(ctx context.Context, a Account) error {
	return m.CreateAccount(ctx, a)
}

func (m *MemStore) Account(_ context.Context, id string) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return a, nil
}

func (m *MemStore) AccountByEmail(_ context.Context, email string) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if a.Email == email {
			return a, nil
		}
	}
	return Account{}, ErrNotFound
}

func (m *MemStore) ListAccounts(context.Context) ([]Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return values(m.accounts), nil
}

func (m *MemStore) SetRecoveryCodes(_ context.Context, id string, hashes []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recovery[id] = slices.Clone(hashes)
	return nil
}

func (m *MemStore) UseRecoveryCode(_ context.Context, id, hash string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	codes := m.recovery[id]
	i := slices.Index(codes, hash)
	if i < 0 {
		return false, nil
	}
	m.recovery[id] = slices.Delete(codes, i, i+1)
	return true, nil
}

func (m *MemStore) PutInvite(_ context.Context, inv Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invites[inv.SecretHash] = inv
	return nil
}

func (m *MemStore) InviteByHash(_ context.Context, hash string) (Invite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[hash]
	if !ok {
		return Invite{}, ErrNotFound
	}
	return inv, nil
}

func (m *MemStore) UseInvite(_ context.Context, hash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv := m.invites[hash]
	inv.Used = true
	m.invites[hash] = inv
	return nil
}

func (m *MemStore) PutSession(_ context.Context, s Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[s.SecretHash] = s
	return nil
}

func (m *MemStore) SessionByHash(_ context.Context, hash string) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[hash]
	if !ok {
		return Session{}, ErrNotFound
	}
	return s, nil
}

func (m *MemStore) UpdateSession(ctx context.Context, s Session) error { return m.PutSession(ctx, s) }

func (m *MemStore) ListSessions(_ context.Context, accountID string) ([]Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return filter(m.sessions, func(s Session) bool { return s.AccountID == accountID }), nil
}

func (m *MemStore) RevokeSessions(_ context.Context, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, s := range m.sessions {
		if s.AccountID == accountID {
			s.Revoked = true
			m.sessions[k] = s
		}
	}
	return nil
}

func (m *MemStore) PutToken(_ context.Context, t Token) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokens[t.SecretHash] = t
	return nil
}

func (m *MemStore) TokenByHash(_ context.Context, hash string) (Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tokens[hash]
	if !ok {
		return Token{}, ErrNotFound
	}
	return t, nil
}

func (m *MemStore) UpdateToken(ctx context.Context, t Token) error { return m.PutToken(ctx, t) }

func (m *MemStore) ListTokens(_ context.Context, accountID string) ([]Token, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return filter(m.tokens, func(t Token) bool { return t.AccountID == accountID }), nil
}

func (m *MemStore) RevokeTokens(_ context.Context, accountID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, t := range m.tokens {
		if t.AccountID == accountID {
			t.Revoked = true
			m.tokens[k] = t
		}
	}
	return nil
}

func values[K comparable, V any](m map[K]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func filter[K comparable, V any](m map[K]V, keep func(V) bool) []V {
	var out []V
	for _, v := range m {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}
