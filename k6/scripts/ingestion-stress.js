/**
 * Ingestion stress test — ramp-arrival-rate up to 200 batch req/s.
 *
 * setup() creates one API key shared across all VUs.
 * Each iteration sends a 10-event batch to POST /logs/batch.
 * Goal: find the throughput ceiling of the Redpanda → ClickHouse pipeline.
 */
import { check } from "k6";
import { register, login, createProject, createAPIKey, batchIngest } from "../helpers.js";

export const options = {
  scenarios: {
    ingestion_stress: {
      executor: "ramping-arrival-rate",
      startRate: 10,
      timeUnit: "1s",
      preAllocatedVUs: 50,
      maxVUs: 300,
      stages: [
        { duration: "1m", target: 50 }, // warm-up: 50 req/s
        { duration: "2m", target: 100 }, // ramp: 100 req/s
        { duration: "2m", target: 200 }, // push: 200 req/s (~2000 events/s)
        { duration: "1m", target: 0 }, // ramp down
      ],
    },
  },
  thresholds: {
    http_req_duration: ["p(95)<300"],
    http_req_failed: ["rate<0.05"],
  },
};

const EMAIL = "stress@loadtest.internal";
const PASSWORD = "Password123!";

export function setup() {
  const r = register(EMAIL, PASSWORD, "Stress Test");
  if (r.status !== 201 && r.status !== 409) {
    throw new Error(`register failed: ${r.status} ${r.body}`);
  }

  const token = login(EMAIL, PASSWORD);
  if (!token) throw new Error("login failed");

  const projectId = createProject(token, `stress-${Date.now()}`);
  if (!projectId) throw new Error("project creation failed");

  const apiKey = createAPIKey(token, projectId, "stress-key");
  if (!apiKey) throw new Error("api key creation failed");

  return { apiKey };
}

const BATCH_SIZE = 10;
const LEVELS = ["debug", "info", "info", "warn", "error"];

export default function (data) {
  const events = Array.from({ length: BATCH_SIZE }, (_, i) => ({
    level: LEVELS[i % LEVELS.length],
    message: `stress batch event ${i} — vu ${__VU}`,
    service: "k6-stress",
    environment: "staging",
  }));

  const res = batchIngest(data.apiKey, events);
  check(res, { "batch 202": (r) => r.status === 202 });
}
