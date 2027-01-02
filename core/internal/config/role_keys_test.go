package config

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
)

func setRoleTestEnv(t *testing.T) {
	t.Helper()
	setProductionTestEnv(t)
	t.Setenv("APP_ORIGIN", "http://localhost:3000")
	t.Setenv("COOKIE_SECURE", "false")
	for _, key := range append(append([]string{}, vapidKeys...), "GITHUB_PUBLIC_TOKEN", "PUBLIC_REPORTS_ENABLED", "ADMIN_GITHUB_IDS") {
		t.Setenv(key, "")
	}
}

func setSharedGitHubEnv(t *testing.T) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_APP_ID", "1")
	t.Setenv("GITHUB_CLIENT_ID", "id")
	t.Setenv("GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("GITHUB_PRIVATE_KEY", string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})))
}

func setAPIGitHubEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GITHUB_WEBHOOK_SECRET", "hook")
	t.Setenv("GITHUB_OAUTH_CALLBACK_URL", "http://localhost:3000/api/v1/auth/callback")
	t.Setenv("GITHUB_APP_SLUG", "app")
}

func setVAPIDEnv(t *testing.T) string {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	t.Setenv("VAPID_PUBLIC_KEY", public)
	t.Setenv("VAPID_PRIVATE_KEY", base64.RawURLEncoding.EncodeToString(key.Bytes()))
	t.Setenv("VAPID_SUBJECT", "mailto:ops@example.test")
	return public
}

func TestWorkerNeedsOnlyTheGitHubKeysItReads(t *testing.T) {
	setRoleTestEnv(t)
	setSharedGitHubEnv(t)
	cfg, err := Load(ModeWorker)
	if err != nil {
		t.Fatalf("worker without api-only GitHub keys: %v", err)
	}
	if cfg.GitHub == nil || cfg.GitHub.ClientSecret != "secret" || cfg.GitHub.AppID != 1 {
		t.Fatalf("worker GitHub config = %+v, want the App and OAuth client", cfg.GitHub)
	}

	// An older manifest still passes the api-only keys; the worker accepts and ignores them.
	setAPIGitHubEnv(t)
	cfg, err = Load(ModeWorker)
	if err != nil {
		t.Fatalf("worker with every GitHub key: %v", err)
	}
	if len(cfg.GitHub.WebhookSecret) != 0 || cfg.GitHub.OAuthCallback != "" || cfg.GitHub.InstallURL != "" {
		t.Fatalf("worker kept api-only GitHub fields: %+v", cfg.GitHub)
	}
}

func TestAPIStillNeedsEveryGitHubKey(t *testing.T) {
	setRoleTestEnv(t)
	setSharedGitHubEnv(t)
	if _, err := Load(ModeAPI); err == nil || !strings.Contains(err.Error(), "GITHUB_WEBHOOK_SECRET") {
		t.Fatalf("api without its GitHub keys: %v, want a partial configuration error", err)
	}
	setAPIGitHubEnv(t)
	cfg, err := Load(ModeAPI)
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.GitHub.WebhookSecret) != "hook" || cfg.GitHub.InstallURL != "https://github.com/apps/app/installations/new" {
		t.Fatalf("api GitHub config = %+v", cfg.GitHub)
	}
}

func TestAPIReadsOnlyTheVAPIDPublicKey(t *testing.T) {
	setRoleTestEnv(t)
	public := setVAPIDEnv(t)
	t.Setenv("VAPID_PRIVATE_KEY", "")
	t.Setenv("VAPID_SUBJECT", "")
	cfg, err := Load(ModeAPI)
	if err != nil {
		t.Fatalf("api with only the public key: %v", err)
	}
	if cfg.VAPID == nil || cfg.VAPID.PublicKey != public || cfg.VAPID.PrivateKey != "" {
		t.Fatalf("api VAPID = %+v, want the public key alone", cfg.VAPID)
	}
	if _, err := Load(ModeWorker); err == nil || !strings.Contains(err.Error(), "VAPID configuration is partial") {
		t.Fatalf("worker with only the public key: %v, want a partial configuration error", err)
	}

	// An older manifest passes all three; the api keeps only the public key.
	setVAPIDEnv(t)
	cfg, err = Load(ModeAPI)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VAPID.PrivateKey != "" || cfg.VAPID.Subject != "" {
		t.Fatalf("api kept VAPID keys it does not read: %+v", cfg.VAPID)
	}
	cfg, err = Load(ModeWorker)
	if err != nil || cfg.VAPID == nil || cfg.VAPID.PrivateKey == "" {
		t.Fatalf("worker VAPID = %+v, err = %v, want all three keys", cfg.VAPID, err)
	}

	t.Setenv("VAPID_PUBLIC_KEY", "not-a-key")
	if _, err := Load(ModeAPI); err == nil || !strings.Contains(err.Error(), "VAPID_PUBLIC_KEY") {
		t.Fatalf("api accepted an invalid public key: %v", err)
	}
}

func TestAPIPublicReportsSetting(t *testing.T) {
	for _, tc := range []struct {
		name, setting, token string
		want                 bool
		wantErr              string
	}{
		{"unset with a token", "", "pat", true, ""},
		{"unset without a token", "", "", false, ""},
		{"on without a token", "true", "", true, ""},
		{"off with a token", "false", "pat", false, ""},
		{"invalid", "yes", "", false, "PUBLIC_REPORTS_ENABLED must be true or false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setRoleTestEnv(t)
			t.Setenv("PUBLIC_REPORTS_ENABLED", tc.setting)
			t.Setenv("GITHUB_PUBLIC_TOKEN", tc.token)
			cfg, err := Load(ModeAPI)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.PublicReportsEnabled != tc.want || cfg.GitHubPublicToken != "" {
				t.Fatalf("reports = %v, token kept = %v; want reports %v and no token", cfg.PublicReportsEnabled, cfg.GitHubPublicToken != "", tc.want)
			}
		})
	}
}

func TestWorkerKeepsThePublicTokenAndIgnoresAPIOnlySettings(t *testing.T) {
	setRoleTestEnv(t)
	t.Setenv("GITHUB_PUBLIC_TOKEN", "pat")
	t.Setenv("ADMIN_GITHUB_IDS", "not-ids")
	t.Setenv("PUBLIC_REPORTS_ENABLED", "maybe")
	cfg, err := Load(ModeWorker)
	if err != nil {
		t.Fatalf("worker rejected api-only settings: %v", err)
	}
	if cfg.GitHubPublicToken != "pat" {
		t.Fatal("worker dropped the public token")
	}
	if _, err := Load(ModeAPI); err == nil || !strings.Contains(err.Error(), "ADMIN_GITHUB_IDS") {
		t.Fatalf("api accepted invalid admin ids: %v", err)
	}
}

func TestVAPIDSubjectAloneTurnsPushOff(t *testing.T) {
	setRoleTestEnv(t)
	t.Setenv("VAPID_SUBJECT", "https://app.example.test")
	for _, mode := range []Mode{ModeAPI, ModeWorker} {
		cfg, err := Load(mode)
		if err != nil || cfg.VAPID != nil {
			t.Fatalf("mode %v with only VAPID_SUBJECT: VAPID = %+v, err = %v; want push off", mode, cfg.VAPID, err)
		}
	}
	// One key with the subject is still a partial configuration in the worker.
	setVAPIDEnv(t)
	t.Setenv("VAPID_PUBLIC_KEY", "")
	if _, err := Load(ModeWorker); err == nil || !strings.Contains(err.Error(), "missing VAPID_PUBLIC_KEY") {
		t.Fatalf("worker with only the private key: %v, want a partial configuration error", err)
	}
	setVAPIDEnv(t)
	t.Setenv("VAPID_SUBJECT", "")
	if _, err := Load(ModeWorker); err == nil || !strings.Contains(err.Error(), "missing VAPID_SUBJECT") {
		t.Fatalf("worker with both keys and no subject: %v, want a partial configuration error", err)
	}
}
