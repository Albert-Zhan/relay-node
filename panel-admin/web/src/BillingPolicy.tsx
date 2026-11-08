import { useEffect, useState, type FormEvent } from "react";
import { api } from "./api";
import { userApi } from "./portal-api";
import { Field } from "./FormField";
import { CommerceDialog, CommerceError } from "./CommerceShared";
import { errorText, when } from "./commerce-api";
import "./activity.css";

type Period = {
  days: number[];
  start_minute: number;
  end_minute: number;
  rate_millis: number;
};
type Policy = {
  id: number;
  base_rate_millis: number;
  timezone: string;
  periods: Period[];
  effective_at: string;
};
type Segment = {
  start_minute: number;
  end_minute: number;
  rate_millis: number;
};
type RateDay = { weekday: number; segments: Segment[] };
type View = { policy: Policy; curve: RateDay[]; current_rate_millis: number };
type Draft = { days: number[]; start: string; end: string; rate: string };
const weekdays = [
  [1, "周一"],
  [2, "周二"],
  [3, "周三"],
  [4, "周四"],
  [5, "周五"],
  [6, "周六"],
  [0, "周日"],
] as const;
const clock = (minute: number) =>
  `${Math.floor(minute / 60)
    .toString()
    .padStart(2, "0")}:${(minute % 60).toString().padStart(2, "0")}`;
function minute(value: string, end = false) {
  if (end && value === "24:00") return 1440;
  if (!/^([01]\d|2[0-3]):[0-5]\d$/.test(value))
    throw new Error("时段请输入 HH:mm，结束时间可为 24:00");
  const [h, m] = value.split(":").map(Number);
  return h * 60 + m;
}
function rate(value: string) {
  if (!/^\d+(\.\d{1,3})?$/.test(value)) throw new Error("倍率最多保留三位小数");
  const n = Math.round(Number(value) * 1000);
  if (n < 1 || n > 100000) throw new Error("倍率范围为 0.001–100");
  return n;
}
function preview(base: number, periods: Period[], day: number): Segment[] {
  const values = Array<number>(1440).fill(base);
  for (const p of periods)
    if (p.days.includes(day))
      for (let i = p.start_minute; i < p.end_minute; i++)
        values[i] = p.rate_millis;
  const segments: Segment[] = [];
  let start = 0;
  for (let i = 1; i <= 1440; i++)
    if (i === 1440 || values[i] !== values[start]) {
      segments.push({
        start_minute: start,
        end_minute: i,
        rate_millis: values[start],
      });
      start = i;
    }
  return segments;
}
export function RateCurve({
  days,
  timezone,
}: {
  days: RateDay[];
  timezone: string;
}) {
  const [day, setDay] = useState(1),
    segments = days.find((d) => d.weekday === day)?.segments || [],
    max = Math.max(1000, ...segments.map((p) => p.rate_millis));
  const x = (m: number) => 60 + (m / 1440) * 630,
    y = (r: number) => 205 - (r / max) * 170;
  const points = segments
    .flatMap((p) => [
      `${x(p.start_minute)},${y(p.rate_millis)}`,
      `${x(p.end_minute)},${y(p.rate_millis)}`,
    ])
    .join(" ");
  return (
    <section className="billing-stack">
      <div className="billing-toolbar">
        <h3>每周倍率曲线</h3>
        <Field label="倍率曲线星期">
          <select value={day} onChange={(e) => setDay(Number(e.target.value))}>
            {weekdays.map(([id, label]) => (
              <option key={id} value={id}>
                {label}
              </option>
            ))}
          </select>
        </Field>
      </div>
      <p className="billing-note">
        按 {timezone} 当地钟表时间；开始时刻包含、结束时刻不包含。
      </p>
      <svg
        className="billing-rate-chart"
        viewBox="0 0 720 250"
        role="img"
        aria-label={`${weekdays.find(([id]) => id === day)?.[1]}计费倍率曲线`}
      >
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line
              x1="60"
              y1={y(max * f)}
              x2="690"
              y2={y(max * f)}
              stroke="#e8edf4"
            />
            <text
              x="52"
              y={y(max * f) + 4}
              textAnchor="end"
              fill="#71809b"
              fontSize="12"
            >
              {((max * f) / 1000).toFixed(3)}×
            </text>
          </g>
        ))}
        {[0, 360, 720, 1080, 1440].map((m) => (
          <text
            key={m}
            x={x(m)}
            y="232"
            textAnchor="middle"
            fill="#71809b"
            fontSize="12"
          >
            {clock(m)}
          </text>
        ))}
        <polyline
          points={points}
          fill="none"
          stroke="#4f67ff"
          strokeWidth="3"
        />
      </svg>
      <div className="table-scroll">
        <table className="billing-table">
          <thead>
            <tr>
              <th>当地时段</th>
              <th>计费倍率</th>
            </tr>
          </thead>
          <tbody>
            {segments.map((s) => (
              <tr key={s.start_minute}>
                <td>
                  {clock(s.start_minute)}–{clock(s.end_minute)}
                </td>
                <td>{s.rate_millis / 1000}×</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}
export function BillingPolicyDialog({
  node,
  close,
  saved,
  userMode = false,
}: {
  node: { id: number; name: string };
  close: () => void;
  saved?: () => void;
  userMode?: boolean;
}) {
  const [data, setData] = useState<View | null>(null),
    [history, setHistory] = useState<Policy[]>([]),
    [error, setError] = useState(""),
    [base, setBase] = useState("1"),
    [zone, setZone] = useState("UTC"),
    [periods, setPeriods] = useState<Draft[]>([]),
    [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    (userMode ? userApi : api)<View>(`/nodes/${node.id}/billing-policy`)
      .then((v) => {
        if (live) {
          setData(v);
          setBase(String(v.policy.base_rate_millis / 1000));
          setZone(v.policy.timezone);
          setPeriods(
            v.policy.periods.map((p) => ({
              days: p.days,
              start: clock(p.start_minute),
              end: clock(p.end_minute),
              rate: String(p.rate_millis / 1000),
            })),
          );
        }
      })
      .catch((e) => {
        if (live) setError(errorText(e));
      });
    if (!userMode)
      api<{ items: Policy[] }>(`/nodes/${node.id}/billing-history`)
        .then((v) => {
          if (live) setHistory(v.items);
        })
        .catch(() => {});
    return () => {
      live = false;
    };
  }, [node.id, userMode]);
  function draftPeriods(): Period[] {
    return periods.map((p) => ({
      days: p.days,
      start_minute: minute(p.start),
      end_minute: minute(p.end, true),
      rate_millis: rate(p.rate),
    }));
  }
  let curve = data?.curve || [];
  if (!userMode) {
    try {
      const p = draftPeriods(),
        b = rate(base);
      if (p.every((r) => r.start_minute < r.end_minute))
        curve = Array.from({ length: 7 }, (_, d) => ({
          weekday: d,
          segments: preview(b, p, d),
        }));
    } catch {
      /* Keep the saved curve until the draft is valid. */
    }
  }
  function update(index: number, value: Partial<Draft>) {
    setPeriods((v) => v.map((p, i) => (i === index ? { ...p, ...value } : p)));
  }
  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!data) return;
    setBusy(true);
    setError("");
    try {
      await api(`/nodes/${node.id}/billing-policy`, "PUT", {
        id: data.policy.id,
        base_rate_millis: rate(base),
        timezone: zone.trim(),
        periods: draftPeriods(),
      });
      saved?.();
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <CommerceDialog
      title={`${node.name} · 计费策略`}
      close={() => {
        if (!busy) close();
      }}
    >
      <div className="modal-body billing-stack">
        <CommerceError error={error} />
        {!data && !error && <p>正在读取计费策略…</p>}
        {data && (
          <>
            <p className="notice">
              当前 {data.current_rate_millis / 1000}× · 基础{" "}
              {data.policy.base_rate_millis / 1000}
              ×。倍率只影响用户配额计费，节点总流量记录原始字节。
            </p>
            {!userMode && (
              <form
                id="billing-policy"
                className="billing-stack"
                onSubmit={submit}
              >
                <div className="form-grid">
                  <Field label="基础计费倍率">
                    <input
                      required
                      inputMode="decimal"
                      value={base}
                      onChange={(e) => setBase(e.target.value)}
                    />
                  </Field>
                  <Field label="计费时区">
                    <input
                      required
                      maxLength={64}
                      value={zone}
                      onChange={(e) => setZone(e.target.value)}
                      placeholder="UTC 或 Asia/Shanghai"
                    />
                  </Field>
                </div>
                <p className="billing-note">
                  未覆盖时段使用基础倍率。时区采用 IANA
                  名称；跨午夜请拆为两个时段，同一天的时段不能重叠。
                </p>
                {periods.map((p, i) => (
                  <fieldset className="activity-period" key={i}>
                    <legend>倍率时段 {i + 1}</legend>
                    <div className="activity-weekdays">
                      {weekdays.map(([id, label]) => (
                        <label key={id}>
                          <input
                            type="checkbox"
                            checked={p.days.includes(id)}
                            onChange={(e) =>
                              update(i, {
                                days: e.target.checked
                                  ? [...p.days, id]
                                  : p.days.filter((d) => d !== id),
                              })
                            }
                          />
                          {label}
                        </label>
                      ))}
                    </div>
                    <div className="form-grid">
                      <Field label={`时段 ${i + 1} 开始时间`}>
                        <input
                          required
                          value={p.start}
                          onChange={(e) => update(i, { start: e.target.value })}
                          placeholder="00:00"
                        />
                      </Field>
                      <Field label={`时段 ${i + 1} 结束时间`}>
                        <input
                          required
                          value={p.end}
                          onChange={(e) => update(i, { end: e.target.value })}
                          placeholder="24:00"
                        />
                      </Field>
                      <Field label={`时段 ${i + 1} 倍率`}>
                        <input
                          required
                          inputMode="decimal"
                          value={p.rate}
                          onChange={(e) => update(i, { rate: e.target.value })}
                        />
                      </Field>
                    </div>
                    <button
                      type="button"
                      className="button"
                      onClick={() =>
                        setPeriods((v) => v.filter((_, n) => n !== i))
                      }
                    >
                      删除时段 {i + 1}
                    </button>
                  </fieldset>
                ))}
                <button
                  type="button"
                  className="button"
                  disabled={periods.length >= 64}
                  onClick={() =>
                    setPeriods((v) => [
                      ...v,
                      {
                        days: [0, 1, 2, 3, 4, 5, 6],
                        start: "00:00",
                        end: "08:00",
                        rate: "0.5",
                      },
                    ])
                  }
                >
                  添加倍率时段
                </button>
                <p className="notice">
                  保存后新策略从当前时间生效，已确认的流量不重新计费。升级后的节点按持久化批次采集时间选择历史策略；旧节点按首次接收时间计费。
                </p>
              </form>
            )}
            <RateCurve
              days={curve}
              timezone={userMode ? data.policy.timezone : zone}
            />
            {!userMode && history.length > 0 && (
              <section>
                <h3>最近策略版本</h3>
                <div className="table-scroll">
                  <table className="billing-table">
                    <thead>
                      <tr>
                        <th>版本</th>
                        <th>生效时间</th>
                        <th>基础倍率</th>
                        <th>时区 / 时段</th>
                      </tr>
                    </thead>
                    <tbody>
                      {history.map((p) => (
                        <tr key={p.id}>
                          <td>#{p.id}</td>
                          <td>{when(p.effective_at)}</td>
                          <td>{p.base_rate_millis / 1000}×</td>
                          <td>
                            {p.timezone} · {p.periods.length} 个时段
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>
            )}
          </>
        )}
      </div>
      {!userMode && data && (
        <div className="modal-actions">
          <button
            form="billing-policy"
            className="button primary"
            disabled={busy}
          >
            {busy ? "正在保存…" : "保存计费策略"}
          </button>
        </div>
      )}
    </CommerceDialog>
  );
}
