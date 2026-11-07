package httpapi

import (
	"encoding/json/v2"
	"log"

	"github.com/gin-gonic/gin"
)

// Encode responses directly so Gin does not fall back to its v1 JSON codec.
func writeJSON(c *gin.Context, status int, value any) {
	raw, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		log.Print("HTTP response encoding failed")
		c.AbortWithStatus(500)
		return
	}
	c.Data(status, "application/json; charset=utf-8", raw)
}

func abortJSON(c *gin.Context, status int, value any) {
	c.Abort()
	writeJSON(c, status, value)
}
