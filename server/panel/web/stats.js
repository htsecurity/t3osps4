// The page asks for the last five minutes every two seconds, and draws them. As in the first page of the
// panel, a console that does not answer has no numbers: old ones are hidden, not shown as if they were live.
// A measure that failed is null. It says so in words, and its line breaks: nothing fills the gap.

import { byId, durationText, fill, language, setText, text } from "/assets/words.js";

const POLL_MS = 2000;
const REQUEST_TIMEOUT_MS = 4000;
const FAILURES_UNTIL_LOST = 2;
const FRESH_FOR_MS = 15000;
const PROGRAMS_SHOWN = 8;
const MISSED_POINTS = 3; // a longer silence between two points is a gap
const CLOCK_JITTER_MS = 2000;

const KILO = 1000; // disks and networks, as in their boxes
const KIB = 1024; // memory
const SVG = "http://www.w3.org/2000/svg";

const number = (value, decimals = 0) =>
  value.toLocaleString(language, { minimumFractionDigits: decimals, maximumFractionDigits: decimals });

// "61 %" or "61%", as each language writes it: [number, unit].
function percentParts(value, decimals = 0) {
  const format = new Intl.NumberFormat(language, { style: "percent", minimumFractionDigits: decimals, maximumFractionDigits: decimals });
  const parts = format.formatToParts(value / 100);
  const unit = parts.findIndex((part) => part.type === "percentSign");
  const join = (list) => list.map((part) => part.value).join("");
  return [join(parts.slice(0, unit)), join(parts.slice(unit))];
}
const degreeParts = (value) => [number(value), " °C"];
const percent = (value) => percentParts(value).join("");
const degrees = (value) => degreeParts(value).join("");

function bytes(value, base) {
  const units = ["B", base === KILO ? "kB" : "KB", "MB", "GB", "TB"];
  let step = 0;
  let amount = value;
  while (amount >= base && step < units.length - 1) {
    amount /= base;
    step += 1;
  }
  return `${number(amount, step > 1 && amount < 100 && !Number.isInteger(amount) ? 1 : 0)} ${units[step]}`;
}
const rate = (value) => `${bytes(value, KILO)}/s`;
const orNot = (format, value) => (value === null ? text.notAvailable : format(value));

const NETWORK = [["down", text.down], ["up", text.up]];
const DISK = [["read", text.read], ["write", text.write]];
const CHARTS = {
  cpu: { lines: [["cpu"]], format: percent, top: 100 },
  gpu: { lines: [["gpu"]], format: percent, top: 100 },
  temperature: { lines: [["temperature"]], format: degrees, top: 100 },
  memory: { lines: [["memory"]], format: percent, top: 100 },
  network: { lines: NETWORK, format: rate },
  disk: { lines: DISK, format: rate },
};
const LEAST_TOP = 100 * KILO; // so that almost nothing does not look like a lot

let data = null;
let startedAt = 0; // when the panel started, in the clock of this browser
let timer = 0;
let turn = 0; // answers from an earlier turn are ignored
let failures = 0;
let lastAnswerAt = 0;
let sort = "cpu";

// Small pieces

function make(tag, className = "", words = "") {
  const element = document.createElement(tag);
  if (className) element.className = className;
  if (words) element.textContent = words;
  return element;
}

function shape(tag, attributes) {
  const element = document.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, value);
  return element;
}

function key(second) {
  const mark = make("i", "key");
  mark.toggleAttribute("data-second", second);
  return mark;
}

function showFigure(id, value, parts) {
  const figure = byId(id);
  figure.toggleAttribute("data-words", value === null);
  figure.toggleAttribute("data-long", Math.round(value) > 99);
  if (value === null) {
    figure.replaceChildren(make("span", "", data.history.length ? text.notAvailable : text.measuring));
    return;
  }
  const [amount, unit] = parts(value);
  figure.replaceChildren(amount.trim(), make("small", "", unit.trim())); // the space is in the styles
}

function showMeter(id, words, share) {
  const meter = byId(id);
  setText(meter.querySelector(".hint"), words);
  const bar = meter.querySelector(".bar");
  bar.hidden = share === null;
  if (share !== null) bar.firstElementChild.style.width = `${Math.min(100, 100 * share)}%`;
}

function showAmount(id, amount, base) {
  if (!amount) showMeter(id, data.history.length ? text.notAvailable : text.measuring, null);
  else if (amount.total === 0) showMeter(id, text.none, null);
  else showMeter(id, fill(text.used, { used: bytes(amount.used, base), total: bytes(amount.total, base) }), amount.used / amount.total);
}
const usedOf = (usage) => usage && { used: usage.total - usage.free, total: usage.total };

// Charts

const clockTime = (point) => new Date(startedAt + point.t * 1000).toLocaleTimeString(language);

// 1, 2 or 5 and zeros: a scale that does not move with every measure.
function topOf(chart, points) {
  if (chart.top) return chart.top;
  const highest = Math.max(LEAST_TOP, ...points.flatMap((point) => chart.lines.map(([name]) => point[name] ?? 0)));
  const zeros = 10 ** Math.floor(Math.log10(highest));
  return [1, 2, 5, 10].map((step) => step * zeros).find((top) => top >= highest);
}

// The points that go together. A null, or a silence, ends a run.
function runsOf(points, name) {
  const runs = [];
  let previous = null;
  for (const point of points) {
    if (point[name] === null) {
      previous = null;
      continue;
    }
    if (!previous || point.t - previous.t > MISSED_POINTS * data.interval) runs.push([]);
    runs.at(-1).push(point);
    previous = point;
  }
  return runs;
}

function draw(chart) {
  const { box, format, lines } = chart;
  const points = data.history.filter((point) => point.t >= data.at - data.span);
  const empty = data.history.length > 0 && !points.some((point) => lines.some(([name]) => point[name] !== null));
  box.hidden = empty;
  box.nextElementSibling.hidden = empty;
  const width = box.clientWidth;
  const height = box.clientHeight;
  if (empty || !width) return;

  const top = topOf(chart, points);
  const x = (point) => width - ((data.at - point.t) / data.span) * width;
  const y = (value) => height - Math.min(1, value / top) * height;
  const at = (point, name) => `${x(point).toFixed(1)} ${y(point[name]).toFixed(1)}`;
  const shapes = [0, 0.5, 1].map((part) => shape("line", { x1: 0, x2: width, y1: height * part, y2: height * part }));
  lines.forEach(([name], index) => {
    for (const run of runsOf(points, name)) {
      const path = `M${run.map((point) => at(point, name)).join("L")}`;
      if (lines.length === 1) {
        shapes.push(shape("path", { class: "area", d: `${path}L${x(run.at(-1)).toFixed(1)} ${height}L${x(run[0]).toFixed(1)} ${height}Z` }));
      }
      // A run of one point is still a point: the round ends of a line without length draw it.
      const stroke = shape("path", { class: "stroke", d: run.length === 1 ? `${path}h0.01` : path });
      stroke.toggleAttribute("data-second", index > 0);
      shapes.push(stroke);
    }
  });
  chart.svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
  setText(chart.topLabel, format(top));

  const marked = chart.marked === null ? null : nearest(points, chart.marked);
  chart.marked = marked?.t ?? null;
  chart.tip.hidden = !marked;
  if (marked) {
    shapes.push(shape("line", { class: "mark", x1: x(marked), x2: x(marked), y1: 0, y2: height }));
    lines.forEach(([name], index) => {
      if (marked[name] === null) return;
      const dot = shape("circle", { class: "dot", cx: x(marked), cy: y(marked[name]), r: 5 });
      dot.toggleAttribute("data-second", index > 0);
      shapes.push(dot);
    });
    showTip(chart, marked, x(marked), width);
  }
  chart.svg.replaceChildren(...shapes);
  tellSlider(chart, points, marked);
}

const nearest = (points, t) =>
  points.reduce((best, point) => (best && Math.abs(best.t - t) <= Math.abs(point.t - t) ? best : point), null);

function showTip(chart, point, left, width) {
  const { tip, format, lines } = chart;
  tip.replaceChildren(make("span", "hint", clockTime(point)), ...lines.map(([name, words], index) => {
    const row = make("p");
    if (words) row.append(key(index > 0));
    row.append(make("strong", "", orNot(format, point[name])));
    if (words) row.append(make("span", "hint", words));
    return row;
  }));
  const free = width - tip.offsetWidth;
  const wanted = left + 12 > free ? left - tip.offsetWidth - 12 : left + 12;
  tip.style.left = `${Math.max(0, Math.min(free, wanted))}px`;
}

// For whoever does not see the chart. With a mark, these words stay the same while the line moves on, until the
// measure is too old for the chart.
function tellSlider({ box, format, lines }, points, marked) {
  const point = marked ?? points.at(-1);
  if (!point) return;
  const values = lines.map(([name, words]) => [words, orNot(format, point[name])].filter(Boolean).join(" "));
  const told = { valuemin: 0, valuemax: points.length - 1, valuenow: points.indexOf(point), valuetext: `${clockTime(point)}: ${values.join(", ")}` };
  for (const [name, value] of Object.entries(told)) box.setAttribute(`aria-${name}`, value);
}

function mark(chart, t) {
  chart.marked = t;
  if (data) draw(chart);
}

const KEYS = { ArrowLeft: -1, ArrowDown: -1, ArrowRight: 1, ArrowUp: 1, PageDown: -15, PageUp: 15, Home: -Infinity, End: Infinity };

function moveMark(event, chart) {
  const step = KEYS[event.key];
  if (!step || !data?.history.length) return;
  event.preventDefault();
  const points = data.history.filter((point) => point.t >= data.at - data.span);
  if (!points.length) return;
  const from = chart.marked === null ? points.length - 1 : points.indexOf(nearest(points, chart.marked));
  mark(chart, points[Math.max(0, Math.min(points.length - 1, from + step))].t);
}

function prepare(box) {
  const chart = CHARTS[box.dataset.chart];
  Object.assign(chart, { box, marked: null, svg: shape("svg", { "aria-hidden": "true" }), topLabel: make("span", "chart-top"), tip: make("div", "tip") });
  chart.tip.hidden = true;
  chart.topLabel.setAttribute("aria-hidden", "true");
  chart.tip.setAttribute("aria-hidden", "true"); // the slider says it already
  box.append(chart.svg, chart.topLabel, chart.tip);
  const point = (event) => {
    if (!data) return;
    const { left, width } = box.getBoundingClientRect();
    mark(chart, data.at - (1 - (event.clientX - left) / width) * data.span);
  };
  box.addEventListener("pointerdown", point);
  box.addEventListener("pointermove", point);
  // A finger that leaves was a tap, and its mark stays until another one touches elsewhere. The path of the
  // event still has the chart, and the shape under the finger does not: draw() has already replaced it.
  box.addEventListener("pointerleave", (event) => { if (event.pointerType === "mouse") mark(chart, null); });
  box.addEventListener("pointercancel", () => mark(chart, null)); // the finger was moving the page
  document.addEventListener("pointerdown", (event) => { if (!event.composedPath().includes(box)) mark(chart, null); });
  // Only for the keyboard: the browser also gives the focus back when somebody returns from another app.
  box.addEventListener("focus", () => {
    if (box.matches(":focus-visible") && chart.marked === null && data?.history.length) mark(chart, data.at);
  });
  box.addEventListener("blur", () => mark(chart, null));
  box.addEventListener("keydown", (event) => moveMark(event, chart));
}

// The rest of the page

function showLegend(id, lines) {
  byId(id).replaceChildren(...lines.map(([name, words], index) => {
    const item = make("li");
    const value = data.now ? orNot(rate, data.now[name]) : data.history.length ? text.notAvailable : text.measuring;
    item.append(key(index > 0), make("span", "hint", words), make("strong", "", value));
    return item;
  }));
}

function showCores({ cores, clock_mhz: mhz }) {
  const count = cores?.length;
  const speed = mhz === null ? null : number(mhz / 1000, 1);
  setText(byId("cpu-note"), !count ? "" : fill(speed === null ? text.coreCount : text.coresAt, { n: count, speed }));
  byId("cores").hidden = !cores;
  byId("cores-problem").hidden = Boolean(cores);
  if (!cores) {
    setText(byId("cores-problem"), data.history.length ? text.notAvailable : text.measuring);
    return;
  }
  byId("cores").replaceChildren(...cores.map((load, index) => {
    const item = make("li");
    const bar = item.appendChild(make("div"));
    bar.appendChild(make("i")).style.height = `${load}%`;
    item.append(make("span", "unseen", `${fill(text.core, { n: index + 1 })} `), number(load));
    return item;
  }));
}

function showPrograms(programs) {
  const body = byId("programs");
  if (!programs?.length) {
    const cell = make("td", "hint", programs ? text.measuring : text.notAvailable);
    cell.colSpan = 3;
    body.replaceChildren(make("tr"));
    body.firstElementChild.append(cell);
    return;
  }
  const sorted = [...programs].sort((a, b) => b[sort] - a[sort]).slice(0, PROGRAMS_SHOWN);
  body.replaceChildren(...sorted.map(({ name, cpu, memory, count }) => {
    const row = make("tr");
    const title = make("td");
    title.append(make("bdi", "", name));
    if (count > 1) title.append(" ", make("span", "hint", `×${number(count)}`));
    row.append(title, make("td", "", percentParts(cpu, 1).join("")), make("td", "", bytes(memory, KIB)));
    return row;
  }));
}

const TEMPERATURE_WORDS = { good: text.temperatureGood, low: text.temperatureLow, bad: text.temperatureBad };

function showTemperature(temperature) {
  const note = byId("temperature-note");
  note.dataset.level = temperature?.level ?? "unknown";
  setText(note, temperature ? TEMPERATURE_WORDS[temperature.level] : "");
}

function render() {
  const { now, memory, uptime_seconds: uptime } = data;
  showFigure("cpu", now?.cpu ?? null, percentParts);
  showFigure("gpu", now?.gpu ?? null, percentParts);
  showFigure("temperature", now?.temperature ?? null, degreeParts);
  showFigure("memory", now?.memory ?? null, percentParts);
  showTemperature(data.temperature);
  showCores(data);
  showAmount("memory-used", usedOf(memory), KIB);
  showAmount("gpu-memory", data.gpu_memory, KIB);
  showAmount("swap", data.swap, KIB);
  showAmount("disk-space", data.disk, KILO);
  showLegend("network-legend", NETWORK);
  showLegend("disk-legend", DISK);
  showPrograms(data.programs);
  setText(byId("uptime"), uptime === null ? "" : fill(text.onFor, { time: durationText(uptime) }));
  for (const chart of Object.values(CHARTS)) {
    // A mark goes away with its measure. The one of the keyboard stays at the edge, or Home would lose its place.
    const gone = chart.marked !== null && chart.marked < data.at - data.span;
    if (gone && !chart.box.matches(":focus-visible")) chart.marked = null;
    draw(chart);
  }
}

// What there is to see: loading, live or lost

function show(view, title = "", lead = "") {
  const notice = byId("notice");
  document.body.dataset.view = view;
  byId("readings").hidden = view !== "live";
  byId("retry").hidden = view !== "lost";
  if (view !== "live") setText(byId("uptime"), "");
  if (notice.textContent === title + lead) return;
  notice.replaceChildren(...(title ? [make("h2", "", title), make("p", "", lead)] : []));
}

function showLost() {
  if (navigator.onLine) show("lost", text.lostTitle, text.lostLead);
  else show("lost", text.offlineTitle, text.offlineLead);
}

async function ask() {
  const response = await fetch("/api/stats", { signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS) });
  if (response.status === 401) location.replace("/login"); // the session is over
  if (!response.ok) throw new Error(`stats: ${response.status}`);
  return response.json();
}

async function refresh() {
  clearTimeout(timer);
  const mine = ++turn;
  let answer = null;
  try {
    answer = await ask();
  } catch (error) {
    console.debug("stats:", error); // expected while the console is away; the page says so
  }
  if (mine !== turn) return;
  if (answer) {
    data = answer;
    failures = 0;
    lastAnswerAt = Date.now();
    const started = lastAnswerAt - data.at * 1000;
    if (Math.abs(started - startedAt) > CLOCK_JITTER_MS) startedAt = started; // or the times of the marks would tremble
    show("live");
    render();
  } else {
    failures += 1;
    if (failures >= FAILURES_UNTIL_LOST) showLost();
  }
  if (!document.hidden) timer = setTimeout(refresh, POLL_MS);
}

function wakeUp() {
  if (document.hidden) {
    clearTimeout(timer);
    turn += 1;
    return;
  }
  if (Date.now() - lastAnswerAt > FRESH_FOR_MS) show("loading", text.loadingTitle, text.loadingLead);
  refresh();
}

// Start

for (const box of document.querySelectorAll("[data-chart]")) prepare(box);
for (const button of document.querySelectorAll("[data-sort]")) {
  button.addEventListener("click", () => {
    sort = button.dataset.sort;
    for (const other of document.querySelectorAll("[data-sort]")) {
      if (other === button) other.closest("th").setAttribute("aria-sort", "descending");
      else other.closest("th").removeAttribute("aria-sort");
    }
    if (data) showPrograms(data.programs);
  });
}
byId("retry").addEventListener("click", refresh);
document.addEventListener("visibilitychange", wakeUp);
addEventListener("pageshow", (event) => { if (event.persisted) wakeUp(); });
addEventListener("online", refresh);
addEventListener("offline", showLost);
addEventListener("resize", () => { if (data) for (const chart of Object.values(CHARTS)) draw(chart); });
show("loading", text.loadingTitle, text.loadingLead);
refresh();
