package user

import (
	"errors"

	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/interfaces"
	"golang.org/x/crypto/bcrypt"
)

const passwordHashCost = 14

type userService struct {
	repo      UserRepository
	validator interfaces.Validator
	sanitizer interfaces.Sanitizer
}

func NewUserService(userRepository UserRepository, validator interfaces.Validator, sanitizer interfaces.Sanitizer) UserService {
	return &userService{
		repo:      userRepository,
		validator: validator,
		sanitizer: sanitizer,
	}
}

func (s *userService) GetUsers(actor Actor) ([]User, error) {
	if actor == nil || !actor.ActorRole().IsAdmin() {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetUsers()
}

func (s *userService) GetUser(actor Actor, id string) (*User, error) {
	if actor == nil {
		return nil, errs.ErrForbidden
	}
	if actor.ActorID() != id && !actor.ActorRole().IsAdmin() {
		return nil, errs.ErrForbidden
	}
	return s.repo.GetUser(id)
}

func (s *userService) GetUserByEmailOrUsername(emailOrUsername string) (*User, error) {
	return s.repo.GetUserByEmailOrUsername(s.sanitizer.Lower(s.sanitizer.Trim(emailOrUsername)))
}

func (s *userService) GetUserByEmailOrUsernameFromUser(usr *User) (*User, error) {
	err := s.sanitizer.SanitizeStruct(usr)
	if err != nil {
		return nil, errs.ErrSanitizer
	}
	return s.repo.GetUserByEmailOrUsernameFromUser(usr)
}

func (s *userService) GetUserByID(id string) (*User, error) {
	return s.repo.GetUser(id)
}

func (s *userService) CreateUser(usr *User) (*User, error) {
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

	return s.repo.CreateUser(usr)
}

func (s *userService) UpdateUserByID(actor Actor, id string, usr *User) (*User, error) {
	curr, err := s.repo.GetUser(id)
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

	sameEmailUsr, err := s.repo.GetUserByEmailOrUsername(usr.Email)
	if err != nil && !errors.Is(err, errs.ErrDocumentNotFound) {
		return nil, err
	}
	if sameEmailUsr != nil && sameEmailUsr.ID != id {
		return nil, errs.ErrDocumentAlreadyExists
	}

	sameUsernameUsr, err := s.repo.GetUserByEmailOrUsername(usr.Username)
	if err != nil && !errors.Is(err, errs.ErrDocumentNotFound) {
		return nil, err
	}
	if sameUsernameUsr != nil && sameUsernameUsr.ID != id {
		return nil, errs.ErrDocumentAlreadyExists
	}

	return s.repo.UpdateUserByID(id, usr)
}

func (s *userService) UnsetCraftsmanByID(actor Actor, id string) (*User, error) {
	curr, err := s.repo.GetUser(id)
	if err != nil {
		return nil, err
	}
	if !canManageCraftsman(actor, curr) {
		return nil, errs.ErrForbidden
	}
	return s.repo.UnsetCraftsmanByID(id)
}
