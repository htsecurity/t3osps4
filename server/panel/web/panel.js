// The page asks for the state every few seconds and draws one of these views:
//   loading  nothing recent to show yet
//   live     fresh data
//   lost     the console stopped answering: old data is hidden, not shown as if it were live
//   busy     an action is under way
//   done     the console went away because it was asked to

const POLL_MS = 5000;
const RETRY_MS = 1000;
const REQUEST_TIMEOUT_MS = 4000;
const FAILURES_UNTIL_LOST = 2;
const FRESH_FOR_MS = 15000;

const WATCH_MS = 1500;
const FAILURES_UNTIL_GONE = 3;
const SLOW_AFTER_MS = 90000;

const NOTICE_MS = 12000;

const CHECK_MS = 400;
const CONFIRM_WITHIN_MS = 8000;

const DEVICES_MS = 60000;
const ORDERS_KEY = "ps4-panel-orders"; // welcome.js keeps it when this browser enters

const JELLYFIN_PORT = 8096;
const GB_DISK = 1e9; // as phones and disk boxes count
const GB_MEMORY = 1024 ** 3;

const byId = (id) => document.getElementById(id);
const text = JSON.parse(byId("text").textContent); // in the language of this browser
const language = document.documentElement.lang;
const fill = (template, values) => template.replace(/\{(\w+)\}/g, (_, name) => values[name]);

const headline = byId("headline");
const details = byId("details");
const retryButton = byId("retry");

let timer = 0;
let turn = 0; // answers from an earlier turn are ignored
let failures = 0;
let lastAnswerAt = 0;
let lastStatus = null;
let watched = null; // the action under way, if any
let devicesAt = 0; // when the list of devices was asked for
let change = null; // the light or fan option that the console has not confirmed yet, if any

// Requests

class ServerError extends Error {}

async function request(path, body) {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  try {
    const headers = { "X-Panel-Orders": localStorage.getItem(ORDERS_KEY) ?? "" };
    if (body) headers["Content-Type"] = "application/json";
    const response = await fetch(path, {
      method: body ? "POST" : "GET",
      headers,
      body: body ? JSON.stringify(body) : undefined,
      signal: controller.signal,
    });
    // The session is over, or the browser has only one of its two keys.
    if (response.status === 401 || response.status === 403) location.replace("/login?again");
    const data = await response.json();
    if (!response.ok) throw new ServerError(data.error);
    return data;
  } finally {
    clearTimeout(timeout);
  }
}

// Drawing

// Rewriting the same text would make screen readers repeat it on every poll.
function setText(element, words) {
  if (element.textContent !== words) element.textContent = words;
}

function showStage(view, title, lead, { controls = false, wayBack = false, retry = "" } = {}) {
  document.body.dataset.view = view;
  setText(headline, title);
  setText(byId("lead"), lead);
  byId("controls").hidden = !controls;
  for (const button of byId("controls").children) button.disabled = view !== "live";
  byId("way-back").hidden = !wayBack;
  retryButton.hidden = !retry;
  if (retry) setText(retryButton, retry);
  details.hidden = view !== "live";
  if (view !== "live") {
    dropChange();
    byId("notice").hidden = true;
    document.querySelector("dialog[open]")?.close(); // its question no longer applies
  }
}

function showLoading() {
  showStage("loading", text.loadingTitle, text.loadingLead, { controls: true });
}

const WHERE = { internal: text.liveInternal, usb: text.liveUsb };

function showLive(status) {
  showStage("live", text.liveTitle, WHERE[status.root_disk] ?? text.liveUnknown, { controls: true });
  drawServices(status.services);
  drawHealth(status);
  drawSettings(status);
  if (Date.now() - devicesAt > DEVICES_MS) loadDevices();
}

function showLost() {
  if (!navigator.onLine) {
    showStage("lost", text.offlineTitle, text.offlineLead, { retry: text.tryNow });
    return;
  }
  showStage("lost", text.lostTitle, text.lostLead, { wayBack: true, retry: text.tryNow });
}

function showNotice(words) {
  const notice = byId("notice");
  notice.hidden = false;
  setText(notice, words);
  setTimeout(() => { notice.hidden = true; }, NOTICE_MS);
}

function drawServices(services) {
  byId("jellyfin").hidden = !services.jellyfin;
  setText(byId("samba-state"), services.samba ? text.shareOn : text.shareOff);
  setText(byId("t3code-state"), services.t3code ? text.t3On : text.t3Off);
  byId("t3code-open").hidden = !services.t3code;
}

const DISK_WORDS = { good: text.diskGood, low: text.diskLow, bad: text.diskBad };
const MEMORY_WORDS = { good: text.memoryGood, low: text.memoryLow, bad: text.memoryBad };
const TEMPERATURE_WORDS = { good: text.temperatureGood, low: text.temperatureLow, bad: text.temperatureBad };

function drawHealth({ disk, memory, temperature, uptime_seconds: uptime }) {
  drawRow("disk", disk, DISK_WORDS, disk && usageText(disk, GB_DISK), text.diskAdvice);
  drawRow("memory", memory, MEMORY_WORDS, memory && usageText(memory, GB_MEMORY));
  drawRow("temperature", temperature, TEMPERATURE_WORDS, temperature && `${Math.round(temperature.celsius)} °C`, text.temperatureAdvice);
  byId("temperature").hidden = !temperature; // not every console has a sensor
  setText(byId("uptime").querySelector("strong"), uptime === null ? text.unreadable : durationText(uptime));
}

function drawRow(id, reading, words, number, advice = "") {
  const row = byId(id);
  const [strong, span] = row.querySelectorAll("strong, span");
  row.dataset.level = reading?.level ?? "unknown";
  setText(strong, reading ? words[reading.level] : text.unreadable);
  const worrying = reading && reading.level !== "good";
  setText(span, [number, worrying && advice].filter(Boolean).join(". "));
}

function usageText({ free, total }, unit) {
  const format = (bytes) => {
    const amount = bytes / unit;
    return amount.toLocaleString(language, { maximumFractionDigits: amount < 10 ? 1 : 0 });
  };
  return fill(text.usage, { free: format(free), total: format(total) });
}

function durationText(seconds) {
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);
  const count = (n, one, many) => fill(n === 1 ? one : many, { n });
  if (minutes < 1) return text.underMinute;
  if (hours < 1) return count(minutes, text.minute, text.minutes);
  if (days < 1) return count(hours, text.hour, text.hours);
  const rest = hours % 24;
  const wholeDays = count(days, text.day, text.days);
  return rest ? fill(text.and, { a: wholeDays, b: count(rest, text.hour, text.hours) }) : wholeDays;
}

// Light and fan

const FAN_DEGREES = { normal: 75, cool: 68, max: 60 };
const SETTINGS = { light: byId("light"), fan: byId("fan") };

function drawSettings({ light, light_driver: hasLight, fan }) {
  SETTINGS.light.hidden = !hasLight;
  SETTINGS.fan.hidden = !fan;
  byId("settings").hidden = !hasLight && !fan;

  // The fan is what the console says it is doing now, not what was chosen: at a start they can differ.
  const fanWord = Object.keys(FAN_DEGREES).find((word) => FAN_DEGREES[word] === fan?.target);
  drawOptions("light", light);
  drawOptions("fan", fanWord);

  if (!change?.sent) return;
  const done = change.setting === "light" ? light === change.word : fan?.mode === change.word && fanWord === change.word;
  if (done) endChange("");
  else if (Date.now() > change.until) endChange(text.notChanged);
}

function drawOptions(setting, current) {
  for (const input of SETTINGS[setting].querySelectorAll("input")) {
    input.checked = input.value === current;
    input.closest(".option").toggleAttribute("data-waiting", change?.setting === setting && change.word === input.value);
  }
  byId("settings").toggleAttribute("data-busy", change !== null);
}

function showSettingMessage(setting, words, failed) {
  const message = SETTINGS[setting].querySelector(".setting-message");
  message.toggleAttribute("data-failed", failed);
  setText(message, words);
}

function endChange(problem) {
  const { setting } = change;
  change = null;
  showSettingMessage(setting, problem, problem !== "");
  drawSettings(lastStatus);
}

// For when the page stops being live: nobody will confirm it any more.
function dropChange() {
  if (!change) return;
  showSettingMessage(change.setting, "", false);
  change = null;
}

async function changeSetting(input) {
  if (change) {
    drawSettings(lastStatus); // one at a time: the console keeps only the last order it gets
    return;
  }
  const mine = { setting: input.name, word: input.value, sent: false, until: 0 };
  change = mine;
  for (const setting of Object.keys(SETTINGS)) showSettingMessage(setting, "", false);
  showSettingMessage(mine.setting, text.changing, false);
  drawSettings(lastStatus);
  try {
    await request("/api/action", { action: `${mine.setting}-${mine.word}` });
    if (change !== mine) return; // the console went away meanwhile
    mine.sent = true;
    mine.until = Date.now() + CONFIRM_WITHIN_MS;
    turn += 1; // drop any answer that was already on its way
    schedule(CHECK_MS);
  } catch (error) {
    if (change !== mine) return;
    endChange(error instanceof ServerError ? fill(text.tryAgain, { problem: error.message }) : text.noAnswer);
  }
}

// Polling

function schedule(delay) {
  clearTimeout(timer);
  if (!document.hidden) timer = setTimeout(refresh, delay);
}

async function refresh() {
  clearTimeout(timer);
  const mine = ++turn;
  let status = null;
  try {
    status = await request("/api/status");
  } catch (error) {
    console.debug("status:", error); // expected while the console is away; the view says so
  }
  if (mine !== turn) return;

  if (status) {
    failures = 0;
    lastAnswerAt = Date.now();
    lastStatus = status;
  } else {
    failures += 1;
  }
  if (watched) {
    watchStep(status);
    return;
  }
  if (status) showLive(status);
  else if (failures >= FAILURES_UNTIL_LOST) showLost();
  if (change?.sent) schedule(CHECK_MS);
  else schedule(status || failures >= FAILURES_UNTIL_LOST ? POLL_MS : RETRY_MS);
}

// Actions

const ACTIONS = {
  playstation: {
    closing: [text.playStationClosing, text.playStationClosingLead],
    gone: [text.closed, text.playStationGone],
  },
  poweroff: {
    closing: [text.powerOffClosing, text.powerOffClosingLead],
    gone: [text.closed, text.powerOffGone],
  },
  restart: {
    closing: [text.restarting, text.restartingLead],
    gone: [text.restarting, text.restartGone],
  },
};

function startWatching(action) {
  watched = { action, startedAt: Date.now(), instance: lastStatus?.instance, gone: false };
  failures = 0;
  showStage("busy", ...ACTIONS[action].closing);
  headline.focus({ preventScroll: true });
  scrollTo(0, 0);
  turn += 1; // drop any answer that was already on its way
  schedule(WATCH_MS);
}

function stopWatching(status) {
  const { action } = watched;
  watched = null;
  showLive(status);
  if (action === "restart") showNotice(text.restarted);
  schedule(POLL_MS);
}

function watchStep(status) {
  // A new instance means that the panel was restarted, even if it was too quick to miss a poll.
  if (status && status.instance !== watched.instance) {
    stopWatching(status);
    return;
  }
  // Without a network on this side, silence says nothing about the console.
  watched.gone = !status && (watched.gone || (navigator.onLine && failures >= FAILURES_UNTIL_GONE));

  const { action, gone, startedAt } = watched;
  const words = ACTIONS[action];
  const slow = Date.now() - startedAt > SLOW_AFTER_MS;
  if (gone && action !== "restart") {
    showStage("done", ...words.gone, { wayBack: true });
  } else if (gone && slow) {
    showStage("busy", text.slowTitle, text.slowLead, { retry: text.tryNow });
  } else if (gone) {
    showStage("busy", ...words.gone);
  } else if (slow && status) {
    showStage("busy", text.stillOnTitle, text.stillOnLead, { retry: text.backToPanel });
  } else {
    showStage("busy", ...words.closing);
  }
  schedule(gone ? POLL_MS : WATCH_MS);
}

async function sendAction(button) {
  if (button.getAttribute("aria-disabled") === "true") return;
  const dialog = button.closest("dialog");
  const problem = dialog.querySelector(".problem");
  const label = button.textContent;
  problem.hidden = true;
  button.setAttribute("aria-disabled", "true"); // disabled would drop the keyboard focus
  button.textContent = text.sending;
  try {
    await request("/api/action", { action: button.dataset.action });
    dialog.close();
    startWatching(button.dataset.action);
  } catch (error) {
    problem.hidden = false;
    problem.textContent = error instanceof ServerError
      ? fill(text.tryAgain, { problem: error.message })
      : text.noAnswerOrder;
  } finally {
    button.removeAttribute("aria-disabled");
    button.textContent = label;
  }
}

// Who is in

async function loadDevices() {
  devicesAt = Date.now();
  try {
    const { sessions } = await request("/api/sessions");
    byId("devices").replaceChildren(...sessions.map(deviceRow));
  } catch (error) {
    console.debug("devices:", error); // the list stays as it was, and is asked for again later
  }
}

function deviceRow({ name, device, ends, temporary, current }) {
  const row = document.createElement("li");
  const [title, until, button] = ["strong", "span", "button"].map((tag) => row.appendChild(document.createElement(tag)));
  const known = device || text.unknownDevice;
  const date = new Date(ends * 1000).toLocaleString(language, { dateStyle: "medium", timeStyle: temporary ? "short" : undefined });
  title.textContent = current ? fill(text.thisDevice, { device: known }) : known;
  until.textContent = fill(temporary ? text.guestUntil : text.inUntil, { date });
  button.type = "button";
  button.className = "button button-small";
  button.textContent = text.endOne;
  button.setAttribute("aria-label", fill(text.endOneOf, { device: title.textContent }));
  button.addEventListener("click", () => endSession(name, current));
  return row;
}

async function endSession(name, current) {
  const message = byId("devices-message");
  try {
    await request("/api/sessions/end", { session: name });
    if (current) {
      leave();
      return;
    }
    setText(message, text.ended);
  } catch (error) {
    console.debug("end:", error);
    setText(message, text.notEnded);
  }
  await loadDevices();
}

async function endEverySession() {
  const problem = byId("confirm-everyone").querySelector(".problem");
  problem.hidden = true;
  try {
    await request("/api/sessions/end-all", {});
    leave();
  } catch (error) {
    console.debug("end all:", error);
    problem.hidden = false;
    problem.textContent = text.notEnded;
  }
}

function leave() {
  localStorage.removeItem(ORDERS_KEY);
  location.replace("/login");
}

// Start

for (const button of document.querySelectorAll("[data-opens]")) {
  button.addEventListener("click", () => {
    const dialog = byId(button.dataset.opens);
    dialog.querySelector(".problem").hidden = true;
    dialog.showModal();
  });
}
for (const button of document.querySelectorAll("[data-action]")) {
  button.addEventListener("click", () => sendAction(button));
}
// "click" and not "change": choosing the same option again sends it again. The keyboard's arrows click too.
for (const input of document.querySelectorAll(".option input")) {
  input.addEventListener("click", () => changeSetting(input));
}
byId("end-all").addEventListener("click", endEverySession);

retryButton.addEventListener("click", () => {
  if (watched && !watched.gone) {
    watched = null;
    showLoading();
  }
  refresh();
});

function wakeUp() {
  if (document.hidden) {
    clearTimeout(timer);
    turn += 1;
    return;
  }
  if (!watched && Date.now() - lastAnswerAt > FRESH_FOR_MS) showLoading();
  refresh();
}
document.addEventListener("visibilitychange", wakeUp);
addEventListener("pageshow", (event) => { if (event.persisted) wakeUp(); });
addEventListener("online", refresh);
addEventListener("offline", () => { if (!watched) showLost(); });

byId("jellyfin-open").href = `http://${location.hostname}:${JELLYFIN_PORT}`;
refresh();
