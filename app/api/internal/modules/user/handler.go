package user

import (
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logstorm/api/internal/response"
)

type updateProfileRequest struct {
	FullName string `json:"full_name" binding:"required"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password"     binding:"required"`
}

type UserHandler struct {
	userSvc *UserService
}

func NewUserHandler(userSvc *UserService) *UserHandler {
	return &UserHandler{userSvc: userSvc}
}

type meResponse struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	FullName   string `json:"full_name"`
	Status     string `json:"status"`
	IsVerified bool   `json:"is_verified"`
	CreatedAt  string `json:"created_at"`
}

// authUserIDKey mirrors auth.UserIDKey — kept as a string literal to avoid an
// import cycle (auth imports user for UserProvider).
const authUserIDKey = "auth_user_id"

func userIDFromContext(c *gin.Context) (uuid.UUID, bool) {
	id, exists := c.Get(authUserIDKey)
	if !exists {
		return uuid.Nil, false
	}
	uid, ok := id.(uuid.UUID)
	return uid, ok
}

func (h *UserHandler) Me(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		response.Unauthorized(c, "MISSING_TOKEN", "user not authenticated")
		return
	}

	u, err := h.userSvc.GetByID(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			response.NotFound(c, "USER_NOT_FOUND", "user not found")
			return
		}
		response.InternalServerError(c)
		return
	}

	response.OK(c, toMeResponse(u))
}

func (h *UserHandler) UpdateProfile(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		response.Unauthorized(c, "MISSING_TOKEN", "user not authenticated")
		return
	}

	var req updateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.UnprocessableEntity(c, "VALIDATION_ERROR", "full_name is required")
		return
	}

	u, err := h.userSvc.UpdateProfile(c.Request.Context(), userID, req.FullName)
	if err != nil {
		if errors.Is(err, ErrValidation) {
			response.UnprocessableEntity(c, "VALIDATION_ERROR", validationMessage(err))
			return
		}
		if errors.Is(err, ErrUserNotFound) {
			response.NotFound(c, "USER_NOT_FOUND", "user not found")
			return
		}
		response.InternalServerError(c)
		return
	}

	response.OK(c, toMeResponse(u))
}

func (h *UserHandler) ChangePassword(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		response.Unauthorized(c, "MISSING_TOKEN", "user not authenticated")
		return
	}

	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.UnprocessableEntity(c, "VALIDATION_ERROR", "current_password and new_password are required")
		return
	}

	err := h.userSvc.ChangePassword(c.Request.Context(), userID, req.CurrentPassword, req.NewPassword)
	if err != nil {
		if errors.Is(err, ErrValidation) {
			response.UnprocessableEntity(c, "VALIDATION_ERROR", validationMessage(err))
			return
		}
		if errors.Is(err, ErrInvalidCredentials) {
			response.Unauthorized(c, "INVALID_CREDENTIALS", "current password is incorrect")
			return
		}
		if errors.Is(err, ErrUserNotFound) {
			response.NotFound(c, "USER_NOT_FOUND", "user not found")
			return
		}
		response.InternalServerError(c)
		return
	}

	response.NoContent(c)
}

// validationMessage strips the ErrValidation sentinel prefix so only the
// user-visible part reaches the HTTP response.
func validationMessage(err error) string {
	return strings.TrimPrefix(err.Error(), ErrValidation.Error()+": ")
}

func toMeResponse(u *User) meResponse {
	return meResponse{
		ID:         u.ID.String(),
		Email:      u.Email,
		FullName:   u.FullName,
		Status:     u.Status,
		IsVerified: u.IsVerified,
		CreatedAt:  u.CreatedAt.Format(time.RFC3339),
	}
}
