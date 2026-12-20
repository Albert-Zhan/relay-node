package relaypanel

import (
	"context"
	"github.com/Albert-Zhan/relay-node/api"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGeoDownloadCredentialBoundary(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer other.Close()
	sha := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer private-node-key" {
			t.Error("credential boundary violated")
		}
		if r.URL.Path != "/api/node/v1/geodata/assets/"+sha {
			t.Error("unexpected asset path")
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer server.Close()
	client := New(&api.Config{MachineID: 7, APIHost: server.URL + "/?key=discard", Key: "private-node-key"})
	if r, err := client.OpenGeoAsset(t.Context(), sha); err == nil {
		r.Close()
		t.Fatal("redirect accepted")
	}
	if leaked.Load() {
		t.Fatal("credentials redirected to another host")
	}
	for _, bad := range []string{"../../file", strings.Repeat("A", 64)} {
		if r, err := client.OpenGeoAsset(context.Background(), bad); err == nil {
			r.Close()
			t.Fatal("invalid digest accepted")
		}
	}
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "bounded bytes") }))
	defer good.Close()
	client = New(&api.Config{MachineID: 7, APIHost: good.URL, Key: "key"})
	r, err := client.OpenGeoAsset(t.Context(), sha)
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
}
