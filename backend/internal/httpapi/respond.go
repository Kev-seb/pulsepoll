package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/pulsepoll/backend/internal/validate"
)

// All errors share one JSON shape: {"error": "...", "fields": {...}}.

func fail(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"error": msg})
}

func failFields(c *gin.Context, errs validate.Errors) {
	c.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
		"error":  "Please fix the highlighted fields",
		"fields": errs,
	})
}

func badJSON(c *gin.Context) {
	fail(c, http.StatusBadRequest, "Malformed request body")
}

func internal(c *gin.Context, err error) {
	_ = c.Error(err) // logged by the request logger; never leaked to the client
	fail(c, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
}
