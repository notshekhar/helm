package admin

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	op "github.com/notshekhar/helm/internal/operator"
	router "github.com/notshekhar/helm/internal/route"
	"github.com/notshekhar/helm/internal/storage"
)

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store") // shown-once secrets must not sit in a cache
	w.WriteHeader(status)
	json.MarshalWrite(w, body, json.Deterministic(true))
}

func writeError(w http.ResponseWriter, status int, class, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"class": class, "message": message}})
}

// errBadRequest marks an error the request's own content caused.
var errBadRequest = errors.New("bad request")

func badRequest(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errBadRequest, fmt.Sprintf(format, args...))
}

func notFoundf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", op.ErrNotFound, fmt.Sprintf(format, args...))
}

// orEmpty answers a list as [], never null.
func orEmpty[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// errConfigRefused: the edit would leave a config that fails a check, so
// it was rolled back and the current one keeps serving.
var errConfigRefused = errors.New("refused: the config would not build")

// statuses maps the operator package's errors to answers.
var statuses = []struct {
	err    error
	status int
	class  string
}{
	{op.ErrBadCredentials, http.StatusUnauthorized, "bad_credentials"},
	{op.ErrCodeRequired, http.StatusUnauthorized, "code_required"},
	{op.ErrTwoFactorOn, http.StatusConflict, "two_factor_on"},
	{op.ErrTwoFactorNotSet, http.StatusConflict, "two_factor_not_started"},
	{op.ErrUnauthorized, http.StatusUnauthorized, "unauthorized"},
	{op.ErrLocked, http.StatusTooManyRequests, "locked"},
	{op.ErrStepUpRequired, http.StatusForbidden, "step_up_required"},
	{op.ErrForbidden, http.StatusForbidden, "forbidden"},
	{op.ErrOwnRole, http.StatusForbidden, "own_role"},
	{op.ErrLastOwner, http.StatusConflict, "last_owner"},
	{op.ErrOwnerExists, http.StatusConflict, "owner_exists"},
	{op.ErrInviteInvalid, http.StatusGone, "invite_invalid"},
	{op.ErrNotFound, http.StatusNotFound, "not_found"},
	{op.ErrWeakPassword, http.StatusBadRequest, "weak_password"},
	{op.ErrBadTTL, http.StatusBadRequest, "bad_ttl"},
	{errBadRequest, http.StatusBadRequest, "invalid_request"},
	{errNoKEK, http.StatusServiceUnavailable, "no_kek"},
	{errConfigRefused, http.StatusBadRequest, "config_refused"},
	{storage.ErrSecretSlotsFull, http.StatusConflict, "secret_slots_full"},
}

func writeServiceError(w http.ResponseWriter, err error) {
	if re, ok := errors.AsType[*router.Error](err); ok {
		writeError(w, http.StatusBadRequest, string(re.Class), re.Message) // a dry run the router refused
		return
	}
	for _, s := range statuses {
		if errors.Is(err, s.err) {
			writeError(w, s.status, s.class, err.Error())
			return
		}
	}
	writeError(w, http.StatusInternalServerError, "server", "the change wasn't made") // the cause goes to logs, not callers
}

// decode reads a JSON body, refusing unknown fields: a misspelt "role"
// silently ignored would be a wrong change nobody notices.
func decode[T any](c *call) (T, error) {
	var v T
	err := json.UnmarshalRead(http.MaxBytesReader(c.w, c.r.Body, 1<<20), &v, json.RejectUnknownMembers(true))
	if err != nil {
		return v, badRequest("%v", err)
	}
	return v, nil
}

// loginLimiter caps sign-in attempts per address, on top of the
// per-account lockout: one address can't walk through many accounts.
type loginLimiter struct {
	mu    sync.Mutex
	now   func() time.Time
	start time.Time
	count map[string]int
}

// Sign-in attempts allowed per address per window.
const (
	loginsPerWindow = 20
	loginWindow     = 10 * time.Minute
)

func newLoginLimiter(now func() time.Time) *loginLimiter {
	if now == nil {
		now = time.Now
	}
	return &loginLimiter{now: now, start: now(), count: map[string]int{}}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now().Sub(l.start) > loginWindow {
		l.start, l.count = l.now(), map[string]int{}
	}
	l.count[ip]++
	return l.count[ip] <= loginsPerWindow
}
