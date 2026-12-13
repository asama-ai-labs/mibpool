// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package targets

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/prometheus/snmp_exporter/config"
	"go.yaml.in/yaml/v2"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
	_ "github.com/asama-ai-labs/mibpool/internal/credentials/hashicorp"
	_ "github.com/asama-ai-labs/mibpool/internal/credentials/onepassword"
	_ "github.com/asama-ai-labs/mibpool/internal/credentials/yaml"
)

type Config struct {
	DefaultAuth string            `yaml:"default_auth"`
	Targets     map[string]Target `yaml:"targets"`
}

// authFile is decoded without snmp_exporter's secret checks so 1Password
// profiles can keep protocol settings and omit YAML credentials.
type authFile struct {
	Community     *string `yaml:"community"`
	SecurityLevel *string `yaml:"security_level"`
	Username      *string `yaml:"username"`
	Password      *string `yaml:"password"`
	AuthProtocol  *string `yaml:"auth_protocol"`
	PrivProtocol  *string `yaml:"priv_protocol"`
	PrivPassword  *string `yaml:"priv_password"`
	ContextName   *string `yaml:"context_name"`
	Version       *int    `yaml:"version"`
}

type fileConfig struct {
	DefaultAuth string               `yaml:"default_auth"`
	Auths       map[string]*authFile `yaml:"auths"`
	Targets     map[string]Target    `yaml:"targets"`
	Credentials credentials.Raw      `yaml:"credentials"`
}

type Target struct {
	Auth string `yaml:"auth"`
}

type Map struct {
	defaultAuth string
	byHost      map[string]string
}

// Loaded is a targets file: host→profile names plus the SNMP auth profiles themselves.
type Loaded struct {
	Map         *Map
	Auths       map[string]*config.Auth
	Credentials credentials.Raw
	// Secrets records which secret fields each profile set. The SNMP library
	// default community is not treated as one of those fields.
	Secrets map[*config.Auth]credentials.FileSecrets
}

func LoadFile(path string) (*Loaded, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg fileConfig
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse targets config: %w", err)
	}
	m, err := NewMap(Config{DefaultAuth: cfg.DefaultAuth, Targets: cfg.Targets})
	if err != nil {
		return nil, err
	}
	auths := make(map[string]*config.Auth, len(cfg.Auths))
	secrets := make(map[*config.Auth]credentials.FileSecrets, len(cfg.Auths))
	for name, fileAuth := range cfg.Auths {
		auth := authFromFile(fileAuth)
		if err := validateAuthShape(name, auth); err != nil {
			return nil, err
		}
		auths[name] = auth
		secrets[auth] = fileSecrets(fileAuth)
	}
	if len(auths) > 0 {
		if m.defaultAuth != "" {
			if _, ok := auths[m.defaultAuth]; !ok {
				return nil, fmt.Errorf("default_auth %q is not defined in auths", m.defaultAuth)
			}
		}
		for host, auth := range m.byHost {
			if _, ok := auths[auth]; !ok {
				return nil, fmt.Errorf("targets[%q]: auth %q is not defined in auths", host, auth)
			}
		}
	}
	return &Loaded{Map: m, Auths: auths, Credentials: cfg.Credentials, Secrets: secrets}, nil
}

func fileSecrets(fileAuth *authFile) credentials.FileSecrets {
	if fileAuth == nil {
		return credentials.FileSecrets{}
	}
	return credentials.FileSecrets{
		Community:    fileAuth.Community != nil,
		Username:     fileAuth.Username != nil,
		Password:     fileAuth.Password != nil,
		PrivPassword: fileAuth.PrivPassword != nil,
	}
}

func authFromFile(fileAuth *authFile) *config.Auth {
	auth := config.DefaultAuth
	if fileAuth == nil {
		return &auth
	}
	if fileAuth.Community != nil {
		auth.Community = config.Secret(*fileAuth.Community)
	}
	if fileAuth.SecurityLevel != nil {
		auth.SecurityLevel = *fileAuth.SecurityLevel
	}
	if fileAuth.Username != nil {
		auth.Username = *fileAuth.Username
	}
	if fileAuth.Password != nil {
		auth.Password = config.Secret(*fileAuth.Password)
	}
	if fileAuth.AuthProtocol != nil {
		auth.AuthProtocol = *fileAuth.AuthProtocol
	}
	if fileAuth.PrivProtocol != nil {
		auth.PrivProtocol = *fileAuth.PrivProtocol
	}
	if fileAuth.PrivPassword != nil {
		auth.PrivPassword = config.Secret(*fileAuth.PrivPassword)
	}
	if fileAuth.ContextName != nil {
		auth.ContextName = *fileAuth.ContextName
	}
	if fileAuth.Version != nil {
		auth.Version = *fileAuth.Version
	}
	return &auth
}

func NewMap(cfg Config) (*Map, error) {
	m := &Map{
		defaultAuth: strings.TrimSpace(cfg.DefaultAuth),
		byHost:      map[string]string{},
	}
	for host, t := range cfg.Targets {
		key, err := normalizeHostKey(host)
		if err != nil {
			return nil, fmt.Errorf("targets[%q]: %w", host, err)
		}
		auth := strings.TrimSpace(t.Auth)
		if auth == "" {
			return nil, fmt.Errorf("targets[%q]: auth is required", host)
		}
		m.byHost[key] = auth
	}
	return m, nil
}

func (m *Map) DefaultAuth() string {
	if m == nil {
		return ""
	}
	return m.defaultAuth
}

func (m *Map) HostCount() int {
	if m == nil {
		return 0
	}
	return len(m.byHost)
}

func (m *Map) AuthFor(target string) (string, error) {
	if m == nil {
		return "", fmt.Errorf("targets map not configured")
	}
	key, err := normalizeHostKey(target)
	if err != nil {
		return "", err
	}
	if auth, ok := m.byHost[key]; ok {
		return auth, nil
	}
	if m.defaultAuth != "" {
		return m.defaultAuth, nil
	}
	return "", fmt.Errorf("no auth mapping for target %q (add targets.%s or default_auth)", target, key)
}

func normalizeHostKey(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", fmt.Errorf("empty target")
	}
	target = strings.TrimPrefix(target, "tcp://")
	target = strings.TrimPrefix(target, "udp://")
	if host, _, err := net.SplitHostPort(target); err == nil {
		target = host
	}
	target = strings.TrimSuffix(target, ".")
	if target == "" {
		return "", fmt.Errorf("invalid target %q", target)
	}
	return strings.ToLower(target), nil
}

func validateAuthShape(name string, auth *config.Auth) error {
	if auth == nil {
		return fmt.Errorf("auths[%s]: profile is empty", name)
	}
	if auth.Version < 1 || auth.Version > 3 {
		return fmt.Errorf("auths[%s]: SNMP version must be 1, 2 or 3", name)
	}
	if auth.Version != 3 {
		return nil
	}
	switch auth.SecurityLevel {
	case "authPriv":
		if !validPrivProtocol(auth.PrivProtocol) {
			return fmt.Errorf("auths[%s]: priv protocol must be DES or AES", name)
		}
		fallthrough
	case "authNoPriv":
		if !validAuthProtocol(auth.AuthProtocol) {
			return fmt.Errorf("auths[%s]: auth protocol must be SHA or MD5", name)
		}
		fallthrough
	case "noAuthNoPriv":
		return nil
	default:
		return fmt.Errorf("auths[%s]: security level must be one of authPriv, authNoPriv or noAuthNoPriv", name)
	}
}

func validAuthProtocol(v string) bool {
	switch v {
	case "MD5", "SHA", "SHA224", "SHA256", "SHA384", "SHA512":
		return true
	default:
		return false
	}
}

func validPrivProtocol(v string) bool {
	switch v {
	case "DES", "AES", "AES192", "AES192C", "AES256", "AES256C":
		return true
	default:
		return false
	}
}
