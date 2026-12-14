package repository

import (
	"database/sql"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestImage8KPostgresMigration(t *testing.T) {
	dsn := os.Getenv("UPSTREAM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("UPSTREAM_TEST_DATABASE_URL is not configured")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	tx, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// A temporary table shadows public.usage_logs for this transaction only.
	_, err = tx.Exec(`CREATE TEMP TABLE usage_logs (
		image_count INTEGER, billing_mode TEXT, video_count INTEGER, image_size TEXT,
		CONSTRAINT usage_logs_image_billing_size_check CHECK (image_size IN ('1K','2K','4K','mixed'))
	)`)
	require.NoError(t, err)
	sqlBytes, err := migrations.FS.ReadFile("291_usage_logs_image_8k.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = tx.Exec(string(sqlBytes))
		require.NoError(t, err)
	}
	_, err = tx.Exec(`INSERT INTO usage_logs VALUES
		(4,'image',0,'8K'), (2,'image',0,'4K'), (2,'image',0,'mixed'),
		(1,'token',1,NULL), (1,'video',0,NULL), (0,'token',0,NULL)`)
	require.NoError(t, err)
	_, err = tx.Exec(`INSERT INTO usage_logs VALUES (1,'image',0,'16K')`)
	var pgErr *pq.Error
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "usage_logs_image_billing_size_check", pgErr.Constraint)
}
