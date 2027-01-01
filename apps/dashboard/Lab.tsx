import { create } from "zustand";
import { read, type State } from "./src";

export type Ledger = {
  checkedAt: string;
  edge: number;
  acked: number;
  cloud: number;
  pending: number;
  lost: number;
  missing: number;
  matched: boolean;
};
type Outcome = { ok: boolean; text: string };
type Result = {
  state: "running" | "passed" | "failed" | "skipped";
  observed: string;
};
const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

async function post(action: string) {
  const r = await fetch("/" + action, { method: "POST" });
  if (!r.ok) throw Error((await r.text()).trim() || "Request failed");
}
// The gateway is unreachable for a moment during a restart, so failed polls are retried.
async function until(
  condition: (s: State) => boolean,
  seconds: number,
  goal: string,
) {
  const end = Date.now() + seconds * 1000;
  while (Date.now() < end) {
    const s = await read<State>("/status").catch(() => null);
    if (s && condition(s)) return s;
    await wait(400);
  }
  throw Error(`Timed out after ${seconds} s waiting for ${goal}`);
}
const drained = (s: State) => s.mode === "ONLINE" && s.pending <= 10;
const settle = () => until(drained, 90, "the queue to drain");
const buffered = (n: number) =>
  until((s) => s.pending >= n, 60, n + " buffered events");
async function ledger(text: string): Promise<Outcome> {
  const l = await read<Ledger>("/reconcile");
  return {
    ok: l.matched,
    text: `${text} ${l.lost} acknowledged events lost, ${l.missing} sequence gaps in the cloud.`,
  };
}

export const scenarios: Array<{
  id: string;
  name: string;
  remote?: boolean;
  expected: string;
  run: () => Promise<Outcome>;
}> = [
  {
    id: "A",
    name: "60 second disconnect",
    expected:
      "Acknowledgments stop, the edge keeps accepting, then the queue drains without loss.",
    async run() {
      await post("outage");
      const start = await until((s) => s.mode === "OFFLINE", 10, "OFFLINE");
      let peak = start;
      const back = await until(
        (s) => {
          if (s.mode === "OFFLINE") peak = s;
          return s.mode !== "OFFLINE";
        },
        80,
        "the link to return",
      );
      const t = Date.now();
      await settle();
      const held = peak.stored === start.stored;
      const result = await ledger(
        `${peak.accepted - start.accepted} events accepted offline, ${back.pending} waiting at reconnect, drained in ${((Date.now() - t) / 1000).toFixed(1)} s.`,
      );
      return { ...result, ok: result.ok && held };
    },
  },
  {
    id: "B",
    name: "Gateway restart with pending events",
    remote: true,
    expected:
      "The process exits abruptly. Every accepted event is still queued after the restart.",
    async run() {
      await post("outage");
      const before = await buffered(30);
      await post("restart-gateway");
      const after = await until(
        (s) => s.started !== before.started,
        60,
        "a new gateway process",
      );
      await post("restore");
      await settle();
      const result = await ledger(
        `${before.pending} pending before, ${after.pending} after the restart.`,
      );
      return { ...result, ok: result.ok && after.pending >= before.pending };
    },
  },
  {
    id: "C",
    name: "Duplicate delivery",
    expected:
      "A repeated cycle is reported as duplicate and creates no extra rows.",
    async run() {
      const before = await read<State>("/status");
      await post("replay");
      if (!before.remote) {
        await settle();
        return ledger("Cycle sent again.");
      }
      const after = await until(
        (s) => s.duplicates >= before.duplicates + 10,
        20,
        "duplicate receipts",
      );
      await settle();
      return ledger(
        `${after.duplicates - before.duplicates} duplicate receipts.`,
      );
    },
  },
  {
    id: "D",
    name: "Out of order delivery",
    remote: true,
    expected:
      "The newer half of a batch arrives first. Both halves are stored and no gap remains.",
    async run() {
      const before = await read<State>("/status");
      await post("reorder");
      await until(
        (s) => s.reordered > before.reordered,
        30,
        "a reordered batch",
      );
      await settle();
      return ledger("1 batch sent newer half first.");
    },
  },
  {
    id: "E",
    name: "Synthetic thermal anomaly",
    expected: "motor-002 exceeds 80 °C and is flagged within a few seconds.",
    async run() {
      const t = Date.now();
      await post("inject");
      const s = await until(
        (s) =>
          s.machines.some(
            (m) =>
              m.machineId === "motor-002" &&
              m.fault &&
              Date.parse(m.timestamp) >= t - 1000,
          ),
        15,
        "a flagged reading",
      );
      const m = s.machines.find((m) => m.machineId === "motor-002")!;
      return {
        ok: m.temperature > 80,
        text: `Flagged at ${m.temperature.toFixed(1)} °C after ${((Date.now() - t) / 1000).toFixed(1)} s, cycle ${m.sequenceNumber}.`,
      };
    },
  },
  {
    id: "F",
    name: "Restore and reconcile",
    expected:
      "An early restore drains the backlog and both ledgers agree on every acknowledged event.",
    async run() {
      await post("outage");
      const peak = await buffered(50);
      await post("restore");
      const t = Date.now();
      await settle();
      const l = await read<Ledger>("/reconcile");
      return {
        ok: l.matched,
        text: `${peak.pending} events drained in ${((Date.now() - t) / 1000).toFixed(1)} s. Edge ${l.edge.toLocaleString("en-US")}, acknowledged ${l.acked.toLocaleString("en-US")}, cloud ${l.cloud.toLocaleString("en-US")}. ${l.lost} lost, ${l.missing} gaps.`,
      };
    },
  },
];

// Results live outside the page so a run continues while the operator navigates.
const useLab = create<{ busy: boolean; results: Record<string, Result> }>(
  () => ({ busy: false, results: {} }),
);
const record = (id: string, result: Result) =>
  useLab.setState((s) => ({ results: { ...s.results, [id]: result } }));

async function start(ids: string[]) {
  if (useLab.getState().busy) return;
  useLab.setState({ busy: true });
  for (const { id, remote, run } of scenarios.filter((s) =>
    ids.includes(s.id),
  )) {
    record(id, { state: "running", observed: "Running" });
    try {
      const s = await settle();
      if (remote && !s.remote) {
        record(id, {
          state: "skipped",
          observed: "Needs the Compose stack. The Go sandbox has no network.",
        });
        continue;
      }
      const { ok, text } = await run();
      record(id, { state: ok ? "passed" : "failed", observed: text });
    } catch (e) {
      record(id, { state: "failed", observed: (e as Error).message });
      await post("restore").catch(() => {});
    }
  }
  useLab.setState({ busy: false });
}

export function Scenarios() {
  const { busy, results } = useLab();
  return (
    <>
      <div className="controls">
        <button
          disabled={busy}
          onClick={() => start(scenarios.map((s) => s.id))}
        >
          Run all scenarios
        </button>
        <small>About three minutes. Uses only the local simulation.</small>
      </div>
      <ol className="scenarios">
        {scenarios.map((s) => {
          const result = results[s.id];
          return (
            <li key={s.id}>
              <button
                disabled={busy}
                aria-label={"Run scenario " + s.id}
                onClick={() => start([s.id])}
              >
                {s.id}
              </button>
              <div>
                <h3>
                  {s.name}
                  <small className={result?.state} data-scenario={s.id}>
                    {result?.state ?? "not run"}
                  </small>
                </h3>
                <dl>
                  <dt>Expected</dt>
                  <dd>{s.expected}</dd>
                  <dt>Observed</dt>
                  <dd>{result?.observed ?? "No run in this session"}</dd>
                </dl>
              </div>
            </li>
          );
        })}
      </ol>
    </>
  );
}
