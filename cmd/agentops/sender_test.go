package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// fakeHTTP exercises both SDK tenant authentication and message encoding.
type fakeHTTP struct {
	t       *testing.T
	deliver func(string) (string, error)
}

func (f fakeHTTP) Do(r *http.Request) (*http.Response, error) {
	body := `{"code":0,"tenant_access_token":"fake","expire":7200}`
	if strings.HasSuffix(r.URL.Path, "/im/v1/messages") {
		var data, content map[string]string
		if r.URL.Query().Get("receive_id_type") != "chat_id" || json.NewDecoder(r.Body).Decode(&data) != nil ||
			data["receive_id"] != "a" || data["msg_type"] != "text" || json.Unmarshal([]byte(data["content"]), &content) != nil {
			f.t.Error("incorrect message", data)
			return nil, errors.New("bad request")
		}
		var err error
		body, err = f.deliver(content["text"])
		if err != nil {
			return nil, err
		}
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

const delivered = `{"code":0,"data":{"message_id":"fake"}}`

func TestSDKSender(t *testing.T) {
	const text = "排查 \"502\"\n\\"
	for _, mode := range []string{"success", "network", "business", "empty"} {
		sent := false
		transport := fakeHTTP{t, func(got string) (string, error) {
			sent = true
			if got != text {
				t.Error(got)
			}
			switch mode {
			case "network":
				return "", errors.New("private")
			case "business":
				return `{"code":100,"msg":"private"}`, nil
			case "empty":
				return "{}", nil
			default:
				return delivered, nil
			}
		}}
		err := sdkSender("fake-"+mode, "private", transport)(t.Context(), "a", text)
		if !sent || (err == nil) != (mode == "success") || err != nil && strings.Contains(err.Error(), "private") {
			t.Fatal(mode, err)
		}
	}
}
