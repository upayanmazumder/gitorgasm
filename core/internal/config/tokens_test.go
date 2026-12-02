package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRotationConfigurationDoesNotRequireRuntimeIntegrations(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/rotation")
	t.Setenv("TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32)))
	t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "2")
	t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	for _, key := range []string{"APP_ORIGIN", "SCORING_BIN", "GITHUB_APP_ID", "WORKER_CONCURRENCY", "TOKEN_REFRESH_SKEW"} {
		t.Setenv(key, "not-a-runtime-value")
	}
	cfg, err := Load(ModeRotateKey)
	if err != nil {
		t.Fatal(err)
	}
	keyring, err := cfg.NewKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if keyring.Version() != 2 {
		t.Fatal("configured active version was not used")
	}
	previous := &Config{TokenKeyVersion: 1, TokenKey: bytes.Repeat([]byte{1}, 32)}
	old, err := previous.NewKeyring()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := keyring.Open(1, old.Seal([]byte("credential"), []byte("1")), []byte("1")); err != nil || string(got) != "credential" {
		t.Fatalf("previous key unavailable: %q %v", got, err)
	}
}

func TestTokenKeyConfigurationRejectsMalformedVersionsAndKeys(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	for _, tc := range []struct{ name, variable, value string }{
		{"zero active", "TOKEN_ENCRYPTION_KEY_VERSION", "0"},
		{"negative active", "TOKEN_ENCRYPTION_KEY_VERSION", "-1"},
		{"overflow active", "TOKEN_ENCRYPTION_KEY_VERSION", "32768"},
		{"malformed active", "TOKEN_ENCRYPTION_KEY_VERSION", "one"},
		{"bad active key", "TOKEN_ENCRYPTION_KEY", "private-not-base64"},
		{"short active key", "TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 31))},
		{"active reused", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "1:" + key},
		{"duplicate previous", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "2:" + key + ",2:" + key},
		{"zero previous", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "0:" + key},
		{"negative previous", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "-1:" + key},
		{"overflow previous", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "32768:" + key},
		{"short previous", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "2:" + base64.StdEncoding.EncodeToString(make([]byte, 31))},
		{"bad previous key", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "2:private-not-base64"},
		{"missing delimiter", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "2"},
		{"empty entry", "TOKEN_ENCRYPTION_KEY_PREVIOUS", "2:" + key + ","},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://localhost/rotation")
			t.Setenv("TOKEN_ENCRYPTION_KEY", key)
			t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "1")
			t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "")
			t.Setenv(tc.variable, tc.value)
			if _, err := Load(ModeRotateKey); err == nil || !strings.Contains(err.Error(), tc.variable) || strings.Contains(err.Error(), "private-not-base64") {
				t.Fatalf("configuration error must identify variable without key material: %v", err)
			}
		})
	}
}

func TestRuntimeTokenRefreshSkewBoundaries(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/runtime")
	t.Setenv("SYSTEM_DATABASE_URL", "postgres://gitorgasm_system@localhost/runtime")
	t.Setenv("TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "")
	t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "")
	t.Setenv("SCORING_BIN", binary)
	t.Setenv("DB_MAX_CONNS", "")
	t.Setenv("WORKER_CONCURRENCY", "4")
	for _, key := range githubKeys {
		t.Setenv(key, "")
	}
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"default", "", true}, {"minimum", "1ns", true}, {"below lifetime", "7h59m59s", true},
		{"zero", "0", false}, {"negative", "-1s", false}, {"lifetime", "8h", false},
		{"beyond lifetime", "9h", false}, {"malformed", "five", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TOKEN_REFRESH_SKEW", tc.value)
			cfg, err := Load(ModeWorker)
			if tc.valid {
				if err != nil {
					t.Fatal(err)
				}
				if tc.value == "" && (cfg.TokenRefreshSkew != 5*time.Minute || cfg.TokenKeyVersion != 1) {
					t.Fatal("incorrect defaults")
				}
			} else if err == nil || !strings.Contains(err.Error(), "TOKEN_REFRESH_SKEW") {
				t.Fatalf("invalid refresh skew accepted: %v", err)
			}
		})
	}
}
