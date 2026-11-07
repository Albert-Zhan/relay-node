package httpapi

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestResponseUsesJSONV2NilCollections(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	writeJSON(c, 200, gin.H{"items": []string(nil)})
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json; charset=utf-8" || w.Body.String() != `{"items":[]}` {
		t.Fatalf("unexpected API response: %d %s", w.Code, w.Body)
	}
}

func TestBindingRejectsAmbiguousJSON(t *testing.T) {
	for _, raw := range []string{
		`{"enabled":true,"enabled":false}`,
		`{"Enabled":true}`,
		`{"unknown":true}`,
		`{"enabled":true} {"enabled":false}`,
		`{"enabled":true} trailing`,
		"{\"name\":\"invalid-\xff\"}",
	} {
		t.Run(raw, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(raw))
			var input struct {
				Enabled bool   `json:"enabled"`
				Name    string `json:"name"`
			}
			if bind(c, &input) || w.Code != 400 {
				t.Fatalf("invalid request accepted: %d", w.Code)
			}
		})
	}
}

func TestETagStableForNestedMaps(t *testing.T) {
	data := gin.H{"sort": 11, "custom_config": gin.H{"network": "tcp", "offset_port_node": 8443, "tls": false}}
	var tag, representation string
	for i := range 32 {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		etag(c, data)
		c.Writer.WriteHeaderNow()
		if i == 0 {
			tag, representation = w.Header().Get("ETag"), w.Body.String()
			var response struct {
				Data map[string]any `json:"data"`
			}
			if tag == "" || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Data) != 2 {
				t.Fatal("initial node response missing data or ETag")
			}
		} else if w.Code != 200 || w.Header().Get("ETag") != tag || w.Body.String() != representation {
			t.Fatalf("unchanged configuration changed its representation or ETag: %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Request.Header.Set("If-None-Match", tag)
	etag(c, data)
	c.Writer.WriteHeaderNow()
	if w.Code != 304 || w.Header().Get("ETag") != tag || w.Body.Len() != 0 {
		t.Fatalf("unchanged configuration invalidated ETag: %d", w.Code)
	}
}
