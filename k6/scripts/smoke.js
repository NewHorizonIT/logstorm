/**
 * Smoke test — 1 VU, 1 iteration.
 * Validates the full happy path end-to-end before running heavier tests.
 */
import { check } from "k6";
import http from "k6/http";
import {
  register,
  login,
  createProject,
  createAPIKey,
  ingest,
  batchIngest,
  BASE_URL,
} from "../helpers.js";

export const options = {
  vus: 1,
  iterations: 1,
  thresholds: {
    http_req_failed: ["rate<0.01"],
    http_req_duration: ["p(95)<2000"],
  },
};

const EMAIL = "smoke@loadtest.internal";
const PASSWORD = "Password123!";

export function setup() {
  const r = register(EMAIL, PASSWORD, "Smoke Test");
  // 201 (new) or 409 (already exists from a previous run) are both fine
  if (r.status !== 201 && r.status !== 409) {
    console.error(`register failed: ${r.status} ${r.body}`);
  }
}

export default function () {
  // 1. Health
  const health = http.get(`${BASE_URL}/health`);
  check(health, { "health 200": (r) => r.status === 200 });

  // 2. Login
  const token = login(EMAIL, PASSWORD);
  check(token, { "login ok": (t) => t !== null });
  if (!token) return;

  // 3. Create project
  const projectId = createProject(token, `smoke-${Date.now()}`);
  check(projectId, { "project created": (id) => id !== null });
  if (!projectId) return;

  // 4. Create API key
  const apiKey = createAPIKey(token, projectId, "smoke-key");
  check(apiKey, { "api key created": (k) => k !== null });
  if (!apiKey) return;

  // 5. Single log ingest
  const single = ingest(apiKey, {
    level: "info",
    message: "smoke test single log",
    service: "k6-smoke",
    environment: "staging",
  });
  check(single, { "ingest 202": (r) => r.status === 202 });

  // 6. Batch log ingest
  const batch = batchIngest(apiKey, [
    { level: "debug", message: "batch log debug", service: "k6-smoke" },
    { level: "info", message: "batch log info", service: "k6-smoke" },
    { level: "warn", message: "batch log warn", service: "k6-smoke" },
    { level: "error", message: "batch log error", service: "k6-smoke" },
  ]);
  check(batch, { "batch ingest 202": (r) => r.status === 202 });
}
