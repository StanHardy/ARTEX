// Command pgdsn prints the PostgreSQL DSN the application resolves for
// scripts/race-tests.sh: ARTEX_PG_DSN first, then the ARTEX_PG_* components,
// then the config file. It prints nothing when no database is configured, so a
// caller can tell "nothing to isolate" from a broken configuration.
//
// When the DSN leaves the database name implicit (pgx defaults it to the user),
// the printed URL names it, so the script's _race suffix has something to
// rewrite.
package main

import (
	"fmt"
	"net/url"

	"github.com/Autumn-27/artex/config"
	"github.com/jackc/pgx/v5"
)

func main() {
	dsn, _, err := config.PostgresDSN()
	if err != nil || dsn == "" {
		return
	}
	if u, err := url.Parse(dsn); err == nil && (u.Path == "" || u.Path == "/") {
		if cfg, err := pgx.ParseConfig(dsn); err == nil {
			db := cfg.Database
			if db == "" {
				// PostgreSQL defaults an omitted database to the user name.
				db = cfg.User
			}
			if db != "" {
				u.Path = "/" + db
				dsn = u.String()
			}
		}
	}
	fmt.Println(dsn)
}
