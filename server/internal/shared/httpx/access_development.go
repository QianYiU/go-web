package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Gin renders JSON in one Write. Inspect that exact representation so custom
// marshalers, omitempty and large numbers match the response sent to the client.
type developmentWriter struct {
	gin.ResponseWriter
	meta *accessMeta
}

func (w *developmentWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *developmentWriter) Write(p []byte) (int, error) {
	first := w.Size() <= 0
	n, err := w.ResponseWriter.Write(p)
	kind, _, _ := strings.Cut(w.Header().Get("Content-Type"), ";")
	if first && err == nil && n == len(p) && kind == "application/json" && w.Header().Get("Content-Disposition") == "" {
		if fields, ok := decodeLogObject(p); ok {
			// The error envelope echoes the raw request path. The access
			// record already includes its route template.
			delete(fields, "path")
			if w.Status() == http.StatusInternalServerError {
				delete(fields, "data")
				delete(fields, "errors")
				fields["message"] = http.StatusText(w.Status())
			}
			for k, v := range fields {
				w.meta.response[k] = v
			}
		}
	}
	return n, err
}

func decodeLogObject(raw []byte) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var fields map[string]any
	if dec.Decode(&fields) != nil || fields == nil || dec.Decode(new(any)) != io.EOF {
		return nil, false
	}
	return fields, true
}

func (meta *accessMeta) developmentParams(c *gin.Context) {
	if len(c.Params) != 0 {
		params := make(map[string]any, len(c.Params))
		for _, p := range c.Params {
			params[p.Key] = p.Value
		}
		meta.request["params"] = params
	}
	if c.Request.URL.RawQuery != "" {
		query := map[string]any{}
		for k, values := range c.Request.URL.Query() {
			if len(values) == 1 {
				query[k] = values[0]
			} else {
				query[k] = values
			}
		}
		meta.request["query"] = query
	}
}
