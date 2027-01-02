package deploycheck

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// serverSettings turns `-c name=value` arguments into a map.
func serverSettings(t *testing.T, where string, args []string) map[string]string {
	t.Helper()
	settings := map[string]string{}
	for i := 0; i < len(args); i++ {
		if args[i] != "-c" {
			continue
		}
		if i+1 >= len(args) {
			t.Fatalf("%s: -c without a setting", where)
		}
		name, value, ok := strings.Cut(args[i+1], "=")
		if !ok {
			t.Fatalf("%s: malformed setting %q", where, args[i+1])
		}
		settings[name] = value
		i++
	}
	return settings
}

type postgresContainer struct {
	Name      string
	Args      []string
	Resources struct {
		Limits map[string]string
	}
}

func productionPostgres(t *testing.T, root string) postgresContainer {
	t.Helper()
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
						Containers []postgresContainer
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
				return c
			}
		}
	}
	t.Fatal("postgres.yaml: no postgres container in a StatefulSet")
	return postgresContainer{}
}

func composePostgresSettings(t *testing.T, root string) map[string]string {
	t.Helper()
	var compose struct {
		Services map[string]struct{ Command []string }
	}
	if err := yaml.Unmarshal(readFile(t, root, "compose.yaml"), &compose); err != nil {
		t.Fatalf("compose.yaml: %v", err)
	}
	return serverSettings(t, "compose.yaml", compose.Services["postgres"].Command)
}

// TestPostgresLogsNoParameterValues keeps parameter values out of the server log
// wherever statements are logged, locally and in production.
func TestPostgresLogsNoParameterValues(t *testing.T) {
	root := repoRoot(t)
	all := map[string]map[string]string{
		"postgres.yaml": serverSettings(t, "postgres.yaml", productionPostgres(t, root).Args),
		"compose.yaml":  composePostgresSettings(t, root),
	}
	for where, settings := range all {
		for _, name := range []string{"log_parameter_max_length", "log_parameter_max_length_on_error"} {
			if got := settings[name]; got != "0" {
				t.Errorf("%s: %s = %q, want 0", where, name, got)
			}
		}
	}
}

// TestPostgresMemorySettingsFitThePod pins the server and pool sizing chosen for
// the pod's memory limit, so a change to either is deliberate.
func TestPostgresMemorySettingsFitThePod(t *testing.T) {
	root := repoRoot(t)
	container := productionPostgres(t, root)
	if got := container.Resources.Limits["memory"]; got != "512Mi" {
		t.Errorf("postgres memory limit = %q, want 512Mi (review the settings below with it)", got)
	}
	settings := serverSettings(t, "postgres.yaml", container.Args)
	for name, want := range map[string]string{
		"shared_buffers":       "64MB",
		"effective_cache_size": "384MB",
		"random_page_cost":     "1.1",
		"work_mem":             "2MB",
		"maintenance_work_mem": "32MB",
		"temp_file_limit":      "512MB",
		"max_connections":      "80",
	} {
		if got := settings[name]; got != want {
			t.Errorf("postgres.yaml: %s = %q, want %q", name, got, want)
		}
	}

	pool := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(readFile(t, root, "deploy/kustomize/base/pgbouncer.ini")))
	section := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = line
			continue
		}
		if name, value, ok := strings.Cut(line, "="); ok && section == "[pgbouncer]" {
			pool[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("pgbouncer.ini: %v", err)
	}
	for name, want := range map[string]string{
		"pool_mode":               "transaction",
		"default_pool_size":       "20",
		"max_client_conn":         "200",
		"max_prepared_statements": "200",
	} {
		if got := pool[name]; got != want {
			t.Errorf("pgbouncer.ini: %s = %q, want %q", name, got, want)
		}
	}
}
