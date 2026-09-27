"use client";

import { useEffect, useId, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode, type RefObject } from "react";

// Dependency-free chart primitives. Marks are drawn in pixel space from the measured container
// width so text never scales down on a phone. Every chart has one tab stop: the arrow keys move
// through the values and a live readout repeats what hover shows, and a data table sits under it.

function useWidth<T extends HTMLElement>(): [RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const element = ref.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    // The observer reports the initial size too, so no synchronous measurement is needed.
    const observer = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)));
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return [ref, width];
}

/** Rounded ticks (1-2-5 steps) covering 0..max. */
export function niceTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0, 1];
  const raw = max / count;
  const power = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 5, 10].map((factor) => factor * power).find((candidate) => candidate >= raw) ?? raw;
  const ticks: number[] = [];
  for (let value = 0; value < max + step * 0.999; value += step) ticks.push(Number(value.toFixed(6)));
  return ticks;
}

const tickFormat = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 });

/** A column path with a 4px rounded data end and a square baseline, growing up or down. */
function columnPath(center: number, width: number, base: number, end: number): string {
  const left = center - width / 2;
  const right = center + width / 2;
  const radius = Math.min(4, width / 2, Math.abs(end - base));
  if (end < base) {
    return `M${left},${base}V${end + radius}Q${left},${end} ${left + radius},${end}H${right - radius}Q${right},${end} ${right},${end + radius}V${base}Z`;
  }
  return `M${left},${base}V${end - radius}Q${left},${end} ${left + radius},${end}H${right - radius}Q${right},${end} ${right},${end - radius}V${base}Z`;
}

export type BandContext = { x: (index: number) => number; band: number; y: (value: number) => number; active: number | null; barWidth: number };

type BandChartProps = {
  label: string;
  summary: string;
  categories: string[];
  readouts: string[];
  domain: [number, number];
  ticks: number[];
  formatTick?: (value: number) => string;
  height?: number;
  children: (context: BandContext) => ReactNode;
};

/** Shared frame for per-category charts: axes, gridlines, hover/keyboard focus and readout. */
export function BandChart({ label, summary, categories, readouts, domain, ticks, formatTick, height = 200, children }: BandChartProps) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const [active, setActive] = useState<number | null>(null);
  const titleId = useId();
  const readoutId = useId();
  const count = categories.length;
  const margin = { top: 12, right: 10, bottom: 28, left: 42 };
  const plotWidth = Math.max(0, width - margin.left - margin.right);
  const plotHeight = height - margin.top - margin.bottom;
  const band = count ? plotWidth / count : 0;
  const barWidth = Math.max(2, Math.min(24, band - 4));
  const span = domain[1] - domain[0] || 1;
  const x = (index: number) => margin.left + band * (index + 0.5);
  const y = (value: number) => margin.top + plotHeight * (1 - (value - domain[0]) / span);
  const labelEvery = Math.max(1, Math.ceil(52 / Math.max(band, 1)));
  const format = formatTick ?? ((value: number) => tickFormat.format(value));

  const move = (event: KeyboardEvent<HTMLDivElement>) => {
    if (!count) return;
    const current = active ?? -1;
    let next: number | null = null;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") next = Math.min(count - 1, current + 1);
    else if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = Math.max(0, current < 0 ? 0 : current - 1);
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = count - 1;
    else if (event.key === "Escape") { setActive(null); return; }
    if (next !== null) { event.preventDefault(); setActive(next); }
  };
  const hover = (event: MouseEvent<SVGSVGElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    const index = Math.floor((event.clientX - box.left - margin.left) / (band || 1));
    setActive(index >= 0 && index < count ? index : null);
  };

  return (
    <div className="an-chart">
      <p className="an-readout" id={readoutId} aria-live="polite">
        {active !== null && readouts[active] ? readouts[active] : "Hover, or focus and use the arrow keys, to read values."}
      </p>
      <div
        ref={ref}
        className="an-plot"
        tabIndex={0}
        role="group"
        aria-label={`${label}. Use the left and right arrow keys to read each value.`}
        aria-describedby={readoutId}
        onKeyDown={move}
        onBlur={() => setActive(null)}
      >
        {width > 0 && (
          <svg width={width} height={height} role="img" aria-labelledby={titleId} onMouseMove={hover} onMouseLeave={() => setActive(null)}>
            <title id={titleId}>{`${label}. ${summary}`}</title>
            {ticks.map((tick) => (
              <g key={tick}>
                <line className={tick === 0 ? "an-axis" : "an-grid"} x1={margin.left} x2={width - margin.right} y1={y(tick)} y2={y(tick)} />
                <text className="an-tick" x={margin.left - 6} y={y(tick)} dy="0.32em" textAnchor="end">{format(tick)}</text>
              </g>
            ))}
            {active !== null && <rect className="an-hover-band" x={margin.left + band * active} y={margin.top} width={band} height={plotHeight} />}
            {children({ x, band, y, active, barWidth })}
            {categories.map((category, index) => index % labelEvery === 0 ? (
              <text key={index} className="an-tick" x={x(index)} y={height - 8} textAnchor="middle">{category}</text>
            ) : null)}
          </svg>
        )}
      </div>
    </div>
  );
}

export type ColumnPoint = { label: string; value: number | null; readout: string };

/** One series of columns. Null values are drawn as a short gray tick on the baseline ("not recorded"). */
export function ColumnChart({ label, summary, points, tone = "primary", height, formatTick, domainMax }: {
  label: string; summary: string; points: ColumnPoint[]; tone?: "primary" | "muted"; height?: number;
  formatTick?: (value: number) => string; domainMax?: number;
}) {
  const max = domainMax ?? Math.max(0, ...points.map((point) => point.value ?? 0));
  const ticks = niceTicks(max);
  return (
    <BandChart
      label={label} summary={summary} height={height} formatTick={formatTick}
      categories={points.map((point) => point.label)} readouts={points.map((point) => point.readout)}
      domain={[0, ticks[ticks.length - 1]]} ticks={ticks}
    >
      {({ x, y, barWidth, active }) => points.map((point, index) => point.value === null ? (
        <line key={index} className="an-missing" x1={x(index) - 4} x2={x(index) + 4} y1={y(0) - 3} y2={y(0) - 3} />
      ) : point.value > 0 ? (
        <path key={index} className={`an-mark ${tone}${active === index ? " active" : ""}`} d={columnPath(x(index), barWidth, y(0), y(point.value))} />
      ) : null)}
    </BandChart>
  );
}

export type MirrorPoint = { label: string; up: number; down: number; readout: string };

/** Two measures of the same unit around one baseline: the first grows up, the second down. */
export function MirrorChart({ label, summary, points, height = 220 }: { label: string; summary: string; points: MirrorPoint[]; height?: number }) {
  const max = Math.max(1, ...points.map((point) => Math.max(point.up, point.down)));
  const half = niceTicks(max, 2);
  const top = half[half.length - 1];
  const ticks = [...half.slice(1).map((tick) => -tick).reverse(), ...half];
  return (
    <BandChart
      label={label} summary={summary} height={height} formatTick={(value) => tickFormat.format(Math.abs(value))}
      categories={points.map((point) => point.label)} readouts={points.map((point) => point.readout)}
      domain={[-top, top]} ticks={ticks}
    >
      {({ x, y, barWidth, active }) => points.map((point, index) => (
        <g key={index} className={active === index ? "active" : undefined}>
          {point.up > 0 && <path className="an-mark primary" d={columnPath(x(index), barWidth, y(0) - 1, y(point.up))} />}
          {point.down > 0 && <path className="an-mark muted" d={columnPath(x(index), barWidth, y(0) + 1, y(-point.down))} />}
        </g>
      ))}
    </BandChart>
  );
}

export type LineSeries = { name: string; values: (number | null)[]; tone: "primary" | "muted"; marker: "circle" | "square" };

/** Up to two series on one shared axis. A null breaks the line instead of being drawn as zero. */
export function LineChart({ label, summary, categories, readouts, series, domain, formatTick }: {
  label: string; summary: string; categories: string[]; readouts: string[]; series: LineSeries[];
  domain: [number, number]; formatTick?: (value: number) => string;
}) {
  const ticks = niceTicks(domain[1]);
  return (
    <BandChart label={label} summary={summary} categories={categories} readouts={readouts} domain={[domain[0], ticks[ticks.length - 1]]} ticks={ticks} formatTick={formatTick}>
      {({ x, y, active }) => series.map((line) => {
        const segments: string[] = [];
        let current = "";
        line.values.forEach((value, index) => {
          if (value === null) { if (current) segments.push(current); current = ""; return; }
          current += `${current ? "L" : "M"}${x(index)},${y(value)}`;
        });
        if (current) segments.push(current);
        return (
          <g key={line.name}>
            {segments.map((segment, index) => <path key={index} className={`an-line ${line.tone}`} d={segment} />)}
            {line.values.map((value, index) => value === null ? null : line.marker === "circle" ? (
              <circle key={index} className={`an-dot ${line.tone}`} cx={x(index)} cy={y(value)} r={active === index ? 5.5 : 4} />
            ) : (
              <rect key={index} className={`an-dot ${line.tone}`} x={x(index) - (active === index ? 5 : 4)} y={y(value) - (active === index ? 5 : 4)} width={active === index ? 10 : 8} height={active === index ? 10 : 8} rx={1} />
            ))}
          </g>
        );
      })}
    </BandChart>
  );
}

/** Legend keys for charts with two series; the swatch shape repeats the marker so identity is not colour alone. */
export function Legend({ entries }: { entries: { label: string; tone: "primary" | "muted"; shape: "circle" | "square" | "bar" }[] }) {
  return (
    <ul className="an-legend">
      {entries.map((entry) => (
        <li key={entry.label}><span className={`an-key ${entry.tone} ${entry.shape}`} aria-hidden="true" />{entry.label}</li>
      ))}
    </ul>
  );
}

export type BarRow = { key: string; label: ReactNode; value: number; display: string; detail?: ReactNode };

/** Horizontal bars in HTML so long labels wrap. Values are printed, so nothing is read from length alone. */
export function HBars({ label, rows, max }: { label: string; rows: BarRow[]; max?: number }) {
  const top = max ?? Math.max(0, ...rows.map((row) => row.value));
  return (
    <ul className="an-hbars" aria-label={label}>
      {rows.map((row) => (
        <li key={row.key}>
          <span className="an-hbar-label">{row.label}</span>
          <span className="an-hbar-track" aria-hidden="true">
            {row.value > 0 && <span className="an-hbar-fill" style={{ width: `${top > 0 ? Math.max(1, (row.value / top) * 100) : 0}%` }} />}
          </span>
          <span className="an-hbar-value">{row.display}</span>
          {row.detail && <span className="an-hbar-detail">{row.detail}</span>}
        </li>
      ))}
    </ul>
  );
}

/** Collapsible table twin for a chart: the accessible, exact version of what is drawn. */
export function DataTable({ caption, headers, rows }: { caption: string; headers: string[]; rows: ReactNode[][] }) {
  return (
    <details className="an-table">
      <summary>Show data table</summary>
      <div className="table-wrap">
        <table>
          <caption className="an-sr">{caption}</caption>
          <thead><tr>{headers.map((header) => <th key={header} scope="col">{header}</th>)}</tr></thead>
          <tbody>{rows.map((row, index) => <tr key={index}>{row.map((cell, column) => <td key={column}>{cell}</td>)}</tr>)}</tbody>
        </table>
      </div>
    </details>
  );
}
