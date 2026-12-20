# Staging & Load Tests

An isolated staging stack is included for performance testing.

## Setup

```bash
make staging-up      # Start staging stack (builds API image)
make staging-down    # Tear down and remove volumes
```

## Test Scenarios

| Test    | Command                  | Purpose                                     |
| ------- | ------------------------ | ------------------------------------------- |
| Smoke   | `make staging-k6-smoke`  | Validate happy path (1 VU)                  |
| Journey | `make staging-k6-load`   | Simulate real traffic (20 VUs, 5 min)       |
| Stress  | `make staging-k6-stress` | Find throughput ceiling (ramp to 200 req/s) |
| Ingest  | `make staging-k6-ingest` | p95 of single `POST /logs` (200 req/s)      |
| Spike   | `make staging-k6-spike`  | Sudden burst (1,000 req/s)                  |

## Results

Benchmarked on Ubuntu Server, Core i3-8130U, 8 GB RAM via Docker staging stack.

| Test                | Peak events/s | p(95) | Errors |
| ------------------- | ------------- | ----- | ------ |
| Journey (20 VUs)    | ~1,500        | 10ms  | 0%     |
| Stress (200 req/s)  | ~2,000        | 7.8ms | 0%     |
| Spike (1,000 req/s) | ~10,000       | 15ms  | 0%     |

The ingestion ceiling has not been reached on this hardware. See [docs/load-tests/](../docs/load-tests/) for full reports.
