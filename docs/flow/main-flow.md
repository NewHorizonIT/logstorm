```mermaid
sequenceDiagram
    participant SDK as Go SDK / Client
    participant API as HTTP Handler
    participant AKM as apikey.Middleware
    participant RL as SDKEventLimiter
    participant Entity as ingestion.Entity
    participant Producer as RedpandaProducer
    participant RP as Redpanda<br/>(topic: logs)
    participant Processor as LogProcessor
    participant CH as ClickHouse

    SDK->>API: POST /api/v1/logs<br/>X-API-Key: lsk_...<br/>{ level, message, ... }
    API->>AKM: ValidateAPIKey
    Note over AKM: sha256(raw_key)<br/>→ lookup key_hash WHERE revoked_at IS NULL
    AKM-->>API: projectID

    API->>RL: eventLimiter.Check(projectID, 1)
    alt rate limit exceeded
        RL-->>API: denied (RetryAfterSeconds)
        API-->>SDK: 429 Too Many Requests<br/>Retry-After: N
    else allowed
        RL-->>API: ok

        API->>Entity: input.ToLogEvent(projectID, "sdk")
        Note over Entity: validate level/message<br/>default env + timestamp
        Entity-->>API: *LogEvent

        API->>Producer: Publish(ctx, event)
        Note over Producer: franz-go async Produce<br/>enqueue vào internal buffer
        Producer-->>API: return nil ngay lập tức
        API-->>SDK: 202 Accepted { id }

        Producer->>RP: flush record<br/>key=project_id, value=JSON(event)
        Note over Producer,RP: broker error → error callback<br/>log(topic, project_id) — không retry<br/>client luôn nhận 202
    end

    Note over API,RL: POST /logs/batch: cùng flow<br/>eventLimiter.Check(projectID, n)<br/>PublishBatch gọi Publish cho từng event

    loop mỗi 5 giây hoặc 100 records
        Processor->>RP: PollRecords(ctx, 100)
        RP-->>Processor: []kgo.Record
        Processor->>Processor: json.Unmarshal → []*LogEvent
        Processor->>CH: PrepareBatch INSERT INTO logs
        loop mỗi event
            Processor->>CH: batch.Append(fields)
        end
        Processor->>CH: batch.Send()
        CH-->>Processor: ok
    end
```
