import http from "k6/http";
import { check, sleep } from "k6";
export const options = {
  vus: 2,
  duration: "15s",
  thresholds: { checks: ["rate==1"] },
};
const base = "http://127.0.0.1:" + (__ENV.IN_API ? "8080" : "5080") + "/api/v1";
const headers = {
  Authorization: "Bearer " + (__ENV.NEXUS_TOKEN || "simulation-only"),
  "Content-Type": "application/json",
};
export function setup() {
  const events = http.get(base + "/events", { headers }).json();
  if (!events.length) throw Error("Wait for a stored cycle");
  return events.slice(0, 10).map(({ cursor, ...event }) => event);
}
export default function (batch) {
  const response = http.post(
    base + "/telemetry/batches",
    JSON.stringify(batch),
    { headers },
  );
  check(response, {
    "all duplicates": (r) =>
      r.status === 200 && r.json("duplicates") === batch.length,
  });
  sleep(0.2);
}
