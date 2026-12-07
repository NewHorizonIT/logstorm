package auth

import "github.com/gin-gonic/gin"

func RegisterRoutes(router *gin.RouterGroup, h *AuthHandler, loginLimit, registerLimit gin.HandlerFunc) {
	g := router.Group("/auth")
	g.POST("/register", registerLimit, h.Register)
	g.POST("/login", loginLimit, h.Login)
	g.POST("/logout", h.Logout)
	g.POST("/refresh", h.Refresh)
}
