package user

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// fakeUserRepository is a hand-written test double for UserRepository.
type fakeUserRepository struct {
	createFn          func(ctx context.Context, params CreateUserParams) (*User, error)
	getByIDFn         func(ctx context.Context, id uuid.UUID) (*User, error)
	getByEmailFn      func(ctx context.Context, email string) (*User, error)
	updateProfileFn   func(ctx context.Context, id uuid.UUID, params UpdateProfileParams) (*User, error)
	updatePasswordFn  func(ctx context.Context, id uuid.UUID, passwordHash string) error
}

func (f *fakeUserRepository) Create(ctx context.Context, params CreateUserParams) (*User, error) {
	return f.createFn(ctx, params)
}

func (f *fakeUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	return f.getByIDFn(ctx, id)
}

func (f *fakeUserRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	return f.getByEmailFn(ctx, email)
}

func (f *fakeUserRepository) UpdateProfile(ctx context.Context, id uuid.UUID, params UpdateProfileParams) (*User, error) {
	return f.updateProfileFn(ctx, id, params)
}

func (f *fakeUserRepository) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	return f.updatePasswordFn(ctx, id, passwordHash)
}

func fixedUser(email, fullName string) *User {
	return &User{
		ID:        uuid.New(),
		Email:     email,
		FullName:  fullName,
		Status:    "active",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
}

func TestCreateUser_Success(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{
		createFn: func(_ context.Context, params CreateUserParams) (*User, error) {
			return fixedUser(params.Email, params.FullName), nil
		},
	}
	svc := NewUserService(repo)

	got, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "quan@example.com",
		PasswordHash: "hashed",
		FullName:     "Anh Quan",
	})

	require.NoError(t, err)
	assert.Equal(t, "quan@example.com", got.Email)
	assert.Equal(t, "Anh Quan", got.FullName)
}

func TestCreateUser_TrimsWhitespace(t *testing.T) {
	t.Parallel()

	var captured CreateUserParams
	repo := &fakeUserRepository{
		createFn: func(_ context.Context, params CreateUserParams) (*User, error) {
			captured = params
			return fixedUser(params.Email, params.FullName), nil
		},
	}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "  quan@example.com  ",
		PasswordHash: "hashed",
		FullName:     "  Anh Quan  ",
	})

	require.NoError(t, err)
	assert.Equal(t, "quan@example.com", captured.Email)
	assert.Equal(t, "Anh Quan", captured.FullName)
}

func TestCreateUser_EmailAlreadyExists(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{
		createFn: func(_ context.Context, _ CreateUserParams) (*User, error) {
			return nil, ErrUserEmailAlreadyExists
		},
	}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "quan@example.com",
		PasswordHash: "hashed",
		FullName:     "Anh Quan",
	})

	assert.ErrorIs(t, err, ErrUserEmailAlreadyExists)
}

func TestCreateUser_InvalidEmail(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "not-an-email",
		PasswordHash: "hashed",
		FullName:     "Anh Quan",
	})

	assert.ErrorIs(t, err, ErrValidation)
	assert.False(t, errors.Is(err, ErrUserEmailAlreadyExists), "should not reach the repository")
}

func TestCreateUser_EmptyEmail(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "   ",
		PasswordHash: "hashed",
		FullName:     "Anh Quan",
	})

	assert.ErrorIs(t, err, ErrValidation)
}

func TestCreateUser_EmptyFullName(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "quan@example.com",
		PasswordHash: "hashed",
		FullName:     "  ",
	})

	assert.ErrorIs(t, err, ErrValidation)
}

func TestCreateUser_FullNameTooLong(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "quan@example.com",
		PasswordHash: "hashed",
		FullName:     strings.Repeat("a", 101),
	})

	assert.ErrorIs(t, err, ErrValidation)
}

func TestGetByEmail_Delegates(t *testing.T) {
	t.Parallel()

	want := fixedUser("found@example.com", "Found User")
	repo := &fakeUserRepository{
		getByEmailFn: func(_ context.Context, _ string) (*User, error) {
			return want, nil
		},
	}
	svc := NewUserService(repo)

	got, err := svc.GetByEmail(context.Background(), "found@example.com")

	require.NoError(t, err)
	assert.Equal(t, want.ID, got.ID)
	assert.Equal(t, want.Email, got.Email)
}

func TestGetByEmail_NotFound(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{
		getByEmailFn: func(_ context.Context, _ string) (*User, error) {
			return nil, ErrUserNotFound
		},
	}
	svc := NewUserService(repo)

	_, err := svc.GetByEmail(context.Background(), "nobody@example.com")

	assert.ErrorIs(t, err, ErrUserNotFound)
}

func TestCreateUser_FullNameAtMaxLength(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{
		createFn: func(_ context.Context, params CreateUserParams) (*User, error) {
			return fixedUser(params.Email, params.FullName), nil
		},
	}
	svc := NewUserService(repo)

	_, err := svc.CreateUser(context.Background(), CreateUserInput{
		Email:        "quan@example.com",
		PasswordHash: "hashed",
		FullName:     strings.Repeat("a", 100),
	})

	require.NoError(t, err)
}

func TestUpdateProfile_Success(t *testing.T) {
	t.Parallel()

	userID := uuid.New()
	repo := &fakeUserRepository{
		updateProfileFn: func(_ context.Context, id uuid.UUID, params UpdateProfileParams) (*User, error) {
			u := fixedUser("quan@example.com", params.FullName)
			u.ID = id
			return u, nil
		},
	}
	svc := NewUserService(repo)

	got, err := svc.UpdateProfile(context.Background(), userID, "New Name")

	require.NoError(t, err)
	assert.Equal(t, "New Name", got.FullName)
}

func TestUpdateProfile_TrimsWhitespace(t *testing.T) {
	t.Parallel()

	var captured UpdateProfileParams
	repo := &fakeUserRepository{
		updateProfileFn: func(_ context.Context, _ uuid.UUID, params UpdateProfileParams) (*User, error) {
			captured = params
			return fixedUser("quan@example.com", params.FullName), nil
		},
	}
	svc := NewUserService(repo)

	_, err := svc.UpdateProfile(context.Background(), uuid.New(), "  New Name  ")

	require.NoError(t, err)
	assert.Equal(t, "New Name", captured.FullName)
}

func TestUpdateProfile_EmptyName(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.UpdateProfile(context.Background(), uuid.New(), "   ")

	assert.ErrorIs(t, err, ErrValidation)
}

func TestUpdateProfile_NameTooLong(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	_, err := svc.UpdateProfile(context.Background(), uuid.New(), strings.Repeat("a", 101))

	assert.ErrorIs(t, err, ErrValidation)
}

func TestChangePassword_Success(t *testing.T) {
	t.Parallel()

	raw := "oldpass1"
	hash, err := bcrypt.GenerateFromPassword([]byte(raw), bcrypt.MinCost)
	require.NoError(t, err)

	userID := uuid.New()
	u := fixedUser("quan@example.com", "Anh Quan")
	u.ID = userID
	u.PasswordHash = string(hash)

	var savedHash string
	repo := &fakeUserRepository{
		getByIDFn: func(_ context.Context, _ uuid.UUID) (*User, error) { return u, nil },
		updatePasswordFn: func(_ context.Context, _ uuid.UUID, h string) error {
			savedHash = h
			return nil
		},
	}
	svc := NewUserService(repo)

	err = svc.ChangePassword(context.Background(), userID, raw, "newpass123")

	require.NoError(t, err)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(savedHash), []byte("newpass123")))
}

func TestChangePassword_WrongCurrentPassword(t *testing.T) {
	t.Parallel()

	hash, err := bcrypt.GenerateFromPassword([]byte("correct"), bcrypt.MinCost)
	require.NoError(t, err)

	u := fixedUser("quan@example.com", "Anh Quan")
	u.PasswordHash = string(hash)

	repo := &fakeUserRepository{
		getByIDFn: func(_ context.Context, _ uuid.UUID) (*User, error) { return u, nil },
	}
	svc := NewUserService(repo)

	err = svc.ChangePassword(context.Background(), uuid.New(), "wrong", "newpass123")

	assert.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestChangePassword_NewPasswordTooShort(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	err := svc.ChangePassword(context.Background(), uuid.New(), "current", "short")

	assert.ErrorIs(t, err, ErrValidation)
}

func TestChangePassword_UserNotFound(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{
		getByIDFn: func(_ context.Context, _ uuid.UUID) (*User, error) { return nil, ErrUserNotFound },
	}
	svc := NewUserService(repo)

	err := svc.ChangePassword(context.Background(), uuid.New(), "current", "newpass123")

	assert.ErrorIs(t, err, ErrUserNotFound)
}

func TestChangePassword_SamePassword(t *testing.T) {
	t.Parallel()

	repo := &fakeUserRepository{}
	svc := NewUserService(repo)

	err := svc.ChangePassword(context.Background(), uuid.New(), "samepass1", "samepass1")

	assert.ErrorIs(t, err, ErrValidation)
}
