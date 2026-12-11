# Load Test Reports

Performance benchmarks for the LogStorm ingestion pipeline.

## Environment

| | |
|---|---|
| Server | Ubuntu Server, Core i3-8130U, 8 GB RAM |
| Stack | Docker (staging) — isolated volumes and ports |
| k6 runner | Local machine → lab via Tailscale |
| API version | `feature/load-test` branch |

## Results Summary

| Test | Date | Script | Peak req/s | Peak events/s | p(95) | Errors |
|---|---|---|---|---|---|---|
| Journey | 2026-12-09 | `journey.js` | 151 | ~1,500 | 10.05ms | 0% |
| Stress | 2026-12-10 | `ingestion-stress.js` | 200 | ~2,000 | 7.83ms | 0% |
| Spike | 2026-12-10 | `spike.js` | ~1,000 | ~10,000 | 15.19ms | 0% |

**Ceiling not yet reached.** All three tests passed thresholds with zero errors. The system handled 10,000 events/s on a Core i3-8130U without measurable degradation.

## Reports

- [2026-12-09 Journey](2026-12-09-journey.md)
- [2026-12-10 Stress](2026-12-10-stress.md)
- [2026-12-10 Spike](2026-12-10-spike.md)

## How to Run

```bash
# Start staging stack on lab machine
make staging-up

# Run from local — replace IP with lab's Tailscale address
k6 run -e BASE_URL=http://<tailscale-ip>:8090/api/v1 k6/scripts/smoke.js
k6 run -e BASE_URL=http://<tailscale-ip>:8090/api/v1 k6/scripts/journey.js
k6 run -e BASE_URL=http://<tailscale-ip>:8090/api/v1 k6/scripts/ingestion-stress.js
k6 run -e BASE_URL=http://<tailscale-ip>:8090/api/v1 k6/scripts/spike.js

# Tear down
make staging-down
```
