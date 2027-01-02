package deploycheck

import (
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type secretEnv struct {
	Kind     string
	Metadata struct{ Name string }
	Spec     struct {
		Template struct {
			Spec struct {
				Containers     []secretContainer
				InitContainers []secretContainer `yaml:"initContainers"`
			}
		}
	}
}

type secretContainer struct {
	Name string
	Env  []struct {
		Name      string
		ValueFrom struct {
			Secret *secretRef `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	}
	EnvFrom []struct {
		Secret *secretRef `yaml:"secretRef"`
	} `yaml:"envFrom"`
}

// apiSecretKeys and workerSecretKeys list the Secret keys core/internal/config Load reads for each role, by variable name.
var (
	apiSecretKeys = []string{
		"SYSTEM_DATABASE_URL", "TOKEN_ENCRYPTION_KEY", "TOKEN_ENCRYPTION_KEY_VERSION", "TOKEN_ENCRYPTION_KEY_PREVIOUS",
		"GITHUB_APP_ID", "GITHUB_APP_SLUG", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GITHUB_PRIVATE_KEY",
		"GITHUB_WEBHOOK_SECRET", "VAPID_PUBLIC_KEY", "ADMIN_GITHUB_IDS",
	}
	workerSecretKeys = []string{
		"SYSTEM_DATABASE_URL", "TOKEN_ENCRYPTION_KEY", "TOKEN_ENCRYPTION_KEY_VERSION", "TOKEN_ENCRYPTION_KEY_PREVIOUS",
		"GITHUB_APP_ID", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "GITHUB_PRIVATE_KEY",
		"GITHUB_PUBLIC_TOKEN", "VAPID_PUBLIC_KEY", "VAPID_PRIVATE_KEY",
	}
)

// roleSecretEnv maps each variable of keys to the Secret key of the same name, and DATABASE_URL to dsnKey.
func roleSecretEnv(dsnKey string, keys []string) map[string]string {
	env := map[string]string{"DATABASE_URL": dsnKey}
	for _, key := range keys {
		env[key] = key
	}
	return env
}

// runtimeSecretEnv lists every Secret variable that the api or the worker reads.
func runtimeSecretEnv() map[string]string {
	env := roleSecretEnv("", apiSecretKeys)
	maps.Copy(env, roleSecretEnv("", workerSecretKeys))
	return env
}

// containerSecretEnv maps workload/container to the variable name and Secret key it must receive, and nothing more.
var containerSecretEnv = map[string]map[string]string{
	"api/migrate":         {"DATABASE_URL": "DATABASE_URL"},
	"api/api":             roleSecretEnv("API_DATABASE_URL", apiSecretKeys),
	"worker/migrate":      {"DATABASE_URL": "DATABASE_URL"},
	"worker/worker":       roleSecretEnv("WORKER_DATABASE_URL", workerSecretKeys),
	"pgbouncer/userlist":  {"API_DATABASE_URL": "API_DATABASE_URL"},
	"pgbouncer/pgbouncer": {},
	"postgres/postgres":   {},
}

func loadContainerSecretEnv(t *testing.T) map[string]map[string]string {
	t.Helper()
	got := make(map[string]map[string]string)
	for _, name := range []string{"api.yaml", "worker.yaml", "pgbouncer.yaml", "postgres.yaml"} {
		file, err := os.Open(filepath.Join(repoRoot(t), "deploy/kustomize/base", name))
		if err != nil {
			t.Fatalf("cannot open %s", name)
		}
		decoder := yaml.NewDecoder(file)
		for {
			var doc secretEnv
			err := decoder.Decode(&doc)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("%s: invalid YAML", name)
			}
			pod := doc.Spec.Template.Spec
			for _, c := range slices.Concat(pod.InitContainers, pod.Containers) {
				id := doc.Metadata.Name + "/" + c.Name
				env := make(map[string]string)
				for _, from := range c.EnvFrom {
					if from.Secret != nil {
						t.Errorf("%s reads every key of Secret %s; reference each key it needs", id, from.Secret.Name)
					}
				}
				for _, e := range c.Env {
					if ref := e.ValueFrom.Secret; ref != nil {
						if ref.Name != coreSecret && ref.Name != "gitorgasm-postgres" {
							t.Errorf("%s reads unknown Secret %s", id, ref.Name)
						}
						env[e.Name] = ref.Key
					}
				}
				got[id] = env
			}
		}
		_ = file.Close()
	}
	return got
}

func TestContainersReceiveOnlyTheSecretKeysTheyRead(t *testing.T) {
	got := loadContainerSecretEnv(t)
	// PostgreSQL reads its own password from a separate Secret.
	delete(got["postgres/postgres"], "POSTGRES_PASSWORD")
	for _, id := range slices.Sorted(maps.Keys(containerSecretEnv)) {
		env, ok := got[id]
		if !ok {
			t.Errorf("container %s not found", id)
			continue
		}
		if want := containerSecretEnv[id]; !maps.Equal(env, want) {
			t.Errorf("%s secret variables = %v, want %v", id, env, want)
		}
	}
	for id := range got {
		if _, ok := containerSecretEnv[id]; !ok {
			t.Errorf("container %s has no expected secret variables; add it to containerSecretEnv", id)
		}
	}
}

func TestEverySecretKeyHasAConsumer(t *testing.T) {
	file, err := os.Open(filepath.Join(repoRoot(t), "deploy/argocd/secrets.sops.yaml"))
	if err != nil {
		t.Fatal("cannot open deploy/argocd/secrets.sops.yaml")
	}
	docs, err := readDocuments(file)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	used := make(map[string]bool)
	for _, env := range loadContainerSecretEnv(t) {
		for _, key := range env {
			used[key] = true
		}
	}
	for _, doc := range docs {
		if doc.Kind != "Secret" || doc.Metadata.Name != coreSecret {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(doc.TextData)) {
			if !used[key] {
				t.Errorf("Secret %s key %s reaches no container", coreSecret, key)
			}
		}
		if len(doc.Data) > 0 {
			t.Errorf("Secret %s keeps keys under data; the check reads stringData", coreSecret)
		}
	}
}

func TestRuntimeSecretEnvMatchesConfigLoader(t *testing.T) {
	sources, err := filepath.Glob(filepath.Join(repoRoot(t), "core/internal/config/*.go"))
	if err != nil || len(sources) == 0 {
		t.Fatal("cannot list config sources")
	}
	var text strings.Builder
	for _, name := range sources {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		body, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("cannot read %s", name)
		}
		text.Write(body)
	}
	read := func(key string) bool { return strings.Contains(text.String(), `"`+key+`"`) }
	for name := range runtimeSecretEnv() {
		if !read(name) {
			t.Errorf("config no longer reads %s; remove it from the api and worker manifests", name)
		}
	}
	file, err := os.Open(filepath.Join(repoRoot(t), "deploy/argocd/secrets.sops.yaml"))
	if err != nil {
		t.Fatal("cannot open deploy/argocd/secrets.sops.yaml")
	}
	docs, err := readDocuments(file)
	_ = file.Close()
	if err != nil {
		t.Fatal(err)
	}
	runtime := runtimeSecretEnv()
	for _, doc := range docs {
		if doc.Kind != "Secret" || doc.Metadata.Name != coreSecret {
			continue
		}
		for key := range doc.TextData {
			if _, ok := runtime[key]; !ok && read(key) {
				t.Errorf("config reads Secret key %s, but api and worker do not receive it", key)
			}
		}
	}
}
