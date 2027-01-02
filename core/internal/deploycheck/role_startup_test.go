package deploycheck

import (
	"bufio"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

type startupEnv struct {
	Metadata struct{ Name string }
	Spec     struct {
		Template struct {
			Spec struct {
				Containers []struct {
					Name string
					Env  []struct {
						Name      string
						Value     *string
						ValueFrom struct {
							Secret   *secretRef `yaml:"secretKeyRef"`
							Resource *struct {
								Resource string
							} `yaml:"resourceFieldRef"`
						} `yaml:"valueFrom"`
					}
				}
			}
		}
	}
}

// productionConfigMap reads the base config.env with the production overlay merged over it.
func productionConfigMap(t *testing.T) map[string]string {
	t.Helper()
	values := make(map[string]string)
	for _, name := range []string{"deploy/kustomize/base/config.env", "deploy/kustomize/overlays/production/config.env"} {
		file, err := os.Open(filepath.Join(repoRoot(t), name))
		if err != nil {
			t.Fatalf("cannot open %s", name)
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if key, value, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
				values[key] = value
			}
		}
		_ = file.Close()
	}
	return values
}

// fakeSecretValues returns a valid synthetic value for each Secret key a runtime reads.
func fakeSecretValues(t *testing.T) map[string]string {
	t.Helper()
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	vapid, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"API_DATABASE_URL":              "postgres://gitorgasm_api@localhost/test",
		"WORKER_DATABASE_URL":           "postgres://gitorgasm_worker@localhost/test",
		"SYSTEM_DATABASE_URL":           "postgres://gitorgasm_system@localhost/test",
		"TOKEN_ENCRYPTION_KEY":          base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"TOKEN_ENCRYPTION_KEY_VERSION":  "1",
		"TOKEN_ENCRYPTION_KEY_PREVIOUS": "",
		"GITHUB_APP_ID":                 "1",
		"GITHUB_APP_SLUG":               "app",
		"GITHUB_CLIENT_ID":              "id",
		"GITHUB_CLIENT_SECRET":          "secret",
		"GITHUB_PRIVATE_KEY":            string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(rsaKey)})),
		"GITHUB_WEBHOOK_SECRET":         "hook",
		"GITHUB_PUBLIC_TOKEN":           "pat",
		"VAPID_PUBLIC_KEY":              base64.RawURLEncoding.EncodeToString(vapid.PublicKey().Bytes()),
		"VAPID_PRIVATE_KEY":             base64.RawURLEncoding.EncodeToString(vapid.Bytes()),
		"ADMIN_GITHUB_IDS":              "1",
	}
}

// configVariableNames lists every quoted upper-case name in the config loader's sources, a superset of what it reads.
func configVariableNames(t *testing.T) []string {
	t.Helper()
	sources, err := filepath.Glob(filepath.Join(repoRoot(t), "core/internal/config/*.go"))
	if err != nil || len(sources) == 0 {
		t.Fatal("cannot list config sources")
	}
	seen := map[string]bool{"DATABASE_URL": true}
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("cannot read %s", name)
		}
		for _, match := range variableName.FindAllStringSubmatch(string(body), -1) {
			seen[match[1]] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

var variableName = regexp.MustCompile(`"([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)"`)

// Each runtime container must start with exactly the production ConfigMap, its own plain values, and its Secret
// references, with and without its optional keys. A key removed from a manifest while the loader still needs it fails here.
func TestRuntimeContainersStartWithTheirManifestEnvironment(t *testing.T) {
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	loaderVariables := configVariableNames(t)
	secrets := fakeSecretValues(t)
	configMap := productionConfigMap(t)
	modes := map[string]config.Mode{"api/api": config.ModeAPI, "worker/worker": config.ModeWorker}
	found := 0
	for _, name := range []string{"api.yaml", "worker.yaml"} {
		file, err := os.Open(filepath.Join(repoRoot(t), "deploy/kustomize/base", name))
		if err != nil {
			t.Fatalf("cannot open %s", name)
		}
		decoder := yaml.NewDecoder(file)
		for {
			var doc startupEnv
			err := decoder.Decode(&doc)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("%s: invalid YAML", name)
			}
			for _, c := range doc.Spec.Template.Spec.Containers {
				id := doc.Metadata.Name + "/" + c.Name
				mode, ok := modes[id]
				if !ok {
					continue
				}
				found++
				for _, withOptional := range []bool{false, true} {
					env := maps.Clone(configMap)
					for _, e := range c.Env {
						switch {
						case e.Value != nil:
							env[e.Name] = *e.Value
						case e.ValueFrom.Resource != nil:
							env[e.Name] = "335544320"
						case e.ValueFrom.Secret != nil && (withOptional || !e.ValueFrom.Secret.Optional):
							env[e.Name] = secrets[e.ValueFrom.Secret.Key]
						}
					}
					if !withOptional {
						// Production sets VAPID_SUBJECT next to the VAPID keys; this pass models a Secret without push.
						delete(env, "VAPID_SUBJECT")
					}
					env["SCORING_BIN"] = binary
					// Clear every variable the loader names, so only this pass's manifest values count.
					for _, key := range loaderVariables {
						t.Setenv(key, "")
					}
					for key, value := range env {
						t.Setenv(key, value)
					}
					if _, err := config.Load(mode); err != nil {
						t.Errorf("%s (optional keys set: %v) does not start: %v", id, withOptional, err)
					}
				}
			}
		}
		_ = file.Close()
	}
	if found != len(modes) {
		t.Fatalf("found %d runtime containers, want %d", found, len(modes))
	}
}
