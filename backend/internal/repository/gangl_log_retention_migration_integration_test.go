//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestMigration273LogRetention(t *testing.T) {
	raw, err := migrations.FS.ReadFile("273_gangl_log_retention.sql")
	require.NoError(t, err)
	for _, tc := range []struct {
		name, audit, wantAudit, runtime, wantRuntime string
	}{
		{"old defaults", "180", "60", `{"request_retention_days":90,"retention_days":7,"level":"warn"}`, `{"request_retention_days":60,"retention_days":7,"level":"warn"}`},
		{"custom", "90", "90", `{"request_retention_days":14}`, `{"request_retention_days":14}`},
		{"unlimited", "0", "0", `{"request_retention_days":0}`, `{"request_retention_days":0}`},
		{"legacy inherits deployment", "180", "60", `{"retention_days":90}`, `{"retention_days":90}`},
		{"malformed", "180", "60", "{bad", "{bad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := testTx(t)
			_, err := tx.Exec(`INSERT INTO settings(key,value) VALUES ('audit_log_retention_days',$1), ('ops_runtime_log_config',$2)
 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, tc.audit, tc.runtime)
			require.NoError(t, err)
			for range 2 {
				_, err = tx.Exec(string(raw))
				require.NoError(t, err)
			}
			var audit, runtime string
			require.NoError(t, tx.QueryRow("SELECT value FROM settings WHERE key='audit_log_retention_days'").Scan(&audit))
			require.NoError(t, tx.QueryRow("SELECT value FROM settings WHERE key='ops_runtime_log_config'").Scan(&runtime))
			require.Equal(t, tc.wantAudit, audit)
			if tc.runtime == tc.wantRuntime {
				require.Equal(t, tc.wantRuntime, runtime)
			} else {
				require.JSONEq(t, tc.wantRuntime, runtime)
			}
		})
	}
}
