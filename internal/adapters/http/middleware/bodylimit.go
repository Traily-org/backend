package middleware

import (
	nethttp "net/http"

	"github.com/gin-gonic/gin"
)

// MaxBodyBytes returns a middleware that stops reading the request body after
// limit bytes, so that a client cannot make the API read and decode an
// arbitrarily large payload. Reading past the limit fails with an
// *http.MaxBytesError, which response.BindError turns into 413
// PAYLOAD_TOO_LARGE.
func MaxBodyBytes(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = nethttp.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
