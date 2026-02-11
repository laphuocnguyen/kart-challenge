package middleware

import (
	"kart-challenge/internal/util/config"
	"net/http"
	"github.com/gin-gonic/gin"
)

func APIKeyAuth() gin.HandlerFunc {
	cfg := config.GetConfig()
	return func(c *gin.Context) {
		if c.Request.Method == "OPTIONS" {
			c.Next()
			return
		}
		apiKey := c.GetHeader("api_key")
		if apiKey != cfg.Auth.ApiKey {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			c.Abort()
			return
		}
		c.Next()
	}
}
