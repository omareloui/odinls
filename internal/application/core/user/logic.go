package user

import (
	"context"
	"errors"

	"github.com/omareloui/odinls/internal/application/core/events"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"github.com/omareloui/odinls/internal/logger"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"
)

const passwordHashCost = 14

type userService struct {
	repo      UserRepository
	tx        interfaces.Transactor
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
	events    events.Publisher
}

// NewUserService builds the user service. publisher gets the user events
// (verification and reset emails) once the write commits; nil drops them.
func NewUserService(userRepository UserRepository, tx interfaces.Transactor, validator interfaces.Validator, sanitizer interfaces.Sanitizer, publisher events.Publisher) UserService {
	return &userService{
		repo:      userRepository,
		tx:        interfaces.OrNoTx(tx),
		validator: validator,
		sanitizer: sanitizer,
		events:    events.AfterCommit(publisher, interfaces.OrNoTx(tx)),
	}
}

func (s *userService) GetUsers(ctx context.Context, actor Actor) ([]User, error) {
	if actor == nil || !actor.ActorRole().IsAdmin() {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetUsers(ctx)
}

func (s *userService) GetUser(ctx context.Context, actor Actor, id string) (*User, error) {
	if actor == nil {
		return nil, errs.ErrForbidden
	}
	if actor.ActorID() != id && !actor.ActorRole().IsAdmin() {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetUser(ctx, id)
}

func (s *userService) GetUserByEmailOrUsername(ctx context.Context, emailOrUsername string) (*User, error) {
	return s.repo.GetUserByEmailOrUsername(ctx, s.sanitizer.Lower(s.sanitizer.Trim(emailOrUsername)))
}

func (s *userService) GetUserByEmailOrUsernameFromUser(ctx context.Context, usr *User) (*User, error) {
	err := s.sanitizer.SanitizeStruct(usr)
	if err != nil {
		return nil, errs.ErrSanitizer
	}
	return s.repo.GetUserByEmailOrUsernameFromUser(ctx, usr)
}

func (s *userService) GetUserByID(ctx context.Context, id string) (*User, error) {
	return s.repo.GetUser(ctx, id)
}

func (s *userService) CreateUser(ctx context.Context, usr *User) (*User, error) {
	// Sign-up input comes straight from a public form: it must never grant
	// authority (e.g. a posted "craftsman.hourly_rate" would make a staff
	// member) or claim a verified email or OAuth link.
	usr.ID = ""
	usr.Role = NoAuthority
	usr.Craftsman = nil
	usr.EmailVerified = false
	usr.OAuthID = ""
	usr.OAuthProvider = ""

	err := s.sanitizer.SanitizeStruct(usr)
	if err != nil {
		return nil, errs.ErrSanitizer
	}

	if err := s.validator.Validate(usr); err != nil {
		return nil, err
	}

	passStr := usr.Password
	hash, err := bcrypt.GenerateFromPassword([]byte(passStr), passwordHashCost)
	if err != nil {
		return nil, err
	}

	usr.Password = string(hash)

	// Hashed above, outside the transaction: bcrypt is too slow to hold it
	// over.
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		created, err := s.repo.CreateUser(ctx, usr)
		if err != nil {
			return nil, err
		}
		// The account works without it: a failed email mustn't fail sign-up,
		// and the user can ask for another link.
		if err := s.sendVerification(ctx, created); err != nil {
			logger.FromCtx(ctx).Error("sending the email verification", zap.String("user_id", created.ID), zap.Error(err))
		}
		return created, nil
	})
}

func (s *userService) UpdateUserByID(ctx context.Context, actor Actor, id string, usr *User) (*User, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		curr, err := s.repo.GetUser(ctx, id)
		if err != nil {
			return nil, err
		}
		if !canManage(actor, curr) {
			return nil, errs.ErrForbidden
		}

		// Fields the edit form doesn't own are kept from the stored user.
		usr.ID = id
		usr.Role = curr.Role
		usr.OAuthID = curr.OAuthID
		usr.OAuthProvider = curr.OAuthProvider
		usr.EmailVerified = curr.EmailVerified
		usr.CreatedAt = curr.CreatedAt
		if !canManageCraftsman(actor, curr) {
			usr.Craftsman = curr.Craftsman
		}

		err = s.sanitizer.SanitizeStruct(usr)
		if err != nil {
			return nil, errs.ErrSanitizer
		}
		if usr.Email != curr.Email {
			usr.EmailVerified = false
		}

		if err := s.validator.Validate(usr); err != nil {
			delete(err.Errors, "Password")
			if len(err.Errors) > 0 {
				return nil, err
			}
		}

		sameEmailUsr, err := s.repo.GetUserByEmailOrUsername(ctx, usr.Email)
		if err != nil && !errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, err
		}
		if sameEmailUsr != nil && sameEmailUsr.ID != id {
			return nil, errs.ErrDocumentAlreadyExists
		}

		sameUsernameUsr, err := s.repo.GetUserByEmailOrUsername(ctx, usr.Username)
		if err != nil && !errors.Is(err, errs.ErrDocumentNotFound) {
			return nil, err
		}
		if sameUsernameUsr != nil && sameUsernameUsr.ID != id {
			return nil, errs.ErrDocumentAlreadyExists
		}

		return s.repo.UpdateUserByID(ctx, id, usr)
	})
}

func (s *userService) UnsetCraftsmanByID(ctx context.Context, actor Actor, id string) (*User, error) {
	return interfaces.InTx(ctx, s.tx, func(ctx context.Context) (*User, error) {
		curr, err := s.repo.GetUser(ctx, id)
		if err != nil {
			return nil, err
		}
		if !canManageCraftsman(actor, curr) {
			return nil, errs.ErrForbidden
		}
		return s.repo.UnsetCraftsmanByID(ctx, id)
	})
}
