# LogStorm Architecture Overview

## 1. Overview

LogStorm is a developer-first observability platform focused on
application log collection, processing, storage, search, and monitoring.

The MVP uses a modular monolith with an event-driven log ingestion
pipeline.

---

## 2. High-Level Architecture

```mermaid
flowchart TD
    A[Web / SDK] --> Logstorm[Logstorm API]

    Logstorm --> Postgres[(Postgres)]
    Logstorm --> Redpanda[(Redpanda)]
    Logstorm --> Query[Query Layer]

    Redpanda --> Processor[Log Processor]

    Query --> ClickHouse[(ClickHouse)]
    Processor --> ClickHouse

```

## 3. Components

| Component     | Responsibility                                          |
| ------------- | ------------------------------------------------------- |
| LogStorm API  | HTTP API, authentication, authorization, business logic |
| PostgreSQL    | Transactional/domain data                               |
| Redpanda      | Event streaming and buffering                           |
| Log Processor | Consume, process, and persist log events                |
| ClickHouse    | Analytical log storage and queries                      |
| Web UI        | Log management and visualization                        |
| Go SDK        | Send logs from applications                             |

## 4. Core Data Flows

### Log Ingestion

```mermaid
flowchart LR
    Application[Application] --> Ingestion[Ingestion API]
    Ingestion --> Redpanda[(Redpanda)]
    Redpanda --> Processor[Log Processor]
    Processor --> ClickHouse[(ClickHouse)]
```

### Log Query

```mermaid
flowchart LR
    WebUI[Web UI] --> API[API]
    API --> Query[Query Layer]
    Query --> ClickHouse[(ClickHouse)]
```

### User Management

```mermaid
flowchart LR
    WebUI[Web UI] --> API[API]
    API --> PostgreSQL[(PostgreSQL)]
```

## 5. Data Ownership

Each storage system has a clear responsibility.

| System     | Owns                                                               |
| ---------- | ------------------------------------------------------------------ |
| PostgreSQL | Users, workspaces, projects, API key metadata, transactional state |
| Redpanda   | Log events while they are being transported                        |
| ClickHouse | Analytical log data                                                |

Do not use PostgreSQL as the primary log store.
Do not use ClickHouse as the source of truth for transactional data.
Do not treat Redpanda as permanent storage.

## 6. Domain Boundaries

The backend is organized as a modular monolith.
Core domains:

```text
Authentication
Workspace
Project
API Key
Ingestion
Log Query
Dashboard
Live Tail
```

Domain boundaries should remain explicit even though they share the same
application.

## 7. Security Boundary

Workspace isolation is a core architectural constraint.

```mermaid
flowchart LR
    User[User] --> Authentication[Authentication]
    Authentication --> Authorization[Authorization]
    Authorization --> Workspace[Workspace]
    Workspace --> Resource[Resource]
```

Every workspace-owned resource must verify authorization.

Application log ingestion uses API keys and must remain separate from
user-management authentication.

## 8. Architectural Principles

### Monorepo

Keep project is the monorepo

### Event-Driven Ingestion

### Polyglot Persistence

Use each storage system for the workload it is designed for:

```text
PostgreSQL → Transactional data
Redpanda   → Event transport
ClickHouse → Log analytics
```

### Tenant Isolation

No request may access resources belonging to another workspace.

### Incremental Evolution

The MVP should remain simple while allowing future expansion into:

Metrics
Tracing
Alerting
OpenTelemetry
AI-assisted analysis

Do not implement future capabilities prematurely.

## 9. Architectural Changes

Changes affecting the following are architectural changes:

- System boundaries
- Data ownership
- Event flows
- Storage strategy
- Delivery guarantees
- Multi-tenancy
- Security boundaries
- Major infrastructure components

Architectural changes require:

1. Impact analysis
2. Design proposal
3. Human approval
4. Documentation update
5. ADR when appropriate
