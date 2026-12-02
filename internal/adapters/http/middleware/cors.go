package middleware

import (
	nethttp "net/http"
	"slices"

	"github.com/gin-gonic/gin"
)

// CORS lets the listed browser origins call the API, for the web build of
// the app used in development. The mobile app does not need it: native HTTP
// clients ignore CORS. Preflight requests are answered here.
func CORS(allowedOrigins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" || !slices.Contains(allowedOrigins, origin) {
			c.Next()
			return
		}

		h := c.Writer.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		// Lets the web app read when to retry after a 429.
		h.Set("Access-Control-Expose-Headers", "Retry-After")
		if c.Request.Method == nethttp.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
			c.AbortWithStatus(nethttp.StatusNoContent)
			return
		}
		c.Next()
	}
}
