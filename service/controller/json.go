package controller

import "encoding/json/v2"

// marshalSettings bridges JSON v2 output to the core's raw configuration type.
// Core models distinguish nil from empty collections (e.g. SS2022 clients/users).
func marshalSettings[T ~[]byte](target **T, value any) error {
	raw, err := json.Marshal(value, json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
	if err == nil {
		*target = new(T(raw))
	}
	return err
}
