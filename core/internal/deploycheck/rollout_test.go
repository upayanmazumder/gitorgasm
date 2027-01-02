package deploycheck

import (
	"bytes"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// TestGeneratedConfigMapsArePrunedLast keeps replaced ConfigMaps until the new pods are healthy.
func TestGeneratedConfigMapsArePrunedLast(t *testing.T) {
	root := repoRoot(t)
	for _, name := range []string{"deploy/kustomize/base/kustomization.yaml", "deploy/kustomize/overlays/production/kustomization.yaml"} {
		var k struct {
			GeneratorOptions struct {
				Annotations map[string]string
			} `yaml:"generatorOptions"`
			ConfigMapGenerator []struct {
				Name     string
				Behavior string
				Options  struct {
					Annotations           map[string]string
					DisableNameSuffixHash bool `yaml:"disableNameSuffixHash"`
				}
			} `yaml:"configMapGenerator"`
		}
		if err := yaml.Unmarshal(readFile(t, root, name), &k); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, g := range k.ConfigMapGenerator {
			// A merge keeps the annotations of the base generator.
			if g.Behavior == "merge" || g.Options.DisableNameSuffixHash {
				continue
			}
			value := g.Options.Annotations["argocd.argoproj.io/sync-options"]
			if value == "" {
				value = k.GeneratorOptions.Annotations["argocd.argoproj.io/sync-options"]
			}
			if !strings.Contains(value, "PruneLast=true") {
				t.Errorf("%s: ConfigMap %s has a hashed name but no PruneLast=true sync option", name, g.Name)
			}
		}
	}
}

// TestAPIGracePeriodCoversShutdown checks preStop + SHUTDOWN_TIMEOUT + trace flush + margin fit the grace period.
func TestAPIGracePeriodCoversShutdown(t *testing.T) {
	const margin = 5 * time.Second
	root := repoRoot(t)
	decoder := yaml.NewDecoder(bytes.NewReader(readFile(t, root, "deploy/kustomize/base/api.yaml")))
	var grace, preStop time.Duration
	found := false
	for {
		var doc struct {
			Kind string
			Spec struct {
				Template struct {
					Spec struct {
						Grace      *int `yaml:"terminationGracePeriodSeconds"`
						Containers []struct {
							Name      string
							Lifecycle struct {
								PreStop struct {
									Sleep struct{ Seconds int }
								} `yaml:"preStop"`
							}
						}
					}
				}
			}
		}
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("api.yaml: %v", err)
		}
		if doc.Kind != "Deployment" {
			continue
		}
		spec := doc.Spec.Template.Spec
		if spec.Grace == nil {
			t.Fatal("api.yaml: no terminationGracePeriodSeconds")
		}
		grace = time.Duration(*spec.Grace) * time.Second
		for _, c := range spec.Containers {
			if c.Name == "api" {
				preStop = time.Duration(c.Lifecycle.PreStop.Sleep.Seconds) * time.Second
				found = true
			}
		}
	}
	if !found {
		t.Fatal("api.yaml: no api container in a Deployment")
	}
	shutdown := envDuration(t, root, "SHUTDOWN_TIMEOUT")
	m := regexp.MustCompile(`tracingFlushTimeout\s*=\s*(\d+)\s*\*\s*time\.Second`).FindSubmatch(readFile(t, root, "core/cmd/gitorgasm/api.go"))
	if m == nil {
		t.Fatal("api.go: tracingFlushTimeout is not a whole number of seconds")
	}
	seconds, _ := strconv.Atoi(string(m[1]))
	flush := time.Duration(seconds) * time.Second
	if need := preStop + shutdown + flush + margin; grace < need {
		t.Errorf("api grace period %s < preStop %s + SHUTDOWN_TIMEOUT %s + trace flush %s + margin %s", grace, preStop, shutdown, flush, margin)
	}
}

// envDuration reads a duration from the production config.env, else from the base one.
func envDuration(t *testing.T, root, key string) time.Duration {
	t.Helper()
	for _, name := range []string{"deploy/kustomize/overlays/production/config.env", "deploy/kustomize/base/config.env"} {
		for line := range strings.SplitSeq(string(readFile(t, root, name)), "\n") {
			value, ok := strings.CutPrefix(strings.TrimSpace(line), key+"=")
			if !ok {
				continue
			}
			d, err := time.ParseDuration(value)
			if err != nil {
				t.Fatalf("%s: %s=%q: %v", name, key, value, err)
			}
			return d
		}
	}
	t.Fatalf("config.env: no %s", key)
	return 0
}
