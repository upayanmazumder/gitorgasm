package deploycheck

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const coreSecret = "gitorgasm-core"

var requiredDSNs = [...]string{"DATABASE_URL", "API_DATABASE_URL", "WORKER_DATABASE_URL", "SYSTEM_DATABASE_URL"}

var encryptedValue = regexp.MustCompile(`^ENC\[AES256_GCM,data:[^,\]]+,iv:[^,\]]+,tag:[^,\]]+,type:str\]$`)

type document struct {
	Kind     string
	Metadata struct{ Name string }
	Data     map[string]string
	TextData map[string]string `yaml:"stringData"`
	Spec     struct {
		Template struct {
			Spec struct {
				Containers     []container
				InitContainers []container `yaml:"initContainers"`
			}
		}
	}
}

type secretRef struct {
	Name     string
	Key      string
	Optional bool
}

type container struct {
	Name string
	Env  []struct {
		ValueFrom struct {
			Secret *secretRef `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	}
	EnvFrom []struct {
		Secret *secretRef `yaml:"secretRef"`
	} `yaml:"envFrom"`
}

func readDocuments(r io.Reader) ([]document, error) {
	decoder := yaml.NewDecoder(r)
	var documents []document
	for n := 1; ; n++ {
		var doc document
		switch err := decoder.Decode(&doc); {
		case errors.Is(err, io.EOF):
			return documents, nil
		case err != nil:
			// Decoder errors can contain Secret values.
			return nil, fmt.Errorf("invalid YAML document %d", n)
		}
		documents = append(documents, doc)
	}
}

func checkContract(documents []document) error {
	secrets := make(map[string]map[string]struct{})
	var failures []error
	for _, doc := range documents {
		if doc.Kind != "Secret" {
			continue
		}
		name := doc.Metadata.Name
		keys := make(map[string]struct{}, len(doc.Data)+len(doc.TextData))
		for _, values := range [...]map[string]string{doc.Data, doc.TextData} {
			for key, value := range values {
				keys[key] = struct{}{}
				if !encryptedValue.MatchString(value) {
					failures = append(failures, fmt.Errorf("Secret %s key %s must have an encrypted value", name, key))
				}
			}
		}
		secrets[name] = keys
	}
	for _, key := range requiredDSNs {
		if _, ok := secrets[coreSecret][key]; !ok {
			failures = append(failures, fmt.Errorf("Secret %s is missing key %s", coreSecret, key))
		}
	}
	for _, doc := range documents {
		pod := doc.Spec.Template.Spec
		for _, containers := range [...][]container{pod.InitContainers, pod.Containers} {
			for _, c := range containers {
				for _, env := range c.Env {
					ref := env.ValueFrom.Secret
					if ref == nil || ref.Optional {
						continue
					}
					if _, ok := secrets[ref.Name][ref.Key]; !ok {
						failures = append(failures, fmt.Errorf("workload %s container %s requires Secret %s key %s", doc.Metadata.Name, c.Name, ref.Name, ref.Key))
					}
				}
				for _, envFrom := range c.EnvFrom {
					ref := envFrom.Secret
					if ref == nil || ref.Optional {
						continue
					}
					if _, ok := secrets[ref.Name]; !ok {
						failures = append(failures, fmt.Errorf("workload %s container %s requires Secret %s", doc.Metadata.Name, c.Name, ref.Name))
					}
				}
			}
		}
	}
	return errors.Join(failures...)
}

// repoRoot returns the repository root, located from this source file.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate deployment files")
	}
	return filepath.Join(filepath.Dir(source), "..", "..", "..")
}

func TestProductionSecretContract(t *testing.T) {
	root := repoRoot(t)
	var documents []document
	for _, name := range []string{
		"deploy/argocd/secrets.sops.yaml",
		"deploy/kustomize/base/api.yaml",
		"deploy/kustomize/base/worker.yaml",
		"deploy/kustomize/base/postgres.yaml",
		"deploy/kustomize/base/pgbouncer.yaml",
	} {
		file, err := os.Open(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("cannot open %s", name)
		}
		docs, err := readDocuments(file)
		_ = file.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		documents = append(documents, docs...)
	}
	if err := checkContract(documents); err != nil {
		t.Fatal(err)
	}
}

func TestSecretContractFixtures(t *testing.T) {
	const ciphertext = "ENC[AES256_GCM,data:AA==,iv:AA==,tag:AA==,type:str]"
	const secrets = `kind: Secret
metadata: {name: gitorgasm-core}
data:
  DATABASE_URL: ` + ciphertext + `
  API_DATABASE_URL: ` + ciphertext + `
stringData:
  WORKER_DATABASE_URL: ` + ciphertext + `
  SYSTEM_DATABASE_URL: ` + ciphertext + `
`
	const workloads = `---
kind: Service
metadata: {name: api}
---
kind: Deployment
metadata: {name: api}
spec:
  template:
    spec:
      initContainers:
        - name: migrate
          env:
            - valueFrom:
                secretKeyRef: {name: gitorgasm-core, key: DATABASE_URL}
      containers:
        - name: api
          envFrom:
            - secretRef: {name: gitorgasm-core}
          env:
            - valueFrom:
                secretKeyRef: {name: gitorgasm-core, key: API_DATABASE_URL}
`
	cases := []struct{ name, input, want string }{
		{"complete", secrets + workloads, ""},
		{"missing secret", secrets + strings.Replace(workloads, "secretRef: {name: gitorgasm-core}", "secretRef: {name: missing}", 1), "workload api container api requires Secret missing"},
		{"missing specific key", secrets + strings.Replace(workloads, "key: API_DATABASE_URL", "key: WRONG", 1), "workload api container api requires Secret gitorgasm-core key WRONG"},
		{"missing optional references", secrets + strings.ReplaceAll(workloads, "name: gitorgasm-core}", "name: missing, optional: true}") + `            - valueFrom:
                secretKeyRef: {name: gitorgasm-core, key: OPTIONAL, optional: true}
`, ""},
		{"malformed YAML", secrets + "---\nstringData: [\n", "invalid YAML document 2"},
		{"invalid type", strings.Replace(secrets, ciphertext, "{private-upstream-text: true}", 1), "invalid YAML document 1"},
		{"plaintext", strings.Replace(secrets, ciphertext, "private-upstream-text", 1), "Secret gitorgasm-core key DATABASE_URL must have an encrypted value"},
		{"empty value", strings.Replace(secrets, ciphertext, `""`, 1), "Secret gitorgasm-core key DATABASE_URL must have an encrypted value"},
	}
	for _, key := range requiredDSNs {
		cases = append(cases, struct{ name, input, want string }{
			"missing " + key,
			strings.Replace(secrets, "  "+key+": "+ciphertext+"\n", "", 1) + workloads,
			"Secret gitorgasm-core is missing key " + key,
		})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			docs, err := readDocuments(strings.NewReader(tc.input))
			if err == nil {
				err = checkContract(docs)
			}
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "private-upstream-text") {
				t.Fatal("diagnostic exposes a Secret value")
			}
		})
	}
}
