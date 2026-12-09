/**
 * User journey load test — ramp 1→20 VU, hold 3 min, ramp down.
 *
 * Each VU registers once (first iteration) then loops ingesting logs.
 * Module-level state persists across iterations for the same VU.
 */
import { check, sleep } from "k6";
import { register, login, createProject, createAPIKey, ingest } from "../helpers.js";

export const options = {
  scenarios: {
    journey: {
      executor: "ramping-vus",
      startVUs: 1,
      stages: [
        { duration: "1m", target: 20 },
        { duration: "3m", target: 20 },
        { duration: "1m", target: 0 },
      ],
    },
  },
  thresholds: {
    http_req_duration: ["p(95)<500", "p(99)<1000"],
    http_req_failed: ["rate<0.01"],
  },
};

const PASSWORD = "Password123!";
const LEVELS = ["debug", "info", "info", "warn", "error"];

// Module-level state: initialised once per VU, persists across iterations.
const VU_EMAIL = `k6-vu${__VU}@loadtest.internal`;
let _token = null;
let _apiKey = null;

function ensureReady() {
  if (_token && _apiKey) return true;

  const r = register(VU_EMAIL, PASSWORD, `VU ${__VU}`);
  if (r.status !== 201 && r.status !== 409) {
    console.error(`[VU${__VU}] register failed: ${r.status}`);
    return false;
  }

  _token = login(VU_EMAIL, PASSWORD);
  if (!_token) {
    console.error(`[VU${__VU}] login failed`);
    return false;
  }

  const projectId = createProject(_token, `journey-vu${__VU}`);
  if (!projectId) {
    console.error(`[VU${__VU}] project creation failed`);
    _token = null;
    return false;
  }

  _apiKey = createAPIKey(_token, projectId, `journey-key-vu${__VU}`);
  if (!_apiKey) {
    console.error(`[VU${__VU}] api key creation failed`);
    _token = null;
    return false;
  }

  return true;
}

export default function () {
  if (!ensureReady()) return;

  const level = LEVELS[Math.floor(Math.random() * LEVELS.length)];
  const res = ingest(_apiKey, {
    level,
    message: `journey test — vu ${__VU} iter ${__ITER}`,
    service: "k6-journey",
    environment: "staging",
    attributes: { vu: String(__VU), iter: String(__ITER) },
  });

  check(res, { "ingest 202": (r) => r.status === 202 });
  sleep(0.1);
}
