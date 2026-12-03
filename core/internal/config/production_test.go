package config

import (
	"encoding/base64"
	"os"
	"testing"
)

func setProductionTestEnv(t *testing.T) {
	t.Helper()
	for _, key := range githubKeys {
		t.Setenv(key, "")
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/test")
	t.Setenv("SYSTEM_DATABASE_URL", "postgres://gitorgasm_system@localhost/test")
	t.Setenv("DB_MAX_CONNS", "")
	t.Setenv("WORKER_CONCURRENCY", "")
	t.Setenv("TOKEN_ENCRYPTION_KEY_VERSION", "")
	t.Setenv("TOKEN_ENCRYPTION_KEY_PREVIOUS", "")
	t.Setenv("TOKEN_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCORING_BIN", binary)
}

func TestProductionRequiresSecureCookiesAndHTTPSOrigin(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		origin  string
		cookie  string
		wantErr string
	}{
		{
			name: "production https", env: "production",
			origin: "https://app.example.test", cookie: "true",
		},
		{
			name: "insecure cookies", env: "production",
			origin: "https://app.example.test", cookie: "false",
			wantErr: "COOKIE_SECURE must be true when GITORGASM_ENV=production",
		},
		{
			name: "http origin", env: "production",
			origin: "http://app.example.test", cookie: "true",
			wantErr: "APP_ORIGIN must use https when GITORGASM_ENV=production",
		},
		{
			name: "relative origin", env: "production",
			origin: "/app", cookie: "true",
			wantErr: "APP_ORIGIN must be an absolute URL such as https://gitorgasm.upayan.dev",
		},
		{
			name: "development http", env: "development",
			origin: "http://localhost:3000", cookie: "false",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setProductionTestEnv(t)
			t.Setenv("GITORGASM_ENV", tt.env)
			t.Setenv("APP_ORIGIN", tt.origin)
			t.Setenv("COOKIE_SECURE", tt.cookie)
			_, err := Load(ModeAPI)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("valid configuration rejected: %v", err)
				}
			} else if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("error = %v; want %q", err, tt.wantErr)
			}
		})
	}
}

func TestProductionCookiePolicyAppliesOnlyToAPI(t *testing.T) {
	setProductionTestEnv(t)
	t.Setenv("GITORGASM_ENV", "production")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("APP_ORIGIN", "")
	for _, mode := range []Mode{ModeWorker, ModeMigrate, ModeRotateKey} {
		if _, err := Load(mode); err != nil {
			t.Errorf("%v rejected production settings without an API origin: %v", mode, err)
		}
	}
}
