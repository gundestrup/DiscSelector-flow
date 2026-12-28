// Tests of the interface code, without a browser: node --test internal/web/
// app.js is one Alpine component; here it runs against a small stand-in for the
// browser and the server.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath, pathToFileURL } from "node:url";
import vm from "node:vm";

const here = dirname(fileURLToPath(import.meta.url));
const read = (name) => readFileSync(join(here, name), "utf8");
const script = read("static/app.js"), page = read("static/index.html");
const plain = (v) => JSON.parse(JSON.stringify(v)); // of another realm

const TYPES = [
  { id: "selector-50", name: "Selector 50", capacity: 50, shape: "selector-50", layouts: [{ id: "standard", w: 99.12, h: 129.06, cols: 2, pages: 1, size: "99 × 129 mm" }, { id: "fan", size: "x", estimated: true }] },
  { id: "custom", name: "Other / custom", capacity: 100, shape: "box", layouts: [{ id: "standard", estimated: true }] },
];

// start gives the component, and the requests it makes. answers: "GET /api/x" -> value or Error.
function start(answers = {}, hash = "") {
  let make;
  const calls = [];
  const dialog = () => ({ open: false, showModal() { this.open = true; }, close() { this.open = false; } });
  const toast = { matches: () => false, showPopover() {}, hidePopover() {} };
  const element = () => ({ value: "", focus() {}, scrollIntoView() {}, querySelector: () => null });
  const refs = Object.fromEntries(["askDialog", "moveDialog", "spaceDialog", "discDialog", "renameDialog", "folderDialog"].map((n) => [n, dialog()]));
  Object.assign(refs, { main: element(), find: element(), discForm: { reportValidity: () => true } });
  const location = { hash };
  const streams = []; // the requests that stay open
  class EventSource {
    constructor(url) { Object.assign(this, { url, open: true }); streams.push(this); }
    close() { this.open = false; }
  }
  const world = {
    document: {
      addEventListener: (_, run) => run(), title: "", documentElement: { dataset: {} },
      getElementById: (id) => (id === "toast" ? toast : element()),
      querySelectorAll: () => Object.values(refs).filter((r) => r.open),
    },
    Alpine: { data: (_, f) => { make = f; } }, EventSource,
    fetch: async (url, o) => {
      const key = `${o.method} ${url}`;
      calls.push({ key, body: typeof o.body === "string" ? JSON.parse(o.body) : o.body, catalog: o.headers["X-Catalog"] });
      let v = answers[key];
      if (typeof v === "function") v = v(calls.at(-1));
      if (v === undefined) throw new Error("not expected: " + key);
      if (v instanceof Error) return { ok: false, status: 400, json: async () => ({ error: v.message }) };
      return { ok: true, json: async () => structuredClone(v) };
    },
    location, history: { back() {} }, scrollTo() {}, open() {}, clearTimeout, setTimeout: (f, ms) => setTimeout(f, ms).unref(), URLSearchParams, Intl, FormData, Blob, File, console, structuredClone,
  };
  // The project's own app.js runs in a sandbox here, never untrusted code.
  vm.runInNewContext(script, world, { filename: pathToFileURL(join(here, "static/app.js")).href }); // NOSONAR
  const app = make();
  Object.assign(app, { $refs: refs, $nextTick: (f) => f?.(), $el: element() });
  return { app, calls, location, refs, world, streams };
}

const state = (more = {}) => ({
  catalog: { id: "K1", open: { name: "My discs", path: "/d/My discs", catalog: true }, problem: "", recent: [{ name: "My discs", path: "/d/My discs", catalog: true }, { name: "Old", path: "/d/Old", catalog: false }], parent: "/d", name: "My discs 2" },
  local: true, designs: [], papers: [], settings: {}, badModels: [], models: [], table: [], types: TYPES,
  units: [{ id: 1, label: "A", name: "Films", type: "selector-50", capacity: 50, count: 2 }, { id: 2, label: "B", name: "Music", type: "own-gone", capacity: 9, count: 0 }],
  categories: [{ id: 1, name: "DVD", sameAs: 0, subs: [{ id: 5, name: "Drama" }], original: true }, { id: 2, name: "Blu-ray", sameAs: 1, subs: [{ id: 5, name: "Drama" }], original: true }],
  ...more,
});
const disc = (slot, title, more = {}) => ({ slot, title, artist: "", category: "", subcategory: "", notes: "", ...more });

test("every name the page uses is in the component", () => {
  const { app } = start();
  const known = new Set(Object.getOwnPropertyNames(app));
  const words = new Set("true false null undefined Boolean Number String $event $el".split(" "));
  let text = page;
  for (let before = ""; before !== text;) {
    before = text;
    text = text.replace(/<!--[\s\S]*?-->/g, "");
  }
  const missing = new Set();
  let n = 0;
  for (const [, name, , raw] of text.matchAll(/\s((?:x-[\w:.-]+|:[\w.-]+))=("|')(.*?)\2/g)) {
    if (name === "x-data" || name === "x-ref" || name === "x-cloak") continue;
    const local = new Set([...text.matchAll(/x-for="(\w+) in/g)].map((m) => m[1]));
    const code = raw.replace(/^\w+ in /, "").replace(/'[^']*'/g, "");
    for (const [, before, id] of code.matchAll(/(^|[^\w$.])([A-Za-z_$][\w$]*)/g)) {
      n++;
      if (!known.has(id) && !words.has(id) && !local.has(id)) missing.add(`${id} in ${name}="${raw}"${before && ""}`);
    }
  }
  assert.ok(n > 300, `only ${n} names found`);
  assert.deepEqual([...missing], []);
});

test("every dialog, field label and icon exists", () => {
  for (const [, ref] of script.matchAll(/\$refs\.(\w+)/g)) assert.ok(page.includes(`x-ref="${ref}"`), ref);
  for (const [, id] of page.matchAll(/<label[^>]* for="([^"]+)"/g)) assert.ok(page.includes(`id="${id}"`), id);
  const icons = read("static/icons.svg");
  for (const [, name] of script.matchAll(/\bicon\("([\w-]+)"\)/g)) if (name !== "shape-") assert.ok(icons.includes(`id="${name}"`), name);
});

test("the server knows every address the interface uses", () => {
  const go = read("web.go") + read("setup.go") + read("lookup.go");
  const routes = [...go.matchAll(/"((?:GET|POST|PUT|DELETE) \/[^"]*)"/g)].map((m) => m[1].replace(/\{\w+\}/g, "*"));
  const used = [...script.matchAll(/api\((?:id \? "PUT" : )?"(\w+)", (["`])(\/api\/[^"`]*)\2/g)].map((m) => `${m[1]} ${m[3].replace(/\$\{[^}]*\}/g, "*").replace(/\/$/, "/*").replace(/\?$/, "")}`);
  assert.ok(used.length > 25, `only ${used.length} found`);
  for (const u of used) assert.ok(routes.includes(u) || routes.includes(u + "/*"), u);
});

test("the first start shows the catalog page and nothing else", async () => {
  const closed = { catalog: { id: "", open: { name: "" }, problem: "", recent: [], parent: "/d", name: "My discs" }, local: true, designs: [], papers: [], settings: {} };
  let now = closed;
  const { app, calls, location } = start({ "GET /api/state": () => now, "POST /api/catalog/create": () => { now = state({ units: [] }); return now.catalog; } }, "#/unit/3");
  await app.init();
  assert.equal(app.page, "catalog");
  assert.equal(app.title, "Welcome to DiscSelector");
  assert.deepEqual(plain(app.navItems.map((n) => n.text)), ["Help"]);
  assert.deepEqual(plain(app.newCatalog), { name: "My discs", folder: "/d" });
  await app.createCatalog();
  assert.deepEqual(calls.find((c) => c.key === "POST /api/catalog/create").body, { name: "My discs", folder: "/d" });
  assert.equal(location.hash, "#/");
  await app.route();
  assert.equal(app.page, "welcome");
  assert.equal(app.navItems.length, 5);
});

test("choosing a folder", async () => {
  const listing = (path, catalog, folders = []) => ({ name: path, path, parent: "/", catalog, folders, places: [] });
  const { app, refs } = start({
    "GET /api/state": state(), "GET /api/folders?path=%2Fgone": new Error("this folder cannot be opened"), "GET /api/folders?path=": listing("/home", false),
    "GET /api/folders?path=%2Fd": listing("/d", false, [{ name: "Old", path: "/d/Old", catalog: true }]), "POST /api/catalog/open": state().catalog,
  });
  await app.init();
  app.newCatalog.folder = "/gone";
  await app.chooseParent();
  assert.equal(app.folders.path, "/home"); // a folder that is gone is no dead end
  assert.equal(app.folderBlocked, false);
  app.folderChosen();
  assert.equal(app.newCatalog.folder, "/home");
  await app.chooseCatalog();
  assert.equal(app.folderBlocked, true); // no catalog in it
  await app.enterFolder(app.folders.folders[0]);
  assert.equal(refs.folderDialog.open, false);
  assert.deepEqual(plain(app.otherCatalogs.map((f) => f.name)), ["Old"]);
});

test("a change names the catalog that is shown", async () => {
  const { app, calls } = start({ "GET /api/state": state(), "PUT /api/settings": new Error("another catalog was opened in the meantime. Reload this page") });
  await app.init();
  await app.switchLook();
  assert.equal(calls.at(-1).catalog, "K1");
  assert.match(app.toast.text, /^Another catalog was opened/);
  assert.equal(app.toast.cls, "is-danger");
  assert.equal(app.modern, false); // still the look it had
});

test("one disc in one storage unit", async () => {
  const units = [{ ...state().units[0], count: 1 }];
  const { app } = start({ "GET /api/state": state({ units }), "GET /api/library": [{ ...disc(1, "Post"), unitId: 1, unitLabel: "A", unitName: "Films" }], "GET /api/infos": {} });
  await app.init();
  assert.equal(app.totalText, "You have 1 disc in 1 storage unit.");
  app.deleteUnit(app.units[0]);
  assert.match(app.ask.text, /and 1 disc listed in it/);
  app.go("#/library");
  await app.route();
  assert.equal(app.libInfo, "1 disc");
});

test("search", async () => {
  const all = [
    disc(1, "Blade Runner", { artist: "", notes: "Lent to Bo" }), disc(2, "Runner, the blade"), disc(3, "Post", { artist: "Björk", category: "Music" }),
    disc(4, "Ærø på kryds"), disc(5, "blade runner!"),
  ].map((d) => ({ ...d, unitId: 1, unitLabel: "A", unitName: "Films" }));
  const { app } = start({ "GET /api/state": state({ table: [{ id: 7, from: "B02", ...disc(0, "Loose one") }] }), "GET /api/library": all, "GET /api/infos": {} }, "#/library?q=blade%20runner");
  await app.init();
  const find = (text) => { app.libText = text; app.drawLibrary(); return plain(app.rows.map((r) => r.id)); };
  assert.deepEqual(plain(app.rows.map((r) => r.id)), ["A01", "A02", "A05"]);
  assert.deepEqual(find('"blade runner"'), ["A01", "A05"]);
  assert.deepEqual(find("blade -lent"), ["A02", "A05"]);
  assert.deepEqual(find("BJORK music"), ["A03"]);
  assert.deepEqual(find("aero"), ["A04"]);
  assert.deepEqual(find("b02"), ["Table"]);
  assert.deepEqual(find('"unclosed'), []);
  assert.equal(find("").length, 6);
  assert.equal(find("lent").length, 1);
  assert.equal(app.rows[0].note, "Notes: Lent to Bo");
  app.libText = ""; app.libDuplicates = true; app.drawLibrary();
  assert.deepEqual(plain(app.rows.map((r) => r.id)), ["A01", "A05"]);
  app.libDuplicates = false; app.sortBy("artist");
  assert.equal(app.rows[0].artist, "Björk"); // empty ones last
  app.sortBy("artist");
  assert.equal(app.rows[0].artist, "Björk");
});

test("a unit: rows, selecting and adding a disc", async () => {
  const discs = [disc(1, "One"), disc(2, "Two"), disc(4, "Four")];
  const { app, calls } = start({
    "GET /api/state": state(), "GET /api/units/1/discs": discs, "GET /api/library": [], "PUT /api/units/1/discs/3": "ok",
    "POST /api/units/1/move": (c) => (c.body.toSlot === 1 ? new Error("A01 is not empty") : [5, 6]),
  }, "#/unit/1");
  await app.init();
  assert.equal(app.rows.length, 50);
  assert.equal(app.nextFree, 3);
  assert.equal(app.rows[2].actText, "Add a disc in A03");
  app.pick({ target: { checked: true } }, { slot: 1 });
  app.pick({ target: { checked: true }, shiftKey: true }, { slot: 4 });
  assert.deepEqual(plain(app.picked), [1, 2, 4]); // not the empty slot
  await app.moveTo([1, 2], 1, 1);
  assert.match(app.toast.text, /A01 is not empty/);
  await app.moveTo([1, 2], 1, 5);
  assert.equal(app.toast.text, "Moved 2 discs to A05, A06.");
  await app.editDisc(3);
  Object.assign(app.disc, { title: "Three" });
  await app.saveDisc(false);
  const put = calls.find((c) => c.key === "PUT /api/units/1/discs/3");
  assert.equal(put.body.isNew, true); // so that the server refuses a slot that was filled meanwhile
  app.sortBy("title");
  assert.deepEqual(plain(app.rows.map((r) => r.title)), ["Four", "One", "Two"]);
});

test("models and categories in words", async () => {
  const mine = { id: "wooden-box", name: "Wooden box", capacity: 90, w: 200, h: 120.5, cols: 3, pages: 2, overview: true, color: "#112233" };
  const own = { id: "own-wooden-box", name: "Wooden box", capacity: 90, shape: "box", own: true, picture: "", layouts: [{ id: "all" }] };
  const { app, calls } = start({ "GET /api/state": state({ models: [mine], types: [own, ...TYPES] }), "GET /api/library": [disc(1, "x", { category: "Blu-ray", subcategory: "War" })], "PUT /api/models/wooden-box": mine }, "#/model/wooden-box");
  await app.init();
  assert.equal(app.typeName("own-gone"), "Missing model (gone.json)");
  assert.equal(app.typeName("own-wooden-box"), "Wooden box");
  assert.equal(app.modelText(mine), "90 discs, sheet 200 × 120.5 mm, 3 columns, 2 pages and an overview");
  assert.equal(app.page, "model");
  assert.equal(app.modelRows, "That gives 15 rows in each column.");
  assert.match(app.previewUrl, /capacity=90&w=200&h=120.5&cols=3&pages=2&overview=1&color=%23112233/);
  app.startFrom("selector-50");
  assert.equal(app.model.w, 99.1);
  await app.saveModel();
  assert.equal(calls.find((c) => c.key.startsWith("PUT")).body.capacity, 50);
  (await app.showCategories(2))();
  assert.equal(app.subHeading, "Sub-categories, shared with DVD");
  assert.equal(app.unlisted[0].text, "Blu-ray, War (1)");
});

test("the table, dragging and making room", async () => {
  let now = state({ table: [{ id: 7, from: "B02", ...disc(0, "Loose") }] });
  const { app, calls, refs } = start({
    "GET /api/state": () => now, "GET /api/units/1/discs": [disc(1, "One"), disc(2, "Two")], "POST /api/units/1/table": "ok", "DELETE /api/units/1/discs/1": "ok",
    "PUT /api/table/7/units/1/3": "ok", "DELETE /api/table/7": "ok", "POST /api/units/1/move": [9],
    "POST /api/units/1/space": (c) => (c.body.count > 9 ? new Error("there is not enough room") : { first: 1, last: c.body.count, moved: 2 }),
  }, "#/unit/1");
  await app.init();
  const drag = { dataTransfer: { setData() {} }, preventDefault() {} };
  const last = () => plain(calls.filter((c) => !c.key.startsWith("GET")).at(-1).body ?? null);
  assert.equal(app.tableTitle, "The table (1)");

  app.hold(7);
  assert.equal(app.rows[2].actText, "Put the disc in A03");
  await app.rowAction(app.rows[2]);
  assert.equal(app.toast.text, "Put in A03.");
  assert.equal(app.held, 0);
  app.dragLoose(drag, { id: 7 });
  app.dragOver(drag, app.rows[2]);
  assert.equal(app.rowClass(app.rows[2]).over, true);
  await app.drop(app.rows[2]);

  app.picked = [1, 2];
  app.dragRow(drag, app.rows[1]); // one of the selected takes the others along
  await app.drop(app.rows[8]);
  assert.deepEqual(last(), { slots: [1, 2], toUnit: 1, toSlot: 9 });
  app.dragRow(drag, app.rows[1]);
  app.dragOverTable(drag);
  await app.dropOnTable();
  assert.deepEqual(last(), { slots: [2] });
  assert.equal(await app.drop(app.rows[2]), undefined); // nothing is being dragged

  app.openSpace();
  await app.previewSpace();
  assert.equal(app.plan.text, "Then A01 is empty. 2 discs will move and get a new number.");
  app.space.count = 10;
  await app.previewSpace();
  assert.equal(app.planBlocked, true);
  app.space.count = 3;
  await app.spaceNow();
  assert.equal(app.toast.text, "A01 to A03 are empty now.");
  assert.equal(last().preview, false);

  app.rowAction(app.rows[0]);
  assert.equal(refs.askDialog.open, true); // nothing goes without asking
  assert.ok(!calls.some((c) => c.key === "DELETE /api/units/1/discs/1"));
  await app.confirmed();
  assert.ok(calls.some((c) => c.key === "DELETE /api/units/1/discs/1"));
  now = state({ table: [] });
  app.deleteLoose({ id: 7, title: "Loose" });
  await app.confirmed();
  assert.equal(app.tableTitle, "The table");
});

test("importing", async () => {
  const found = { header: ["Disc ID", ""], sample: [["A01", "x"]], mapping: { id: 0, title: 1 }, units: [{ label: "A", new: true, rows: 1, capacity: 50 }], added: 1, updated: 0, unchanged: 0, conflicts: 2, problems: ["Row 3"] };
  const { app, calls } = start({ "GET /api/state": state(), "POST /api/import": found }, "#/transfer");
  await app.init();
  await app.startImport(new File(["x"], "discs.csv"));
  const sent = () => { const f = calls.filter((c) => c.key === "POST /api/import").at(-1).body; return { options: JSON.parse(f.get("options")), commit: f.get("commit") }; };
  assert.equal(sent().commit, null); // only looked at
  assert.equal(app.importText, "Import 1 disc");
  assert.deepEqual(plain(app.stats.map((s) => s.n)), ["1", "2", "1"]);
  assert.equal(app.sampleHead[1].text, "Column 2");
  await app.impType("A", "selector-50");
  await app.impMap("title", "-1");
  await app.impMap("artist", "1");
  assert.deepEqual(sent().options.mapping, { id: 0, title: 1, artist: 1 });
  assert.deepEqual(sent().options.types, { A: "selector-50" });
  await app.importNow();
  assert.equal(sent().commit, "1");
  assert.equal(app.toast.text, "Imported 1 disc.");
});

test("printing remembers its settings per model", async () => {
  const { app, calls } = start({ "GET /api/state": state({ settings: { print: { paper: "legal" }, layouts: { "selector-50": "fan" } } }), "PUT /api/settings": "ok" }, "#/print/1");
  await app.init();
  assert.match(app.previewUrl, /^\/print\/unit\/1\?paper=legal&design=black&.*layout=fan/);
  assert.equal(app.estimated, true);
  await app.setMeasured("sx", { value: "148", reportValidity: () => true });
  assert.equal(app.print.sx, 101.351); // 150 mm came out as 148
  await app.setPrint("layout", "standard");
  assert.deepEqual(calls.at(-1).body.layouts, { "selector-50": "standard" });
  assert.equal(calls.at(-1).body.print.paper, "legal");
  assert.match(app.sizeText, /99 × 129 mm/);
});

test("a unit whose model file is gone cannot be printed", async () => {
  const { app } = start({ "GET /api/state": state() }, "#/print/2");
  await app.init();
  assert.equal(app.page, "nomodel");
  assert.equal(app.lostFile(app.unit.type), "gone.json");
  assert.equal(app.lostFile("selector-50"), "");
});

test("fill bars have a value from the start", () => {
  // Alpine leaves out a value that is the default already, and a bar without one looks half full.
  const bars = page.match(/<progress [^>]*>/g);
  assert.ok(bars.length >= 2);
  for (const b of bars) assert.match(b, / value="0"/);
});

test("changing categories", async () => {
  const ok = Object.fromEntries(["PUT /api/categories/1", "PUT /api/categories/2", "DELETE /api/categories/1", "PUT /api/subcategories/5", "DELETE /api/subcategories/5", "POST /api/categories/1/subcategories", "POST /api/categories/1/restore", "POST /api/categories/restore"].map((k) => [k, "ok"]));
  const { app, calls, refs } = start({ "GET /api/state": state(), "GET /api/library": [disc(1, "x", { category: "DVD", subcategory: "Drama" }), disc(2, "y", { category: "Tape" })], "POST /api/categories": 1, ...ok }, "#/categories/1");
  await app.init();
  const did = (key) => calls.some((c) => c.key === key);
  app.renameSub({ id: 5, name: "Drama" });
  assert.equal(app.rename.note, "1 disc has it and will get the new name.");
  await app.renameNow();
  assert.ok(did("PUT /api/subcategories/5"));
  app.newSub = "War";
  await app.addSub();
  await app.deleteSub({ id: 5, name: "Drama" });
  await app.listIt(app.unlisted[0]);
  assert.equal(calls.find((c) => c.key === "POST /api/categories").body.name, "Tape");
  app.pickCategory(app.categories[0]);
  app.cat.sameAs = 2; // its own list would be lost, so it asks
  app.saveCategory();
  assert.equal(refs.askDialog.open, true);
  assert.ok(!did("PUT /api/categories/1"));
  await app.confirmed();
  assert.ok(did("PUT /api/categories/1"));
  for (const [ask, key] of [["deleteCategory", "DELETE /api/categories/1"], ["restoreCategory", "POST /api/categories/1/restore"], ["resetCategories", "POST /api/categories/restore"]]) {
    app.pickCategory(app.categories[0]);
    app[ask]();
    assert.ok(!did(key), ask);
    await app.confirmed();
    assert.ok(did(key), ask);
  }
});

test("a program that stopped, and quitting", async () => {
  const { app, world, streams } = start({ "GET /api/state": state(), "POST /api/quit": "bye" });
  await app.init();
  assert.deepEqual(streams.map((s) => [s.url, s.open]), [["/api/alive", true]]); // the program knows there is a page
  app.quit();
  await app.confirmed();
  assert.equal(app.stopped, true);
  assert.equal(streams[0].open, false); // it does not go on calling
  world.fetch = async () => { throw new TypeError("Failed to fetch"); };
  await app.attempt(() => app.reload());
  assert.match(app.toast.text, /not running any more/);
});

// A slow answer or a search that waits must not draw on the page that came after.
test("a page that was left is not drawn any more", async () => {
  let let1;
  const slow = new Promise((r) => { let1 = r; });
  const disc = (unitId, slot, title) => ({ unitId, slot, title, artist: "", category: "", subcategory: "", notes: "", id: "A0" + slot, unit: "A: Films" });
  const { app, location, world } = start({
    "GET /api/state": state(), "GET /api/library": [disc(1, 1, "One"), disc(1, 2, "Two")], "GET /api/infos": {},
    "GET /api/units/1/discs": [disc(1, 1, "One")], "GET /api/units/2/discs": [],
  }, "#/library");
  await app.init();
  assert.equal(app.rows.length, 2);
  location.hash = "#/unit/2";
  await app.route();
  const rows = plain(app.rows);
  app.drawLibrary(); // the search that was still waiting
  assert.deepEqual(plain(app.rows), rows);

  location.hash = "#/unit/1";
  await app.route();
  const fetch = world.fetch;
  world.fetch = async (url, o) => { if (url === "/api/state") await slow; return fetch(url, o); };
  const late = app.refresh();
  location.hash = "#/help";
  await app.route();
  let1();
  await late;
  assert.equal(app.page, "help");
});

test("the answer to an older import check is dropped", async () => {
  const waiting = [];
  const { app, world } = start({ "GET /api/state": state() }, "#/transfer");
  await app.init();
  const found = (added) => ({ added, updated: 0, unchanged: 0, conflicts: 0, units: [], problems: [], mapping: {}, header: [], sample: [] });
  world.fetch = () => new Promise((r) => { waiting.push((v) => r({ ok: true, json: async () => v })); });
  const all = [app.startImport(new File(["x"], "x.csv")), app.impSet("overwrite", true)];
  await new Promise((r) => { setTimeout(r, 5); });
  waiting[1](found(2));
  waiting[0](found(1));
  await Promise.all(all);
  assert.equal(app.found.added, 2);
});
