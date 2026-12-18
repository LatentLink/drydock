package model_spec

import (
	"encoding/json/v2"
	"fmt"
)

// Decode strictly decodes and validates one JSON drydock-model/v1 spec.
// Unknown/misspelled fields, duplicate keys, and trailing JSON values are
// rejected (stdlib encoding/json/v2; case-sensitive member matching).
func Decode(data []byte) (Spec, error) {
	var spec Spec
	if err := json.Unmarshal(data, &spec, json.RejectUnknownMembers(true)); err != nil {
		return Spec{}, fmt.Errorf("model_spec: decode: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return Spec{}, err
	}
	return spec, nil
}
