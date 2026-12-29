// Drives an installed Chrome without a window, over its DevTools protocol. It
// has a profile of its own and can reach this computer only.
import { spawn } from "node:child_process";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// lit quotes a value for the code strings sent to Chrome. Escaping < > and the
// line separators keeps the value safe in a script tag too.
export const lit = (v) => JSON.stringify(v).replace(/[<>\u2028\u2029]/g, (c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, "0")}`);

const PLACES = [
  process.env.CHROME,
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "/Applications/Chromium.app/Contents/MacOS/Chromium",
  "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser",
  "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe", "C:\\Program Files (x86)\\Microsoft\\Edge\\Application\\msedge.exe",
];

// Runs in the page before anything else. It notes which elements of index.html
// had one of their handlers called: they are numbered with data-n.
const SPY = `(() => {
  const add = EventTarget.prototype.addEventListener, remove = EventTarget.prototype.removeEventListener, spies = new WeakMap();
  window.__used = new Set();
  window.__problems = [];
  window.__busy = 0; // requests that are on their way, looking up aside
  const ask = window.fetch;
  window.fetch = async (...all) => {
    const counts = !String(all[0]).includes("/api/lookup/");
    window.__busy += counts;
    try { return await ask(...all); } finally { if (counts) setTimeout(() => { window.__busy--; }, 10); }
  };
  const note = (el, type) => {
    const at = el === window ? document.body : el;
    if (!at?.dataset?.n) return;
    for (const { name } of at.attributes) {
      const [event, ...mods] = name.startsWith("x-on:") ? name.slice(5).split(".") : [""];
      if (event === type && mods.includes("window") === (el === window)) window.__used.add(at.dataset.n + " " + name);
      if (name.split(".")[0] === "x-model" && (type === "input" || type === "change")) window.__used.add(at.dataset.n + " " + name);
    }
  };
  EventTarget.prototype.addEventListener = function (type, fn, o) {
    if (typeof fn !== "function") return add.call(this, type, fn, o);
    let spy = spies.get(fn);
    if (!spy) spies.set(fn, spy = function (e) { note(e.currentTarget, type); return fn.call(this, e); });
    return add.call(this, type, spy, o);
  };
  EventTarget.prototype.removeEventListener = function (type, fn, o) { return remove.call(this, type, spies.get(fn) ?? fn, o); };
  add.call(window, "error", (e) => window.__problems.push(String(e.message)));
  add.call(window, "unhandledrejection", (e) => window.__problems.push(String(e.reason)));
  add.call(document, "securitypolicyviolation", (e) => window.__problems.push("refused by the policy: " + e.violatedDirective + " " + e.blockedURI));
})();`;

// Finds what a person would click: by its words, its label or a CSS selector.
const FIND = `(what, inside) => {
  const seen = (e) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && e.checkVisibility(); };
  const open = [...document.querySelectorAll("dialog[open]")].at(-1);
  const root = inside === "dialog" ? open : inside ? document.querySelector(inside) : open ?? document;
  if (!root) return null;
  if (what.startsWith("css:")) return [...root.querySelectorAll(what.slice(4))].find((e) => seen(e) || e.type === "file") ?? null;
  const text = (e) => [e.getAttribute("aria-label"), e.title, e.matches("select, input, textarea") ? "" : e.innerText?.replace(/\\s+/g, " ")].filter(Boolean).map((t) => t.trim().toLowerCase());
  const all = [...root.querySelectorAll("button, a, summary, label, select, input, textarea")].filter(seen), want = what.toLowerCase();
  return all.find((e) => text(e).includes(want)) ?? all.find((e) => text(e).some((t) => t.startsWith(want))) ?? null;
}`;

export async function startChrome({ width = 1300, height = 900 } = {}) {
  const program = PLACES.find((p) => p && existsSync(p));
  if (!program) throw new Error("Chrome is not installed. Set CHROME to its program file.");
  const profile = mkdtempSync(join(tmpdir(), "discselector-chrome-"));
  const child = spawn(program, [
    "--headless=new", "--remote-debugging-pipe", `--user-data-dir=${profile}`, "--no-first-run", "--no-default-browser-check", "--disable-sync", "--disable-extensions",
    "--disable-background-networking", "--disable-component-update", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1", `--window-size=${width},${height}`,
    ...(process.env.CI ? ["--no-sandbox"] : []), "about:blank",
  ], { stdio: ["ignore", "ignore", "ignore", "pipe", "pipe"] });
  const [, , , out, back] = child.stdio;

  let last = 0, rest = "";
  const waiting = new Map(), listeners = [];
  back.setEncoding("utf8");
  back.on("data", (data) => {
    const parts = (rest + data).split("\0");
    rest = parts.pop();
    for (const p of parts) {
      const m = JSON.parse(p);
      if (!m.id) { for (const l of listeners.slice()) l(m); continue; }
      const { done, fail, method } = waiting.get(m.id);
      waiting.delete(m.id);
      if (m.error) fail(new Error(`${method}: ${m.error.message}`)); else done(m.result);
    }
  });
  const raw = (method, params = {}, sessionId) => new Promise((done, fail) => {
    waiting.set(++last, { done, fail, method });
    out.write(JSON.stringify({ id: last, method, params, sessionId }) + "\0");
  });

  // page opens a tab. change may alter a page or script on its way in.
  async function page(change) {
    const { targetId } = await raw("Target.createTarget", { url: "about:blank" });
    const { sessionId } = await raw("Target.attachToTarget", { targetId, flatten: true });
    const send = (method, params) => raw(method, params, sessionId);
    const on = (method, run) => listeners.push((m) => { if (m.sessionId === sessionId && m.method === method) run(m.params); });
    const tab = { targetId, send, on, console: [], dialogs: [] };
    on("Runtime.exceptionThrown", (p) => tab.console.push(p.exceptionDetails.exception?.description ?? p.exceptionDetails.text));
    on("Runtime.consoleAPICalled", (p) => { if (["error", "warning"].includes(p.type)) tab.console.push(p.args.map((a) => a.value ?? a.description).join(" ")); });
    await Promise.all([send("Page.enable"), send("Runtime.enable"), send("DOM.enable"), send("Profiler.enable")]);
    await send("Profiler.startPreciseCoverage", { callCount: true, detailed: true });
    await send("Page.addScriptToEvaluateOnNewDocument", { source: SPY });
    await send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false });
    if (change) {
      const alter = async ({ requestId, request, responseStatusCode, responseHeaders }) => {
        const { body, base64Encoded } = await send("Fetch.getResponseBody", { requestId });
        const text = change(request.url, Buffer.from(body, base64Encoded ? "base64" : "utf8").toString());
        await send("Fetch.fulfillRequest", { requestId, responseCode: responseStatusCode, responseHeaders: responseHeaders.filter((h) => !/^content-length$/i.test(h.name)), body: Buffer.from(text).toString("base64") });
      };
      on("Fetch.requestPaused", (p) => alter(p).catch((e) => { if (!/InterceptionId/.test(e.message)) tab.console.push(e.message); })); // that one was called off
      await send("Fetch.enable", { patterns: [{ urlPattern: "*", resourceType: "Document", requestStage: "Response" }] });
    }

    tab.run = async (code) => {
      const r = await send("Runtime.evaluate", { expression: code, awaitPromise: true, returnByValue: true, userGesture: true });
      if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
      return r.result.value;
    };
    // until waits for something to become true, and says what it waited for.
    tab.until = async (code, ms = 5000, said = false) => {
      const start = Date.now();
      let end = start + ms;
      for (;;) {
        const v = await tab.run(code).catch((e) => { if (Date.now() > end) throw e; });
        if (v) return v;
        // A save can be slow on a busy computer: go on while one is running, up to half a minute.
        if (Date.now() > end && Date.now() < start + 30000 && await tab.run("window.__busy > 0").catch(() => false)) end = Date.now() + 1000;
        if (Date.now() > end) throw new Error(`waited in vain${said ? "" : " for " + code}\n${await tab.run("(([...document.querySelectorAll('dialog[open]')].at(-1) ?? document.body).innerText + '\\n[' + document.getElementById('toast')?.innerText + ']').slice(0, 1200)")}`);
        await new Promise((r) => setTimeout(r, 25));
      }
    };
    tab.go = async (url) => {
      await send("Page.navigate", { url });
      await tab.until("document.readyState === 'complete'");
    };
    // spot is the middle of an element, after making sure nothing covers it.
    tab.spot = async (what, inside) => {
      const find = `(${FIND})(${lit(what)}, ${lit(inside ?? "")})`;
      await tab.until(`!!${find}`, 5000, true).catch((e) => { throw new Error(`cannot find ${what}: ${e.message}`); });
      return tab.until(`(async () => {
        const e = ${find};
        if (!e || window.__busy || window.Alpine?.$data(document.body).reading) return null;
        e.scrollIntoView({ block: "center", inline: "center" });
        // Alpine shows and hides at the next redraw, which can be late on a busy computer.
        await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
        const place = () => { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].join(); };
        const was = place();
        await new Promise((r) => setTimeout(r, 40));
        if (place() !== was || window.__busy) return null; // it still moves
        const b = e.getBoundingClientRect(), x = b.x + b.width / 2, y = b.y + b.height / 2, top = document.elementFromPoint(x, y);
        return top && (e.contains(top) || top.contains(e) && e.control !== undefined || e.closest("label")?.contains(top)) && !e.disabled ? { x, y } : null;
      })()`, 5000, true).catch((e) => { throw new Error(`cannot click ${what}: ${e.message}`); });
    };
    const mouse = (type, { x, y }, more) => send("Input.dispatchMouseEvent", { type, x, y, button: "left", clickCount: 1, ...more });
    tab.click = async (what, { inside, shift = false, times = 1 } = {}) => {
      const at = await tab.spot(what, inside);
      await mouse("mouseMoved", at, { button: "none" });
      for (let n = 1; n <= times; n++) {
        await mouse("mousePressed", at, { clickCount: n, modifiers: shift ? 8 : 0 });
        await mouse("mouseReleased", at, { clickCount: n, modifiers: shift ? 8 : 0 });
      }
    };
    tab.drag = async (from, to, { over } = {}) => {
      await send("Input.setInterceptDrags", { enabled: true });
      const start = await tab.spot(from);
      const picked = new Promise((r) => { on("Input.dragIntercepted", (p) => r(p.data)); });
      await mouse("mouseMoved", start, { button: "none" });
      await mouse("mousePressed", start);
      await mouse("mouseMoved", { x: start.x + 8, y: start.y + 8 });
      await mouse("mouseMoved", { x: start.x + 12, y: start.y + 12 });
      const data = await picked;
      const drag = (type, at) => send("Input.dispatchDragEvent", { type, x: at.x, y: at.y, data });
      for (const stop of [...(over ? [over] : []), to]) {
        const at = await tab.spot(stop);
        await drag("dragEnter", at);
        await drag("dragOver", at);
        await drag("dragOver", { x: at.x + 1, y: at.y });
        if (stop === to) await drag("drop", at);
      }
      await mouse("mouseReleased", await tab.spot(to));
      await send("Input.setInterceptDrags", { enabled: false });
    };
    tab.key = async (key, modifiers = 0) => {
      const text = key.length === 1 ? key : key === "Enter" ? "\r" : undefined;
      const code = { Enter: 13, Escape: 27, ArrowUp: 38, ArrowDown: 40, ArrowLeft: 37, ArrowRight: 39, Home: 36, End: 35, Tab: 9, Backspace: 8 }[key] ?? key.toUpperCase().charCodeAt(0);
      await send("Input.dispatchKeyEvent", { type: text ? "keyDown" : "rawKeyDown", key, text, windowsVirtualKeyCode: code, modifiers });
      await send("Input.dispatchKeyEvent", { type: "keyUp", key, windowsVirtualKeyCode: code, modifiers });
    };
    // type clicks a field, clears it and types.
    tab.type = async (field, text) => {
      await tab.click(field);
      await tab.run("document.activeElement.select?.()");
      if (text === "") return tab.key("Backspace");
      await send("Input.insertText", { text });
    };
    // choose picks from a list, as a click on it opens a window of the system.
    tab.choose = async (field, value) => {
      await tab.spot(field);
      await tab.run(`(() => {
        const e = (${FIND})(${lit(field)}, ""), v = ${lit(String(value))};
        const o = [...e.options].find((x) => x.value === v || x.text.trim() === v);
        if (!o) throw new Error("no " + v + " in " + [...e.options].map((x) => x.text));
        e.focus(); e.value = o.value;
        e.dispatchEvent(new Event("input", { bubbles: true })); e.dispatchEvent(new Event("change", { bubbles: true }));
      })()`);
    };
    // slide sets a slider or a colour, which have no keys that go to a value.
    tab.slide = async (field, value) => {
      await tab.spot(field);
      await tab.run(`(() => { const e = (${FIND})(${lit(field)}, ""); e.value = ${lit(String(value))}; e.dispatchEvent(new Event("input", { bubbles: true })); e.dispatchEvent(new Event("change", { bubbles: true })); })()`);
    };
    tab.file = async (field, path) => {
      const { root } = await send("DOM.getDocument");
      const { nodeId } = await send("DOM.querySelector", { nodeId: root.nodeId, selector: field });
      await send("DOM.setFileInputFiles", { nodeId, files: [path] });
    };
    tab.shot = async () => Buffer.from((await send("Page.captureScreenshot", { format: "png" })).data, "base64");
    tab.used = () => tab.run("[...window.__used ?? []]");
    tab.problems = async () => [...tab.console, ...await tab.run("window.__problems ?? []")];
    tab.coverage = async () => (await send("Profiler.takePreciseCoverage")).result;
    tab.close = () => raw("Target.closeTarget", { targetId });
    return tab;
  }

  // opened waits for a tab that the page itself opened, and closes it.
  const opened = (run) => new Promise((done, fail) => {
    const late = setTimeout(() => fail(new Error("no new tab")), 8000);
    const seen = async (m) => {
      if (m.method !== "Target.targetInfoChanged" || m.params.targetInfo.type !== "page" || m.params.targetInfo.url === "about:blank" || !m.params.targetInfo.openerId) return;
      listeners.splice(listeners.indexOf(seen), 1);
      clearTimeout(late);
      await raw("Target.closeTarget", { targetId: m.params.targetInfo.targetId });
      done(m.params.targetInfo.url);
    };
    listeners.push(seen);
    run().catch(fail);
  });
  await raw("Target.setDiscoverTargets", { discover: true });

  const close = async () => {
    const gone = new Promise((r) => { child.once("exit", r); });
    await raw("Browser.close").catch(() => {});
    await Promise.race([gone, new Promise((r) => setTimeout(r, 3000))]);
    if (child.exitCode === null) { child.kill("SIGKILL"); await gone; }
    rmSync(profile, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
  };
  return { page, opened, close, raw };
}
