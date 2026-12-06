// Command pgdsn prints the PostgreSQL DSN the application resolves for
// scripts/race-tests.sh: ARTEX_PG_DSN first, then the ARTEX_PG_* components,
// then the config file. It prints nothing when no database is configured at
// all, so a caller can tell that from a resolution failure (exit status 1).
//
// When the DSN leaves the database name implicit (pgx defaults it to the user),
// the printed URL names it, so the script's _race suffix has something to
// rewrite.
package main

import (
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/Autumn-27/artex/config"
	"github.com/jackc/pgx/v5"
)

func main() {
	dsn, err := resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgdsn: %v\n", err)
		os.Exit(1)
	}
	if dsn != "" {
		fmt.Println(dsn)
	}
}

// resolve returns the DSN the application would connect with, or "" when no
// database is configured at all.
func resolve() (string, error) {
	dsn, _, err := config.PostgresDSN()
	if err != nil {
		if !databaseConfigured() {
			return "", nil
		}
		return "", err
	}
	return explicitDatabase(dsn), nil
}

// databaseConfigured reports whether any source PostgresDSN consults is set, so
// its "no database config found" error can be told apart from a real failure.
func databaseConfigured() bool {
	if strings.TrimSpace(os.Getenv("ARTEX_PG_DSN")) != "" {
		return true
	}
	for _, key := range [...]string{
		"ARTEX_PG_HOST", "ARTEX_PG_PORT", "ARTEX_PG_USER",
		"ARTEX_PG_DBNAME", "ARTEX_PG_SSLMODE",
	} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	if os.Getenv("ARTEX_PG_PASSWORD") != "" {
		return true
	}
	c, err := config.Load()
	if err != nil {
		return true // the file exists but is broken; surface that error
	}
	d := c.Database
	return strings.TrimSpace(d.DSN) != "" || d.Host != "" || d.DBName != "" || d.User != ""
}

// explicitDatabase names the database when the DSN leaves it implicit (pgx and
// PostgreSQL default it to the user), so the runner's _race suffix has a name
// to rewrite. Non-URL DSNs are returned unchanged.
func explicitDatabase(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || (u.Path != "" && u.Path != "/") {
		return dsn
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return dsn
	}
	db := cfg.Database
	if db == "" {
		db = cfg.User
	}
	if db == "" {
		return dsn
	}
	u.Path = "/" + db
	return u.String()
}
