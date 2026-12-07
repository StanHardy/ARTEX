package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// isolate clears every database source so a test sees only what it sets.
func isolate(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"ARTEX_PG_DSN", "ARTEX_PG_HOST", "ARTEX_PG_PORT", "ARTEX_PG_USER",
		"ARTEX_PG_PASSWORD", "ARTEX_PG_DBNAME", "ARTEX_PG_SSLMODE",
		"PGDATABASE", "PGUSER",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("ARTEX_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func parse(t *testing.T, dsn string) *pgx.ConnConfig {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse %q: %v", dsn, err)
	}
	return cfg
}

func TestResolve(t *testing.T) {
	cases := []struct {
		name     string
		env      map[string]string
		config   string
		database string
		user     string
		password string
		host     string
		port     uint16
		tls      bool
	}{
		{
			name:     "env dsn",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h/envdb?sslmode=disable"},
			database: "envdb", user: "u", host: "h", port: 5432,
		},
		{
			name:     "env query dbname",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?dbname=artextest&sslmode=disable"},
			database: "artextest", user: "u", host: "h", port: 5432,
		},
		{
			name:     "env query database",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?database=artextest&sslmode=disable"},
			database: "artextest", user: "u", host: "h", port: 5432,
		},
		{
			name:     "env empty query alias uses the user",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?dbname=&sslmode=disable"},
			database: "u", user: "u", host: "h", port: 5432,
		},
		{
			name:     "env duplicate alias takes the first",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?dbname=a&dbname=b&sslmode=disable"},
			database: "a", user: "u", host: "h", port: 5432,
		},
		{
			name:     "env uppercase alias is not one",
			env:      map[string]string{"ARTEX_PG_DSN": "postgres://u@h:5432/plain?DBNAME=artextest&sslmode=disable"},
			database: "plain", user: "u", host: "h", port: 5432,
		},
		{
			name: "components",
			env: map[string]string{
				"ARTEX_PG_HOST": "db.example", "ARTEX_PG_PORT": "6543",
				"ARTEX_PG_USER": "us er", "ARTEX_PG_PASSWORD": "p@ss:w/rd",
				"ARTEX_PG_DBNAME": "artextest", "ARTEX_PG_SSLMODE": "require",
			},
			database: "artextest", user: "us er", password: "p@ss:w/rd",
			host: "db.example", port: 6543, tls: true,
		},
		{
			name:     "components without a database name use the user",
			env:      map[string]string{"ARTEX_PG_HOST": "db.example", "ARTEX_PG_USER": "artex"},
			database: "artex", user: "artex", host: "db.example", port: 5432,
		},
		{
			name:     "config fields",
			config:   `{"database":{"host":"cfg.example","port":6544,"user":"u","password":"p@ss","dbname":"artextest","sslmode":"require"}}`,
			database: "artextest", user: "u", password: "p@ss",
			host: "cfg.example", port: 6544, tls: true,
		},
		{
			name:     "config dsn",
			config:   `{"database":{"dsn":"postgres://u:p@cfg.example:5432/artextest?sslmode=verify-full"}}`,
			database: "artextest", user: "u", password: "p",
			host: "cfg.example", port: 5432, tls: true,
		},
		{
			name:     "config dsn without a database name",
			config:   `{"database":{"dsn":"postgres://u@cfg.example:5432?sslmode=disable"}}`,
			database: "u", user: "u", host: "cfg.example", port: 5432,
		},
		{
			name:     "config query alias",
			config:   `{"database":{"dsn":"postgres://u@cfg.example:5432/plain?database=artextest&sslmode=disable"}}`,
			database: "artextest", user: "u", host: "cfg.example", port: 5432,
		},
		{
			name:     "keyword dsn passes through",
			config:   `{"database":{"dsn":"host=cfg.example user=u dbname=artextest sslmode=disable"}}`,
			database: "artextest", user: "u", host: "cfg.example", port: 5432,
		},
		{
			name:     "keyword dsn with a url value passes through",
			config:   `{"database":{"dsn":"host=cfg.example user=u password='https://x/y?z' dbname=artextest sslmode=disable"}}`,
			database: "artextest", user: "u", password: "https://x/y?z", host: "cfg.example", port: 5432,
		},
		{
			name:     "postgresql scheme",
			env:      map[string]string{"ARTEX_PG_DSN": "postgresql://u@h/envdb?sslmode=disable"},
			database: "envdb", user: "u", host: "h", port: 5432,
		},
		{
			name: "whitespace dsn uses the components",
			env: map[string]string{
				"ARTEX_PG_DSN": "   ", "ARTEX_PG_HOST": "db.example",
				"ARTEX_PG_USER": "artex", "ARTEX_PG_DBNAME": "artextest",
			},
			database: "artextest", user: "artex", host: "db.example", port: 5432,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			if tc.config != "" {
				t.Setenv("ARTEX_CONFIG", writeConfig(t, tc.config))
			}
			dsn, err := resolve()
			if err != nil {
				t.Fatal(err)
			}
			if dsn == "" {
				t.Fatal("resolve returned no DSN")
			}
			cfg := parse(t, dsn)
			if cfg.Database != tc.database || cfg.User != tc.user || cfg.Password != tc.password ||
				cfg.Host != tc.host || cfg.Port != tc.port || (cfg.TLSConfig != nil) != tc.tls {
				t.Fatalf("resolved %q -> database=%q user=%q password=%q host=%q port=%d tls=%v",
					dsn, cfg.Database, cfg.User, cfg.Password, cfg.Host, cfg.Port, cfg.TLSConfig != nil)
			}
			if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
				u, err := url.Parse(dsn)
				if err != nil {
					t.Fatal(err)
				}
				for _, alias := range []string{"dbname", "database"} {
					if _, ok := u.Query()[alias]; ok {
						t.Fatalf("%s alias left in %q", alias, dsn)
					}
				}
			}
		})
	}
}

func TestResolveNoDatabase(t *testing.T) {
	isolate(t)
	dsn, err := resolve()
	if err != nil || dsn != "" {
		t.Fatalf("resolve() = %q, %v; want empty and no error", dsn, err)
	}
}

func TestResolveErrors(t *testing.T) {
	t.Run("broken config", func(t *testing.T) {
		isolate(t)
		t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":`))
		if dsn, err := resolve(); err == nil {
			t.Fatalf("resolve() = %q, nil; want an error", dsn)
		}
	})
	t.Run("bad port", func(t *testing.T) {
		isolate(t)
		t.Setenv("ARTEX_PG_HOST", "db.example")
		t.Setenv("ARTEX_PG_PORT", "nope")
		if dsn, err := resolve(); err == nil {
			t.Fatalf("resolve() = %q, nil; want an error", dsn)
		}
	})
}
