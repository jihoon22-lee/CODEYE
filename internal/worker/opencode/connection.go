package opencode

import (
	"net/url"
	"strings"

	"github.com/jihoon22-lee/CODEYE/internal/domain"
)

// ConnectionDigest groups aliases of a server without persisting its
// address, model name, headers or credentials. Built-in providers without
// a configured URL share their provider identity.
func (cfg Config) ConnectionDigest() string {
	p, _ := cfg.provider()
	if p != nil {
		return connectionDigest(cfg.Provider(), p.BaseURL)
	}
	return connectionDigest(cfg.Provider(), "")
}

func connectionDigest(provider, base string) string {
	if u, err := url.Parse(base); err == nil && u.Hostname() != "" {
		port := u.Port()
		if port == "" {
			switch strings.ToLower(u.Scheme) {
			case "http":
				port = "80"
			case "https":
				port = "443"
			}
		}
		return domain.Digest([]byte("endpoint:" + strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")) + ":" + port))
	}
	return domain.Digest([]byte("provider:" + strings.ToLower(provider)))
}
