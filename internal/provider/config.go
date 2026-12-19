package provider

import (
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
)

// FromEnv validates the model and endpoint before constructing a client.
func FromEnv() (string, func() LLMProvider, error) {
	name := strings.TrimSpace(os.Getenv("LLM_MODEL"))
	key := strings.TrimSpace(os.Getenv("LLM_API_KEY"))
	if key == "" {
		return "", nil, errors.New("LLM_API_KEY is required")
	}
	if name == "" {
		name = "deepseek-flash"
	}
	protocol := strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROTOCOL")))
	model := strings.ToLower(name)
	family := ""
	switch {
	case strings.HasPrefix(model, "claude-"):
		family = "anthropic"
	case strings.HasPrefix(model, "deepseek-"), strings.HasPrefix(model, "gpt-"):
		family = "openai"
	}
	if protocol == "" {
		protocol = family
	}
	if (protocol != "openai" && protocol != "anthropic") || (family != "" && protocol != family) {
		return "", nil, errors.New("set LLM_PROTOCOL to openai or anthropic matching LLM_MODEL")
	}
	base := strings.TrimSpace(os.Getenv("LLM_BASE_URL"))
	if base == "" && strings.HasPrefix(model, "deepseek-") {
		base = "https://api.deepseek.com"
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", nil, errors.New("set LLM_BASE_URL to the selected service endpoint")
	}
	host := strings.ToLower(u.Hostname())
	local := host == "localhost" || net.ParseIP(host).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return "", nil, errors.New("LLM_BASE_URL requires HTTPS except on loopback")
	}
	if (host == "api.anthropic.com" && protocol != "anthropic") || ((host == "api.openai.com" || host == "api.deepseek.com") && protocol != "openai") {
		return "", nil, errors.New("LLM_BASE_URL conflicts with LLM_PROTOCOL")
	}
	return name, func() LLMProvider {
		if protocol == "anthropic" {
			return NewAnthropicProvider(key, base, name)
		}
		return NewOpenAIProvider(key, base, name)
	}, nil
}
