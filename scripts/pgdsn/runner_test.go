//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// raceRunner installs a stub go that delegates `go run` to the real toolchain
// and records the DSN the runner exports to `go test`. It returns the repo
// root, the stub directory and the capture path.
func raceRunner(t *testing.T) (root, stubDir, capture string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not in PATH")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not in PATH")
	}
	root, err = filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	stubDir = t.TempDir()
	capture = filepath.Join(stubDir, "dsn")
	body := fmt.Sprintf("#!/usr/bin/env bash\n"+
		"if [ \"$1\" = \"run\" ]; then\n"+
		"  exec %s \"$@\"\n"+
		"fi\n"+
		"printf '%%s' \"${ARTEX_PG_DSN:-}\" > \"$CAPTURE\"\n", shellQuote(goBin))
	if err := os.WriteFile(filepath.Join(stubDir, "go"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, stubDir, capture
}

// runRace runs the race script with only the given database variables and an
// optional config file, and returns the DSN its stub go recorded.
func runRace(t *testing.T, root, stubDir, capture string, vars map[string]string, config string) (string, []byte, error) {
	t.Helper()
	_ = os.Remove(capture)
	env := cleanEnv()
	env = append(env, "PATH="+stubDir+":"+os.Getenv("PATH"), "CAPTURE="+capture)
	if config != "" {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
		env = append(env, "ARTEX_CONFIG="+path)
	}
	for key, value := range vars {
		env = append(env, key+"="+value)
	}
	cmd := exec.Command("bash", "scripts/race-tests.sh")
	cmd.Dir = root
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", out, err
	}
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("stub go did not record a DSN: %v", err)
	}
	return strings.TrimSpace(string(raw)), out, nil
}

func TestRaceRunnerDerivedDatabases(t *testing.T) {
	root, stubDir, capture := raceRunner(t)
	cases := []struct {
		name   string
		env    map[string]string
		config string
	}{
		{
			name: "env dsn",
			env:  map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/artextest?sslmode=disable"},
		},
		{
			name: "env query alias",
			env:  map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?dbname=artextest&sslmode=disable"},
		},
		{
			name: "postgresql scheme",
			env:  map[string]string{"ARTEX_PG_DSN": "postgresql://u@h:5432/artextest?sslmode=disable"},
		},
		{
			name: "components",
			env: map[string]string{
				"ARTEX_PG_HOST": "db.example", "ARTEX_PG_USER": "artex",
				"ARTEX_PG_DBNAME": "artextest",
			},
		},
		{
			name:   "config fields",
			config: `{"database":{"host":"cfg.example","user":"u","dbname":"artextest"}}`,
		},
		{
			name:   "config query alias",
			config: `{"database":{"dsn":"postgres://u@cfg.example:5432/plain?database=artextest"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn, out, err := runRace(t, root, stubDir, capture, tc.env, tc.config)
			if err != nil {
				t.Fatalf("scripts/race-tests.sh: %v\n%s", err, out)
			}
			if dbName := parse(t, dsn).Database; dbName != "artextest_race" {
				t.Fatalf("database = %q in %q, want artextest_race", dbName, dsn)
			}
			t.Setenv("ARTEX_PG_DSN", dsn)
			db.SuffixTestDatabase("agent")
			if dbName := parse(t, os.Getenv("ARTEX_PG_DSN")).Database; dbName != "artextest_race_agent" {
				t.Fatalf("package-suffixed database = %q, want artextest_race_agent", dbName)
			}
		})
	}
}

func TestRaceRunnerRefusesUnisolated(t *testing.T) {
	root, stubDir, capture := raceRunner(t)
	cases := []struct {
		name   string
		env    map[string]string
		config string
	}{
		{
			name: "keyword dsn",
			env:  map[string]string{"ARTEX_PG_DSN": "host=h dbname=artextest"},
		},
		{
			name: "keyword dsn with a url value",
			env:  map[string]string{"ARTEX_PG_DSN": "host=h password='https://x/y?z' dbname=artextest"},
		},
		{
			name:   "keyword config",
			config: `{"database":{"dsn":"host=h dbname=artextest"}}`,
		},
		{
			name:   "broken config",
			config: `{"database":`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, out, err := runRace(t, root, stubDir, capture, tc.env, tc.config)
			if err == nil {
				t.Fatalf("scripts/race-tests.sh ran an unisolated DSN:\n%s", out)
			}
			if !strings.Contains(string(out), "refusing to run the race tests unisolated") {
				t.Fatalf("missing refusal in output:\n%s", out)
			}
			if _, statErr := os.Stat(capture); !os.IsNotExist(statErr) {
				t.Fatalf("go test ran after the refusal")
			}
		})
	}
}

// cleanEnv drops the database variables so each case sees only what it sets.
func cleanEnv() []string {
	drop := map[string]bool{
		"ARTEX_PG_DSN": true, "ARTEX_PG_HOST": true, "ARTEX_PG_PORT": true,
		"ARTEX_PG_USER": true, "ARTEX_PG_PASSWORD": true, "ARTEX_PG_DBNAME": true,
		"ARTEX_PG_SSLMODE": true, "ARTEX_CONFIG": true, "CAPTURE": true,
	}
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if !drop[key] {
			env = append(env, kv)
		}
	}
	return env
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
