package deploycheck

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

type memoryContainer struct {
	Name string
	Env  []struct {
		Name      string
		Value     *string
		ValueFrom *struct {
			ResourceFieldRef *struct {
				ContainerName string `yaml:"containerName"`
				Resource      string
				Divisor       string
			} `yaml:"resourceFieldRef"`
		} `yaml:"valueFrom"`
	}
	Resources struct {
		Limits map[string]string
	}
}

// The api and worker size their scorer processes from their own container limit and their Go target.
func TestAPIAndWorkerReadTheirMemoryLimitAndGoTarget(t *testing.T) {
	for _, want := range []struct {
		file, container, limitVar, goLimit string
	}{
		{"api.yaml", "api", "API_MEMORY_LIMIT_BYTES", "64MiB"},
		{"worker.yaml", "worker", "WORKER_MEMORY_LIMIT_BYTES", "64MiB"},
	} {
		c := deploymentContainer(t, want.file, want.container)
		if c.Resources.Limits["memory"] == "" {
			t.Errorf("%s has no memory limit", want.container)
		}
		var goLimit *string
		fromLimit := false
		for _, env := range c.Env {
			switch env.Name {
			case "GOMEMLIMIT":
				goLimit = env.Value
			case want.limitVar:
				ref := env.ValueFrom
				fromLimit = env.Value == nil && ref != nil && ref.ResourceFieldRef != nil &&
					ref.ResourceFieldRef.Resource == "limits.memory" &&
					(ref.ResourceFieldRef.ContainerName == "" || ref.ResourceFieldRef.ContainerName == want.container) &&
					ref.ResourceFieldRef.Divisor == "1" // unset keeps Argo CD out of sync: Kubernetes stores "0"
			}
		}
		if goLimit == nil || *goLimit != want.goLimit {
			got := "unset"
			if goLimit != nil {
				got = *goLimit
			}
			t.Errorf("%s GOMEMLIMIT = %s, want %s", want.container, got, want.goLimit)
		}
		if !fromLimit {
			t.Errorf("%s must read %s in bytes from its own limits.memory, with divisor \"1\"", want.container, want.limitVar)
		}
	}
}

func deploymentContainer(t *testing.T, file, name string) memoryContainer {
	t.Helper()
	f, err := os.Open(filepath.Join(repoRoot(t), "deploy/kustomize/base", file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	decoder := yaml.NewDecoder(f)
	for {
		var doc struct {
			Kind string
			Spec struct {
				Template struct {
					Spec struct{ Containers []memoryContainer }
				}
			}
		}
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			t.Fatalf("%s has no Deployment container %q", file, name)
		}
		if err != nil {
			t.Fatal(err)
		}
		if doc.Kind != "Deployment" {
			continue
		}
		for _, c := range doc.Spec.Template.Spec.Containers {
			if c.Name == name {
				return c
			}
		}
	}
}
