package repository

import (
	"context"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

var _ service.ChannelMonitorSpeedRepository = (*channelMonitorRepository)(nil)

func (r *channelMonitorRepository) ClaimSpeedTest(ctx context.Context, id int64, model, hash string) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
INSERT INTO channel_monitor_speed_samples (monitor_id, model, config_hash, last_attempt_at)
SELECT id, $2, $3, NOW() FROM channel_monitors
WHERE id=$1 AND enabled AND speed_test_enabled AND check_mode <> 'quota'
ON CONFLICT (monitor_id, model) DO UPDATE SET
 config_hash=EXCLUDED.config_hash, last_attempt_at=NOW(),
 samples=CASE WHEN channel_monitor_speed_samples.config_hash=EXCLUDED.config_hash
 THEN channel_monitor_speed_samples.samples ELSE '[]'::jsonb END
WHERE channel_monitor_speed_samples.last_attempt_at <= NOW() - (
 (SELECT speed_test_interval_seconds FROM channel_monitors WHERE id=$1) * INTERVAL '1 second')`,
		id, model, hash)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (r *channelMonitorRepository) SaveSpeedSample(ctx context.Context, id int64, model, hash string, sample service.MonitorSpeedSample) error {
	data, err := json.Marshal([]service.MonitorSpeedSample{sample})
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `UPDATE channel_monitor_speed_samples SET samples=(
 SELECT jsonb_agg(value ORDER BY ord) FROM (
   SELECT value, ord FROM jsonb_array_elements(samples || $4::jsonb) WITH ORDINALITY AS e(value, ord)
   ORDER BY ord DESC LIMIT 3
 ) recent
) WHERE monitor_id=$1 AND model=$2 AND config_hash=$3`, id, model, hash, string(data))
	return err
}

func (r *channelMonitorRepository) ListSpeedSamples(ctx context.Context, ids []int64) ([]service.MonitorSpeedRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT monitor_id, model, config_hash, samples
FROM channel_monitor_speed_samples WHERE monitor_id=ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var records []service.MonitorSpeedRecord
	for rows.Next() {
		var record service.MonitorSpeedRecord
		var data []byte
		if err := rows.Scan(&record.MonitorID, &record.Model, &record.ConfigHash, &data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(data, &record.Samples); err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, rows.Err()
}
