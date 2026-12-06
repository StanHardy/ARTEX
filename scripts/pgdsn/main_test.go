package main

import (
	"net/url"
	"os"
	"path/filepath"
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

func database(t *testing.T, dsn string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse %q: %v", dsn, err)
	}
	return u.Path
}

func effectiveDatabase(t *testing.T, dsn string) string {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("pgx parse %q: %v", dsn, err)
	}
	return cfg.Database
}

func TestResolveNoDatabase(t *testing.T) {
	isolate(t)
	dsn, err := resolve()
	if err != nil || dsn != "" {
		t.Fatalf("resolve() = %q, %v; want empty and no error", dsn, err)
	}
}

func TestResolveEnvDSNWins(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"dbname":"file"}}`))
	t.Setenv("ARTEX_PG_DSN", "postgres://u@h/envdb")
	dsn, err := resolve()
	if err != nil || dsn != "postgres://u@h/envdb" {
		t.Fatalf("resolve() = %q, %v", dsn, err)
	}
}

func TestResolveComponents(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_PG_HOST", "db.example")
	t.Setenv("ARTEX_PG_PORT", "6543")
	t.Setenv("ARTEX_PG_USER", "us er")
	t.Setenv("ARTEX_PG_PASSWORD", "p@ss:w/rd")
	t.Setenv("ARTEX_PG_DBNAME", "artextest")
	t.Setenv("ARTEX_PG_SSLMODE", "require")
	dsn, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse %q: %v", dsn, err)
	}
	pw, _ := u.User.Password()
	if u.Path != "/artextest" || u.User.Username() != "us er" || pw != "p@ss:w/rd" ||
		u.Host != "db.example:6543" || u.Query().Get("sslmode") != "require" {
		t.Fatalf("components DSN %q parsed as path=%q user=%q password=%q host=%q query=%q",
			dsn, u.Path, u.User.Username(), pw, u.Host, u.RawQuery)
	}
}

func TestResolveComponentsImplicitDatabase(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_PG_HOST", "db.example")
	t.Setenv("ARTEX_PG_USER", "artex")
	dsn, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	// No DBNAME: PostgreSQL uses the user name, so the URL must name it.
	if got := database(t, dsn); got != "/artex" {
		t.Fatalf("implicit database path = %q in %q, want /artex", got, dsn)
	}
}

func TestResolveConfigFields(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"host":"cfg.example","port":6544,"user":"u","password":"p@ss","dbname":"artextest","sslmode":"require"}}`))
	dsn, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse %q: %v", dsn, err)
	}
	pw, _ := u.User.Password()
	if u.Path != "/artextest" || u.Host != "cfg.example:6544" || pw != "p@ss" ||
		u.Query().Get("sslmode") != "require" {
		t.Fatalf("config fields DSN %q parsed as path=%q host=%q password=%q query=%q",
			dsn, u.Path, u.Host, pw, u.RawQuery)
	}
}

func TestResolveConfigDSN(t *testing.T) {
	isolate(t)
	const dsn = "postgres://u:p@cfg.example:5432/artextest?sslmode=verify-full"
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"dsn":"`+dsn+`"}}`))
	got, err := resolve()
	if err != nil || got != dsn {
		t.Fatalf("resolve() = %q, %v; want %q", got, err, dsn)
	}
}

func TestResolveConfigDSNWithoutDatabase(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"dsn":"postgres://u@cfg.example:5432?sslmode=disable"}}`))
	got, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if want := "postgres://u@cfg.example:5432/u?sslmode=disable"; got != want {
		t.Fatalf("resolve() = %q, want %q", got, want)
	}
}

func TestResolveQueryDatabaseAliases(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{"dbname", "postgres://u@h:5432/plain?dbname=artextest&sslmode=disable", "artextest"},
		{"database", "postgres://u@h:5432/plain?database=artextest&sslmode=disable", "artextest"},
		{"empty dbname", "postgres://u@h:5432/plain?dbname=&sslmode=disable", "u"},
		{"duplicate dbname", "postgres://u@h:5432/plain?dbname=a&dbname=b&sslmode=disable", "a"},
		{"uppercase is not an alias", "postgres://u@h:5432/plain?DBNAME=artextest&sslmode=disable", "plain"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			t.Setenv("ARTEX_PG_DSN", tc.dsn)
			got, err := resolve()
			if err != nil {
				t.Fatal(err)
			}
			if db := effectiveDatabase(t, got); db != tc.want {
				t.Fatalf("resolved %q -> database %q, want %q", got, db, tc.want)
			}
			u, err := url.Parse(got)
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query()
			if _, ok := q["dbname"]; ok {
				t.Fatalf("dbname alias left in %q", got)
			}
			if _, ok := q["database"]; ok {
				t.Fatalf("database alias left in %q", got)
			}
		})
	}
}

func TestResolveConfigDSNQueryAlias(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"dsn":"postgres://u@cfg.example:5432/plain?database=artextest&sslmode=verify-full"}}`))
	got, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if db := effectiveDatabase(t, got); db != "artextest" {
		t.Fatalf("resolved %q -> database %q, want artestest", got, db)
	}
	if path := database(t, got); path != "/artextest" {
		t.Fatalf("path = %q in %q, want /artextest", path, got)
	}
}

func TestResolveKeywordPassThrough(t *testing.T) {
	isolate(t)
	const dsn = "host=cfg.example dbname=artextest"
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":{"dsn":"`+dsn+`"}}`))
	got, err := resolve()
	if err != nil || got != dsn {
		t.Fatalf("resolve() = %q, %v; want keyword DSN unchanged", got, err)
	}
}

func TestResolveWhitespaceDSNUsesComponents(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_PG_DSN", "   ")
	t.Setenv("ARTEX_PG_HOST", "db.example")
	t.Setenv("ARTEX_PG_USER", "artex")
	t.Setenv("ARTEX_PG_DBNAME", "artextest")
	dsn, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	if got := database(t, dsn); got != "/artextest" {
		t.Fatalf("database path = %q in %q, want /artextest", got, dsn)
	}
}

func TestResolveBrokenConfigIsAnError(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_CONFIG", writeConfig(t, `{"database":`))
	if dsn, err := resolve(); err == nil {
		t.Fatalf("resolve() = %q, nil; want an error for a broken config", dsn)
	}
}

func TestResolveBadPortIsAnError(t *testing.T) {
	isolate(t)
	t.Setenv("ARTEX_PG_HOST", "db.example")
	t.Setenv("ARTEX_PG_PORT", "nope")
	if dsn, err := resolve(); err == nil {
		t.Fatalf("resolve() = %q, nil; want an error for a bad port", dsn)
	}
}
