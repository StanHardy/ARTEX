// Command pgdsn prints the PostgreSQL DSN the application resolves for
// scripts/race-tests.sh: ARTEX_PG_DSN first, then the ARTEX_PG_* components,
// then the config file. It prints nothing when no database is configured, and
// exits nonzero when a configured database cannot be resolved.
//
// The printed URL names the database pgx actually connects to, so the runner's
// _race suffix is authoritative: pgx lets ?dbname= and ?database= override the
// path and defaults an omitted database to the user.
package main

import (
	"errors"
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

// resolve returns the application's DSN, or "" when no database is configured.
func resolve() (string, error) {
	dsn, _, err := config.PostgresDSN()
	switch {
	case errors.Is(err, config.ErrNoDatabaseConfig):
		return "", nil
	case err != nil:
		return "", err
	}
	return explicitDatabase(dsn), nil
}

// explicitDatabase folds pgx's effective database into the URL path and drops
// the query aliases that would otherwise override it. Non-URL DSNs are
// returned unchanged; the runner refuses those rather than share a database.
func explicitDatabase(dsn string) string {
	if !strings.HasPrefix(dsn, "postgres://") && !strings.HasPrefix(dsn, "postgresql://") {
		return dsn
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return dsn
	}
	db := cfg.Database
	if db == "" {
		db = cfg.User // PostgreSQL defaults an omitted database to the user
	}
	if db == "" {
		return dsn
	}
	q := u.Query()
	q.Del("dbname")
	q.Del("database")
	u.RawQuery = q.Encode()
	u.Path = "/" + db
	u.RawPath = ""
	return u.String()
}
