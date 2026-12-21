/**
 * Single-event ingestion latency — POST /logs at a steady arrival rate.
 *
 * setup() creates one API key shared across all VUs.
 * Each iteration sends one event to POST /logs. The API only answers 202
 * once Redpanda has acked the record, so this measures the produce round trip.
 * Goal: keep p95 of POST /logs under 50ms (spec 2026-12-19-ingest-sync-produce, AC23).
 */
import { check } from "k6";
import { register, login, createProject, createAPIKey, ingest } from "../helpers.js";

export const options = {
  scenarios: {
    ingestion_single: {
      executor: "ramping-arrival-rate",
      startRate: 10,
      timeUnit: "1s",
      preAllocatedVUs: 50,
      maxVUs: 300,
      stages: [
        { duration: "1m", target: 100 }, // warm-up: 100 req/s
        { duration: "3m", target: 200 }, // steady: 200 req/s
        { duration: "30s", target: 0 }, // ramp down
      ],
    },
  },
  thresholds: {
    // Only POST /logs counts: setup() requests carry no "name: ingest" tag.
    "http_req_duration{name:ingest}": ["p(95)<50"],
    "http_req_failed{name:ingest}": ["rate<0.01"],
  },
};

const EMAIL = "ingest-single@loadtest.internal";
const PASSWORD = "Password123!";
const LEVELS = ["debug", "info", "info", "warn", "error"];

export function setup() {
  const r = register(EMAIL, PASSWORD, "Ingest Single");
  if (r.status !== 201 && r.status !== 409) {
    throw new Error(`register failed: ${r.status} ${r.body}`);
  }

  const token = login(EMAIL, PASSWORD);
  if (!token) throw new Error("login failed");

  const projectId = createProject(token, `ingest-single-${Date.now()}`);
  if (!projectId) throw new Error("project creation failed");

  const apiKey = createAPIKey(token, projectId, "ingest-single-key");
  if (!apiKey) throw new Error("api key creation failed");

  return { apiKey };
}

export default function (data) {
  const res = ingest(
    data.apiKey,
    {
      level: LEVELS[__ITER % LEVELS.length],
      message: `single event ${__ITER} — vu ${__VU}`,
      service: "k6-ingest-single",
      environment: "staging",
    },
    { name: "ingest" },
  );
  check(res, { "ingest 202": (r) => r.status === 202 });
}
