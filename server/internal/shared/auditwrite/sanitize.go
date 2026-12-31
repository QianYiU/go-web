package auditwrite

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const operationJSONLimit = 2000

func securityParams(e Event) (string, error) {
	// Normalize typed slices, structs and nested maps before walking them.
	// UseNumber avoids rounding 64-bit Snowflake IDs during the round trip.
	data, err := json.Marshal(e.Detail)
	if err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var detail map[string]any
	if err = dec.Decode(&detail); err != nil {
		return "", err
	}
	if detail == nil {
		detail = make(map[string]any)
	}
	detail["targetId"] = e.TargetID
	redact(detail)
	data, err = json.Marshal(detail)
	return string(data), err
}

func redact(data any) {
	switch data := data.(type) {
	case []any:
		for _, item := range data {
			redact(item)
		}
	case map[string]any:
		for key, value := range data {
			if sensitive(key) {
				data[key] = "******"
			} else {
				redact(value)
			}
		}
	}
}

func sensitive(key string) bool {
	key = strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, key)
	switch key {
	case "apikey", "authorization", "cookie", "setcookie", "verificationcode", "tokenhash":
		return true
	}
	return strings.Contains(key, "password") || strings.HasSuffix(key, "secret") || strings.HasSuffix(key, "token")
}

func operationFieldNames(body, query []string) string {
	params := struct {
		Body        []string `json:"bodyKeys"`
		Query       []string `json:"queryKeys"`
		OmittedKeys int      `json:"omittedKeys,omitempty"`
	}{body, query, 0}
	if params.Body == nil {
		params.Body = []string{}
	}
	if params.Query == nil {
		params.Query = []string{}
	}
	encoded, _ := json.Marshal(params)
	if utf8.RuneCount(encoded) <= operationJSONLimit {
		return string(encoded)
	}

	// Reserve room for the omission count and charge the serialized length of
	// each complete key, including escapes, quotes and any separating comma.
	const base = len(`{"bodyKeys":[],"queryKeys":[],"omittedKeys":}`)
	remaining := operationJSONLimit - base - len(strconv.Itoa(len(body)+len(query)))
	params.Body, params.Query = []string{}, []string{}
	for _, group := range []struct {
		keys []string
		kept *[]string
	}{{body, &params.Body}, {query, &params.Query}} {
		for _, key := range group.keys {
			encoded, _ := json.Marshal(key)
			cost := utf8.RuneCount(encoded)
			if len(*group.kept) > 0 {
				cost++
			}
			if cost > remaining {
				params.OmittedKeys++
				continue
			}
			*group.kept = append(*group.kept, key)
			remaining -= cost
		}
	}
	encoded, _ = json.Marshal(params)
	return string(encoded)
}

func operationResult(id string) string {
	result := struct {
		Returned bool   `json:"returned"`
		ID       string `json:"id,omitempty"`
	}{true, id}
	encoded, _ := json.Marshal(result)
	if utf8.RuneCount(encoded) > operationJSONLimit {
		result.ID = ""
		encoded, _ = json.Marshal(result)
	}
	return string(encoded)
}
