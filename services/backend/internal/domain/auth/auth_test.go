package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/sunkek/mishap"

	"github.com/sunkek/samsara-template/backend/internal/common/e"
	"github.com/sunkek/samsara-template/backend/internal/domain/auth/model"
)

// stubDB is an in-memory auth.DB. byEmail/byID are looked up by the use cases;
// a nil entry makes the lookup return a not-found error. down makes every lookup
// fail the way an unreachable database does.
type stubDB struct {
	byEmail   map[string]model.User
	byID      map[string]model.User
	insertErr error
	down      bool
}

var errDBDown = errors.New("connection refused")

func (s *stubDB) InsertUser(_ context.Context, u model.User) (model.User, error) {
	if s.insertErr != nil {
		return model.User{}, s.insertErr
	}
	return u, nil
}

func (s *stubDB) GetUserByEmail(_ context.Context, email string) (model.User, error) {
	if s.down {
		return model.User{}, errDBDown
	}
	if u, ok := s.byEmail[email]; ok {
		return u, nil
	}
	return model.User{}, mishap.New("user not found", e.NotFound)
}

func (s *stubDB) GetUserByID(_ context.Context, id string) (model.User, error) {
	if s.down {
		return model.User{}, errDBDown
	}
	if u, ok := s.byID[id]; ok {
		return u, nil
	}
	return model.User{}, mishap.New("user not found", e.NotFound)
}

// stubRevoker is an in-memory Revoker for tests.
type stubRevoker struct{ revoked map[string]bool }

func (s *stubRevoker) Revoke(_ context.Context, jti string, _ time.Duration) error {
	if s.revoked == nil {
		s.revoked = map[string]bool{}
	}
	s.revoked[jti] = true
	return nil
}

func (s *stubRevoker) IsRevoked(_ context.Context, jti string) (bool, error) {
	return s.revoked[jti], nil
}

func (s *stubRevoker) Claim(ctx context.Context, jti string, ttl time.Duration) (bool, error) {
	if s.revoked[jti] {
		return false, nil
	}
	return true, s.Revoke(ctx, jti, ttl)
}

func codeOf(err error) mishap.Code {
	if m, ok := mishap.As(err); ok {
		return m.Code()
	}
	return ""
}

func newDomain(db DB) *Domain {
	return New(db, &stubRevoker{}, "test-secret", 15*time.Minute, time.Hour)
}

// TestTokenRoundTrip exercises the unexported tokenManager directly: a freshly
// issued access token parses back to its claims, but only as the type it was
// minted for, and only before it expires.
func TestTokenRoundTrip(t *testing.T) {
	tm := tokenManager{secret: []byte("k"), accessTTL: time.Minute, refreshTTL: time.Hour}

	toks, err := tm.issue("user-1", "a@b.com")
	if err != nil {
		t.Fatalf("issue: %v", err)
	}

	claims, err := tm.parse(toks.AccessToken, model.AccessToken)
	if err != nil {
		t.Fatalf("parse access: %v", err)
	}
	if claims.UserID != "user-1" || claims.Email != "a@b.com" {
		t.Errorf("unexpected claims: %+v", claims)
	}

	// An access token must not be accepted where a refresh token is required.
	if _, err := tm.parse(toks.AccessToken, model.RefreshToken); codeOf(err) != e.JWT {
		t.Errorf("want e.JWT for wrong token type, got %v", err)
	}

	// A token signed with a different secret must fail verification.
	other := tokenManager{secret: []byte("other"), accessTTL: time.Minute}
	bad, _ := other.sign("user-1", "a@b.com", model.AccessToken, time.Minute)
	if _, err := tm.parse(bad, model.AccessToken); codeOf(err) != e.JWT {
		t.Errorf("want e.JWT for foreign signature, got %v", err)
	}

	// An expired token must fail.
	expired, _ := tm.sign("user-1", "a@b.com", model.AccessToken, -time.Minute)
	if _, err := tm.parse(expired, model.AccessToken); codeOf(err) != e.JWT {
		t.Errorf("want e.JWT for expired token, got %v", err)
	}
}

func TestRegisterValidation(t *testing.T) {
	tests := []struct {
		name    string
		in      model.RegisterInput
		wantErr mishap.Code
	}{
		{"empty email", model.RegisterInput{Email: "  ", Password: "longenough"}, e.Validation},
		{"short password", model.RegisterInput{Email: "a@b.com", Password: "short"}, e.Validation},
		{"ok", model.RegisterInput{Email: "A@B.com", Password: "longenough"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := newDomain(&stubDB{}).Register(context.Background(), tt.in)
			if tt.wantErr != "" {
				if codeOf(err) != tt.wantErr {
					t.Fatalf("want code %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if u.Email != "a@b.com" {
				t.Errorf("email = %q, want normalized lowercase", u.Email)
			}
			if u.PasswordHash == tt.in.Password || u.PasswordHash == "" {
				t.Error("password must be hashed, not stored in clear")
			}
		})
	}
}

func TestRefresh(t *testing.T) {
	db := &stubDB{byID: map[string]model.User{
		"u1": {ID: "u1", Email: "a@b.com"},
	}}
	d := newDomain(db)

	t.Run("access token rejected as refresh", func(t *testing.T) {
		toks, _ := d.tok.issue("u1", "a@b.com")
		if _, err := d.Refresh(context.Background(), toks.AccessToken); codeOf(err) != e.JWT {
			t.Fatalf("want e.JWT for access-as-refresh, got %v", err)
		}
	})
	t.Run("deleted user cannot mint tokens", func(t *testing.T) {
		// Valid refresh token, but the account is gone from the DB.
		ghost, _ := d.tok.issue("ghost", "ghost@b.com")
		if _, err := d.Refresh(context.Background(), ghost.RefreshToken); codeOf(err) != e.JWT {
			t.Fatalf("want e.JWT when user no longer exists, got %v", err)
		}
	})
	t.Run("success", func(t *testing.T) {
		toks, _ := d.tok.issue("u1", "a@b.com")
		got, err := d.Refresh(context.Background(), toks.RefreshToken)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.AccessToken == "" || got.RefreshToken == "" {
			t.Error("expected a non-empty token pair")
		}
	})
}

// A database outage says nothing about the token. Answering 401 would sign the
// caller out, and spending the token would keep them out once the database is
// back.
func TestRefreshSurvivesADatabaseOutage(t *testing.T) {
	db := &stubDB{byID: map[string]model.User{"u1": {ID: "u1", Email: "a@b.com"}}, down: true}
	d := newDomain(db)
	toks, _ := d.tok.issue("u1", "a@b.com")

	if _, err := d.Refresh(context.Background(), toks.RefreshToken); !errors.Is(err, errDBDown) || codeOf(err) == e.JWT {
		t.Fatalf("during the outage: got %v, want the database error and not e.JWT", err)
	}
	db.down = false
	if _, err := d.Refresh(context.Background(), toks.RefreshToken); err != nil {
		t.Fatalf("after the outage the same token must still work: %v", err)
	}
}

func TestLogoutRevokesRefresh(t *testing.T) {
	db := &stubDB{byID: map[string]model.User{"u1": {ID: "u1", Email: "a@b.com"}}}
	d := New(db, &stubRevoker{}, "test-secret", 15*time.Minute, time.Hour)

	toks, _ := d.tok.issue("u1", "a@b.com")
	if err := d.Logout(context.Background(), toks.RefreshToken); err != nil {
		t.Fatalf("logout: %v", err)
	}
	// A revoked refresh token must no longer mint new tokens.
	if _, err := d.Refresh(context.Background(), toks.RefreshToken); codeOf(err) != e.JWT {
		t.Fatalf("want e.JWT for revoked refresh, got %v", err)
	}
}

func TestRefreshRotatesToken(t *testing.T) {
	db := &stubDB{byID: map[string]model.User{"u1": {ID: "u1", Email: "a@b.com"}}}
	d := New(db, &stubRevoker{}, "test-secret", 15*time.Minute, time.Hour)

	toks, _ := d.tok.issue("u1", "a@b.com")
	if _, err := d.Refresh(context.Background(), toks.RefreshToken); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	// Reusing the same refresh token must fail: it was rotated (revoked) on use.
	if _, err := d.Refresh(context.Background(), toks.RefreshToken); codeOf(err) != e.JWT {
		t.Fatalf("want e.JWT for reused refresh, got %v", err)
	}
}

// bcrypt refuses inputs over 72 bytes; the caller must see that as a bad
// request, not as the server failing.
func TestRegisterRejectsPasswordOverBcryptLimit(t *testing.T) {
	long := strings.Repeat("a", 73)

	_, err := newDomain(&stubDB{byEmail: map[string]model.User{}}).
		Register(context.Background(), model.RegisterInput{Email: "a@b.com", Password: long})

	if codeOf(err) != e.Validation {
		t.Fatalf("want e.Validation (400) for a 73-byte password, got %v", err)
	}
}

// Two concurrent uses of one refresh token must not both mint a pair. This is
// the property the Revoker's Claim exists for: with a check-then-revoke pair,
// both callers pass the check before either write lands.
func TestConcurrentRefreshOfOneTokenYieldsExactlyOneWinner(t *testing.T) {
	db := &stubDB{byID: map[string]model.User{"u1": {ID: "u1", Email: "a@b.com"}}}
	d := New(db, newLockingRevoker(), "test-secret", 15*time.Minute, time.Hour)

	toks, _ := d.tok.issue("u1", "a@b.com")

	const racers = 16
	var wg sync.WaitGroup
	results := make(chan error, racers)
	start := make(chan struct{})
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := d.Refresh(context.Background(), toks.RefreshToken)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	won := 0
	for err := range results {
		if err == nil {
			won++
		}
	}
	if won != 1 {
		t.Fatalf("%d of %d concurrent refreshes succeeded, want exactly 1", won, racers)
	}
}

// lockingRevoker is the stub with the atomicity a real adapter provides.
type lockingRevoker struct {
	mu      sync.Mutex
	revoked map[string]bool
}

func newLockingRevoker() *lockingRevoker {
	return &lockingRevoker{revoked: map[string]bool{}}
}

func (r *lockingRevoker) Claim(_ context.Context, jti string, _ time.Duration) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revoked[jti] {
		return false, nil
	}
	r.revoked[jti] = true
	return true, nil
}

func (r *lockingRevoker) Revoke(_ context.Context, jti string, _ time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revoked[jti] = true
	return nil
}

// IsRevoked models a real store's round-trip latency. That delay is what makes
// this test meaningful: with a check-then-revoke pair, every racer reads "not
// revoked" while the first one is still in flight, and they all mint tokens.
// Only an atomic Claim narrows that to one winner.
func (r *lockingRevoker) IsRevoked(_ context.Context, jti string) (bool, error) {
	r.mu.Lock()
	was := r.revoked[jti]
	r.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	return was, nil
}

func TestLogin(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct-horse"), bcrypt.DefaultCost)
	db := &stubDB{byEmail: map[string]model.User{
		"a@b.com": {ID: "u1", Email: "a@b.com", PasswordHash: string(hash)},
	}}

	t.Run("unknown user", func(t *testing.T) {
		_, err := newDomain(db).Login(context.Background(), model.LoginInput{Email: "nobody@b.com", Password: "x"})
		if codeOf(err) != e.Unauthorized {
			t.Fatalf("want e.Unauthorized (401), got %v", err)
		}
	})
	t.Run("database outage is not a wrong password", func(t *testing.T) {
		_, err := newDomain(&stubDB{down: true}).Login(context.Background(), model.LoginInput{Email: "a@b.com", Password: "correct-horse"})
		if !errors.Is(err, errDBDown) || codeOf(err) == e.Unauthorized {
			t.Fatalf("got %v, want the database error and not e.Unauthorized", err)
		}
	})
	t.Run("wrong password", func(t *testing.T) {
		_, err := newDomain(db).Login(context.Background(), model.LoginInput{Email: "a@b.com", Password: "nope"})
		if codeOf(err) != e.Unauthorized {
			t.Fatalf("want e.Unauthorized (401), got %v", err)
		}
	})
	// The bound is a floor, so a slow or loaded runner only makes the unknown
	// path slower and cannot fail the test; what fails it is the unknown path
	// skipping bcrypt, which makes it orders of magnitude faster.
	t.Run("unknown user costs as much as a wrong password", func(t *testing.T) {
		d := newDomain(db)
		ctx := context.Background()
		dummyHash() // keep the one-off hash generation out of the measurement

		start := time.Now()
		_, _ = d.Login(ctx, model.LoginInput{Email: "a@b.com", Password: "nope"})
		known := time.Since(start)

		start = time.Now()
		_, _ = d.Login(ctx, model.LoginInput{Email: "nobody@b.com", Password: "nope"})
		unknown := time.Since(start)

		if unknown < known/2 {
			t.Fatalf("unknown email took %v, wrong password %v: the timing reveals which emails exist", unknown, known)
		}
	})
	t.Run("success", func(t *testing.T) {
		toks, err := newDomain(db).Login(context.Background(), model.LoginInput{Email: "A@B.com", Password: "correct-horse"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if toks.AccessToken == "" || toks.RefreshToken == "" {
			t.Error("expected a non-empty token pair")
		}
	})
}
