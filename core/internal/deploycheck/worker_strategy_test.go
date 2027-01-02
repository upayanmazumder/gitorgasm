package deploycheck

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The worker is replaced with Recreate: Kubernetes does not count a terminating pod against maxSurge, so a
// rolling update can start the new worker while the old one still drains jobs for up to its grace period.
func TestWorkerStopsBeforeItsReplacementStarts(t *testing.T) {
	decoder := yaml.NewDecoder(bytes.NewReader(readFile(t, repoRoot(t), "deploy/kustomize/base/worker.yaml")))
	for {
		var doc struct {
			Kind string
			Spec struct {
				Replicas int
				Strategy struct {
					Type          string
					RollingUpdate map[string]any `yaml:"rollingUpdate"`
				}
			}
		}
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			t.Fatal("worker.yaml has no Deployment")
		}
		if err != nil {
			t.Fatal(err)
		}
		if doc.Kind != "Deployment" {
			continue
		}
		if doc.Spec.Strategy.Type != "Recreate" || doc.Spec.Strategy.RollingUpdate != nil || doc.Spec.Replicas != 1 {
			t.Fatalf("worker strategy = %+v with %d replicas, want Recreate and one replica", doc.Spec.Strategy, doc.Spec.Replicas)
		}
		return
	}
}
