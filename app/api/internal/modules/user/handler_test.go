package user_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logstorm/api/internal/modules/user"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// authUserIDKey mirrors the constant in handler.go.
const authUserIDKey = "auth_user_id"

type fakeUserRepo struct {
	getByIDFn        func(context.Context, uuid.UUID) (*user.User, error)
	updateProfileFn  func(context.Context, uuid.UUID, user.UpdateProfileParams) (*user.User, error)
	updatePasswordFn func(context.Context, uuid.UUID, string) error
}

func (f *fakeUserRepo) Create(_ context.Context, _ user.CreateUserParams) (*user.User, error) {
	panic("not implemented")
}
func (f *fakeUserRepo) GetByEmail(_ context.Context, _ string) (*user.User, error) {
	panic("not implemented")
}
func (f *fakeUserRepo) GetByID(ctx context.Context, id uuid.UUID) (*user.User, error) {
	return f.getByIDFn(ctx, id)
}
func (f *fakeUserRepo) UpdateProfile(ctx context.Context, id uuid.UUID, p user.UpdateProfileParams) (*user.User, error) {
	return f.updateProfileFn(ctx, id, p)
}
func (f *fakeUserRepo) UpdatePassword(ctx context.Context, id uuid.UUID, hash string) error {
	return f.updatePasswordFn(ctx, id, hash)
}

func newRouter(ownerID uuid.UUID, repo *fakeUserRepo) *gin.Engine {
	svc := user.NewUserService(repo)
	h := user.NewUserHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(authUserIDKey, ownerID)
		c.Next()
	})
	user.RegisterRoutes(r.Group("/api/v1"), h)
	return r
}

func doJSON(r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	var buf *bytes.Buffer
	if body != nil {
		b, _ := json.Marshal(body)
		buf = bytes.NewBuffer(b)
	} else {
		buf = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, buf)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func fixedUser(id uuid.UUID, fullName string) *user.User {
	return &user.User{
		ID:        id,
		Email:     "quan@example.com",
		FullName:  fullName,
		Status:    "active",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
}

// --- UpdateProfile ---

func TestHandler_UpdateProfile_Success(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{
		updateProfileFn: func(_ context.Context, id uuid.UUID, p user.UpdateProfileParams) (*user.User, error) {
			return fixedUser(id, p.FullName), nil
		},
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": "New Name"})

	assert.Equal(t, http.StatusOK, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	data := body["data"].(map[string]any)
	assert.Equal(t, "New Name", data["full_name"])
}

func TestHandler_UpdateProfile_EmptyName(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": ""})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

// L2: whitespace-only name must also be rejected (service trim path).
func TestHandler_UpdateProfile_WhitespaceName(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{
		updateProfileFn: func(_ context.Context, _ uuid.UUID, _ user.UpdateProfileParams) (*user.User, error) {
			panic("should not reach repo")
		},
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": "   "})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "VALIDATION_ERROR", body["code"])
}

func TestHandler_UpdateProfile_ValidationError(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{
		updateProfileFn: func(_ context.Context, _ uuid.UUID, _ user.UpdateProfileParams) (*user.User, error) {
			return nil, fmt.Errorf("%w: full name is required", user.ErrValidation)
		},
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": "x"})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "full name is required", body["message"])
}

func TestHandler_UpdateProfile_Unauthorized(t *testing.T) {
	t.Parallel()

	svc := user.NewUserService(&fakeUserRepo{})
	h := user.NewUserHandler(svc)
	r := gin.New() // no auth middleware
	user.RegisterRoutes(r.Group("/api/v1"), h)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": "x"})

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandler_UpdateProfile_InternalError(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{
		updateProfileFn: func(_ context.Context, _ uuid.UUID, _ user.UpdateProfileParams) (*user.User, error) {
			return nil, errors.New("db error")
		},
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me", map[string]string{"full_name": "x"})

	assert.Equal(t, http.StatusInternalServerError, w.Code)
}

// --- ChangePassword ---

// M2: real 204 success path.
func TestHandler_ChangePassword_Success(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	rawCurrent := "currentpass1"
	hash, err := bcrypt.GenerateFromPassword([]byte(rawCurrent), bcrypt.MinCost)
	require.NoError(t, err)

	repo := &fakeUserRepo{
		getByIDFn: func(_ context.Context, id uuid.UUID) (*user.User, error) {
			u := fixedUser(id, "Anh Quan")
			u.PasswordHash = string(hash)
			return u, nil
		},
		updatePasswordFn: func(_ context.Context, _ uuid.UUID, _ string) error { return nil },
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me/password", map[string]string{
		"current_password": rawCurrent,
		"new_password":     "newpass123",
	})

	assert.Equal(t, http.StatusNoContent, w.Code)
}

// H1: wrong current password must return 401, not 400.
func TestHandler_ChangePassword_InvalidCredentials(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	hash, err := bcrypt.GenerateFromPassword([]byte("correct"), bcrypt.MinCost)
	require.NoError(t, err)

	repo := &fakeUserRepo{
		getByIDFn: func(_ context.Context, id uuid.UUID) (*user.User, error) {
			u := fixedUser(id, "Anh Quan")
			u.PasswordHash = string(hash)
			return u, nil
		},
	}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me/password", map[string]string{
		"current_password": "wrongpass",
		"new_password":     "newpass123",
	})

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, "INVALID_CREDENTIALS", body["code"])
}

func TestHandler_ChangePassword_ValidationError(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me/password", map[string]string{
		"current_password": "current",
		"new_password":     "short",
	})

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestHandler_ChangePassword_MissingBody(t *testing.T) {
	t.Parallel()

	ownerID := uuid.New()
	repo := &fakeUserRepo{}
	r := newRouter(ownerID, repo)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me/password", nil)

	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
}

func TestHandler_ChangePassword_Unauthorized(t *testing.T) {
	t.Parallel()

	svc := user.NewUserService(&fakeUserRepo{})
	h := user.NewUserHandler(svc)
	r := gin.New()
	user.RegisterRoutes(r.Group("/api/v1"), h)

	w := doJSON(r, http.MethodPut, "/api/v1/users/me/password", map[string]string{
		"current_password": "current",
		"new_password":     "newpass123",
	})

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}
