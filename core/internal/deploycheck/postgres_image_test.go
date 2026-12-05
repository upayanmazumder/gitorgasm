package deploycheck

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

var resetImage = regexp.MustCompile(`(?m)^const image = '([^']+)';`)

// normalizeImage drops the default Docker Hub registry prefixes, so short and
// fully qualified references to the same image compare equal.
func normalizeImage(image string) string {
	for _, prefix := range []string{"index.docker.io/library/", "docker.io/library/"} {
		if rest, ok := strings.CutPrefix(image, prefix); ok {
			return rest
		}
	}
	return image
}

func readFile(t *testing.T, root, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return data
}

// TestPostgresImagePinned keeps every PostgreSQL image (local, CI, production and
// the reset test) on one digest. Dependabot does not bump workflow service images.
func TestPostgresImagePinned(t *testing.T) {
	root := repoRoot(t)
	images := map[string]string{}

	var compose struct {
		Services map[string]struct{ Image string }
	}
	if err := yaml.Unmarshal(readFile(t, root, "compose.yaml"), &compose); err != nil {
		t.Fatalf("compose.yaml: %v", err)
	}
	images["compose.yaml postgres"] = compose.Services["postgres"].Image
	images["compose.yaml bootstrap"] = compose.Services["bootstrap"].Image

	var workflow struct {
		Jobs map[string]struct {
			Services map[string]struct{ Image string }
		}
	}
	if err := yaml.Unmarshal(readFile(t, root, ".github/workflows/core.yml"), &workflow); err != nil {
		t.Fatalf("core.yml: %v", err)
	}
	images["core.yml test service"] = workflow.Jobs["test"].Services["postgres"].Image

	file, err := os.Open(filepath.Join(root, "deploy/kustomize/base/postgres.yaml"))
	if err != nil {
		t.Fatalf("open postgres.yaml: %v", err)
	}
	defer func() { _ = file.Close() }()
	decoder := yaml.NewDecoder(file)
	for {
		var doc struct {
			Kind string
			Spec struct {
				Template struct {
					Spec struct {
						Containers []struct{ Name, Image string }
					}
				}
			}
		}
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("postgres.yaml: %v", err)
		}
		if doc.Kind != "StatefulSet" {
			continue
		}
		for _, c := range doc.Spec.Template.Spec.Containers {
			if c.Name == "postgres" {
				images["postgres.yaml"] = c.Image
			}
		}
	}

	match := resetImage.FindSubmatch(readFile(t, root, "tests/development-reset/reset.test.mjs"))
	if match == nil {
		t.Fatal("reset.test.mjs: no `const image = '…';` line")
	}
	images["reset.test.mjs"] = string(match[1])

	want := normalizeImage(images["postgres.yaml"])
	if want == "" || !strings.Contains(want, "@sha256:") {
		t.Fatalf("postgres.yaml image %q must be pinned by digest", images["postgres.yaml"])
	}
	for where, image := range images {
		if got := normalizeImage(image); got != want {
			t.Errorf("%s uses %q, want %q", where, image, want)
		}
	}
}
