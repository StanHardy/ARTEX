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
	"github.com/jackc/pgx/v5"
)

// TestRaceRunnerDerivedDatabases drives scripts/race-tests.sh with a stub go
// that records the DSN exported to its test call. It then checks the database
// pgx actually connects to and the per-package suffix a TestMain adds, so a
// regression in the runner's rewriting is caught here and not by a live run.
func TestRaceRunnerDerivedDatabases(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go not in PATH")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not in PATH")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	stubDir := t.TempDir()
	capture := filepath.Join(stubDir, "dsn")
	stub := filepath.Join(stubDir, "go")
	body := fmt.Sprintf("#!/usr/bin/env bash\n"+
		"if [ \"$1\" = \"run\" ]; then\n"+
		"  exec %s \"$@\"\n"+
		"fi\n"+
		"printf '%%s' \"${ARTEX_PG_DSN:-}\" > \"$CAPTURE\"\n", shellQuote(goBin))
	if err := os.WriteFile(stub, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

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
			if err := os.Remove(capture); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			env := cleanEnv()
			env = append(env, "PATH="+stubDir+":"+os.Getenv("PATH"), "CAPTURE="+capture)
			if tc.config != "" {
				path := filepath.Join(t.TempDir(), "config.json")
				if err := os.WriteFile(path, []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
				env = append(env, "ARTEX_CONFIG="+path)
			}
			for key, value := range tc.env {
				env = append(env, key+"="+value)
			}
			cmd := exec.Command("bash", "scripts/race-tests.sh")
			cmd.Dir = root
			cmd.Env = env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("scripts/race-tests.sh: %v\n%s", err, out)
			}
			raw, err := os.ReadFile(capture)
			if err != nil {
				t.Fatalf("stub go did not record a DSN: %v", err)
			}
			dsn := strings.TrimSpace(string(raw))
			if dsn == "" {
				t.Fatal("race runner exported an empty DSN")
			}
			cfg, err := pgx.ParseConfig(dsn)
			if err != nil {
				t.Fatalf("pgx parse %q: %v", dsn, err)
			}
			if cfg.Database != "artextest_race" {
				t.Fatalf("database = %q in %q, want artextest_race", cfg.Database, dsn)
			}

			t.Setenv("ARTEX_PG_DSN", dsn)
			db.SuffixTestDatabase("agent")
			suffixed, err := pgx.ParseConfig(os.Getenv("ARTEX_PG_DSN"))
			if err != nil {
				t.Fatalf("pgx parse suffixed %q: %v", os.Getenv("ARTEX_PG_DSN"), err)
			}
			if suffixed.Database != "artextest_race_agent" {
				t.Fatalf("package-suffixed database = %q, want artextest_race_agent", suffixed.Database)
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
