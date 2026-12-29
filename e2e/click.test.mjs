// Uses the real program the way a person does, with a mouse and a keyboard, in
// an installed Chrome: node --test e2e/
// At the end it fails if one button, field or function was never used.
import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { basename, delimiter, join } from "node:path";
import { after, before, test as run } from "node:test";
import { pathToFileURL } from "node:url";
import { lit, startChrome } from "./chrome.mjs";
import { picture as draw, startSources } from "./sources.mjs";

const root = join(import.meta.dirname, "..");
const top = mkdtempSync(join(tmpdir(), "discselector-click-"));
const home = join(top, "home"), docs = join(top, "My documents"), bin = join(top, "bin"), counts = process.env.COVERAGE ?? join(root, "coverage");
const program = join(top, process.platform === "win32" ? "DiscSelector.exe" : "DiscSelector");
const env = { ...process.env, HOME: home, USERPROFILE: home, APPDATA: join(home, "AppData"), XDG_CONFIG_HOME: join(home, ".config"), GOCOVERDIR: join(counts, "go-click"), PATH: bin + delimiter + process.env.PATH };
const LIST = `Disc ID,Artist/Author,Title,Category,SubCategory,Notes
A01,,The Matrix (1999),DVD,Science Fiction,Lent to Bo
A02,,Blade Runner (1982),Blu-ray,Science Fiction,
A03,,Some Show s01,DVD,TV Series,
A04,,Some Show s02,DVD,TV Series,
A05,,Twins,DVD,Comedy,
A06,,Nowhere to be found,DVD,Drama,
A08,,<b>Bold</b> & co,DVD,Comedy,
A09,,Zebra crossing,Blu-ray,Drama,
A10,,Æblerov på Ærø,Tape,Danish,
B01,Nirvana,Nevermind,Music,Rock,
B02,Björk,Post,Music,Electronic,
B03,,Windows 95,Software,OS,
`;
const list = join(top, "discs.csv"), again = join(top, "again.csv"), picture = join(top, "box.png");

// Each step builds on the one before, so the first that fails ends it.
let broken = false;
const test = (name, step) => run(name, async (t) => {
  if (broken) return t.skip("an earlier step failed");
  broken = true;
  try { await step(t); } catch (e) { // what was on the screen then
    if (app) writeFileSync(join(counts, "failed.png"), await app.shot().catch(() => ""));
    throw e;
  }
  broken = false;
});

let sources, chrome, app, server, url, expected = [];
const used = new Set(), functions = new Map(), problems = [];

// number marks every element of the page that has a handler.
function number(address, html) {
  if (new URL(address).pathname !== "/") return html;
  expected = [];
  return html.replace(/<([a-z][a-z0-9]*)((?:\s+[^\s"'>=]+(?:="[^"]*"|='[^']*')?)+)\s*>/g, (tag, name, attributes, at) => {
    const own = [...attributes.matchAll(/\s(x-on:[^\s=]+|x-model)[^\s=]*="([^"]*)"/g)];
    if (!own.length) return tag;
    const n = String(at), line = html.slice(0, at).split("\n").length;
    for (const [whole, , run] of own) expected.push({ key: `${n} ${whole.trim().split("=")[0]}`, text: `index.html:${line} <${name}> ${whole.trim().split("=")[0]}="${run}"` });
    return `<${name} data-n="${n}"${attributes}>`;
  });
}

// keep collects what was used so far; a page forgets it when it is loaded again.
async function keep(tab, source) {
  for (const k of await tab.used()) used.add(k);
  for (const script of await tab.coverage()) {
    if (!script.url) continue; // one of the test's own
    const name = source ?? new URL(script.url).pathname.slice(1);
    if (!["app.js", "print.js", "phone.html"].includes(name)) continue;
    for (const f of script.functions) {
      const { startOffset, endOffset, count } = f.ranges[0];
      const key = `${name} ${startOffset} ${endOffset}`, old = functions.get(key);
      functions.set(key, { file: name, at: startOffset, name: f.functionName, count: (old?.count ?? 0) + count });
    }
  }
}

const launch = (...args) => new Promise((done, fail) => {
  const child = spawn(program, args, { env });
  let said = "";
  const heard = (d) => {
    said += d;
    const m = said.match(/running at (http:\S+)/);
    if (m) done({ child, url: m[1], said: () => said });
  };
  child.stdout.on("data", heard);
  child.stderr.on("data", heard);
  child.once("exit", (code) => fail(Object.assign(new Error(said), { code })));
});
const toast = (text) => app.until(`document.getElementById("toast").matches(":popover-open") && document.getElementById("toast").innerText.includes(${lit(text)})`);
const page = (title) => app.until(`document.querySelector("h1").textContent === ${lit(title)}`);
const text = (css) => app.run(`[...document.querySelectorAll(${lit(css)})].filter((e) => e.checkVisibility()).map((e) => e.innerText.trim())`);
const has = (css, want) => app.until(`[...document.querySelectorAll(${lit(css)})].some((e) => e.checkVisibility() && e.innerText.includes(${lit(want)}))`);
const shows = async (css, want) => { // waits a while for exactly these
  for (let i = 0; i < 80 && JSON.stringify(await text(css)) !== JSON.stringify(want); i++) await new Promise((r) => setTimeout(r, 25));
  assert.deepEqual(await text(css), want);
};
const get = async (path) => (await fetch(url + path)).json();
const closed = () => app.until(`!document.querySelector("dialog[open]")`);
const go = async (hash, title) => { await app.run(`location.hash = ${lit(hash)}`); await page(title); };

// reload loads the page once more, as after a restart.
// The logo, the name and the whole menu are there on the narrowest
// window that shows the menu in full.
async function header(look) {
  const size = (width) => app.send("Emulation.setDeviceMetricsOverride", { width, height: 900, deviceScaleFactor: 1, mobile: false });
  await size(1024);
  await app.until(`document.documentElement.dataset.ui === "${look}" && document.querySelector(".logo img").naturalWidth > 0`);
  assert.deepEqual(await app.run(`(() => {
    const at = (s) => document.querySelector(s).getBoundingClientRect(), bar = at(".navbar");
    return [at(".logo").right <= at(".navbar-start").left + 1, at(".navbar-end").right <= bar.right, document.querySelector(".logo .name use").getBBox().width > 0, document.documentElement.scrollWidth <= innerWidth];
  })()`), [true, true, true, true], "the header does not fit");
  await size(1300);
}

async function reload() {
  await keep(app);
  problems.push(...await app.problems());
  app.console.length = 0;
  await app.send("Page.reload");
  await app.until(`window.__used?.size === 0 && document.readyState === "complete" && !!document.querySelector("h1")`);
}

before(async () => {
  for (const d of [home, docs, bin, join(docs, "Films"), env.GOCOVERDIR]) mkdirSync(d, { recursive: true });
  for (const f of readdirSync(env.GOCOVERDIR)) rmSync(join(env.GOCOVERDIR, f));
  writeFileSync(list, LIST);
  writeFileSync(picture, draw(5, 300, 200));
  writeFileSync(again, "Title,ID,Extra\nThe Matrix,A01,x\nNew one,C01,y\n");
  if (process.platform !== "win32") { // so that no real browser opens
    // Each writes the address it was given: the last argument.
    for (const name of ["open", "xdg-open", "google-chrome"]) writeFileSync(join(bin, name), `#!/bin/sh\nfor a; do :; done\necho "\${a#--app=}" > "${join(top, "opened")}"\n`, { mode: 0o755 });
  }
  sources = await startSources();
  execFileSync("go", ["build", "-cover", "-coverpkg=./...", "-ldflags", `-X main.testSources=${sources.url}`, "-o", program, "."], { cwd: root, stdio: "inherit" });
  chrome = await startChrome();
  // A port of its own: on the usual one it would join a copy that already runs,
  // and that could be someone's real catalog.
  server = await launch("-addr", "127.0.0.1:0", ...(process.platform === "win32" ? ["-no-browser"] : []));
  url = server.url;
  app = await chrome.page(number);
  await app.go(url);
});

after(async () => {
  await chrome?.close();
  sources?.close();
  if (server?.child.exitCode === null) server.child.kill();
  rmSync(top, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
});

test("the first start opens the browser and asks for a catalog", async () => {
  if (process.platform !== "win32") {
    for (let i = 0; i < 100 && !existsSync(join(top, "opened")); i++) await new Promise((r) => setTimeout(r, 20));
    assert.equal(readFileSync(join(top, "opened"), "utf8").trim(), url);
  }
  await page("Welcome to DiscSelector");
  await app.click("Choose…");
  await app.until(`document.querySelector("input[aria-label=Folder]").value !== ""`);
  await app.type("css:input[aria-label=Folder]", docs);
  await app.click("Go");
  await app.click("Films");
  await app.click("Up");
  await app.click("css:.modal-card-body .buttons .button"); // the first of the usual places
  await app.type("css:input[aria-label=Folder]", join(top, "not there"));
  await app.key("Enter");
  await has("dialog .is-danger", "folder");
  await app.type("css:input[aria-label=Folder]", docs);
  await app.key("Enter");
  await has(".folders", "Films");
  await app.click("Put it here");
  assert.equal(await app.run(`document.getElementById("k-in").value`), docs);
  await app.type("css:#k-in", docs);
  await app.type("css:#k-name", "First");
  await app.click("Create catalog");
  await toast("Created First");
  await page("Welcome");
});

test("storage units", async () => {
  await app.click("Add storage unit");
  await page("Add storage unit");
  await app.click("Back");
  await page("Welcome");
  await app.click("Add storage unit");
  await app.type("css:#p-name", "Shelf");
  await app.type("css:#p-label", "Z");
  await app.choose("css:#p-type", "custom");
  await app.type("css:#p-cap", "12");
  await app.click("Add", { inside: "main" });
  await toast("has been added");
  const shelf = (await get("/api/state")).units.find((u) => u.label === "Z");
  assert.deepEqual([shelf?.name, shelf?.type, shelf?.capacity], ["Shelf", "custom", 12]);
  await page("Storage unit catalog");
  await app.click("My units");
  await app.click("Delete Shelf");
  await app.click("Cancel", { inside: "dialog" });
  await closed();
  await app.click("Delete Shelf");
  await app.click("Delete");
  await toast("has been deleted");
  assert.equal((await get("/api/state")).units.length, 0);
  await page("Welcome");
});

test("importing a list", async () => {
  await app.click("Import a list");
  await page("Import and export");
  const at = await app.spot("css:.drop"), away = await app.spot("css:h2");
  const files = { items: [], files: [list], dragOperationsMask: 1 };
  const drag = (type, { x, y }) => app.send("Input.dispatchDragEvent", { type, x, y, data: files });
  await drag("dragEnter", at);
  await drag("dragOver", at);
  await app.until(`!!document.querySelector(".drop.is-primary")`);
  await drag("dragOver", away); // out again
  await app.until(`!document.querySelector(".drop.is-primary")`);
  await drag("dragOver", at);
  await drag("drop", at);
  await has("h3", "Check before you import");
  await app.click("Cancel", { inside: "main" });
  await app.until(`!document.querySelector(".mapping")`);
  await app.file(".drop input", list);
  await has("h3", "Check before you import");
  await app.choose("css:#i-type", "selector-60");
  await app.until(`[...document.querySelectorAll("td select")].every((s) => s.value === "selector-60")`);
  await app.choose("Type of unit A", "selector-50");
  await app.type("css:input[aria-label='Name of unit A']", "Films");
  await app.click("css:summary");
  await app.click("css:summary");
  await app.click("Import 12 discs");
  await toast("Imported 12 discs");
  const { units } = await get("/api/state");
  assert.deepEqual(units.map((u) => [u.name, u.type, u.count]), [["Films", "selector-50", 9], ["Unit B", "selector-60", 3]]);

  // A file that differs, with a column that has to be told.
  await go("#/transfer", "Import and export");
  await app.file(".drop input", again);
  await has("h3", "Check before you import");
  await app.until(`!Alpine.$data(document.body).reading && document.querySelectorAll("#map-notes").length === 1`);
  for (let i = 0; i < 3 && !(await app.run(`!!document.querySelector("details[open] #map-notes")`)); i++) await app.click("Columns in the file");
  await app.choose("css:#map-notes", "2");
  await app.click("Replace discs that differ");
  await has(".tag", "to update");
  await app.click("Import 2 discs");
  await toast("Imported 2 discs");
  const discs = await get("/api/units/1/discs");
  assert.deepEqual([discs[0].title, discs[0].notes], ["The Matrix", "x"]);
});

test("adding and changing discs", async () => {
  await app.click("Open Films");
  await page("Storage unit catalog");
  await app.click("Add disc");
  await has("dialog h2", "Add disc A07");
  await app.type("css:#d-title", "Seventh");
  await app.type("css:#d-artist", "Somebody");
  await app.type("css:#d-cat", "DVD");
  await app.type("css:#d-sub", "Drama");
  await app.type("css:#d-notes", "Mine");
  await app.click("Add and next");
  await has("dialog h2", "Add disc A11");
  await app.click("Close", { inside: "dialog" });
  await closed();
  await app.until(`document.querySelector("#slot-7 .c-title").innerText.trim() === "Seventh"`);
  await app.click("css:#slot-7 .c-artist button");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("css:#slot-7 .c-title button");
  await app.type("css:#d-title", "Moved");
  await app.choose("css:#d-unit", "2");
  await app.type("css:#d-slot", "20");
  await app.key("Enter");
  await toast("has been updated");
  await app.until(`document.querySelector("#slot-20 .c-title")?.innerText.trim() === "Moved"`);
  await app.click("Delete Moved");
  await app.click("Remove");
  await toast("Disc has been removed");
  await app.choose("css:#other", "1");
  await has("caption", "Films");
});

test("sorting, selecting and moving", async () => {
  await app.click("Title", { inside: "thead" });
  await app.until(`document.querySelector("tbody .c-title").innerText.trim() === "<b>Bold</b> & co"`);
  await app.click("ID", { inside: "thead" });
  await app.click("css:#slot-1 input");
  await app.click("css:#slot-3 input", { shift: true });
  await has(".chosen", "3 discs selected");
  await app.click("Clear");
  await app.click("Select all discs");
  await app.click("Select all discs");
  await app.click("css:#slot-1 input");
  await app.click("Move", { inside: ".chosen" });
  await app.choose("css:#m-unit", "2");
  await app.type("css:#m-slot", "1");
  await has("dialog .plan", "not empty");
  await app.type("css:#m-slot", "30");
  await has("dialog .plan", "Goes into B30");
  await app.click("Close", { inside: "dialog" });
  await app.click("Move", { inside: ".chosen" });
  await app.type("css:#m-slot", "31");
  await has("dialog .plan", "Goes into B31");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Move", { inside: ".chosen" });
  await has("dialog .plan", "Goes into");
  await app.choose("css:#m-unit", "1");
  await app.type("css:#m-slot", "7");
  await has("dialog .plan", "Goes into A07");
  await app.click("Move", { inside: "dialog" });
  await toast("Moved 1 disc to A07");
  await app.until(`document.querySelector("#slot-7 .c-title").innerText.trim() === "The Matrix"`);
});

test("dragging, and the table", async () => {
  await app.drag("css:#slot-7 .c-title", "css:#slot-1", { over: "css:#slot-2" });
  await toast("Moved 1 disc to A01");
  await app.drag("css:#slot-1 .c-title", "css:.thetable", { over: "css:#slot-1 th" });
  await toast("put on the table");
  await app.drag("css:#slot-2 .c-title", "css:#slot-11", { over: "css:.thetable" });
  await toast("to A11");
  await app.drag("css:.thetable li", "css:#slot-2");
  await toast("Put in A02");
  await app.click("css:#slot-11 input");
  await app.click("Put on the table");
  await toast("put on the table");
  await app.click("css:.thetable .name");
  await app.click("Put the disc in A01");
  await toast("Put in A01");
  await app.click("css:#slot-10 input");
  await app.click("Put on the table");
  await app.click("Remove Æblerov på Ærø");
  await app.click("Remove");
  await toast("Disc has been removed");
  await app.click("Add a disc in A10");
  await app.click("Cancel", { inside: "dialog" });
  // the two came back in the other order
  await app.until(`document.querySelector("#slot-1 .c-title").innerText.trim() === "Blade Runner (1982)" && document.querySelector("#slot-2 .c-title").innerText.trim() === "The Matrix"`);
});

test("making room", async () => {
  await app.click("Add space");
  await app.click("Close", { inside: "dialog" });
  await app.click("Add space");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Add space");
  await app.type("css:#s-count", "2");
  await app.type("css:#s-at", "2");
  await has("dialog .plan", "will move");
  await app.choose("css:#s-left", "1");
  await app.until(`document.querySelector("dialog[open] .plan").classList.contains("is-danger")`);
  await app.choose("css:#s-left", "");
  await has("dialog .plan", "Then A02, A03 are empty");
  await app.click("Add space", { inside: "dialog" });
  await toast("A02, A03 are empty now");
  await app.until(`!document.getElementById("toast").matches(":popover-open")`); // it goes away by itself
  await app.until(`document.querySelector("#slot-4 .c-title").innerText.trim() === "The Matrix"`);
});

test("printing", async () => {
  await app.click("Print titlesheet");
  await page("Titlesheet for A: Films");
  await app.choose("css:#o-layout", await app.run(`[...document.querySelectorAll("#o-layout option")].at(-1).value`));
  await app.click("css:.designs label:nth-child(3)");
  await app.choose("css:#o-paper", "legal");
  await app.choose("css:#o-order", "title");
  await app.click('Print as "Title - Artist"');
  await app.click("Print the full ID");
  await app.click("Titlesheet scaling tool");
  await app.type("css:#o-sx", "149");
  await app.type("css:#o-sy", "151");
  await app.type("css:#o-ox", "1");
  await app.type("css:#o-oy", "2");
  await app.key("Tab");
  await app.until(`document.querySelector("iframe").src.includes("oy=2") && !window.__busy`);
  const { settings } = await get("/api/state");
  assert.deepEqual([settings.print.paper, settings.print.order, settings.print.titleFirst, settings.print.oy], ["legal", "title", true, 2]);
  assert.match(await chrome.opened(() => app.click("Print titlesheet")), /\/print\/unit\/1\?.*paper=legal.*auto=1/);
  assert.match(await chrome.opened(() => app.click("Print test page")), /\/print\/ruler\?auto=1&paper=legal/);
  // The page that opens asks for the printer by itself.
  const sheet = await chrome.page();
  await sheet.send("Page.addScriptToEvaluateOnNewDocument", { source: "window.asked = 0; window.print = () => { window.asked++; };" });
  await sheet.go(url + "/print/unit/1?auto=1");
  await sheet.until("window.asked === 1");
  await keep(sheet);
  await sheet.close();
});

test("models of your own", async () => {
  await app.click("Set up");
  await page("Your own models");
  await app.click("Define a model");
  await app.click("Back");
  await app.click("Define a model");
  await app.type("css:#b-name", "Wooden box");
  await app.choose("css:#b-from", "selector-50");
  for (const [field, value] of [["cap", "40"], ["w", "200"], ["h", "120"], ["cols", "4"]]) await app.type("css:#b-" + field, value);
  await app.choose("css:#b-pages", "2");
  await app.click("Also an overview with all discs on one page");
  await app.slide("css:#b-color", "#336699");
  await app.until(`document.querySelector("iframe").src.includes("%23336699")`);
  await app.file(".pickfile input", picture);
  await app.until(`!!document.querySelector("img[alt='Your picture']").src`, 10000);
  await app.click("Remove picture");
  await app.file(".pickfile input", picture);
  await app.until(`!!document.querySelector("img[alt='Your picture']").src`, 10000);
  await app.click("Add", { inside: "main form" });
  await toast("Model has been added");
  assert.equal((await get("/api/state")).models[0].name, "Wooden box");
  await app.click("Change Wooden box");
  await app.click("Remove picture");
  await app.click("Update", { inside: "main form" });
  await toast("Model has been updated");
  // A unit of that model, and then the file of the model is gone.
  const { id } = (await get("/api/state")).models[0], at = join(docs, "First", "models"), kept = new Map(readdirSync(at).map((f) => [f, readFileSync(join(at, f))]));
  await go("#/properties/new", "Add storage unit");
  await app.type("css:#p-name", "Corner");
  await app.choose("css:#p-type", "own-" + id);
  await app.click("Add", { inside: "main" });
  await toast("has been added");
  const corner = (await get("/api/state")).units.find((u) => u.name === "Corner");
  assert.deepEqual([corner.label, corner.capacity], ["D", 40]);
  await go("#/models", "Your own models");
  await has("main", "Used by unit D");
  for (const f of kept.keys()) rmSync(join(at, f));
  await go("#/units", "My storage units");
  await reload();
  await has("main", "Missing model");
  await go(`#/print/${corner.id}`, "Titlesheet for D: Corner");
  await has("main", "model of this storage unit is missing");
  for (const [f, data] of kept) writeFileSync(join(at, f), data);
  await app.click("Back");
  await page("Storage unit catalog");
  await reload();
  await app.click("My units");
  await app.click("Delete Corner");
  await app.click("Delete");
  await toast("has been deleted");
  await go("#/models", "Your own models");
  await app.click("Delete Wooden box");
  await app.click("Delete");
  await toast("Model has been deleted");
});

test("categories", async () => {
  await app.click("Categories");
  await page("Categories");
  await app.click("css:.catlist li:nth-of-type(2) button");
  await app.type("css:input[aria-label='New category']", "Video tape");
  await app.click("Add", { inside: ".catlist" });
  await toast("Category has been added");
  await app.type("css:#c-name", "Tapes");
  await app.choose("css:#c-same", "Same as DVD");
  await app.click("Update");
  await toast("Category has been updated");
  await app.type("css:input[aria-label='New sub-category']", "Silent film");
  await app.click("Add", { inside: ".addsub" });
  await toast("Sub-category has been added");
  await app.click("Silent film");
  await app.click("Close", { inside: "dialog" });
  await app.click("Silent film");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Silent film");
  await app.type("css:#r-name", "Silent");
  await app.click("Rename", { inside: "dialog" });
  await toast("has been renamed");
  await app.click("Delete Silent");
  await toast("is off the list");
  await app.click("Delete", { inside: "main form.block" });
  await app.click("Delete");
  await toast("Category has been deleted");
  await app.click("css:.catlist li:nth-of-type(3) button");
  await app.click("Restore the original");
  await app.click("Restore");
  await toast("The original list is back");
  await app.click("Bring back missing");
  await toast("are there again");
  await app.click("Restore factory defaults");
  await app.click("Restore defaults");
  await toast("The factory defaults are back");
  assert.equal((await get("/api/state")).categories.length, 8);
  // A value that is in no list
  await go("#/unit/1/4", "Storage unit catalog");
  await app.click("css:#slot-4 .c-title button");
  await app.type("css:#d-sub", "Cyberpunk");
  await app.click("Update");
  await closed();
  await go("#/categories", "Categories");
  await app.click("DVD, Cyberpunk");
  await toast("Cyberpunk is on the list now");
});

test("catalog folders", async () => {
  await app.click("Catalog folder");
  await page("Catalog folder");
  await app.type("css:#k-name", "Second");
  await app.type("css:#k-in", docs);
  await app.key("Enter");
  await toast("Created Second");
  assert.equal((await get("/api/state")).catalog.open.name, "Second");
  await go("#/catalog", "Catalog folder");
  await app.click("Open First");
  await toast("Opened First");
  assert.equal((await get("/api/state")).catalog.open.name, "First");
  await go("#/catalog", "Catalog folder");
  await app.click("Open a folder…");
  await app.type("css:input[aria-label=Folder]", join(docs, "Second"));
  await app.click("Go");
  await app.click("Open this folder");
  await toast("Opened Second");
  assert.equal((await get("/api/state")).catalog.open.name, "Second");
  await go("#/catalog", "Catalog folder");
  await app.click("Open a folder…");
  await app.click("Close", { inside: "dialog" });
  await app.click("Open a folder…");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Open a folder…");
  await app.type("css:input[aria-label=Folder]", docs);
  await app.click("Go");
  await app.click("First");
  await toast("Opened First");
  assert.equal((await get("/api/state")).catalog.open.name, "First");
  await go("#/catalog", "Catalog folder");
  await app.click("Take off this list: Second");
  await app.until(`!document.querySelector(".recent").innerText.includes("Second")`);
  assert.ok(!(await get("/api/state")).catalog.recent.some((f) => f.name === "Second"));
});

test("keys, and looking up all discs", async () => {
  await app.click("Online sources");
  await page("Online sources");
  await app.until(`document.querySelector(".credit img[alt=TMDB]")?.naturalWidth > 0`);
  await app.type("css:#tmdb", "wrong");
  await app.click("Save and test", { inside: ".box" });
  await toast("does not accept your key");
  await app.type("css:#tmdb", "made-up");
  await app.click("Save and test", { inside: ".box" });
  await toast("TMDB accepts the key");
  await app.type("css:#discogsKey", "made-up");
  await app.type("css:#discogsSecret", "made-up");
  await app.click("Save and test", { inside: ".box:nth-of-type(2)" });
  await toast("Discogs accepts the key");
  await app.type("css:#discogsToken", "made-up");
  await app.key("Enter");
  await toast("Discogs accepts the key");
  sources.delay = 250;
  await app.click("Look up all");
  await app.click("Stop");
  await app.until(`[...document.querySelectorAll("button")].some((b) => b.checkVisibility() && b.textContent.trim() === "Look up all")`);
  await app.click("Look up all");
  await go("#/library", "Disc library"); // it goes on behind another page
  await app.until("!Alpine.$data(document.body).batch.running", 20000);
  sources.delay = 0;
  await go("#/sources", "Online sources");
  await has("main", "2 titles without information");
  await has(".unclear", "Nowhere to be found");
  await app.click("Twins", { inside: ".unclear" });
  await has("dialog", "Another");
  await app.click("css:.candidates li:nth-child(2) button");
  await closed();
  const infos = await get("/api/infos");
  assert.ok(Object.values(infos).some((i) => i.title === "Twins" && i.cover && i.cast.length === 2));
  assert.equal(Object.values(infos).find((i) => i.title === "Nevermind").tracks.length, 2);
  // The keys stay out of the catalog, and so out of a backup.
  const files = (dir) => readdirSync(dir, { recursive: true, withFileTypes: true }).filter((f) => f.isFile()).map((f) => join(f.parentPath, f.name));
  const holding = (dir) => files(dir).filter((f) => readFileSync(f).includes("made-up")).map((f) => basename(f));
  assert.deepEqual([holding(docs), holding(home)], [[], ["keys.json"]]);
});

test("looking up one disc from its window", async () => {
  await go("#/unit/1/11", "Storage unit catalog");
  await app.click("Add disc");
  await app.click("Look up");
  await has("dialog[open] h2", "Look up");
  await app.type("css:#l-title", "Nowhere");
  await app.click("Search");
  await has("dialog", "Nothing found");
  await app.choose("css:#l-kind", "movie");
  await app.type("css:#l-title", "A new film");
  await app.type("css:#l-year", "1980");
  await app.key("Enter");
  await has(".candidates", "A new film");
  await app.click("Also use this title for the disc");
  await app.click("Also use this title for the disc");
  await app.click("A new film");
  await app.until(`document.getElementById("d-title").value === "A new film"`);
  await app.click("Add", { inside: "dialog" });
  await toast("Disc has been added");
  const slot = (await get("/api/units/1/discs")).find((d) => d.title === "A new film");
  assert.match(slot.info, /^movie-/);
  await app.click("A new film");
  await has(".linked", "A new film");
  await app.click("Remove link");
  await app.click("Look up");
  await has("dialog[open] h2", "Look up"); // it opens after an answer of the program
  await app.click("Close", { inside: "dialog" });
  await app.click("Look up");
  await app.choose("css:#l-kind", "music");
  await app.type("css:#l-artist", "Somebody");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Update");
  await toast("has been updated");
  assert.equal((await get("/api/units/1/discs")).find((d) => d.title === "A new film").info, "");
});

test("the library in the classic look", async () => {
  await app.type("css:input[aria-label='Find a disc']", "matrix");
  await app.click("Search");
  await page("Disc library");
  await shows("tbody .c-title", ["The Matrix"]);
  await app.type("css:input[aria-label='Search the library']", "");
  await app.choose("css:select[aria-label=Category]", "Music");
  await shows("tbody .c-title", ["Nevermind", "Post"]);
  await app.choose("css:select[aria-label=Category]", "");
  const rename = async (title) => {
    await go("#/unit/3", "Storage unit catalog");
    await app.click("css:#slot-1 .c-title button");
    await app.type("css:#d-title", title);
    await app.click("Update");
    await closed();
    await go("#/library", "Disc library");
  };
  await rename("TWINS!");
  await app.click("Possible duplicates");
  await shows("tbody .c-title", ["Twins", "TWINS!"]);
  await app.click("Possible duplicates");
  await rename("New one");
  await app.click("Title", { inside: "thead" });
  await app.key("/");
  await app.until(`document.activeElement.type === "search"`);
  await app.key("Tab");
});

test("the collection in the modern look", async () => {
  await app.click("Modern look");
  await page("Collection");
  await header("modern");
  await app.click("Collection");
  await app.click("Blade Runner (1982)");
  await has(".details", "Alex Actor");
  await app.key("ArrowDown");
  await app.key("End");
  await has(".details h2", "Zebra crossing");
  await app.key("Home");
  await app.click("The Matrix");
  await app.click("Show in the storage unit");
  await page("A: Films");
  await app.slide("Select a slot", 2);
  await has("output", "A02");
  await app.click("Storage units");
  await page("My units");
  await app.click("Delete Films", { inside: "article" });
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Collection");
  await page("Collection");

  await app.click("Covers");
  const wide = () => app.run(`document.querySelector(".item").offsetWidth`), first = await wide();
  await app.slide("Cover size", 100);
  await app.until(`document.querySelector(".item").offsetWidth !== ${first}`);
  await app.click("Cards");
  await app.click("List");
  await app.choose("Sort by", "year");
  await app.click("Sorted from low to high");
  const years = (await text(".item .y")).filter(Boolean);
  assert.deepEqual(years, years.toSorted().reverse());
  await app.choose("Sort by", "title");
  await app.click("N", { inside: ".letters" });
  await shows(".item .t", ["Nevermind", "New one", "Nowhere to be found"]);
  await app.click("All", { inside: ".letters" });
  for (const by of ["category", "subcategory", "genre", "year", "by", "known"]) {
    await app.choose("css:#g-by", by);
    await has(".groups", { category: "Blu-ray", subcategory: "Comedy", genre: "Grunge", year: "1980s", by: "Nirvana", known: "Not yet" }[by]);
  }
  await app.choose("css:#g-by", "category");
  await app.click("Music", { inside: ".groups" });
  await shows(".item .by", ["Nirvana", "Björk"]);
  await app.click("Nevermind", { inside: ".items" });
  await has(".details", "Second song");
  await app.click("All discs");
  await app.type("css:#lib-find", "alex actor"); // the cast is searched too
  await app.until(`document.querySelectorAll(".item").length === 7`);
  await app.type("css:#lib-find", "");
  await app.click("Duplicates");
  await has(".none", "No discs match");
  await app.click("Duplicates");
  await app.click("Close details");
  await app.run("document.activeElement.blur()");
  await app.key("/");
  await app.until(`document.activeElement.id === "lib-find"`);
});

test("changing a disc from the collection", async () => {
  await app.click("Windows 95", { inside: ".items", times: 2 });
  await has("dialog h2", "Modify disc B03");
  await app.type("css:#d-title", "Windows 98");
  await app.click("Update");
  await has(".details h2", "Windows 98");
  await app.click("Modify");
  await app.click("Cancel", { inside: "dialog" });
  await app.click("Look up", { inside: ".details" });
  await app.type("css:#l-title", "Windows");
  await app.click("Search");
  await app.click("css:.candidates button");
  await has(".details", "Alex Actor");
  await app.click("Remove link");
  await app.until(`!document.querySelector(".details .cast li")`);
  await app.choose("css:#g-by", "unit");
  await app.click("C: Unit C", { inside: ".groups" });
  await app.click("Add a disc");
  await has("dialog h2", "Add disc C02");
  await app.type("css:#d-title", "Æblet");
  await app.click("Add", { inside: "dialog" });
  await toast("Disc has been added");
  await shows(".item .t", ["Æblet", "New one"]);
  await app.click("All discs");
  await app.type("css:#lib-find", "aeblet"); // as it can be typed anywhere
  await shows(".item .t", ["Æblet"]);
  await app.type("css:#lib-find", "music -nevermind");
  await shows(".item .t", ["Post"]);
  await app.type("css:#lib-find", "");
  await go("#/nowhere", "Not found");
  await app.click("My units", { inside: "main" });
  // One that lies on the table is shown there.
  await go("#/unit/2", "B: Unit B");
  await app.click("css:#slot-2 input");
  await app.click("Put on the table");
  await toast("put on the table");
  await go("#/library", "Collection");
  await reload();
  await page("Collection");
  await app.click("Post", { inside: ".items" });
  await app.click("Look up", { inside: ".details" });
  await app.click("css:.candidates button");
  await has(".details", "Second song");
  await app.click("Post", { inside: ".items", times: 2 });
  await app.until(`!!document.querySelector(".thetable .held")`);
});

test("on a narrow screen", async () => {
  await app.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 780, deviceScaleFactor: 2, mobile: true });
  await go("#/library", "Collection");
  await app.click("css:.folderbutton");
  await app.click("A: Films", { inside: ".groups" });
  await app.until(`!document.querySelector(".side.open")`);
  await app.click("Zebra crossing", { inside: ".items" });
  await has(".details h2", "Zebra crossing");
  await app.click("Close details");
  for (const hash of ["#/library", "#/units", "#/unit/1", "#/transfer", "#/sources", "#/categories", "#/help"]) {
    await app.run(`location.hash = "${hash}"`);
    await new Promise((r) => setTimeout(r, 150));
    assert.ok(await app.run("document.documentElement.scrollWidth <= innerWidth"), `${hash} is wider than the screen`);
  }
  await app.click("Menu");
  await app.click("Help", { inside: "header" });
  await page("Help");
  const version = readFileSync(join(root, "VERSION"), "utf8").trim();
  await has("main", `DiscSelector ${version}.`);
  assert.equal(execFileSync(program, ["-version"], { env, encoding: "utf8" }).trim(), `DiscSelector ${version}`);
  await app.send("Emulation.setDeviceMetricsOverride", { width: 1300, height: 900, deviceScaleFactor: 1, mobile: false });
  await app.run(`document.querySelector(".skip").focus()`);
  await app.key("Enter");
  await app.until(`document.activeElement.id === "main"`);
});

test("the phone file", async () => {
  await go("#/transfer", "Import and export");
  await app.click("With small covers");
  const href = await app.run(`document.querySelector("a[href^='/phone.html']").getAttribute("href")`);
  assert.equal(href, "/phone.html?covers=1");
  const html = await (await fetch(url + href)).text(), file = join(top, "phone.html");
  writeFileSync(file, html);
  const phone = await chrome.page();
  await phone.send("Emulation.setDeviceMetricsOverride", { width: 390, height: 780, deviceScaleFactor: 2, mobile: true });
  await phone.go(pathToFileURL(file).href);
  const rows = () => phone.run(`[...document.querySelectorAll("#rows button")].map((b) => b.innerText.replace(/\\s+/g, " "))`);
  await phone.type("css:#find", "bjork");
  assert.match((await rows()).join("|"), /^Table Post Björk · \d{4}$/);
  await phone.type("css:#find", "");
  await phone.choose("css:#unit", "A: Films");
  await phone.choose("css:#category", "DVD");
  await phone.type("css:#find", "matrix keanu");
  assert.deepEqual(await rows(), []);
  await phone.type("css:#find", "matrix alex");
  assert.equal((await rows()).length, 1);
  await phone.click("css:#rows button");
  await phone.until(`document.querySelector("dialog").innerText.includes("Alex Actor") && document.querySelector("dialog img").naturalWidth > 0`);
  await phone.click("Back");
  await phone.choose("css:#unit", "");
  await phone.choose("css:#category", "");
  await phone.type("css:#find", "björk");
  await phone.click("css:#rows button");
  await phone.until(`document.querySelector("dialog").innerText.includes("Second song")`);
  await phone.click("Back");
  assert.match(await phone.run(`document.getElementById("credits").textContent`), /TMDB.*Discogs/);
  assert.ok(await phone.run(`document.querySelector("#credits img[alt=TMDB]").naturalWidth > 0`));
  assert.ok(await phone.run("document.documentElement.scrollWidth <= innerWidth"));
  await keep(phone, "phone.html");
  assert.deepEqual(await phone.problems(), []);
  await phone.close();

  // Many discs come a hundred at a time.
  const many = await chrome.page(), data = JSON.stringify({ made: "2026-01-01", infos: {}, discs: Array.from({ length: 150 }, (_, i) => ({ id: "A" + i, unit: "A: x", title: "Disc " + i })) });
  writeFileSync(file, html.replace(/(id="data">).*?(<\/script>)/s, (_, a, b) => a + data + b));
  await many.go(pathToFileURL(file).href);
  await many.click("Show more");
  assert.equal(await many.run(`document.querySelectorAll("#rows li").length`), 150);
  await keep(many, "phone.html");
  await many.close();
});

test("removing keys and what they brought", async () => {
  await go("#/sources", "Online sources");
  await app.click("Remove all data from Discogs");
  await app.click("Remove");
  await toast("All data from Discogs is gone");
  const infos = await get("/api/infos");
  assert.ok(!Object.keys(infos).some((k) => k.startsWith("master-") || k.startsWith("release-")));
  await app.click("Remove key", { inside: ".box" });
  await toast("The key for TMDB is gone");
  assert.deepEqual((await get("/api/state")).sources, { tmdb: false, discogs: true });
  await go("#/library", "Collection");
  await app.click("All discs");
  await app.click("Nevermind", { inside: ".items" });
  await app.click("Look up", { inside: ".details" });
  await has("dialog", "Nevermind");
  await app.choose("css:#l-kind", "movie");
  await app.click("Search");
  await has("dialog", "TMDB key first");
  assert.match(await app.run(`document.querySelector("dialog[open]").innerText`), /TMDB key first/);
  await app.click("Go to Online sources");
  await page("Online sources");
  await closed();
});

test("back to the classic look, and quit", async () => {
  await app.click("Classic look");
  await header("classic");
  await app.click("Quit");
  await app.click("Quit", { inside: "dialog" });
  await has(".bye", "DiscSelector has stopped");
  assert.deepEqual([...problems, ...await app.problems()], []);
  await keep(app);
  if (server.child.exitCode === null) await new Promise((r) => server.child.once("exit", r));
  assert.equal(server.child.exitCode, 0);
  // It tells what is wrong when it cannot start.
  await assert.rejects(launch("-no-browser", "-addr", "256.0.0.1:1"), (e) => e.code === 1 && /-addr/.test(e.message));
});

test("every button, field and function of the interface was used", () => {
  const left = expected.filter((e) => !used.has(e.key)).map((e) => e.text);
  const source = { "app.js": "internal/web/static/app.js", "print.js": "internal/web/static/print.js", "phone.html": "internal/web/phone.html" };
  const never = [...functions.values()].filter((f) => f.count === 0).map((f) => {
    const all = readFileSync(join(root, source[f.file]), "utf8"), start = f.file === "phone.html" ? all.lastIndexOf("<script>") + 8 : 0;
    return `${source[f.file]}:${all.slice(0, start + f.at).split("\n").length} ${f.name || "(no name)"}`;
  });
  console.log(`handlers used: ${expected.length - left.length} of ${expected.length}, functions used: ${functions.size - never.length} of ${functions.size}`);
  assert.deepEqual([...left, ...never], []);
});
