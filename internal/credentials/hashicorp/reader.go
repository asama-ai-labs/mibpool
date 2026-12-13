// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/vault/api"
)

// Reader is the part of Vault the provider uses. The real implementation wraps
// the Vault SDK; tests supply a fake through credentials.Deps.Hook.
//
// A Reader returns an *Error classified as KindNotFound, KindDenied or
// KindUnavailable. Any other error is treated as KindUnavailable.
type Reader interface {
	// Read returns the data stored at path in the configured mount. A missing
	// secret is KindNotFound. The data of a deleted secret may be empty.
	Read(ctx context.Context, path string) (map[string]any, error)
	// Token describes the token this reader authenticates with.
	Token(ctx context.Context) (TokenInfo, error)
	// MountVersion reports whether the mount is KV version 1 or 2.
	MountVersion(ctx context.Context) (int, error)
	// Close drops the token held by the client.
	Close() error
}

// TokenInfo is what Vault says about the token, for the startup log.
type TokenInfo struct {
	// TTL is the time left. Zero means the token does not expire.
	TTL       time.Duration
	Renewable bool
	Policies  []string
}

// DialFunc opens a Reader. Tests set it through credentials.Deps.Hook.
type DialFunc func(ctx context.Context, settings Settings, token string) (Reader, error)

type apiReader struct {
	client *api.Client
	mount  string
	kv     string // "1", "2" or "auto"

	mu      sync.Mutex
	version int // resolved KV version, 0 until known
}

// dialSDK opens a Reader on the Vault SDK. SDK retries are off: the provider
// retries inside credentials.timeout, and the SDK default would spend several
// seconds on one sealed Vault.
func dialSDK(_ context.Context, settings Settings, token string) (Reader, error) {
	cfg := api.DefaultConfig()
	if cfg.Error != nil {
		return nil, errors.New("invalid VAULT_* environment")
	}
	cfg.Address = settings.Address
	// The SDK sends requests to VAULT_AGENT_ADDR instead of the address when it
	// is set, so an agent address left in the environment would silently point
	// mibpool at another endpoint. The configured address is the only one used.
	cfg.AgentAddress = ""
	cfg.MaxRetries = 0
	cfg.Timeout = settings.Timeout
	if settings.CACert != "" || settings.InsecureSkipVerify {
		if err := cfg.ConfigureTLS(&api.TLSConfig{CACert: settings.CACert, Insecure: settings.InsecureSkipVerify}); err != nil {
			return nil, errors.New("invalid TLS settings")
		}
	}
	// ConfigureTLS can only turn certificate skipping on, and DefaultConfig has
	// already turned it on when VAULT_SKIP_VERIFY=true. The resolved setting
	// wins in both directions, so a flag can restore verification.
	if transport, ok := cfg.HttpClient.Transport.(*http.Transport); ok && transport.TLSClientConfig != nil {
		transport.TLSClientConfig.InsecureSkipVerify = settings.InsecureSkipVerify
	}
	client, err := api.NewClient(cfg)
	if err != nil {
		return nil, errors.New("failed to create Vault client")
	}
	client.SetToken(token)
	// The settings are authoritative, including an empty namespace.
	client.SetNamespace(settings.Namespace)
	return &apiReader{client: client, mount: settings.Mount, kv: settings.KVVersion}, nil
}

func (r *apiReader) Close() error {
	if r != nil && r.client != nil {
		r.client.ClearToken()
	}
	return nil
}

func (r *apiReader) Read(ctx context.Context, path string) (map[string]any, error) {
	version, err := r.kvVersion(ctx)
	if err != nil {
		return nil, err
	}
	var data map[string]any
	if version == 1 {
		secret, err := r.client.KVv1(r.mount).Get(ctx, path)
		if err != nil {
			return nil, classify(err, "")
		}
		if secret != nil {
			data = secret.Data
		}
	} else {
		secret, err := r.client.KVv2(r.mount).Get(ctx, path)
		if err != nil {
			return nil, classify(err, "")
		}
		if secret != nil {
			data = secret.Data
		}
	}
	return data, nil
}

func (r *apiReader) kvVersion(ctx context.Context) (int, error) {
	switch r.kv {
	case "1":
		return 1, nil
	case "2", "":
		return 2, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.version != 0 {
		return r.version, nil
	}
	version, err := r.MountVersion(ctx)
	if err != nil {
		return 0, err
	}
	r.version = version
	return version, nil
}

// MountVersion asks Vault what the mount is, the way the vault CLI does for
// "vault kv". Guessing instead (try v2, then v1) would report a missing secret
// as a permission error when a narrow policy covers only the v2 path.
func (r *apiReader) MountVersion(ctx context.Context) (int, error) {
	secret, err := r.client.Logical().ReadWithContext(ctx, "sys/internal/ui/mounts/"+r.mount)
	if err != nil {
		return 0, classify(err, "the mount does not exist or the token has no access to it")
	}
	if secret == nil || secret.Data == nil {
		return 0, &Error{Kind: KindDenied, Hint: "the mount does not exist or the token has no access to it"}
	}
	if typ, _ := secret.Data["type"].(string); typ != "kv" && typ != "generic" {
		return 0, &Error{Kind: KindMount, Mount: r.mount, Reason: "the mount is not a KV secrets engine"}
	}
	options, _ := secret.Data["options"].(map[string]any)
	switch version, _ := options["version"].(string); version {
	case "2":
		return 2, nil
	case "", "1":
		return 1, nil
	default:
		return 0, &Error{Kind: KindMount, Mount: r.mount, Reason: "the mount has an unknown KV version"}
	}
}

func (r *apiReader) Token(ctx context.Context) (TokenInfo, error) {
	secret, err := r.client.Auth().Token().LookupSelfWithContext(ctx)
	if err != nil {
		return TokenInfo{}, classify(err, "")
	}
	ttl, err := secret.TokenTTL()
	if err != nil {
		return TokenInfo{}, &Error{Kind: KindUnavailable}
	}
	renewable, _ := secret.TokenIsRenewable()
	policies, _ := secret.TokenPolicies()
	return TokenInfo{TTL: ttl, Renewable: renewable, Policies: policies}, nil
}

// classify maps an SDK error to a provider error.
//
//	404            not found
//	403            denied (policy, or a bad or expired token)
//	anything else  unavailable (5xx, sealed, 429, network, timeout)
func classify(err error, deniedHint string) *Error {
	if errors.Is(err, api.ErrSecretNotFound) {
		return &Error{Kind: KindNotFound}
	}
	var response *api.ResponseError
	if errors.As(err, &response) {
		switch response.StatusCode {
		case http.StatusNotFound:
			return &Error{Kind: KindNotFound}
		case http.StatusForbidden:
			hint, tokenInvalid := deniedReason(response)
			if deniedHint != "" {
				hint = deniedHint
			}
			return &Error{Kind: KindDenied, Hint: hint, TokenInvalid: tokenInvalid, Status: response.StatusCode}
		default:
			return &Error{Kind: KindUnavailable, Status: response.StatusCode}
		}
	}
	return &Error{Kind: KindUnavailable}
}

// deniedReason tells a bad or expired token from a policy miss. Vault says
// "invalid token" only for the first.
func deniedReason(response *api.ResponseError) (hint string, tokenInvalid bool) {
	for _, message := range response.Errors {
		if strings.Contains(strings.ToLower(message), "invalid token") {
			return "the token is invalid or expired", true
		}
	}
	return "the policy does not allow this path (a KV v2 policy must name <mount>/data/<path>)", false
}

// describe formats a duration for the startup log.
func describe(d time.Duration) string {
	if d <= 0 {
		return "no expiry"
	}
	return fmt.Sprintf("%s (%s)", d.Round(time.Second), strconv.FormatFloat(d.Hours()/24, 'f', 1, 64)+" days")
}
