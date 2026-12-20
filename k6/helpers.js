import http from "k6/http";

export const BASE_URL = __ENV.BASE_URL || "http://localhost:8090/api/v1";

export function register(email, password, fullName) {
  return http.post(
    `${BASE_URL}/auth/register`,
    JSON.stringify({ email, password, full_name: fullName }),
    { headers: { "Content-Type": "application/json" } },
  );
}

export function login(email, password) {
  const res = http.post(`${BASE_URL}/auth/login`, JSON.stringify({ email, password }), {
    headers: { "Content-Type": "application/json" },
  });
  if (res.status !== 200) return null;
  return JSON.parse(res.body)?.data?.access_token ?? null;
}

export function jsonAuth(token) {
  return { headers: { "Content-Type": "application/json", Authorization: `Bearer ${token}` } };
}

export function createProject(token, name) {
  const res = http.post(`${BASE_URL}/projects`, JSON.stringify({ name }), jsonAuth(token));
  if (res.status !== 201) return null;
  return JSON.parse(res.body)?.data?.id ?? null;
}

export function createAPIKey(token, projectId, name) {
  const res = http.post(
    `${BASE_URL}/api-keys`,
    JSON.stringify({ project_id: projectId, name }),
    jsonAuth(token),
  );
  if (res.status !== 201) return null;
  return JSON.parse(res.body)?.data?.key ?? null;
}

export function ingest(apiKey, payload, tags = {}) {
  return http.post(`${BASE_URL}/logs`, JSON.stringify(payload), {
    headers: { "Content-Type": "application/json", "X-API-Key": apiKey },
    tags,
  });
}

export function batchIngest(apiKey, events) {
  return http.post(`${BASE_URL}/logs/batch`, JSON.stringify({ events }), {
    headers: { "Content-Type": "application/json", "X-API-Key": apiKey },
  });
}
