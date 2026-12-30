import React, { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import { create } from "zustand";
import { motion } from "motion/react";
import {
  LayoutDashboard,
  Boxes,
  Box,
  CloudCog,
  BrainCircuit,
  FlaskConical,
  History,
  Activity,
  ChevronRight,
  ArrowUpRight,
  Search,
  Menu,
  X,
  Radio,
  Database,
  Zap,
  TriangleAlert,
  Factory,
} from "lucide-react";
import * as chart from "echarts/core";
import { LineChart } from "echarts/charts";
import { GridComponent, TooltipComponent } from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import "@fontsource/inter/latin-400.css";
import "@fontsource/inter/latin-600.css";
import "@fontsource/ibm-plex-mono/latin-400.css";
import "./style.css";
import Twin from "./Twin";
chart.use([LineChart, GridComponent, TooltipComponent, CanvasRenderer]);
export type Sample = {
  machineId: string;
  temperature: number;
  vibration: number;
  powerKw: number;
  rpm: number;
  status: string;
  sequenceNumber: number;
  timestamp: string;
  fault: boolean;
  operatingHours: number;
  productionCount: number;
};
type State = {
  brokerPaused: boolean;
  workerRestarts: number;
  generated: number;
  accepted: number;
  pending: number;
  stored: number;
  mode: string;
  machines: Sample[];
  missing: number;
  duplicates: number;
  rejected: number;
  uploadMs: number;
  freeBytes: number;
  batch: number;
  until: number;
  remote: boolean;
  lastSeen: number;
};
type Run = [number, number, number];
const pages = [
  "Factory overview",
  "Machine explorer",
  "Digital twin",
  "Edge synchronization",
  "AI intelligence",
  "Resilience lab",
  "Historical playback",
  "Observability",
];
const icons = [
  LayoutDashboard,
  Boxes,
  Box,
  CloudCog,
  BrainCircuit,
  FlaskConical,
  History,
  Activity,
];
const useNav = create<{
  page: number;
  id: string;
  go: (page: number) => void;
  select: (id: string) => void;
}>((set) => ({
  page: 0,
  id: "",
  go: (page) => set({ page, id: "" }),
  select: (id) => set({ id }),
}));
async function read<T>(url: string): Promise<T> {
  const r = await fetch(url);
  if (!r.ok) throw Error(r.statusText);
  return r.json();
}
function useFeed<T>(url: string, rate: number | false = 1000) {
  return useQuery({
    queryKey: [url],
    queryFn: () => read<T>(url),
    refetchInterval: rate,
    retry: false,
  });
}
const time = (s: string) => s.slice(11, 19);
const stamp = (n: number) =>
  new Date(n * 1000).toISOString().slice(0, 19).replace("T", " ") + " UTC";
const fmt = (n: number) => n.toLocaleString("en-US");
function Plot({
  values,
  labels,
  color = "#43d9a3",
}: {
  values: number[];
  labels: string[];
  color?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const el = ref.current!,
      c = chart.init(el);
    const ro = new ResizeObserver(() => c.resize());
    ro.observe(el);
    return () => {
      ro.disconnect();
      c.dispose();
    };
  }, []);
  useEffect(() => {
    chart.getInstanceByDom(ref.current!)?.setOption({
      animation: false,
      grid: { left: 42, right: 24, top: 15, bottom: 26 },
      tooltip: { trigger: "axis" },
      xAxis: {
        type: "category",
        data: labels,
        axisLabel: { color: "#9ba7b5", hideOverlap: true },
        axisTick: { show: false },
      },
      yAxis: {
        type: "value",
        scale: true,
        splitNumber: 3,
        splitLine: { lineStyle: { color: "#27313c" } },
        axisLabel: { color: "#9ba7b5" },
      },
      series: [
        {
          type: "line",
          symbol: "none",
          data: values,
          lineStyle: { color, width: 2 },
          areaStyle: { color, opacity: 0.08 },
        },
      ],
    });
  }, [values, labels, color]);
  return (
    <div
      className="plot"
      ref={ref}
      role="img"
      aria-label={"Trend, latest value " + values.at(-1)}
    />
  );
}
function Panel({
  title,
  children,
  action,
}: {
  title: string;
  children: React.ReactNode;
  action?: React.ReactNode;
}) {
  return (
    <section className="panel">
      <div className="heading">
        <h2>{title}</h2>
        {action}
      </div>
      {children}
    </section>
  );
}
function Table({ rows }: { rows: Sample[] }) {
  const select = useNav((s) => s.select);
  return (
    <div className="scroll">
      <table>
        <thead>
          <tr>
            {[
              "Equipment",
              "State",
              "Temp °C",
              "Vib mm/s",
              "RPM",
              "Power kW",
              "Units",
              "Seq",
            ].map((v) => (
              <th key={v}>{v}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((m) => (
            <tr key={m.machineId}>
              <td>
                <button onClick={() => select(m.machineId)}>
                  {m.machineId}
                  <ChevronRight />
                </button>
              </td>
              <td className={m.fault ? "red" : "green"}>{m.status}</td>
              <td>{m.temperature.toFixed(1)}</td>
              <td>{m.vibration.toFixed(2)}</td>
              <td>{m.rpm}</td>
              <td>{m.powerKw.toFixed(2)}</td>
              <td>{m.productionCount}</td>
              <td>{m.sequenceNumber}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {!rows.length && <p>No matching samples</p>}
    </div>
  );
}
function Playback({ history }: { history: Sample[] }) {
  const [frames] = useState(() =>
    Array.from(new Set(history.map((m) => m.sequenceNumber))).map((n) =>
      history.filter((m) => m.sequenceNumber === n),
    ),
  );
  const [i, seek] = useState(0),
    [speed, rate] = useState(1),
    [playing, play] = useState(false);
  useEffect(() => {
    if (!playing) return;
    const t = setInterval(
      () => seek((j) => (j + 1) % frames.length),
      1000 / speed,
    );
    return () => clearInterval(t);
  }, [playing, speed, frames]);
  return (
    <Panel title={"Recorded · " + frames[i][0].timestamp}>
      <div className="controls">
        <button onClick={() => play(!playing)}>
          {playing ? "Pause" : "Play"}
        </button>
        <input
          aria-label="Playback position"
          type="range"
          min={0}
          max={frames.length - 1}
          value={i}
          onChange={(e) => seek(+e.target.value)}
        />
        <select
          aria-label="Speed"
          value={speed}
          onChange={(e) => rate(+e.target.value)}
        >
          {[0.5, 1, 2, 4].map((v) => (
            <option key={v} value={v}>
              {v}×
            </option>
          ))}
        </select>
      </div>
      <Table rows={frames[i]} />
    </Panel>
  );
}
function Intelligence({ s, h, runs }: { s: State; h: Sample[]; runs: Run[] }) {
  const summary = useFeed<
    Array<{
      Machine: string;
      Samples: number;
      Alerts: number;
      MeanPower: number;
      MaxTemperature: number;
      First: string;
      Last: string;
    }>
  >("/summary", 15000);
  const totals = summary.data?.reduce(
    (a, m) => [a[0] + m.Samples, a[1] + m.Alerts],
    [0, 0],
  );
  const scores = useFeed<{
    values: Record<string, { score: number }>;
    timestamp: string;
  }>("/score", 5000);
  const highest = Object.entries(scores.data?.values ?? {}).sort(
    (a, b) => b[1].score - a[1].score,
  )[0];
  const models = useFeed<Record<string, Record<string, number>>>(
    "/evaluation.json",
    false,
  );
  const [q, ask] = useState(0);
  const top = s.machines
    .slice()
    .sort((a, b) => b.temperature - a.temperature)[0];
  const run = runs[0],
    rising = s.machines.filter((m) => {
      const a = h.filter((x) => x.machineId === m.machineId).slice(-20);
      return a.length === 20 && m.vibration > a[0].vibration + 0.15;
    });
  const tools = [
    [
      "Highest anomaly score",
      highest && !scores.isError
        ? highest[0] +
          " · " +
          highest[1].score.toFixed(2) +
          " σ · " +
          scores.data?.timestamp
        : "Rolling model unavailable or warming up. Highest temperature · " +
          top.machineId +
          " · " +
          top.temperature.toFixed(1) +
          " °C",
    ],
    ["Queue depth", fmt(s.pending) + " events awaiting acknowledgment"],
    [
      "Last simulated outage",
      run
        ? stamp(run[0]) +
          " through " +
          stamp(run[1]) +
          " · " +
          run[2] +
          " accepted at start"
        : "No recorded outages",
    ],
    [
      "Rising vibration",
      rising.map((x) => x.machineId).join(", ") ||
        "No rise above 0.15 mm/s over 20 cycles",
    ],
    [
      "Recent faults",
      h.filter((x) => x.fault).length +
        " flagged samples since " +
        h[0]?.timestamp,
    ],
    [
      "Last 30 minutes",
      totals && summary.data?.length
        ? fmt(totals[0]) +
          " observations · " +
          fmt(totals[1]) +
          " warnings · " +
          summary.data[0].First +
          " through " +
          summary.data[0].Last
        : "No available readings in this window",
    ],
  ];
  return (
    <>
      <Panel
        title="Operations assistant"
        action={<small>READ ONLY · LOCAL</small>}
      >
        <div className="controls">
          {tools.map(([name], i) => (
            <button key={name} aria-pressed={i === q} onClick={() => ask(i)}>
              {name}
            </button>
          ))}
        </div>
        <p>{tools[q][1]}</p>
        {q === 5 ? (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>Equipment</th>
                  <th>Samples</th>
                  <th>Warnings</th>
                  <th>Mean kW</th>
                  <th>Peak °C</th>
                </tr>
              </thead>
              <tbody>
                {summary.data?.map((m) => (
                  <tr key={m.Machine}>
                    <td>
                      <button
                        onClick={() => useNav.getState().select(m.Machine)}
                      >
                        {m.Machine}
                        <ChevronRight />
                      </button>
                    </td>
                    <td>{m.Samples}</td>
                    <td>{m.Alerts}</td>
                    <td>{m.MeanPower}</td>
                    <td>{m.MaxTemperature}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <button
            onClick={() => {
              useNav.getState().go([1, 3, 5, 1, 6][q]);
              if (!q)
                useNav
                  .getState()
                  .select(
                    !scores.isError && highest ? highest[0] : top.machineId,
                  );
            }}
          >
            Evidence · {time(top.timestamp)} UTC <ArrowUpRight />
          </button>
        )}
      </Panel>
      <Panel
        title="Detection comparison"
        action={<small>HELD-OUT SYNTHETIC DATA</small>}
      >
        <div className="scroll">
          <table>
            <thead>
              <tr>
                {["Method", "Precision", "Recall", "F1", "FPR", "p95 µs"].map(
                  (v) => (
                    <th key={v}>{v}</th>
                  ),
                )}
              </tr>
            </thead>
            <tbody>
              {Object.entries(models.data ?? {}).map(([name, v]) => (
                <tr key={name}>
                  <td>{name}</td>
                  {["precision", "recall", "f1", "fpr", "p95Microseconds"].map(
                    (k) => (
                      <td key={k}>{v[k].toFixed(3)}</td>
                    ),
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Panel>
      <Panel title="Flagged readings · latest 12">
        {h
          .filter((m) => m.fault)
          .slice(-12)
          .reverse()
          .map((m) => (
            <p key={m.machineId + m.sequenceNumber}>
              {time(m.timestamp)} UTC · {m.machineId} ·{" "}
              {m.temperature.toFixed(1)} °C
            </p>
          ))}
        {!h.some((m) => m.fault) && <p>No flags in this window</p>}
      </Panel>
    </>
  );
}
function App() {
  const status = useFeed<State>("/status"),
    s = status.data;
  const h = useFeed<Sample[]>("/history", 4000).data ?? [],
    runs = useFeed<Run[]>("/runs", 3000).data ?? [];
  const { page, id, select, go } = useNav();
  const [menu, show] = useState(false),
    [search, filter] = useState(""),
    [note, report] = useState("");
  const [samples, save] = useState<State[]>([]);
  useEffect(() => {
    if (s) save((a) => [...a.slice(-89), s]);
  }, [status.dataUpdatedAt]);
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (e.key === "Escape") {
        select("");
        show(false);
      }
      if (e.target instanceof HTMLInputElement || !s?.machines.length) return;
      if (
        ["ArrowRight", "ArrowLeft"].includes(e.key) &&
        [0, 2].includes(page)
      ) {
        const i = s.machines.findIndex((m) => m.machineId === id);
        select(
          s.machines[
            (i + (e.key === "ArrowRight" ? 1 : -1) + s.machines.length) %
              s.machines.length
          ].machineId,
        );
      }
    }
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [s, id, page]);
  if (!s?.machines.length)
    return (
      <main>
        <h1>NEXUS</h1>
        {status.isError
          ? "Gateway disconnected · retrying"
          : "Waiting for the first simulation cycle…"}
      </main>
    );
  const live = s.machines,
    active = live.find((m) => m.machineId === id),
    faults = live.filter((m) => m.fault).length;
  const stale =
    status.isError || Date.now() - Date.parse(live[0].timestamp) > 7000;
  const mode = stale ? "STALE" : s.mode;
  const power = (a: Sample[]) => a.reduce((t, m) => t + m.powerKw, 0);
  const series = new Map<string, number>();
  for (const m of h)
    series.set(m.timestamp, (series.get(m.timestamp) ?? 0) + m.powerKw);
  const history = h.filter((m) => m.machineId === id);
  const stats = [
    ["Running", live.length - faults, "/ " + live.length, Factory],
    ["Total power", power(live).toFixed(1), "kW", Zap],
    ["Active warnings", faults, "", TriangleAlert],
    ["Pending events", fmt(s.pending), "", Database],
  ] as const;
  async function act(k: string) {
    try {
      const r = await fetch("/" + k, { method: "POST" });
      report(
        r.ok
          ? ({
              outage: "Uploads paused for 60 seconds",
              restore: "Link restored · watch the queue drain",
              inject: "Spike requested on motor-002 for 20 seconds",
              replay: "Latest acknowledged cycle queued again",
              "restart-worker":
                "Upload worker restart requested. Pending events remain in SQLite.",
              "pause-broker":
                "MQTT intake paused for 12 seconds. The source retains its current cycle.",
            }[k] ?? "")
          : "Request failed",
      );
      status.refetch();
    } catch {
      report("Gateway unavailable");
    }
  }
  const trend = (key: "pending" | "uploadMs" | "batch") => (
    <Plot
      values={samples.map((v) => v[key])}
      labels={samples.map((v) => time(v.machines[0]?.timestamp ?? ""))}
      color="#78a8ff"
    />
  );
  const queue = (
    <Panel
      title="Synchronization"
      action={<small className={mode}>{mode}</small>}
    >
      <div className="numbers">
        {Object.entries({
          "Generated through edge": s.generated,
          Accepted: s.accepted,
          Acknowledged: s.stored,
          Pending: s.pending,
          Duplicates: s.duplicates,
          "Rejected attempts": s.rejected,
          "Missing at edge": s.missing,
        }).map(([k, v]) => (
          <div key={k}>
            {k}
            <strong>{fmt(v)}</strong>
          </div>
        ))}
      </div>
      <progress value={s.stored} max={s.accepted} />
      <p>Queue depth · latest 90 polls</p>
      {trend("pending")}
    </Panel>
  );
  return (
    <>
      <aside className={menu ? "open" : ""}>
        <div className="brand">
          <svg width="32" height="32" viewBox="0 0 32 32">
            <path
              fill="#43d9a3"
              d="M2 28V4h6l16 16V4h6v24h-6L8 12v16zM12 4h8v8zM12 20l8 8h-8z"
            />
          </svg>
          NEXUS
        </div>
        <small>WORKSPACE</small>
        {pages.map((v, i) => {
          const Icon = icons[i];
          return (
            <React.Fragment key={v}>
              {i === 5 && <small>OPERATIONS</small>}
              <button
                aria-current={page === i ? "page" : undefined}
                onClick={() => {
                  go(i);
                  show(false);
                }}
              >
                <Icon />
                {v}
              </button>
            </React.Fragment>
          );
        })}
        <div className="bottom">
          <Radio /> Synthetic data
          <br />
          Isolated simulation
        </div>
      </aside>
      <main>
        <header>
          <button
            className="mobile"
            aria-label="Navigation"
            onClick={() => show(!menu)}
          >
            <Menu />
          </button>
          <Factory /> Factory 001 <ChevronRight />
          <span>Production floor</span>
          <div className="grow" />
          <small className={mode}>● {mode}</small>
          <small>{time(live[0].timestamp)} UTC</small>
        </header>
        <motion.div
          key={page}
          initial={{ opacity: 0.75 }}
          animate={{ opacity: 1 }}
        >
          <div className="title">
            <h1>{pages[page]}</h1>
            <button onClick={() => go(page === 5 ? 0 : 5)}>
              {page === 5 ? "Overview" : "Resilience lab"}
              <ArrowUpRight />
            </button>
          </div>
          {stale && (
            <p role="alert">
              Telemetry interrupted. Showing last received readings.
            </p>
          )}
          {page === 0 && (
            <div className="stats">
              {stats.map(([k, v, u, I], i) => (
                <div key={k}>
                  <span>
                    <I />
                    {k}
                  </span>
                  <strong className={i === 2 && faults ? "red" : ""}>
                    {v} <small>{u}</small>
                  </strong>
                </div>
              ))}
            </div>
          )}
          {(page === 0 || page === 2) && (
            <div className={page === 2 ? "wide" : "layout"}>
              <Panel
                title="Digital twin"
                action={
                  <small>
                    ● {stale ? "STALE" : "LIVE"} &nbsp; / &nbsp; {live.length}{" "}
                    ASSETS
                  </small>
                }
              >
                <Twin data={live} select={select} id={id} />
              </Panel>
              {page === 0 && (
                <Panel
                  title="Equipment"
                  action={
                    <button aria-label="Explore machines" onClick={() => go(1)}>
                      <ArrowUpRight />
                    </button>
                  }
                >
                  <div className="list">
                    {live.map((m) => (
                      <button
                        key={m.machineId}
                        onClick={() => select(m.machineId)}
                      >
                        <i className={m.fault ? "red" : "green"}>●</i>
                        {m.machineId}
                        <span>{m.temperature.toFixed(1)}°</span>
                        <ChevronRight />
                      </button>
                    ))}
                  </div>
                </Panel>
              )}
            </div>
          )}
          {page === 0 && (
            <Panel
              title="Power demand"
              action={<small>kW · LAST {series.size} CYCLES</small>}
            >
              <Plot
                values={[...series.values()].map((v) => +v.toFixed(2))}
                labels={[...series.keys()].map(time)}
              />
            </Panel>
          )}
          {page === 1 && (
            <Panel title="Equipment registry">
              <label>
                <Search />
                <input
                  placeholder="Search machines"
                  value={search}
                  onChange={(e) => filter(e.target.value)}
                />
              </label>
              <Table
                rows={live.filter((m) =>
                  m.machineId.includes(search.toLowerCase()),
                )}
              />
            </Panel>
          )}
          {page === 3 && queue}
          {page === 4 && <Intelligence s={s} h={h} runs={runs} />}
          {page === 5 && (
            <>
              <Panel title="Simulation controls">
                <div className="controls">
                  {[
                    "outage",
                    "restore",
                    "inject",
                    "replay",
                    "restart-worker",
                    "pause-broker",
                  ].map((k, i) => (
                    <button key={k} onClick={() => act(k)}>
                      {
                        [
                          "Disconnect for 60s",
                          "Restore link",
                          "Inject thermal spike",
                          "Replay latest batch",
                          "Restart worker",
                          "Pause MQTT intake",
                        ][i]
                      }
                    </button>
                  ))}
                </div>
                <p role="status">
                  {note ||
                    "Disconnect to buffer events locally. Restore to drain the queue in batches of 40."}
                </p>
                <p>
                  Observed · {s.pending} pending · {faults} warnings ·{" "}
                  {s.duplicates} duplicate receipts · {s.workerRestarts} worker
                  restarts · MQTT {s.brokerPaused ? "paused" : "enabled"}
                </p>
              </Panel>
              {queue}
              <Panel title="Outage log">
                {runs.map(([a, b, n]) => (
                  <p key={a}>
                    {stamp(a)} → {stamp(b)} · {fmt(n)} accepted at start
                  </p>
                ))}
                {!runs.length && <p>No recorded outages</p>}
              </Panel>
            </>
          )}
          {page === 6 &&
            (h.length ? <Playback history={h} /> : <p>Loading history…</p>)}
          {page === 7 && (
            <>
              <Panel title="Gateway health">
                <p>
                  {s.remote
                    ? "MQTT / SQLite / ASP.NET Core / PostgreSQL"
                    : "SQLite local mode"}{" "}
                  · {mode} · {(s.freeBytes / 1e9).toFixed(1)} GB free
                </p>
              </Panel>
              <Panel title="Rendering">
                <p>
                  {sessionStorage.getItem("frame") ??
                    "Open the digital twin to sample frame times."}
                </p>
              </Panel>
              <Panel title="Batch round trip · ms">{trend("uploadMs")}</Panel>
              <Panel title="Acknowledgments per batch">{trend("batch")}</Panel>
              {queue}
            </>
          )}
        </motion.div>
        <footer>
          NEXUS &nbsp; / &nbsp; Synthetic simulation &nbsp; · &nbsp; No physical
          equipment
        </footer>
      </main>
      {active && (
        <section className="drawer" aria-label="Machine details">
          <div className="heading">
            <h2>{id}</h2>
            <button aria-label="Close details" onClick={() => select("")}>
              <X />
            </button>
          </div>
          <p className={active.fault ? "red" : "green"}>
            ● {active.status} · {time(active.timestamp)} UTC
          </p>
          <div className="numbers">
            {Object.entries({
              "Temperature °C": active.temperature.toFixed(1),
              "Vibration mm/s": active.vibration.toFixed(2),
              RPM: active.rpm,
              "Power kW": active.powerKw.toFixed(2),
              "Runtime h": active.operatingHours.toFixed(2),
              Units: active.productionCount,
            }).map(([k, v]) => (
              <div key={k}>
                {k}
                <strong>{v}</strong>
              </div>
            ))}
          </div>
          <p>Temperature · °C</p>
          <Plot
            values={history.map((m) => +m.temperature.toFixed(1))}
            labels={history.map((m) => time(m.timestamp))}
          />
          <p>Warnings · {history.filter((m) => m.fault).length} readings</p>
          {history
            .filter((m) => m.fault)
            .slice(-3)
            .map((m) => (
              <p key={m.sequenceNumber}>
                {time(m.timestamp)} UTC · {m.temperature.toFixed(1)} °C
              </p>
            ))}
          <p>No maintenance recorded</p>
        </section>
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(
  <QueryClientProvider client={new QueryClient()}>
    <App />
  </QueryClientProvider>,
);
