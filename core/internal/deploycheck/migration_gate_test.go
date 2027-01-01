package deploycheck

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

type gateContainer struct {
	Name  string
	Image string
	Args  []string
	Env   []struct {
		Name      string
		ValueFrom struct {
			Secret *secretRef `yaml:"secretKeyRef"`
		} `yaml:"valueFrom"`
	}
}

type gateDeployment struct {
	Kind string
	Spec struct {
		Template struct {
			Spec struct {
				InitContainers []gateContainer `yaml:"initContainers"`
				Containers     []gateContainer
			}
		}
	}
}

func readGateDeployment(t *testing.T, name string) gateDeployment {
	t.Helper()
	decoder := yaml.NewDecoder(bytes.NewReader(readFile(t, repoRoot(t), "deploy/kustomize/base/"+name+".yaml")))
	for {
		var doc gateDeployment
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			t.Fatalf("%s.yaml has no Deployment", name)
		}
		if err != nil {
			t.Fatalf("%s.yaml: %v", name, err)
		}
		if doc.Kind == "Deployment" {
			return doc
		}
	}
}

func migrateInit(d gateDeployment) *gateContainer {
	for i, c := range d.Spec.Template.Spec.InitContainers {
		if slices.Equal(c.Args, []string{"migrate"}) {
			return &d.Spec.Template.Spec.InitContainers[i]
		}
	}
	return nil
}

func migrationLogin(c *gateContainer) *secretRef {
	for _, env := range c.Env {
		if env.Name == "DATABASE_URL" {
			return env.ValueFrom.Secret
		}
	}
	return nil
}

// A new worker image must not start before the migrations of that image have run.
func TestWorkerRunsMigrationsBeforeItStarts(t *testing.T) {
	api, worker := readGateDeployment(t, "api"), readGateDeployment(t, "worker")
	want, got := migrateInit(api), migrateInit(worker)
	if want == nil {
		t.Fatal("api Deployment has no migrate init container")
	}
	if got == nil {
		t.Fatal("worker Deployment has no migrate init container")
	}
	if len(worker.Spec.Template.Spec.Containers) == 0 || got.Image != worker.Spec.Template.Spec.Containers[0].Image {
		t.Fatalf("worker migrate image = %q, want the worker image", got.Image)
	}
	if got.Image != want.Image {
		t.Fatalf("worker migrate image = %q, api migrate image = %q", got.Image, want.Image)
	}
	if login := migrationLogin(got); login == nil || !reflect.DeepEqual(login, migrationLogin(want)) {
		t.Fatalf("worker migrate DATABASE_URL = %+v, want the api migrate login %+v", login, migrationLogin(want))
	}
}
