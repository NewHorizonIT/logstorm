package user

import (
	"context"
	"fmt"
	"net/mail"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type CreateUserInput struct {
	Email        string
	PasswordHash string
	FullName     string
}

type UserService struct {
	repo UserRepository
}

func NewUserService(repo UserRepository) *UserService {
	return &UserService{repo: repo}
}

func (s *UserService) CreateUser(ctx context.Context, input CreateUserInput) (*User, error) {
	input.Email = strings.TrimSpace(input.Email)
	input.FullName = strings.TrimSpace(input.FullName)

	if input.PasswordHash == "" {
		return nil, fmt.Errorf("%w: password hash is required", ErrValidation)
	}
	if input.Email == "" {
		return nil, fmt.Errorf("%w: email is required", ErrValidation)
	}
	if _, err := mail.ParseAddress(input.Email); err != nil {
		return nil, fmt.Errorf("%w: email is invalid", ErrValidation)
	}
	if input.FullName == "" {
		return nil, fmt.Errorf("%w: full name is required", ErrValidation)
	}
	if len([]rune(input.FullName)) > 100 {
		return nil, fmt.Errorf("%w: full name must not exceed 100 characters", ErrValidation)
	}

	return s.repo.Create(ctx, CreateUserParams{
		Email:        input.Email,
		PasswordHash: input.PasswordHash,
		FullName:     input.FullName,
	})
}

func (s *UserService) GetByEmail(ctx context.Context, email string) (*User, error) {
	return s.repo.GetByEmail(ctx, strings.TrimSpace(email))
}

func (s *UserService) GetByID(ctx context.Context, id uuid.UUID) (*User, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *UserService) UpdateProfile(ctx context.Context, userID uuid.UUID, fullName string) (*User, error) {
	fullName = strings.TrimSpace(fullName)
	if fullName == "" {
		return nil, fmt.Errorf("%w: full name is required", ErrValidation)
	}
	if len([]rune(fullName)) > 100 {
		return nil, fmt.Errorf("%w: full name must not exceed 100 characters", ErrValidation)
	}
	return s.repo.UpdateProfile(ctx, userID, UpdateProfileParams{FullName: fullName})
}

func (s *UserService) ChangePassword(ctx context.Context, userID uuid.UUID, currentPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return fmt.Errorf("%w: new password must be at least 8 characters", ErrValidation)
	}
	if newPassword == currentPassword {
		return fmt.Errorf("%w: new password must differ from current password", ErrValidation)
	}

	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(currentPassword)); err != nil {
		return ErrInvalidCredentials
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	return s.repo.UpdatePassword(ctx, userID, string(hash))
}
