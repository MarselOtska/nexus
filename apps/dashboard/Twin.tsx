import { Canvas, useFrame, useThree } from "@react-three/fiber";
import {
  OrbitControls,
  useGLTF,
  OrthographicCamera,
  PerformanceMonitor,
} from "@react-three/drei";
import {
  useRef,
  useState,
  useEffect,
  Suspense,
  Component,
  type ReactNode,
} from "react";
import { Vector3, Group, Mesh } from "three";
import {
  Grid2x2,
  Maximize,
  RotateCcw,
  Box,
  Tags,
  Warehouse,
} from "lucide-react";
import type { Sample } from "./src";
type Point = [number, number, number];
const pos: Record<string, Point> = {
  "arm-001": [-7, 5, -1],
  "arm-002": [7, 5, -1],
  "conveyor-001": [-11, 2, 2.5],
  "conveyor-002": [11, 2, 2.5],
  "cooling-001": [11.5, 4, -5],
  "packaging-001": [0, 5, 2.5],
  "compressor-001": [-12, 5, -5],
  "motor-001": [-5, 3, 7],
  "motor-002": [0, 3, 7],
  "motor-003": [5, 3, 7],
};
// Camera offsets for a 40 by 24 metre floor. The first is the reset view.
const views: Point[] = [
  [28, 24, 32],
  [0, 48, 0.05],
  [0, 7, 48],
];
type Props = { data: Sample[]; select: (id: string) => void; id: string };
function Part({
  m,
  select,
  labels,
  active,
}: {
  m: Sample;
  select: Props["select"];
  labels: boolean;
  active: boolean;
}) {
  const ref = useRef<Group>(null),
    fan = useRef<Mesh>(null),
    parcel = useRef<Group>(null);
  const [x, y, z] = pos[m.machineId];
  const color = m.fault ? "#fa647a" : active ? "#78a8ff" : "#43d9a3";
  const point = new Vector3(x, y + 0.8, z);
  useFrame(({ clock, camera, size }, dt) => {
    if (labels || active || m.fault) {
      const tag = document.getElementById("tag-" + m.machineId);
      if (tag) {
        point.set(x, y + 0.8, z).project(camera);
        tag.style.transform =
          "translate(-50%,-50%) translate(" +
          ((point.x + 1) * size.width) / 2 +
          "px," +
          ((1 - point.y) * size.height) / 2 +
          "px)";
        tag.style.visibility = point.z > 1 ? "hidden" : "visible";
      }
    }
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    if (ref.current)
      ref.current.rotation.y = Math.sin(clock.elapsedTime * 0.8 + x) * 0.32;
    if (fan.current) fan.current.rotation.x += (dt * m.rpm) / 300;
    if (parcel.current && m.status === "running")
      parcel.current.position.x =
        Math.sign(x) * 7 + ((clock.elapsedTime * 1.35) % 10) - 5;
  });
  const model = useGLTF("/factory.glb").nodes[m.machineId];
  return (
    <group
      onClick={(e) => {
        e.stopPropagation();
        select(m.machineId);
      }}
    >
      <primitive
        object={model}
        ref={m.machineId.startsWith("arm") ? ref : undefined}
      />
      {m.machineId.startsWith("motor") && (
        <mesh ref={fan} position={[x + 2.02, 1.35, z]}>
          <boxGeometry args={[0.09, 1.25, 0.18]} />
          <meshStandardMaterial color="#ffac46" />
        </mesh>
      )}
      {m.machineId.startsWith("conveyor") && (
        <group ref={parcel} position={[x, 1.8, z]}>
          <mesh>
            <boxGeometry args={[1.65, 1.2, 1.4]} />
            <meshStandardMaterial color="#bc9064" />
          </mesh>
          <mesh>
            <boxGeometry args={[0.19, 1.22, 1.42]} />
            <meshStandardMaterial color="#efd6a9" />
          </mesh>
        </group>
      )}
      <mesh position={[x, y, z]}>
        <sphereGeometry args={[0.17, 12, 8]} />
        <meshBasicMaterial color={color} />
      </mesh>
      {active && (
        <mesh rotation={[-Math.PI / 2, 0, 0]} position={[x, 0.055, z]}>
          <ringGeometry args={[2.45, 2.56, 48]} />
          <meshBasicMaterial color={color} />
        </mesh>
      )}
    </group>
  );
}
function World({
  data,
  id,
  select,
  labels,
  ortho,
  view,
}: { labels: boolean; ortho: boolean; view: number } & Props) {
  const { scene, nodes } = useGLTF("/factory.glb");
  const { camera, size } = useThree();
  const controls = useRef<React.ComponentRef<typeof OrbitControls>>(null);
  const dest = useRef<Vector3 | null>(null),
    target = useRef(new Vector3());
  useEffect(() => {
    scene.traverse((o) => {
      if (o instanceof Mesh) {
        o.castShadow = true;
        o.receiveShadow = true;
      }
    });
  }, [scene]);
  useEffect(() => {
    const p = pos[id];
    target.current = p ? new Vector3(p[0], 1, p[2]) : new Vector3(0, -1.7, 0);
    dest.current = target.current
      .clone()
      .add(
        p
          ? new Vector3(12, 12, 15)
          : new Vector3(...views[view]).multiplyScalar(
              Math.max(1.19, (1.66 * size.height) / size.width),
            ),
      );
  }, [camera, id, view, size.width, size.height]);
  const frames = useRef<number[]>([]);
  useFrame((_, dt) => {
    if (!document.hidden && dt > 0) {
      const samples = frames.current;
      samples.push(dt * 1000);
      if (samples.length === 120) {
        samples.sort((a, b) => a - b);
        try {
          sessionStorage.setItem(
            "frame",
            "Last 120 twin frames · p50 " +
              samples[59].toFixed(1) +
              " ms · p95 " +
              samples[113].toFixed(1) +
              " ms · p99 " +
              samples[118].toFixed(1) +
              " ms",
          );
        } catch {}
        samples.length = 0;
      }
    }
    if (!dest.current || !controls.current) return;
    const f = 1 - Math.exp(-dt * 5);
    camera.position.lerp(dest.current, f);
    controls.current.target.lerp(target.current, f);
    if (camera.position.distanceTo(dest.current) < 0.04) dest.current = null;
    controls.current.update();
  });
  return (
    <>
      {ortho && (
        <OrthographicCamera
          makeDefault
          position={[28, 24, 32]}
          zoom={Math.min(size.width / 49, size.height / 37)}
        />
      )}
      <hemisphereLight args={["#e2f1ff", "#92a5bd", 1.8]} />
      <directionalLight
        position={[5, 28, 12]}
        intensity={3.1}
        castShadow
        shadow-mapSize={[2048, 2048]}
        shadow-camera-left={-26}
        shadow-camera-right={26}
        shadow-camera-top={22}
        shadow-camera-bottom={-22}
        shadow-bias={-0.0002}
      />
      <directionalLight
        position={[-10, 9, -14]}
        intensity={2}
        color="#a6cfff"
      />
      <primitive object={nodes.structure} />
      {data.map((m) => (
        <Part
          key={m.machineId}
          m={m}
          active={id === m.machineId}
          select={select}
          labels={labels}
        />
      ))}
      <OrbitControls
        ref={controls}
        makeDefault
        minDistance={7}
        maxDistance={90}
        maxPolarAngle={1.49}
        onStart={() => (dest.current = null)}
      />
    </>
  );
}
class Boundary extends Component<{ children: ReactNode; fallback: ReactNode }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
const webgl = !!document.createElement("canvas").getContext("webgl2");
export default function Twin(p: Props) {
  const [ortho, set] = useState(false),
    [labels, toggle] = useState(false),
    [reset, key] = useState(0),
    [view, look] = useState(0),
    [dpr, scale] = useState(1.5);
  const show = (next: number) => {
    p.select("");
    look(next);
  };
  const fallback = (
    <div className="fallback">
      <p>Equipment view · WebGL unavailable</p>
      {p.data.map((m) => (
        <button key={m.machineId} onClick={() => p.select(m.machineId)}>
          {m.machineId} · {m.temperature.toFixed(1)} °C
        </button>
      ))}
    </div>
  );
  return (
    <section className="scene">
      <div className="tools">
        <button
          aria-label="Reset camera"
          onClick={() => {
            show(0);
            key(reset + 1);
          }}
        >
          <RotateCcw />
        </button>
        <button
          aria-label="Top view"
          aria-pressed={view === 1}
          onClick={() => show(1)}
        >
          <Grid2x2 />
        </button>
        <button
          aria-label="Side view"
          aria-pressed={view === 2}
          onClick={() => show(2)}
        >
          <Warehouse />
        </button>
        <button
          aria-label="Toggle projection"
          aria-pressed={ortho}
          onClick={() => set(!ortho)}
        >
          <Box />
        </button>
        <button
          aria-label="Toggle labels"
          aria-pressed={labels}
          onClick={() => toggle(!labels)}
        >
          <Tags />
        </button>
        <button
          aria-label="Fullscreen"
          onClick={(e) =>
            document.fullscreenElement
              ? document.exitFullscreen()
              : e.currentTarget.closest("section")?.requestFullscreen()
          }
        >
          <Maximize />
        </button>
      </div>
      <div className="caption">
        01 / {ortho ? "ORTHOGRAPHIC" : "PERSPECTIVE"} · 40 × 24 M
      </div>
      {webgl &&
        p.data
          .filter((m) => labels || m.fault || p.id === m.machineId)
          .map((m) => (
            <button
              key={m.machineId}
              id={"tag-" + m.machineId}
              className="tag"
              style={{ borderColor: m.fault ? "#fa647a" : "#43d9a3" }}
              onClick={() => p.select(m.machineId)}
            >
              {m.machineId} · {m.temperature.toFixed(0)} °C
            </button>
          ))}
      <Boundary fallback={fallback}>
        {webgl ? (
          <Canvas
            shadows
            dpr={Math.min(dpr, devicePixelRatio)}
            camera={{ position: [28, 24, 32], fov: 35 }}
            onPointerMissed={() => p.select("")}
          >
            <PerformanceMonitor
              onDecline={() => scale(1)}
              onIncline={() => scale(1.5)}
              flipflops={3}
              onFallback={() => scale(1)}
            >
              <Suspense fallback={null}>
                <World
                  key={reset}
                  {...p}
                  labels={labels}
                  ortho={ortho}
                  view={view}
                />
              </Suspense>
            </PerformanceMonitor>
          </Canvas>
        ) : (
          fallback
        )}
      </Boundary>
    </section>
  );
}
