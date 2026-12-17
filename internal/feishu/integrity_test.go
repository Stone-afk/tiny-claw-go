package feishu

import "testing"

func TestPayloadIntegrity(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"separate objects", "{\"items\":[{\"text\":\"a\"},{\"text\":\"b\"}]}", true},
		{"surrogate bounds", "\"\\uD800\\uDC00\\udbff\\udfff\"", true},
		{"literal backslashes", "\"\\\\udc00\\\\ud800\"", true},
		{"unpaired low", "\"\\udfff\"", false},
		{"two highs", "\"\\ud800\\udbff\"", false},
		{"separated pair", "\"\\ud800x\\udc00\"", false},
		{"escaped low", "\"\\ud800\\\\udc00\"", false},
		{"broken escape", "\"\\ud800\\u\"", false},
		{"bad key", "{\"\\ud800\":1}", false},
		{"escaped duplicate", "{\"chat_id\":1,\"chat_\\u0069d\":2}", false},
		{"case alias", "{\"TEXT\":1,\"text\":2}", false},
		{"folded alias", "{\"token\":1,\"toKen\":2}", false},
		{"duplicate container", "{\"event\":{},\"event\":{}}", false},
		{"array member", "[{\"text\":1,\"text\":2}]", false},
		{"trailing object", "{}{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if validPayload([]byte(tc.body)) != tc.valid {
				t.Fatalf("expected valid=%t", tc.valid)
			}
		})
	}
}
