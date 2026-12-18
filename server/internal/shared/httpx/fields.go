package httpx

import (
	"time"

	"github.com/gin-gonic/gin"
)

// Fail forwards an error to the shared mapper without disclosing its cause.
func Fail(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

func PathID(c *gin.Context, key string) (int64, bool) {
	id, err := ParseID(c.Param(key))
	if err != nil {
		Error(c, &APIError{Code: 400, Message: "Invalid ID", Errors: []FieldError{{Field: key, Message: err.Error()}}})
		return 0, false
	}
	return id, true
}

func ISO(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// Length counts UTF-16 code units, as in the shared string schemas.
func Length(s string) int {
	n := 0
	for _, r := range s {
		n++
		if r > 0xffff {
			n++
		}
	}
	return n
}
