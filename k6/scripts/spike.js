/**
 * Spike test — sudden burst to 1 000 batch req/s (≈ 10 000 events/s).
 *
 * Stress test showed the system handles 200 req/s with p95=7ms and 0 errors.
 * This script jumps 10× higher to find the throughput ceiling and verify
 * the system recovers gracefully after the spike drops.
 *
 * Stages:
 *   30s  — baseline at 100 req/s (warm-up)
 *   10s  — sudden spike to 1 000 req/s
 *   2m   — hold the spike
 *   10s  — drop back to 100 req/s
 *   1m   — recovery: verify latency/errors return to baseline
 *   30s  — ramp down
 */
import { check } from "k6";
import { register, login, createProject, createAPIKey, batchIngest } from "../helpers.js";

export const options = {
  scenarios: {
    spike: {
      executor: "ramping-arrival-rate",
      startRate: 50,
      timeUnit: "1s",
      preAllocatedVUs: 100,
      maxVUs: 500,
      stages: [
        { duration: "30s", target: 100 },
        { duration: "10s", target: 1000 },
        { duration: "2m", target: 1000 },
        { duration: "10s", target: 100 },
        { duration: "1m", target: 100 },
        { duration: "30s", target: 0 },
      ],
    },
  },
  thresholds: {
    // Relaxed thresholds — spike tests are expected to degrade under load.
    // Goal is to observe WHERE it breaks, not to pass a strict SLA.
    http_req_duration: ["p(95)<2000"],
    http_req_failed: ["rate<0.10"],
  },
};

const EMAIL = "spike@loadtest.internal";
const PASSWORD = "Password123!";

export function setup() {
  const r = register(EMAIL, PASSWORD, "Spike Test");
  if (r.status !== 201 && r.status !== 409) {
    throw new Error(`register failed: ${r.status} ${r.body}`);
  }

  const token = login(EMAIL, PASSWORD);
  if (!token) throw new Error("login failed");

  const projectId = createProject(token, `spike-${Date.now()}`);
  if (!projectId) throw new Error("project creation failed");

  const apiKey = createAPIKey(token, projectId, "spike-key");
  if (!apiKey) throw new Error("api key creation failed");

  return { apiKey };
}

const BATCH_SIZE = 10;
const LEVELS = ["debug", "info", "info", "warn", "error"];

export default function (data) {
  const events = Array.from({ length: BATCH_SIZE }, (_, i) => ({
    level: LEVELS[i % LEVELS.length],
    message: `spike batch event ${i} — vu ${__VU}`,
    service: "k6-spike",
    environment: "staging",
  }));

  const res = batchIngest(data.apiKey, events);
  check(res, { "batch 202": (r) => r.status === 202 });
}
