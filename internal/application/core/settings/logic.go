package settings

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	jwtadapter "github.com/omareloui/odinls/internal/adapters/jwt"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
)

// cacheTTL bounds how stale the cached settings can get (e.g. after an edit
// made by another instance).
const cacheTTL = time.Minute

type settingsService struct {
	repo      SettingsRepository
	tx        interfaces.Transactor
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer

	mu       sync.RWMutex
	cached   *StoreSettings
	cachedAt time.Time
	now      func() time.Time
}

func NewSettingsService(repo SettingsRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer) *settingsService {
	return &settingsService{repo: repo, tx: interfaces.OrNoTx(tx), validator: validator, sanitizer: sanitizer, now: time.Now}
}

func (s *settingsService) GetStoreSettings(ctx context.Context, _ *jwtadapter.AccessClaims) (*StoreSettings, error) {
	s.mu.RLock()
	if s.cached != nil && s.now().Sub(s.cachedAt) < cacheTTL {
		out := *s.cached
		s.mu.RUnlock()
		return &out, nil
	}
	s.mu.RUnlock()

	st, err := s.repo.GetStoreSettings(ctx)
	if errors.Is(err, errs.ErrDocumentNotFound) {
		st, err = &StoreSettings{ID: StoreDocID}, nil
	}
	if err != nil {
		return nil, err
	}

	s.store(st)
	out := *st
	return &out, nil
}

func (s *settingsService) UpdateStoreSettings(ctx context.Context, claims *jwtadapter.AccessClaims, st *StoreSettings) (*StoreSettings, error) {
	if claims == nil || !claims.Role.IsAdmin() {
		return nil, errs.ErrForbidden
	}

	if err := s.sanitizer.SanitizeStruct(st); err != nil {
		return nil, errs.ErrSanitizer
	}
	st.SiteURL = strings.TrimRight(st.SiteURL, "/")

	if err := s.validator.Validate(st); err != nil {
		return nil, err
	}

	st.ID = StoreDocID
	st.UpdatedAt = s.now()

	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*StoreSettings, error) {
		saved, err := s.repo.UpsertStoreSettings(ctx, st)
		if err != nil {
			return nil, err
		}

		// A rolled-back save must not reach the cache.
		cached := *saved
		s.tx.AfterCommit(ctx, func(context.Context) { s.store(&cached) })
		out := *saved
		return &out, nil
	})
}

func (s *settingsService) store(st *StoreSettings) {
	c := *st
	s.mu.Lock()
	s.cached, s.cachedAt = &c, s.now()
	s.mu.Unlock()
}
