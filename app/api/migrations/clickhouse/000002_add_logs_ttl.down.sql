ALTER TABLE logs
    REMOVE TTL,
    RESET SETTING ttl_only_drop_parts, materialize_ttl_recalculate_only;
