package config

import (
	"encoding/base64"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

func (c *Config) loadTokenKeys(get func(string, string) string, req func(string) string) []error {
	var errs []error
	key, err := decodeTokenKey(req("TOKEN_ENCRYPTION_KEY"))
	if err != nil {
		errs = append(errs, errors.New("TOKEN_ENCRYPTION_KEY must be 32 bytes, base64-encoded"))
	}
	c.TokenKey = key
	version, err := strconv.ParseInt(get("TOKEN_ENCRYPTION_KEY_VERSION", "1"), 10, 16)
	if err != nil || version <= 0 {
		errs = append(errs, errors.New("TOKEN_ENCRYPTION_KEY_VERSION must be a positive int16"))
	} else {
		c.TokenKeyVersion = int16(version)
	}
	c.TokenKeyPrevious = make(map[int16][]byte)
	if raw := get("TOKEN_ENCRYPTION_KEY_PREVIOUS", ""); raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			v, encoded, ok := strings.Cut(strings.TrimSpace(entry), ":")
			version, versionErr := strconv.ParseInt(v, 10, 16)
			key, keyErr := decodeTokenKey(encoded)
			if !ok || versionErr != nil || version <= 0 || keyErr != nil {
				errs = append(errs, errors.New("TOKEN_ENCRYPTION_KEY_PREVIOUS entries must be positive int16:base64-encoded-32-byte-key"))
				continue
			}
			previousVersion := int16(version)
			if _, exists := c.TokenKeyPrevious[previousVersion]; exists || previousVersion == c.TokenKeyVersion {
				errs = append(errs, errors.New("TOKEN_ENCRYPTION_KEY_PREVIOUS contains duplicate or active versions"))
				continue
			}
			c.TokenKeyPrevious[previousVersion] = key
		}
	}
	return errs
}

func (c *Config) loadTokenRefreshSkew(get func(string, string) string) error {
	var err error
	c.TokenRefreshSkew, err = time.ParseDuration(get("TOKEN_REFRESH_SKEW", "5m"))
	if err != nil || c.TokenRefreshSkew <= 0 || c.TokenRefreshSkew >= 8*time.Hour {
		return errors.New("TOKEN_REFRESH_SKEW must be greater than zero and less than 8h")
	}
	return nil
}

func decodeTokenKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 || strings.ContainsAny(encoded, "\r\n") {
		return nil, errors.New("invalid token encryption key")
	}
	return key, nil
}

func loadRotation() (*Config, error) {
	var errs []error
	get := func(key, fallback string) string {
		if value := os.Getenv(key); value != "" {
			return value
		}
		return fallback
	}
	req := func(key string) string {
		value := os.Getenv(key)
		if value == "" {
			errs = append(errs, errors.New(key+" is required"))
		}
		return value
	}
	c := &Config{DatabaseURL: req("DATABASE_URL"), DBMaxConns: 2}
	for _, item := range []struct {
		key      string
		fallback string
		value    *time.Duration
	}{
		{"DB_STATEMENT_TIMEOUT", "15s", &c.DBStatementTimeout},
		{"DB_LOCK_TIMEOUT", "5s", &c.DBLockTimeout},
		{"DB_IDLE_IN_TX_TIMEOUT", "30s", &c.DBIdleInTxTimeout},
	} {
		value, err := time.ParseDuration(get(item.key, item.fallback))
		if err != nil || value <= 0 {
			errs = append(errs, errors.New(item.key+" must be a positive duration"))
		}
		*item.value = value
	}
	errs = append(errs, c.loadTokenKeys(get, req)...)
	return c, errors.Join(errs...)
}
