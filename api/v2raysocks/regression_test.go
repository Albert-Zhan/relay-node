package v2raysocks

import (
	"testing"

	"github.com/bitly/go-simplejson"

	"github.com/XrayR-project/XrayR/api"
)

func TestInvalidInboundShapeReturnsError(t *testing.T) {
	c := New(&api.Config{NodeType: "Vless"})
	for _, raw := range []string{`{}`, `{"inbounds":null}`, `{"inbounds":[]}`, `{"inbounds":[null]}`, `{"inbounds":[1]}`} {
		t.Run(raw, func(t *testing.T) {
			response, err := simplejson.NewJson([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			for _, parse := range []func(*simplejson.Json) (*api.NodeInfo, error){c.ParseV2rayNodeResponse, c.ParseTrojanNodeResponse, c.ParseSSNodeResponse} {
				if _, err := parse(response); err == nil {
					t.Fatal("invalid inbound accepted")
				}
			}
		})
	}
}
