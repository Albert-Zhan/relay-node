package sspanel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// UnmarshalJSON accepts both historical string scalars and current SSPanel
// numeric/boolean fields without changing the exported legacy field types.
func (c *CustomConfig) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("custom_config must be an object")
	}
	for _, field := range []string{"offset_port_node", "tls", "enable_vless", "allow_insecure", "enable_xtls"} {
		raw, ok := fields[field]
		if !ok {
			continue
		}
		value, err := configScalar(raw, field != "offset_port_node")
		if err != nil {
			return fmt.Errorf("invalid custom_config field %s", field)
		}
		fields[field], _ = json.Marshal(value)
	}
	for _, pair := range [][2]string{{"ws-opts", "ws_opts"}, {"grpc-opts", "grpc_opts"}, {"reality-opts", "reality_opts"}, {"xhttp-opts", "xhttp_opts"}} {
		if a, b := fields[pair[0]], fields[pair[1]]; a != nil && b != nil {
			return fmt.Errorf("configure only one of %s and %s", pair[0], pair[1])
		} else if b != nil {
			fields[pair[0]] = b
			delete(fields, pair[1])
		}
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	type plain CustomConfig
	var next plain
	if err := json.Unmarshal(encoded, &next); err != nil {
		return err
	}
	*c = CustomConfig(next)
	return nil
}

func configScalar(raw json.RawMessage, boolean bool) (string, error) {
	raw = bytes.TrimSpace(raw)
	var text string
	if bytes.Equal(raw, []byte("null")) {
		return "", nil
	}
	if len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return "", err
		}
		// Legacy fields are strings and may contain old enum spellings.
		if !boolean || (strings.ToLower(text) != "true" && strings.ToLower(text) != "false") {
			return text, nil
		}
	} else if boolean && (bytes.Equal(raw, []byte("true")) || bytes.Equal(raw, []byte("false"))) {
		text = string(raw)
	} else {
		var n json.Number
		if err := json.Unmarshal(raw, &n); err != nil {
			return "", err
		}
		if _, err := n.Int64(); err != nil {
			return "", err
		}
		text = n.String()
	}
	if boolean {
		switch strings.ToLower(text) {
		case "true", "1":
			return "1", nil
		case "false", "0", "":
			return "0", nil
		default:
			return "", fmt.Errorf("expected a boolean flag")
		}
	}
	return text, nil
}

func (c *CustomConfig) listenPort() (uint32, error) {
	port, err := strconv.ParseUint(c.OffsetPortNode, 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("offset_port_node must be an integer between 1 and 65535")
	}
	return uint32(port), nil
}
