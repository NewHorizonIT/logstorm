```mermaid
sequenceDiagram
    participant Browser as Browser / Client
    participant API as SSE Handler
    participant JWTMw as JWT Middleware
    participant Hub as livetail.Hub
    participant LTC as LiveTailConsumer
    participant RP as Redpanda<br/>(topic: logs)
    participant PG as PostgreSQL

    Note over LTC,RP: LiveTailConsumer chạy ngầm (goroutine)<br/>ConsumerGroup riêng, ConsumeResetOffset = AtEnd

    %% ─── Subscribe ──────────────────────────────────────────
    Browser->>API: GET /api/v1/live/projects/:id/stream<br/>Authorization: Bearer JWT<br/>?level=error&service=api-gateway
    API->>JWTMw: Authenticate JWT → userID
    JWTMw-->>API: userID

    API->>PG: projectRepo.GetByID(projectID, ownerID)
    alt project not found / not owner
        PG-->>API: ErrProjectNotFound
        API-->>Browser: 403 FORBIDDEN
    else ok
        PG-->>API: *Project

        API->>Hub: Subscribe(projectID, {level, service})
        Note over Hub: tạo subscriber struct<br/>channel buffer = 64<br/>đăng ký vào map[projectID]
        Hub-->>API: ch <-chan *LogRecord, unsub()

        API-->>Browser: 200 OK<br/>Content-Type: text/event-stream<br/>Cache-Control: no-cache

        loop streaming
            LTC->>RP: PollFetches(ctx)
            RP-->>LTC: []kgo.Record
            LTC->>LTC: json.Unmarshal → []*LogEvent
            Note over LTC: drop stale events<br/>(age > 60s)
            LTC->>Hub: Broadcast(batch)
            loop mỗi event
                Note over Hub: match projectID<br/>filter level + service<br/>non-blocking send vào ch<br/>(buffer đầy → bỏ qua)
            end

            Hub-->>API: *LogRecord qua ch
            API->>API: json.Marshal(record)
            API-->>Browser: event: log\ndata: {...}\n\n

            Note over API,Browser: heartbeat mỗi 30 giây<br/>: heartbeat\n\n
        end

        Note over Browser,API: Browser ngắt kết nối
        API->>Hub: unsub()
        Note over Hub: xóa subscriber khỏi map<br/>nếu map rỗng → xóa projectID key
    end
```
