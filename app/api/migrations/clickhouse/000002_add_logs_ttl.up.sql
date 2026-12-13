ALTER TABLE logs
    MODIFY TTL toDateTime(timestamp) + INTERVAL 30 DAY,
    MODIFY SETTING ttl_only_drop_parts = 1, materialize_ttl_recalculate_only = 1;
