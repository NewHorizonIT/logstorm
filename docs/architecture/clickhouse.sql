CREATE TABLE logs
(
    id UUID,

    timestamp DateTime64(3),

    project_id UUID,

    environment LowCardinality(String),

    level LowCardinality(String),

    service LowCardinality(String),

    message String,

    trace_id String DEFAULT '',
    span_id String DEFAULT '',

    source LowCardinality(String),

    attributes Map(String, String)
)
ENGINE = MergeTree
PARTITION BY toDate(timestamp)
ORDER BY
(
    project_id,
    timestamp
)

TTL toDateTime(timestamp) + INTERVAL 30 DAY
SETTINGS ttl_only_drop_parts = 1, materialize_ttl_recalculate_only = 1;

SELECT
    timestamp,
    level,
    service,
    message
FROM logs
WHERE project_id = ?
  AND timestamp >= ?
  AND timestamp < ?
ORDER BY timestamp DESC
LIMIT 100;