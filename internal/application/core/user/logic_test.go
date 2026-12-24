package user_test

import (
	"context"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/omareloui/formmap"
	"github.com/omareloui/odinls/internal/application/core/user"
	user_mock "github.com/omareloui/odinls/internal/application/core/user/mocks"
	"github.com/omareloui/odinls/internal/errs"
	"github.com/omareloui/odinls/internal/sanitizer/conformadaptor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type actor struct {
	id   string
	role user.RoleEnum
}

func (a actor) ActorID() string          { return a.id }
func (a actor) ActorRole() user.RoleEnum { return a.role }

const (
	superID  = "01J00000000000000000000008"
	adminID  = "01J00000000000000000000009"
	normalID = "01J00000000000000000000010"
)

var (
	superAdmin = actor{superID, user.SuperAdmin}
	admin      = actor{adminID, user.Admin}
	normal     = actor{normalID, user.NoAuthority}
)

func stored(id string, role user.RoleEnum, craftsman *user.Craftsman) *user.User {
	return &user.User{
		ID: id, Role: role, Craftsman: craftsman,
		Name: user.Name{First: "Some", Last: "One"}, Username: "some_one" + id[len(id)-2:],
		Email: "some" + id[len(id)-2:] + "@example.com",
	}
}

func newSvc(t *testing.T) (*user_mock.MockUserRepository, user.UserService) {
	repo := user_mock.NewMockUserRepository(t)
	v := formmap.NewValidator()
	_ = v.RegisterValidation("not_blank", func(validator.FieldLevel) bool { return true })
	_ = v.RegisterValidation("alphanum_with_underscore", func(validator.FieldLevel) bool { return true })
	return repo, user.NewUserService(repo, nil, v, conformadaptor.NewSanitizer(), nil)
}

func TestGetUsers(t *testing.T) {
	_, svc := newSvc(t)
	_, err := svc.GetUsers(t.Context(), normal)
	assert.ErrorIs(t, err, errs.ErrForbidden)
	_, err = svc.GetUsers(t.Context(), nil)
	assert.ErrorIs(t, err, errs.ErrForbidden)

	repo, svc := newSvc(t)
	repo.EXPECT().GetUsers(mock.Anything).Return([]user.User{}, nil)
	_, err = svc.GetUsers(t.Context(), admin)
	assert.NoError(t, err)
}

func TestGetUser(t *testing.T) {
	_, svc := newSvc(t)
	_, err := svc.GetUser(t.Context(), normal, adminID)
	assert.ErrorIs(t, err, errs.ErrForbidden)

	repo, svc := newSvc(t)
	repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, nil), nil)
	_, err = svc.GetUser(t.Context(), normal, normalID)
	assert.NoError(t, err)
}

func TestUpdateUserByID(t *testing.T) {
	t.Run("normal user can't edit a super admin", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, superID).Return(stored(superID, user.SuperAdmin, nil), nil)
		_, err := svc.UpdateUserByID(t.Context(), normal, superID, stored(superID, user.NoAuthority, nil))
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("admin can't edit a super admin", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, superID).Return(stored(superID, user.SuperAdmin, nil), nil)
		_, err := svc.UpdateUserByID(t.Context(), admin, superID, stored(superID, user.SuperAdmin, nil))
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("self edit keeps role and craftsman info", func(t *testing.T) {
		repo, svc := newSvc(t)
		curr := stored(normalID, user.Moderator, &user.Craftsman{HourlyRate: 100})
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(curr, nil)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, mock.Anything).Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().UpdateUserByID(mock.Anything, normalID, mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, u *user.User) (*user.User, error) { return u, nil })

		in := stored(normalID, user.SuperAdmin, &user.Craftsman{HourlyRate: 9999})
		updated, err := svc.UpdateUserByID(t.Context(), actor{normalID, user.Moderator}, normalID, in)
		require.NoError(t, err)
		assert.Equal(t, user.Moderator, updated.Role)
		assert.Equal(t, float64(100), updated.Craftsman.HourlyRate)
	})

	t.Run("admin can set a lower user's craftsman info", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, nil), nil)
		repo.EXPECT().GetUserByEmailOrUsername(mock.Anything, mock.Anything).Return(nil, errs.ErrDocumentNotFound)
		repo.EXPECT().UpdateUserByID(mock.Anything, normalID, mock.Anything).
			RunAndReturn(func(_ context.Context, _ string, u *user.User) (*user.User, error) { return u, nil })

		updated, err := svc.UpdateUserByID(t.Context(), admin, normalID, stored(normalID, user.NoAuthority, &user.Craftsman{HourlyRate: 120}))
		require.NoError(t, err)
		assert.Equal(t, float64(120), updated.Craftsman.HourlyRate)
		assert.Equal(t, user.NoAuthority, updated.Role)
	})
}

func TestUnsetCraftsmanByID(t *testing.T) {
	t.Run("normal user can't unset own craftsman", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, normalID).Return(stored(normalID, user.NoAuthority, &user.Craftsman{}), nil)
		_, err := svc.UnsetCraftsmanByID(t.Context(), normal, normalID)
		assert.ErrorIs(t, err, errs.ErrForbidden)
	})

	t.Run("super admin can", func(t *testing.T) {
		repo, svc := newSvc(t)
		repo.EXPECT().GetUser(mock.Anything, adminID).Return(stored(adminID, user.Admin, &user.Craftsman{}), nil)
		repo.EXPECT().UnsetCraftsmanByID(mock.Anything, adminID).Return(stored(adminID, user.Admin, nil), nil)
		_, err := svc.UnsetCraftsmanByID(t.Context(), superAdmin, adminID)
		assert.NoError(t, err)
	})
}
