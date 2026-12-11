package sqlstore_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yaad-index/yaadegar/internal/storage"
	"github.com/yaad-index/yaadegar/internal/storage/sqlstore"
)

// A list with items is refused and left whole; an archived item counts as an
// item (#487). Written once and run on both dialects, because the guard lives in
// the DELETE statement itself.
func checkListDeleteRefusesNonEmpty(t *testing.T, st storage.Store, raw *sql.DB, subdomain string) {
	t.Helper()
	ctx := context.Background()
	ts := st.ForTenant(mkTenant(t, st, subdomain))
	owner, err := ts.Users().Create(ctx, storage.User{Name: "Owner"})
	require.NoError(t, err)
	list, err := ts.Lists().Create(ctx, storage.List{Title: "Kept"}, owner.ID)
	require.NoError(t, err)
	it, err := ts.Items().Create(ctx, storage.Item{ListID: list.ID, Name: "Archived", QuantityWanted: 1})
	require.NoError(t, err)
	archivedNow, err := ts.Items().Archive(ctx, it.ID, time.Now())
	require.NoError(t, err)
	require.True(t, archivedNow)

	assert.ErrorIs(t, ts.Lists().Delete(ctx, list.ID), storage.ErrListNotEmpty)
	_, err = ts.Lists().Get(ctx, list.ID)
	require.NoError(t, err, "the refused list is still there")
	owners, err := ts.Lists().Owners(ctx, list.ID)
	require.NoError(t, err)
	assert.Len(t, owners, 1, "and so is its owner")
	_, err = ts.Items().Get(ctx, it.ID)
	require.NoError(t, err, "and its item")

	require.NoError(t, ts.Items().Delete(ctx, it.ID))
	require.NoError(t, ts.Lists().Delete(ctx, list.ID))
	_, err = ts.Lists().Get(ctx, list.ID)
	assert.ErrorIs(t, err, storage.ErrNotFound)
	// Owners() reads through lists, so it cannot see an ownership row the delete
	// left behind; count the rows themselves.
	var ownerRows int
	require.NoError(t, raw.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM list_owners WHERE list_id = '`+list.ID+`'`).Scan(&ownerRows))
	assert.Zero(t, ownerRows, "the ownership rows go with the list")

	assert.ErrorIs(t, ts.Lists().Delete(ctx, list.ID), storage.ErrNotFound, "a second delete finds nothing")
}

func TestListDeleteRefusesNonEmpty(t *testing.T) {
	st, raw := newRawSQLiteStore(t)
	checkListDeleteRefusesNonEmpty(t, st, raw, "refuse")
}

// checkOrphanCleanup stands up what a list delete used to leave behind, then runs
// the 0025 cleanup migration again over it. The orphans are made the way the old
// delete made them: by removing the list row and nothing else. A healthy list
// with the same kinds of rows sits beside them, so a cleanup that deleted too
// much fails as surely as one that deleted too little.
func checkOrphanCleanup(t *testing.T, st storage.Store, raw *sql.DB, subdomain string) {
	t.Helper()
	ctx := context.Background()
	ts := st.ForTenant(mkTenant(t, st, subdomain))
	owner, err := ts.Users().Create(ctx, storage.User{Name: "Owner"})
	require.NoError(t, err)

	type rows struct {
		item, reservation string
		contributions     []string
		match             string
	}
	n := 0
	token := func() string { n++; return "hash-" + strconv.Itoa(n) }
	populate := func(title string) (storage.List, rows) {
		l, err := ts.Lists().Create(ctx, storage.List{Title: title}, owner.ID)
		require.NoError(t, err)
		reserved, err := ts.Items().Create(ctx, storage.Item{ListID: l.ID, Name: "Reserved", QuantityWanted: 1})
		require.NoError(t, err)
		res, err := ts.Reservations().Create(ctx, storage.Reservation{ItemID: reserved.ID, Quantity: 1, State: storage.StateActive, TokenHash: token()})
		require.NoError(t, err)
		cobuy, err := ts.Items().Create(ctx, storage.Item{ListID: l.ID, Name: "Co-bought", QuantityWanted: 1})
		require.NoError(t, err)
		var cids []string
		for range 2 {
			c, err := ts.Contributions().Create(ctx, storage.Contribution{
				ItemID: cobuy.ID, Pledged: storage.Money{AmountMinor: 500, Currency: "EUR"},
				ContactEmail: "giver@example.com", Status: storage.ContributionMatched, TokenHash: token(),
			})
			require.NoError(t, err)
			cids = append(cids, c.ID)
		}
		m, err := ts.Matches().Create(ctx, storage.Match{ItemID: cobuy.ID, State: storage.MatchProposed, ContributionIDs: cids})
		require.NoError(t, err)
		return l, rows{item: reserved.ID, reservation: res.ID, contributions: cids, match: m.ID}
	}
	_, kept := populate("Healthy")
	gone, orphan := populate("Deleted the old way")
	orphanCobuy := mustMatch(t, ts, orphan.match).ItemID

	matchLinks := func(matchID string) int {
		var n int
		require.NoError(t, raw.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM match_contributions WHERE match_id = '`+matchID+`'`).Scan(&n))
		return n
	}
	require.Equal(t, 2, matchLinks(orphan.match), "the match must link its pledges, or the cleanup of the links proves nothing")

	_, err = raw.ExecContext(ctx, `DELETE FROM lists WHERE id = '`+gone.ID+`'`)
	require.NoError(t, err)
	_, err = ts.Items().Get(ctx, orphan.item)
	require.NoError(t, err, "the orphaned item must be there before the cleanup runs")

	_, err = raw.ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = '0025'`)
	require.NoError(t, err)
	require.NoError(t, st.Migrate(ctx))

	for _, id := range []string{orphan.item, orphanCobuy} {
		_, err = ts.Items().Get(ctx, id)
		assert.ErrorIs(t, err, storage.ErrNotFound, "orphaned item removed")
	}
	_, err = ts.Reservations().Get(ctx, orphan.reservation)
	assert.ErrorIs(t, err, storage.ErrNotFound, "its reservation removed")
	for _, id := range orphan.contributions {
		_, err = ts.Contributions().Get(ctx, id)
		assert.ErrorIs(t, err, storage.ErrNotFound, "its pledges removed")
	}
	_, err = ts.Matches().Get(ctx, orphan.match)
	assert.ErrorIs(t, err, storage.ErrNotFound, "its match removed")
	assert.Zero(t, matchLinks(orphan.match), "and the match's links")

	_, err = ts.Items().Get(ctx, kept.item)
	assert.NoError(t, err, "a healthy list's item stays")
	_, err = ts.Reservations().Get(ctx, kept.reservation)
	assert.NoError(t, err)
	for _, id := range kept.contributions {
		_, err = ts.Contributions().Get(ctx, id)
		assert.NoError(t, err)
	}
	_, err = ts.Matches().Get(ctx, kept.match)
	assert.NoError(t, err)
	assert.Equal(t, 2, matchLinks(kept.match))
}

func mustMatch(t *testing.T, ts storage.TenantStore, id string) storage.Match {
	t.Helper()
	m, err := ts.Matches().Get(context.Background(), id)
	require.NoError(t, err)
	return m
}

// newRawSQLiteStore is newTestStore plus a second handle on the same file, for
// the reads and writes the repos deliberately cannot make.
func newRawSQLiteStore(t *testing.T) (storage.Store, *sql.DB) {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "raw.db")
	st, err := sqlstore.Open(context.Background(), storage.Config{Driver: storage.DriverSQLite, DSN: dsn})
	require.NoError(t, err)
	require.NoError(t, st.Migrate(context.Background()))
	t.Cleanup(func() { _ = st.Close() })
	raw, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	return st, raw
}

func TestOrphanedItemsCleanup(t *testing.T) {
	st, raw := newRawSQLiteStore(t)
	checkOrphanCleanup(t, st, raw, "orphans")
}
