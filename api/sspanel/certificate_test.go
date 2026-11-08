package sspanel

import (
	"encoding/json/jsontext"
	"fmt"
	"github.com/Albert-Zhan/relay-node/api"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCertificateExtensionIsOptionalAndValidated(t *testing.T) {
	c := New(&api.Config{NodeID: 7})
	response := &NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(`{"offset_port_node":443,"security":"tls","host":"node.example.test"}`)}
	node, err := c.ParseSSPanelNodeInfo(response)
	if err != nil || node.Certificate != nil {
		t.Fatal("legacy file mode", err)
	}
	response.Extensions = jsontext.Value(`{"relay_node":{"version":1,"certificate":{"source":"panel","id":3,"revision":2,"server_name":"node.example.test"}}}`)
	node, err = c.ParseSSPanelNodeInfo(response)
	if err != nil || node.Certificate.ID != 3 {
		t.Fatal("extension", err)
	}
	for _, ext := range []string{`{"relay_node":{"version":2,"certificate":{"source":"panel","id":3,"server_name":"node.example.test"}}}`, `{"relay_node":{"version":1,"certificate":{"source":"panel","id":3,"server_name":"wrong.example.test"}}}`, `{"relay_node":{"version":1,"certificate":{"source":"file","id":3,"server_name":"node.example.test"}}}`} {
		response.Extensions = jsontext.Value(ext)
		if _, err = c.ParseSSPanelNodeInfo(response); err == nil {
			t.Fatal("bad extension accepted")
		}
	}
}
func TestCertificateTransportAuthenticationAndRedirect(t *testing.T) {
	var redirected bool
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" || r.URL.RawQuery != "" {
			t.Error("unsafe certificate authentication")
		}
		if r.Method == "POST" {
			fmt.Fprint(w, `{"ok":true}`)
			return
		}
		http.Redirect(w, r, destination.URL, http.StatusFound)
	}))
	defer server.Close()
	c := New(&api.Config{APIHost: server.URL, Key: "secret", Timeout: 2})
	if _, err := c.GetCertificate(&api.CertificateReference{ID: 1}); err == nil || redirected {
		t.Fatal("redirect followed or accepted")
	}
	if err := c.ReportCertificateStatus(api.CertificateStatus{ID: 1, Status: "waiting"}); err != nil {
		t.Fatal(err)
	}
	c.APIHost = "http://untrusted.example.test"
	if _, err := c.GetCertificate(&api.CertificateReference{ID: 1}); err == nil {
		t.Fatal("plain HTTP allowed")
	}
}

func TestUsersStatusCapabilityValidation(t *testing.T) {
	c := New(&api.Config{NodeID: 7})
	response := &NodeInfoResponse{Sort: new(11), CustomConfig: jsontext.Value(`{"offset_port_node":443,"security":"none"}`)}
	for _, version := range []int{0, 1, 2, -1} {
		response.Extensions = jsontext.Value(fmt.Sprintf(`{"relay_node":{"version":1,"users_status_version":%d}}`, version))
		node, err := c.ParseSSPanelNodeInfo(response)
		if version == 0 || version == 1 {
			if err != nil || node.UsersStatusVersion != version {
				t.Fatal(version, err)
			}
		} else if err == nil {
			t.Fatal("unsupported users capability accepted")
		}
	}
}
