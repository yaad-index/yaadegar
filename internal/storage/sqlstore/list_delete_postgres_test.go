//go:build integration

package sqlstore_test

import (
	"database/sql"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func rawPostgres(t *testing.T) *sql.DB {
	t.Helper()
	raw, err := sql.Open("pgx", os.Getenv("YAADEGAR_TEST_POSTGRES_DSN"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	return raw
}

func TestPostgres_ListDeleteRefusesNonEmpty(t *testing.T) {
	st := newPostgresStore(t)
	checkListDeleteRefusesNonEmpty(t, st, rawPostgres(t), "refuse-"+uniqueSuffix(t))
}

func TestPostgres_OrphanedItemsCleanup(t *testing.T) {
	st := newPostgresStore(t)
	checkOrphanCleanup(t, st, rawPostgres(t), "orphans-"+uniqueSuffix(t))
}
