// The whole interface is one Alpine component, "app". The server sends plain
// JSON; index.html holds the markup. Titles are only ever bound with x-text.
// The route table is a Map, so a URL name cannot reach prototype methods.
"use strict";

const collator = new Intl.Collator(undefined, { sensitivity: "base", numeric: true });
const discId = (label, slot) => label + String(slot).padStart(2, "0");
const icon = (name) => "icons.svg#" + name;
const uniq = (list) => [...new Set(list.filter(Boolean))].sort(collator.compare);
const count = (n) => `${n.toLocaleString()} ${n === 1 ? "disc" : "discs"}`;
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

const COLUMNS = [
  { key: "slot", text: "ID", cls: "" },
  { key: "artist", text: "Artist/Author", cls: "c-artist" },
  { key: "title", text: "Title", cls: "c-title" },
  { key: "category", text: "Category", cls: "c-category" },
  { key: "subcategory", text: "Sub-category", cls: "c-subcategory" },
];
const FIELDS = Object.entries({
  id: "Disc ID", artist: "Artist/Author", title: "Title", category: "Category",
  subcategory: "Sub-category", notes: "Notes", unit: "Unit name", type: "Unit type",
}).map(([key, text]) => ({ key, text, inputId: "map-" + key }));

// The catalog this page shows. The server refuses a change meant for another
// one, after a different catalog was opened in a second tab.
let shown = "";

async function api(method, url, body) {
  const raw = body instanceof FormData || body instanceof Blob;
  let r;
  try {
    r = await fetch(url, {
      method,
      body: body === undefined ? undefined : raw ? body : JSON.stringify(body),
      headers: { ...(shown && { "X-Catalog": shown }), ...(body !== undefined && !raw && { "Content-Type": "application/json" }) },
    });
  } catch {
    throw new Error("DiscSelector is not running any more. Start it again and reload this page.");
  }
  const v = await r.json();
  if (!r.ok) throw new Error(v.error || r.statusText);
  return v;
}

// slotsText names slots briefly: B02, B05 to B09.
function slotsText(label, slots) {
  const runs = [];
  for (const s of slots) {
    if (runs.length && runs.at(-1)[1] === s - 1) runs.at(-1)[1] = s; else runs.push([s, s]);
  }
  return runs.map(([a, b]) => discId(label, a) + (b > a ? (b === a + 1 ? ", " : " to ") + discId(label, b) : "")).join(", ");
}

// sorter compares two discs. Empty cells go last, whichever way the list is sorted.
function sorter(key, dir) {
  const place = (a, b) => collator.compare(a.id, b.id);
  return (a, b) => {
    if (key === "slot") return place(a, b) * dir;
    if (!a[key] !== !b[key]) return a[key] ? -1 : 1;
    return collator.compare(a[key], b[key]) * dir || place(a, b);
  };
}

// fold makes a search blind to case and accents: "bjork" finds Björk.
const LETTERS = { ø: "o", æ: "ae", œ: "oe", ß: "ss", ð: "d", þ: "th", ł: "l", đ: "d" };
const fold = (s) => s.toLocaleLowerCase().normalize("NFD").replace(/\p{M}+/gu, "").replace(/[øæœßðþłđ]/g, (c) => LETTERS[c]);

// terms splits a search into words, "exact phrases" and -words to leave out.
function terms(text) {
  const all = (fold(text).match(/-?"[^"]*"?|\S+/g) ?? []).map((w) => {
    const not = w.length > 1 && w[0] === "-";
    return { not, text: (not ? w.slice(1) : w).replaceAll('"', "").trim() };
  }).filter((w) => w.text);
  return { has: all.filter((w) => !w.not).map((w) => w.text), not: all.filter((w) => w.not).map((w) => w.text) };
}

// Every picture of a storage unit has this size; the server takes no other.
const PICTURE = { w: 640, h: 400 };
async function fitPicture(file) {
  let image;
  try { image = await createImageBitmap(file); } catch { throw new Error("That file cannot be read as a picture. Choose a JPEG, PNG or WebP file."); }
  const canvas = Object.assign(document.createElement("canvas"), { width: PICTURE.w, height: PICTURE.h });
  const scale = Math.min(PICTURE.w / image.width, PICTURE.h / image.height);
  const w = image.width * scale, h = image.height * scale;
  const pen = canvas.getContext("2d");
  pen.imageSmoothingQuality = "high";
  pen.drawImage(image, (PICTURE.w - w) / 2, (PICTURE.h - h) / 2, w, h);
  image.close();
  return { url: canvas.toDataURL("image/png"), blob: await new Promise((done) => canvas.toBlob(done, "image/png")) };
}

const same = (a, b) => collator.compare(a, b) === 0;
const sameTitle = (d) => (d.artist + "|" + d.title).toLocaleLowerCase().replace(/[^\p{L}\p{N}|]+/gu, "");

// Kept outside the component, because Alpine would wrap them in proxies.
let library = []; // every disc, for the library page
let importFile = null, previews = 0;
let picture = null; // of the model being edited: a Blob to store
let uses = new Map(); // how many discs have a category, or category and sub-category
let askRun = null;
let toastTimer = 0;
let dragged = null; // {slots} from the open unit, or {loose} from the table
let lastPick = 0; // where a Shift-click starts
let asked = 0; // the latest preview of a move; slower, older ones are dropped
let turn = 0; // the latest navigation; slower, older ones are dropped
let infos = {}; // what TMDB and Discogs know, by key
let todo = []; // titles without any of that
let lookDone = null; // gets the title chosen in the lookup window
let looked = 0; // the latest search there; slower, older ones are dropped
let settingsSave = Promise.resolve(); // saves go in order, so the newest settings stay
let alive = null; // held open: it tells the program that there still is a window

const NAV = [
  { href: "#/", text: "My units", icon: icon("units"), pages: ["welcome", "units", "unit", "print", "properties"] },
  { href: "#/library", text: "Library", icon: icon("library"), pages: ["library"] },
  { href: "#/transfer", text: "Import / export", icon: icon("transfer"), pages: ["transfer"] },
  { href: "#/models", text: "Set up", icon: icon("setup"), pages: ["models", "model", "categories", "catalog", "sources"] },
  { href: "#/help", text: "Help", icon: icon("help"), pages: ["help"] },
];
// The modern look opens with the collection instead of the storage units.
const NAV_MODERN = [{ ...NAV[1], href: "#/", text: "Collection" }, { ...NAV[0], href: "#/units", text: "Storage units" }, ...NAV.slice(2)];

const VIEW = { shape: "list", size: 140, folderBy: "unit" };
const VIEWS = [{ id: "list", name: "List", icon: icon("view-list") }, { id: "cards", name: "Cards", icon: icon("view-cards") }, { id: "covers", name: "Covers", icon: icon("view-covers") }];
const SORTS = [{ key: "title", text: "Title" }, { key: "slot", text: "ID" }, { key: "by", text: "Artist/Director" }, { key: "year", text: "Year" }, { key: "category", text: "Category" }];
const FOLDERS = [
  { id: "unit", name: "Storage unit", of: (d) => [d.place] },
  { id: "category", name: "Category", of: (d) => [d.category] },
  { id: "subcategory", name: "Sub-category", of: (d) => [d.subcategory] },
  { id: "genre", name: "Genre", of: (d) => d.about?.genres ?? [""] },
  { id: "year", name: "Decade", of: (d) => [d.year ? Math.floor(d.year / 10) * 10 + "s" : ""] },
  { id: "by", name: "Artist/Director", of: (d) => [d.by] },
  { id: "known", name: "Looked up", of: (d) => [d.about ? "Yes" : "Not yet"] },
];
const ALL = "*"; // the folder with everything
const LETTERS_OF = [{ key: "", text: "All" }, { key: "#", text: "0-9" }, ...Array.from("ABCDEFGHIJKLMNOPQRSTUVWXYZ", (l) => ({ key: l, text: l }))];
const letterOf = (name) => { const l = fold(name).charAt(0).toUpperCase(); return l >= "A" && l <= "Z" ? l : "#"; };

const SOURCE_CODE = "https://github.com/gundestrup/DiscSelector-flow";
const FLOW_SITE = "https://gundestrup.github.io/flow/"; // the programs this one is part of
const SOURCES = [
  { id: "tmdb", name: "TMDB", what: "Films and series: covers, descriptions, cast and directors.", url: "https://www.themoviedb.org/settings/api", where: "Get a key at themoviedb.org",
    fields: [{ id: "tmdb", text: "API key or API read access token" }], logo: "tmdb.svg", notice: "This product uses the TMDB API but is not endorsed or certified by TMDB." },
  { id: "discogs", name: "Discogs", what: "Music: covers, track lists, labels and genres.", url: "https://www.discogs.com/settings/developers", where: "Get a token at discogs.com",
    fields: [{ id: "discogsToken", text: "Personal access token" }, { id: "discogsKey", text: "Or a consumer key" }, { id: "discogsSecret", text: "with its consumer secret" }], notice: "Not affiliated with, sponsored or endorsed by Discogs." },
];
const sourceOf = (kind) => (kind === "music" ? "discogs" : "tmdb");
const coverOf = (i) => (i?.cover ? `/covers/${i.key}?v=${i.fetched}` : null);
const joined = (...parts) => parts.flat().filter(Boolean).join(" · ");
const refOf = (d) => (d.loose ? { loose: d.loose, title: d.title } : { unitId: d.unitId, slot: d.slot, title: d.title });

// What the server leaves out while no catalog is open.
const NOTHING = { units: [], table: [], types: [], models: [], badModels: [], categories: [] };

document.addEventListener("alpine:init", () => {
  Alpine.data("app", () => ({
    flowSite: FLOW_SITE,
    running: false,
    stopped: false,
    ...NOTHING, designs: [], papers: [], settings: {}, version: "", sourceCode: SOURCE_CODE,
    catalog: { id: "", open: {}, problem: "", recent: [] }, local: true,
    newCatalog: { name: "", folder: "" }, folders: { places: [], folders: [], path: "", parent: "", catalog: false, error: "", creating: false },
    page: "", title: "",
    menuOpen: false, findText: "",
    toast: { text: "", cls: "", icon: icon("tick") },
    ask: { title: "", text: "", action: "" },
    columns: COLUMNS, fields: FIELDS,
    rows: [], sortKey: "slot", sortDir: 1,
    unit: {}, discs: [], picked: [], held: 0, overTable: false, hit: 0, over: 0, railSlot: 1,
    move: {}, space: {}, plan: { text: "", bad: false },
    prop: {},
    disc: {}, categoryNames: [], usedSubcategories: {},
    model: {}, cat: {}, newCategory: "", newSub: "", unlisted: [], rename: {},
    libText: "", libCategory: "", libDuplicates: false, libInfo: "",
    view: { ...VIEW }, views: VIEWS, sorts: SORTS, folderKinds: FOLDERS.map(({ id, name }) => ({ id, name })),
    libLetter: "", letters: LETTERS_OF, groups: [], folder: ALL, foldersOpen: false, chosen: null,
    sources: {}, newKeys: {}, testing: "",
    batch: { running: false, stop: false, total: 0, done: 0, found: 0, ended: false, unclear: [] },
    lookup: { kind: "video", title: "", artist: "", year: "", whole: "", list: [], busy: false, error: "", needsKey: false, nothing: false, canCopy: false, copy: false },
    phoneCovers: false,
    print: {}, previewUrl: "",
    orders: [{ id: "slot", name: "By slot number" }, { id: "title", name: "By title" }, { id: "artist", name: "By artist/author" }],
    found: null, impOptions: {}, reading: "", dropping: false,

    async init() {
      await this.attempt(() => this.reload());
      this.running = true;
      alive = new EventSource("/api/alive");
      await this.route();
    },

    // attempt tells the user what went wrong, so nothing fails in silence.
    async attempt(fn) {
      try { return await fn(); } catch (e) { this.notify(e.message, true); }
    },
    notify(text, bad = false) {
      this.toast = { text: text.charAt(0).toUpperCase() + text.slice(1), cls: bad ? "is-danger" : "is-success", icon: icon(bad ? "del" : "tick") };
      const box = document.getElementById("toast"); // $refs fails once the clicked button is gone
      if (box.matches(":popover-open")) box.hidePopover();
      box.showPopover();
      clearTimeout(toastTimer);
      toastTimer = setTimeout(() => box.hidePopover(), bad ? 8000 : 3500);
    },
    async reload() {
      const state = await api("GET", "/api/state");
      shown = state.catalog.id;
      Object.assign(this, NOTHING, state);
      this.view = { ...VIEW, ...this.settings.view };
      this.applyLook();
    },
    async saveSettings(patch) {
      const before = this.settings;
      this.settings = { ...before, ...patch };
      const mine = this.settings, previous = settingsSave;
      const save = (async () => {
        try { await previous; } catch { /* a failed save must not stop the next */ }
        return api("PUT", "/api/settings", this.settings);
      })();
      settingsSave = save;
      try { await save; } catch (e) { if (this.settings === mine) this.settings = before; throw e; }
    },

    /* ---------- frame ---------- */

    get modern() { return this.settings.ui === "modern"; },
    get classic() { return !this.modern; },
    get versionText() { return `DiscSelector ${this.version}. Copyright © 2026 Svend Gundestrup.`; },
    get lookText() { return this.modern ? "Classic look" : "Modern look"; },
    get menuClass() { return this.menuOpen ? "is-active" : ""; },
    applyLook() {
      const root = document.documentElement;
      root.dataset.ui = this.modern ? "modern" : "classic";
      // The modern look follows the light or dark setting of the computer.
      if (this.modern) delete root.dataset.theme; else root.dataset.theme = "light";
    },
    switchLook() {
      return this.attempt(async () => {
        await this.saveSettings({ ui: this.modern ? "classic" : "modern" });
        this.applyLook();
        this.setTitle();
        if (this.page === "unit") this.drawSlits();
        if (["units", "library"].includes(this.page)) await this.route(); // each look starts with another page
      });
    },
    get isOpen() { return this.catalog.id !== ""; },
    get navItems() { return !this.isOpen ? NAV.slice(-1) : this.modern ? NAV_MODERN : NAV; },
    get unitsHref() { return this.modern ? "#/units" : "#/"; },
    get canFind() { return this.isOpen && !this.browsing; },
    navCurrent(n) { return n.pages.includes(this.page) ? "page" : null; },
    navClass(n) { return this.navCurrent(n) ? "is-active" : ""; },
    find() { this.go("#/library?q=" + encodeURIComponent(this.findText)); },
    skip() { this.$refs.main.focus(); },
    focusOn(el) { this.$nextTick(() => el.focus()); },
    back() { history.back(); },
    shortcut(e) {
      if (e.key !== "/" || !this.isOpen || e.target.closest("input, textarea, select, dialog")) return;
      e.preventDefault();
      if (this.browsing) return document.getElementById("lib-find").focus();
      this.menuOpen = true;
      this.$nextTick(() => this.$refs.find.focus());
    },
    closeDialogs() { for (const d of document.querySelectorAll("dialog[open]")) d.close(); },
    confirm(title, text, action, run) {
      this.ask = { title, text, action };
      askRun = run;
      this.$refs.askDialog.showModal();
    },
    confirmed() {
      return this.attempt(async () => { await askRun(); this.$refs.askDialog.close(); });
    },
    quit() {
      this.confirm("Quit DiscSelector?", "Everything is saved. Start the program again to continue.", "Quit", async () => {
        await api("POST", "/api/quit");
        alive.close(); // or it keeps trying to reach the program
        this.running = false;
        this.stopped = true;
      });
    },

    /* ---------- routing ---------- */

    go(hash) { if (location.hash === hash) return this.route(); location.hash = hash; },
    route() {
      return this.attempt(async () => {
        const mine = ++turn;
        const [path, query = ""] = location.hash.slice(1).split("?");
        const [, name = "", id, slot] = path.split("/");
        const routes = new Map([
          ["", () => (this.modern && this.units.length ? this.showLibrary("") : this.showUnits())],
          ["units", () => this.showUnits()],
          ["unit", () => this.showUnit(id, Number(slot))],
          ["properties", () => this.showProperties(id)],
          ["table", () => this.showTable(Number(id))],
          ["print", () => this.showPrint(id)],
          ["library", () => this.showLibrary(new URLSearchParams(query).get("q") ?? "")],
          ["transfer", () => this.showTransfer()],
          ["models", () => () => { this.page = "models"; }],
          ["model", () => this.showModel(id)],
          ["categories", () => this.showCategories(Number(id))],
          ["catalog", () => this.showCatalog()],
          ["sources", () => this.showSources()],
          ["help", () => () => { this.page = "help"; }],
        ]);
        const open = routes.get(this.isOpen || name === "help" ? name : "catalog") ?? (() => this.missing());
        // Each page loads its data first and is shown in one go afterwards.
        const show = typeof open === "function" ? await open() : this.missing()();
        if (mine !== turn) return;
        this.closeDialogs();
        this.menuOpen = false;
        show();
        this.setTitle();
        if (!Number(slot)) scrollTo(0, 0);
      });
    },
    missing() { return () => { this.page = "missing"; }; },
    setTitle() {
      const u = this.unit;
      this.title = {
        welcome: "Welcome",
        units: this.modern ? "My units" : "My storage units",
        unit: this.modern ? this.unitText(u) : "Storage unit catalog",
        properties: this.prop.id ? "Storage unit properties" : "Add storage unit",
        print: "Titlesheet for " + this.unitText(u), nomodel: "Titlesheet for " + this.unitText(u),
        library: this.modern ? "Collection" : "Disc library",
        transfer: "Import and export",
        models: "Your own models",
        model: this.model.id ? "Change model" : "New model",
        categories: "Categories",
        sources: "Online sources",
        catalog: this.isOpen ? "Catalog folder" : "Welcome to DiscSelector",
        help: "Help",
      }[this.page] ?? "Not found";
      document.title = this.title + (this.isOpen ? " - DiscSelector" : "");
    },

    /* ---------- storage units ---------- */

    typeOf(id) { return this.types.find((t) => t.id === id) ?? this.types.find((t) => t.id === "custom"); },
    // The model of a unit can be missing when its file was taken out of the folder.
    lostFile(id) { return id?.startsWith("own-") && this.typeOf(id).id !== id ? id.slice(4) + ".json" : ""; },
    typeName(id) { const lost = this.lostFile(id); return lost ? `Missing model (${lost})` : this.typeOf(id).name; },
    typeChoice(t) { return t.own ? t.name + " (your own model)" : t.name + (t.layouts[0].estimated && t.id !== "custom" ? " - sheet size estimated" : ""); },
    shape(id) { return icon("shape-" + (this.typeOf(id)?.shape ?? "selector")); },
    pictureOf(id) { return this.typeOf(id)?.picture || null; },
    unitById(id) { return this.units.find((u) => u.id === Number(id)); },
    unitText(u) { return `${u.label}: ${u.name}`; },
    unitHref(u) { return "#/unit/" + u.id; },
    printHref(u) { return "#/print/" + u.id; },
    editHref(u) { return "#/properties/" + u.id; },
    fillText(u) { return `${u.count} / ${u.capacity}`; },
    says(what, u) { return `${what} ${u.name}`; },
    sideCurrent(u) { return u.id === this.unit.id && ["unit", "print", "properties"].includes(this.page) ? "page" : null; },
    sideClass(u) { return this.sideCurrent(u) ? "is-active" : ""; },
    openUnit(id) { this.go("#/unit/" + id); },
    get totalText() {
      const n = this.units.reduce((sum, u) => sum + u.count, 0);
      return `You have ${count(n)} in ${this.units.length} storage ${this.units.length === 1 ? "unit" : "units"}` + (this.table.length ? ` and ${this.table.length} on the table.` : ".");
    },

    showUnits() {
      return () => { this.page = this.units.length ? "units" : "welcome"; };
    },
    deleteUnit(u) {
      this.confirm(`Delete ${this.unitText(u)}?`, u.count
        ? `This removes the storage unit and ${count(u.count)} listed in it. It cannot be undone. Export a backup first if you are unsure.`
        : "This storage unit is empty. Deleting it cannot be undone.", "Delete", async () => {
        await api("DELETE", "/api/units/" + u.id);
        await this.reload();
        this.go(this.unitsHref);
        this.notify("Storage unit has been deleted.");
      });
    },
    freeLabel() {
      const used = new Set(this.units.map((u) => u.label));
      for (let i = 0; i < 702; i++) {
        const l = (i >= 26 ? String.fromCharCode(64 + Math.floor(i / 26)) : "") + String.fromCharCode(65 + (i % 26));
        if (!used.has(l)) return l;
      }
      return "";
    },
    showProperties(id) {
      const u = this.unitById(id);
      if (!u && id !== "new") return this.missing();
      return () => {
        this.unit = u ?? {};
        this.prop = u
          ? { id: u.id, label: u.label, name: u.name, type: u.type, capacity: u.capacity, action: "Update" }
          : { id: 0, label: this.freeLabel(), name: "", type: this.units.at(-1)?.type ?? "selector-100", capacity: 100, action: "Add" };
        this.page = "properties";
      };
    },
    get propHolds() { return this.prop.type === "custom" ? "" : `Holds ${this.typeOf(this.prop.type).capacity} discs.`; },
    saveUnit() {
      return this.attempt(async () => {
        const { id, label, name, type, capacity } = this.prop;
        const saved = await api(id ? "PUT" : "POST", "/api/units" + (id ? "/" + id : ""), { label, name, type, capacity: Number(capacity) });
        await this.reload();
        this.go("#/unit/" + saved.id);
        this.notify(id ? "Storage unit has been updated." : "Storage unit has been added.");
      });
    },

    /* ---------- one unit ---------- */

    async showUnit(id, slot) {
      const u = this.unitById(id);
      if (!u) return this.missing();
      const discs = await api("GET", `/api/units/${u.id}/discs`);
      return () => {
        const another = this.unit.id !== u.id || this.page !== "unit";
        this.unit = this.unitById(id) ?? u;
        this.discs = discs;
        if (another) Object.assign(this, { sortKey: "slot", sortDir: 1, railSlot: 1, rows: [] });
        this.picked = [];
        lastPick = 0;
        if (!this.table.some((l) => l.id === this.held)) this.held = 0;
        this.page = "unit";
        this.hit = 0;
        this.drawUnit();
        this.$nextTick(() => { this.drawSlits(); if (slot) this.reveal(slot, true); });
      };
    },
    // refresh shows the page again after a change, without touching the history.
    async refresh(slot) {
      const mine = turn, here = () => mine === turn; // not when another page was opened meanwhile
      await this.reload();
      if (!here()) return;
      if (this.page === "library") {
        if (this.unit.id) await this.useUnit(this.unit.id);
        if (here()) await this.loadLibrary();
        return this.drawLibrary();
      }
      const show = await this.showUnit(this.unit.id, slot);
      if (here()) show();
    },
    // useUnit makes a unit the one that discs are added to and changed in.
    async useUnit(id) {
      this.discs = await api("GET", `/api/units/${id}/discs`);
      this.unit = this.unitById(id);
    },
    discAt(slot) { return this.discs.find((d) => d.slot === slot); },
    get nextFree() {
      const used = new Set(this.discs.map((d) => d.slot));
      for (let s = 1; s <= this.unit.capacity; s++) if (!used.has(s)) return s;
      return 0;
    },
    get unitTypeText() { return `(${this.typeName(this.unit.type)})`; },
    get artistClass() { return this.rows.some((d) => d.artist) ? "" : "noartist"; },
    drawUnit() {
      const { label, capacity } = this.unit;
      const view = (d, slot) => {
        const id = discId(label, slot);
        const name = d ? d.title || d.artist : "";
        return Object.freeze({
          slot, id, rowId: "slot-" + slot, empty: !d, drag: d ? "true" : null,
          artist: d?.artist ?? "", title: d?.title ?? "", category: d?.category ?? "", subcategory: d?.subcategory ?? "",
          name: d ? d.title || "(no title)" : "", label: name,
          pickText: `Select ${id} ${name}`,
          actText: d ? `Delete ${name}` : this.held ? `Put the disc in ${id}` : `Add a disc in ${id}`,
          actIcon: icon(d ? "minus" : this.held ? "put" : "add"),
        });
      };
      if (this.sortKey === "slot") {
        const bySlot = new Map(this.discs.map((d) => [d.slot, d]));
        this.rows = Array.from({ length: capacity }, (_, i) => view(bySlot.get(i + 1), i + 1));
        if (this.sortDir < 0) this.rows.reverse();
      } else {
        this.rows = this.discs.map((d) => view(d, d.slot)).sort(sorter(this.sortKey, this.sortDir));
      }
    },
    rowClass(d) {
      return { empty: d.empty, ten: this.sortKey === "slot" && d.slot % 10 === 0, hit: d.slot === this.hit, picked: this.isPicked(d.slot), over: d.empty && d.slot === this.over, full: !d.empty && d.slot === this.over };
    },
    ariaSort(key) { return key !== this.sortKey ? null : this.sortDir > 0 ? "ascending" : "descending"; },
    sortBy(key) {
      this.sortDir = key === this.sortKey ? -this.sortDir : 1;
      this.sortKey = key;
      if (this.page === "library") this.drawLibrary(); else this.drawUnit();
    },
    reveal(slot, focus = false) {
      this.hit = slot;
      const tr = document.getElementById("slot-" + slot);
      tr?.scrollIntoView({ block: "center" });
      if (focus) tr?.querySelector("td:not(.pick) button:not([style*=none])")?.focus({ preventScroll: true });
    },

    // The slits are plain elements: a hundred bindings would slow the slider.
    drawSlits() {
      const used = new Set(this.discs.map((d) => d.slot));
      this.$refs.slits?.replaceChildren(...Array.from({ length: this.unit.capacity }, (_, i) => {
        const slit = document.createElement("i");
        slit.className = (used.has(i + 1) ? "on" : "") + (i + 1 === this.railSlot ? " up" : "");
        return slit;
      }));
    },
    pickSlot(v) {
      const slits = this.$refs.slits.children;
      slits[this.railSlot - 1]?.classList.remove("up");
      this.railSlot = Number(v);
      slits[this.railSlot - 1]?.classList.add("up");
    },
    get railId() { return discId(this.unit.label, this.railSlot); },
    get railText() {
      const d = this.discAt(this.railSlot);
      return d ? [d.artist, d.title].filter(Boolean).join(" - ") : "Empty slot";
    },

    /* ---------- moving discs: only ever into empty slots ---------- */

    isPicked(slot) { return this.picked.includes(slot); },
    get allPicked() { return this.discs.length > 0 && this.picked.length === this.discs.length; },
    get pickedText() { return this.picked.length ? count(this.picked.length) + " selected" : ""; },
    pick(e, d) {
      const on = e.target.checked;
      const [a, b] = e.shiftKey && lastPick ? [Math.min(lastPick, d.slot), Math.max(lastPick, d.slot)] : [d.slot, d.slot];
      const set = new Set(this.picked);
      for (const { slot } of this.discs) if (slot >= a && slot <= b) { if (on) set.add(slot); else set.delete(slot); }
      this.picked = [...set].sort((x, y) => x - y);
      lastPick = d.slot;
    },
    pickAll(on) { this.picked = on ? this.discs.map((d) => d.slot) : []; },
    unitApi(path) { return `/api/units/${this.unit.id}/${path}`; },

    moveTo(slots, toUnit, toSlot) {
      return this.attempt(async () => {
        const to = await api("POST", this.unitApi("move"), { slots, toUnit, toSlot });
        const here = toUnit === this.unit.id;
        await this.refresh(here ? to[0] : 0);
        this.closeDialogs();
        this.notify(`Moved ${count(slots.length)} to ${slotsText(this.unitById(toUnit).label, to)}.`);
      });
    },
    // look asks the server what a move would do. Nothing is stored.
    async look(run) {
      const mine = ++asked;
      let plan;
      try { plan = { text: await run(), bad: false }; } catch (e) { plan = { text: e.message, bad: true }; }
      if (mine === asked) this.plan = plan;
    },
    get planClass() { return this.plan.bad ? "is-danger" : ""; },
    get planBlocked() { return this.plan.bad || !this.plan.text; },
    freeText(u) { return `${this.unitText(u)} (${u.capacity - u.count} empty)`; },
    isMoveUnit(u) { return u.id === Number(this.move.unit); },
    get moveMax() { return this.unitById(this.move.unit)?.capacity; },
    get moveHeading() { return `Move ${count(this.picked.length)}`; },
    openMove() {
      const other = this.units.find((u) => u.id !== this.unit.id && u.capacity - u.count >= this.picked.length);
      this.move = { unit: (other ?? this.unit).id, slot: "" };
      this.plan = { text: "", bad: false };
      this.$refs.moveDialog.showModal();
      this.previewMove();
    },
    previewMove() {
      return this.look(async () => {
        const toUnit = Number(this.move.unit);
        const to = await api("POST", this.unitApi("move"), { slots: this.picked, toUnit, toSlot: Number(this.move.slot), preview: true });
        return `Goes into ${slotsText(this.unitById(toUnit).label, to)}.`;
      });
    },
    moveNow() { return this.moveTo(this.picked, Number(this.move.unit), Number(this.move.slot)); },

    openSpace() {
      this.space = { at: this.picked[0] ?? (this.modern ? this.railSlot : this.hit || 1), count: 1, left: "" };
      this.plan = { text: "", bad: false };
      this.$refs.spaceDialog.showModal();
      this.previewSpace();
    },
    addSpace(preview) {
      return api("POST", this.unitApi("space"), { at: Number(this.space.at), count: Number(this.space.count), left: Boolean(this.space.left), preview });
    },
    spaceText(r) {
      const slots = Array.from({ length: r.last - r.first + 1 }, (_, i) => r.first + i);
      return `${slotsText(this.unit.label, slots)} ${slots.length > 1 ? "are" : "is"} empty`;
    },
    previewSpace() {
      return this.look(async () => {
        const r = await this.addSpace(true);
        return r.moved ? `Then ${this.spaceText(r)}. ${count(r.moved)} will move and get a new number.` : `${this.spaceText(r)} already. No disc has to move.`;
      });
    },
    spaceNow() {
      return this.attempt(async () => {
        const r = await this.addSpace(false);
        await this.refresh(r.first);
        this.closeDialogs();
        this.notify(`${this.spaceText(r)} now.`);
      });
    },

    /* ---------- the table: discs taken out and not yet put back ---------- */

    get tableHint() {
      if (!this.table.length) return "Drag discs here to set them aside, or select them and choose Put on the table.";
      return this.held ? "Now choose the arrow in an empty slot, here or in another storage unit." : "Drag a disc to an empty slot, or click it and then choose the slot.";
    },
    get tableTitle() { return this.table.length ? `The table (${this.table.length})` : "The table"; },
    get deskClass() { return this.table.length || this.picked.length ? "busy" : ""; },
    looseName(l) { return l.title || l.artist; },
    looseFrom(l) { return l.from ? "from " + l.from : ""; },
    looseClass(l) { return l.id === this.held ? "held" : ""; },
    isHeld(l) { return l.id === this.held; },
    showTable(id) {
      const u = this.unitById(this.unit.id) ?? this.units.find((x) => x.count < x.capacity) ?? this.units[0];
      if (!u) return this.missing();
      return this.showUnit(u.id).then((show) => () => { show(); if (this.table.some((l) => l.id === id)) this.hold(id); });
    },
    hold(id) {
      this.held = id === this.held ? 0 : id;
      if (this.held) Object.assign(this, { sortKey: "slot", sortDir: 1 }); // or the empty slots are hidden
      this.drawUnit();
    },
    takeOut(slots) {
      return this.attempt(async () => {
        await api("POST", this.unitApi("table"), { slots });
        await this.refresh();
        this.notify(`${count(slots.length)} put on the table.`);
      });
    },
    putIn(id, slot) {
      return this.attempt(async () => {
        await api("PUT", `/api/table/${id}/units/${this.unit.id}/${slot}`);
        if (id === this.held) this.held = 0;
        await this.refresh(slot);
        this.notify(`Put in ${discId(this.unit.label, slot)}.`);
      });
    },
    deleteLoose(l) {
      this.confirm("Remove this disc?", `${this.looseName(l)} is on the table. This removes it from the catalog.`, "Remove", async () => {
        await api("DELETE", "/api/table/" + l.id);
        await this.refresh();
        this.notify("Disc has been removed.");
      });
    },

    startDrag(e, what) {
      dragged = what;
      e.dataTransfer.setData("text/plain", ""); // Firefox drags nothing without data
      e.dataTransfer.effectAllowed = "move";
    },
    dragRow(e, d) { this.startDrag(e, { slots: this.isPicked(d.slot) ? [...this.picked] : [d.slot] }); },
    dragLoose(e, l) { this.startDrag(e, { loose: l.id }); },
    dragEnd() { dragged = null; this.over = 0; this.overTable = false; },
    dragOver(e, d) {
      if (!dragged) return;
      e.preventDefault();
      this.over = d.slot;
    },
    dragLeave(d) { if (this.over === d.slot) this.over = 0; },
    drop(d) {
      const what = dragged;
      this.dragEnd();
      if (!what) return;
      if (what.loose) return this.putIn(what.loose, d.slot);
      if (what.slots.length === 1 && what.slots[0] === d.slot) return;
      return this.moveTo(what.slots, this.unit.id, d.slot);
    },
    dragOverTable(e) {
      if (!dragged?.slots) return;
      e.preventDefault();
      this.overTable = true;
    },
    dropOnTable() {
      const slots = dragged?.slots;
      this.dragEnd();
      if (slots) return this.takeOut(slots);
    },
    rowAction(d) {
      if (d.empty) return this.held ? this.putIn(this.held, d.slot) : this.editDisc(d.slot);
      this.confirm("Remove this disc?", `${d.id}: ${d.label}`, "Remove", async () => {
        await api("DELETE", `/api/units/${this.unit.id}/discs/${d.slot}`);
        await this.refresh();
        this.notify("Disc has been removed.");
      });
    },

    /* ---------- add and modify a disc ---------- */

    get discHeading() { return `${this.disc.isNew ? "Add disc" : "Modify disc"} ${discId(this.unit.label ?? "", this.disc.from ?? 0)}`; },
    get discAction() { return this.disc.isNew ? "Add" : "Update"; },
    get discMax() { return this.unitById(this.disc.unit)?.capacity; },
    isDiscUnit(u) { return u.id === Number(this.disc.unit); },
    // The sub-categories that go with the category chosen in the form.
    get subcategoryChoices() {
      const name = this.disc.category?.trim() ?? "";
      const listed = this.categories.find((c) => same(c.name, name))?.subs ?? [];
      return uniq([...listed, ...(this.usedSubcategories[name] ?? [])].map((s) => s.name));
    },
    editDisc(slot, preset = {}) {
      return this.attempt(async () => {
        const all = await api("GET", "/api/library");
        this.categoryNames = uniq([...this.categories, ...all.map((d) => ({ name: d.category }))].map((c) => c.name));
        this.usedSubcategories = Object.groupBy(all.map((d) => ({ in: d.category, name: d.subcategory })), (s) => s.in);
        const d = this.discAt(slot);
        this.disc = { title: "", artist: "", category: "", subcategory: "", notes: "", info: "", ...preset, ...d, isNew: !d, from: slot, slot, unit: this.unit.id, was: d?.info ?? "", pending: null };
        if (this.disc.info && !infos[this.disc.info]) infos = await api("GET", "/api/infos");
        if (!this.$refs.discDialog.open) this.$refs.discDialog.showModal();
        this.$nextTick(() => document.getElementById("d-title").focus());
      });
    },
    saveDisc(next) {
      if (!this.$refs.discForm.reportValidity()) return;
      return this.attempt(async () => {
        const u = this.unit;
        const { title, artist, category, subcategory, notes, isNew, from } = this.disc;
        const body = { title, artist, category, subcategory, notes };
        const toUnit = Number(this.disc.unit), toSlot = Number(this.disc.slot);
        if (isNew) {
          await api("PUT", `/api/units/${toUnit}/discs/${toSlot}`, { ...body, isNew });
        } else {
          await api("PUT", `/api/units/${u.id}/discs/${from}`, { ...body, toUnit, toSlot });
        }
        await this.saveLink([{ unitId: toUnit, slot: toSlot, title: title.trim() }]);
        this.$refs.discDialog.close();
        const text = isNew ? "Disc has been added." : "Disc has been updated.";
        if (toUnit !== u.id && this.page !== "library") {
          await this.reload();
          this.go(`#/unit/${toUnit}/${toSlot}`);
          return this.notify(text);
        }
        await this.refresh(toSlot);
        if (!next) return this.notify(text);
        let s = toSlot + 1;
        while (s <= u.capacity && this.discAt(s)) s++;
        if (s > u.capacity) return this.notify(text + " There is no empty slot after this one.");
        await this.editDisc(s, { category, subcategory });
        this.notify(text);
      });
    },

    /* ---------- the catalog folder ---------- */

    get setupPage() { return this.isOpen && ["models", "categories", "catalog", "sources"].includes(this.page); },
    get openName() { return this.catalog.open.name; },
    get openPath() { return this.catalog.open.path; },
    get otherCatalogs() { return this.catalog.recent.filter((f) => f.path !== this.openPath); },
    get createHeading() { return this.isOpen ? "Create another catalog" : "Create a catalog"; },
    get openHeading() { return this.isOpen ? "Open another catalog" : "Open a catalog"; },
    async showCatalog() {
      await this.reload(); // folders come and go
      return () => {
        this.newCatalog = { name: this.catalog.name, folder: this.catalog.parent };
        this.page = "catalog";
      };
    },
    // use shows the catalog that run has opened.
    use(run, text) {
      return this.attempt(async () => {
        await run();
        this.batch = { ...this.batch, running: false, ended: false, unclear: [] };
        Object.assign(this, { chosen: null, folder: ALL, unit: {}, discs: [], picked: [], held: 0, rows: [] });
        await this.reload();
        this.closeDialogs();
        this.go("#/");
        this.notify(`${text} ${this.openName}.`);
      });
    },
    openCatalog(folder) { return this.use(() => api("POST", "/api/catalog/open", { folder }), "Opened"); },
    createCatalog() { return this.use(() => api("POST", "/api/catalog/create", { ...this.newCatalog }), "Created"); },
    forgetCatalog(folder) {
      return this.attempt(async () => { this.catalog = await api("POST", "/api/catalog/forget", { folder }); });
    },

    chooseParent() { return this.chooseFolder(true, this.newCatalog.folder); },
    chooseCatalog() { return this.chooseFolder(false, this.catalog.parent); },
    async chooseFolder(creating, path) {
      Object.assign(this.folders, { creating, path: "", parent: "", folders: [] });
      this.$refs.folderDialog.showModal();
      await this.browse(path);
      if (this.folders.error) await this.browse(""); // a folder that is gone
    },
    async browse(path) {
      try {
        Object.assign(this.folders, await api("GET", "/api/folders?" + new URLSearchParams({ path })), { error: "" });
      } catch (e) {
        this.folders.error = e.message;
      }
    },
    enterFolder(f) { return f.catalog && !this.folders.creating ? this.openCatalog(f.path) : this.browse(f.path); },
    get noFolders() { return this.folders.folders.length === 0 && !this.folders.error; },
    get folderHeading() { return this.folders.creating ? "Where should the catalog be?" : "Open a catalog"; },
    get folderAction() { return this.folders.creating ? "Put it here" : "Open this folder"; },
    get folderBlocked() { return Boolean(this.folders.error) || (!this.folders.creating && !this.folders.catalog); },
    folderChosen() {
      if (!this.folders.creating) return this.openCatalog(this.folders.path);
      this.newCatalog.folder = this.folders.path;
      this.closeDialogs();
    },

    /* ---------- the user's own models ---------- */

    get noModels() { return this.models.length === 0; },
    modelHref(m) { return "#/model/" + m.id; },
    modelType(m) { return "own-" + m.id; },
    modelText(m) {
      const cols = `${m.cols} ${m.cols === 1 ? "column" : "columns"}`;
      return `${count(m.capacity)}, sheet ${m.w} × ${m.h} mm, ${cols}` + (m.pages > 1 ? `, ${m.pages} pages${m.overview ? " and an overview" : ""}` : "");
    },
    modelUnits(m) {
      const labels = this.units.filter((u) => u.type === this.modelType(m)).map((u) => u.label);
      return labels.length ? "Used by unit " + labels.join(", ") : "Not used yet";
    },
    showModel(id) {
      const m = this.models.find((x) => x.id === id);
      if (!m && id !== "new") return this.missing();
      return () => {
        picture = null;
        this.model = { name: "", capacity: 100, w: 250, h: 110, cols: 5, pages: 1, overview: false, color: "#000000", ...m, id: m?.id ?? "", shown: m ? this.pictureOf(this.modelType(m)) : null };
        this.page = "model";
        this.previewUrl = this.modelUrl();
      };
    },
    get modelAction() { return this.model.id ? "Update" : "Add"; },
    get modelRows() {
      const { capacity, cols, pages } = this.model;
      const rows = Math.ceil(capacity / (cols * pages));
      return rows > 0 && Number.isFinite(rows) ? `That gives ${rows} rows in each column.` : "";
    },
    get severalPages() { return Number(this.model.pages) > 1; },
    modelUrl() {
      const { name, capacity, w, h, cols, pages, overview, color } = this.model;
      return "/print/model?" + new URLSearchParams({ name, capacity, w, h, cols, pages, overview: Number(overview), color });
    },
    previewModel() { this.previewUrl = this.modelUrl(); },
    startFrom(id) {
      const t = this.types.find((x) => x.id === id);
      if (!t) return;
      const l = t.layouts[0];
      Object.assign(this.model, { capacity: t.capacity, w: Math.round(l.w * 10) / 10, h: Math.round(l.h * 10) / 10, cols: l.cols, pages: l.pages, overview: false });
      this.previewModel();
    },
    choosePicture(el) {
      const file = el.files[0];
      el.value = "";
      if (!file) return;
      return this.attempt(async () => {
        const fitted = await fitPicture(file);
        picture = fitted.blob;
        this.model.shown = fitted.url;
      });
    },
    removePicture() { picture = null; this.model.shown = null; },
    saveModel() {
      return this.attempt(async () => {
        const { id, name, capacity, w, h, cols, pages, overview, color, shown: hasPicture } = this.model;
        const had = this.model.picture > 0;
        const body = { name, capacity: Number(capacity), w: Number(w), h: Number(h), cols: Number(cols), pages: Number(pages), overview: Boolean(overview) && Number(pages) > 1, color };
        const saved = await api(id ? "PUT" : "POST", "/api/models" + (id ? "/" + id : ""), body);
        this.model.id = saved.id; // or a second try would add it twice
        if (picture) await api("PUT", `/api/models/${saved.id}/picture`, picture);
        else if (had && !hasPicture) await api("DELETE", `/api/models/${saved.id}/picture`);
        await this.reload();
        this.go("#/models");
        this.notify(id ? "Model has been updated." : "Model has been added. You can choose it for a storage unit now.");
      });
    },
    deleteModel(m) {
      this.confirm(`Delete ${m.name}?`, "This removes the model and its picture. It cannot be undone.", "Delete", async () => {
        await api("DELETE", "/api/models/" + m.id);
        await this.reload();
        this.notify("Model has been deleted.");
      });
    },

    /* ---------- categories ---------- */

    async showCategories(id) {
      const all = [...await api("GET", "/api/library"), ...this.table];
      return () => {
        uses = new Map();
        for (const d of all) for (const k of [fold(d.category), fold(d.category + "\n" + d.subcategory)]) uses.set(k, (uses.get(k) ?? 0) + 1);
        const known = (d) => this.categories.some((c) => same(c.name, d.category) && (!d.subcategory || c.subs.some((s) => same(s.name, d.subcategory))));
        const seen = new Map(all.filter((d) => d.category && !known(d)).map((d) => [fold(d.category + "\n" + d.subcategory), d]));
        this.unlisted = [...seen].map(([key, d]) => ({ key, category: d.category, sub: d.subcategory, text: [d.category, d.subcategory].filter(Boolean).join(", ") + ` (${uses.get(key)})` }));
        this.pickCategory(this.categories.find((c) => c.id === id) ?? this.categories[0]);
        this.page = "categories";
      };
    },
    async refreshCategories(id) {
      await this.reload();
      (await this.showCategories(id ?? this.cat.id))();
    },
    pickCategory(c) {
      this.cat = c ? { id: c.id, name: c.name, old: c.name, sameAs: c.sameAs, shared: c.sameAs, original: c.original, subs: c.subs } : {};
      this.newSub = "";
    },
    catClass(c) { return c.id === this.cat.id ? "is-active" : ""; },
    catCurrent(c) { return c.id === this.cat.id ? "true" : null; },
    catNote(c) { return c.sameAs ? "as " + this.catName(c.sameAs) : String(c.subs.length); },
    catName(id) { return this.categories.find((c) => c.id === id)?.name ?? ""; },
    isCatLink(c) { return c.id === Number(this.cat.sameAs); },
    // Only a category with its own list can share it.
    get catTargets() { return this.categories.filter((c) => !c.sameAs && c.id !== this.cat.id); },
    get catUse() {
      const n = uses.get(fold(this.cat.old ?? "")) ?? 0;
      return n ? `${count(n)} ${n === 1 ? "has" : "have"} this category. A new name is given to ${n === 1 ? "it" : "them"} too.` : "No disc has this category yet.";
    },
    get subHeading() { return this.cat.shared ? `Sub-categories, shared with ${this.catName(this.cat.shared)}` : "Sub-categories"; },
    get subNote() { return this.cat.shared ? `Every change here also counts for ${this.catName(this.cat.shared)}.` : ""; },
    get restoreText() { return "Restore the original " + this.cat.old; },
    addCategory(name = this.newCategory) {
      return this.attempt(async () => {
        const id = await api("POST", "/api/categories", { name, sameAs: 0 });
        this.newCategory = "";
        await this.refreshCategories(id);
        this.notify("Category has been added.");
      });
    },
    saveCategory() {
      const { id, name, shared, subs } = this.cat;
      const sameAs = Number(this.cat.sameAs);
      const save = async () => {
        await api("PUT", "/api/categories/" + id, { name, sameAs });
        await this.refreshCategories(id);
        this.notify("Category has been updated.");
      };
      if (sameAs && !shared && subs.length) {
        return this.confirm(`Use the sub-categories of ${this.catName(sameAs)}?`, `The ${subs.length} sub-categories in the list of ${this.cat.old} are removed. Your discs are not changed.`, "Use them", save);
      }
      return this.attempt(save);
    },
    deleteCategory() {
      this.confirm(`Delete ${this.cat.old}?`, "This takes the category and its own sub-categories off the list. Discs that have it are not changed.", "Delete", async () => {
        await api("DELETE", "/api/categories/" + this.cat.id);
        await this.refreshCategories(0);
        this.notify("Category has been deleted.");
      });
    },
    addSub() {
      return this.attempt(async () => {
        await api("POST", `/api/categories/${this.cat.id}/subcategories`, { name: this.newSub });
        await this.refreshCategories();
        this.notify("Sub-category has been added.");
      });
    },
    renameSub(s) {
      const n = this.categories.filter((c) => c.subs.some((x) => x.id === s.id)).reduce((sum, c) => sum + (uses.get(fold(c.name + "\n" + s.name)) ?? 0), 0);
      this.rename = { id: s.id, name: s.name, note: n ? `${count(n)} ${n === 1 ? "has" : "have"} it and will get the new name.` : "No disc has it yet." };
      this.$refs.renameDialog.showModal();
    },
    renameNow() {
      return this.attempt(async () => {
        await api("PUT", "/api/subcategories/" + this.rename.id, { name: this.rename.name });
        await this.refreshCategories();
        this.closeDialogs();
        this.notify("Sub-category has been renamed.");
      });
    },
    deleteSub(s) {
      return this.attempt(async () => {
        await api("DELETE", "/api/subcategories/" + s.id);
        await this.refreshCategories();
        this.notify(`${s.name} is off the list. Discs that have it are not changed.`);
      });
    },
    // Values that came in with an import, or were typed for a disc.
    listIt(u) {
      return this.attempt(async () => {
        const id = this.categories.find((c) => same(c.name, u.category))?.id ?? await api("POST", "/api/categories", { name: u.category, sameAs: 0 });
        if (u.sub) await api("POST", `/api/categories/${id}/subcategories`, { name: u.sub });
        await this.refreshCategories(id);
        this.notify(`${u.sub || u.category} is on the list now.`);
      });
    },
    restoreCategory() {
      this.confirm(`${this.restoreText}?`, "Its list becomes the original one again. Sub-categories you added to it are removed. Your discs are not changed.", "Restore", async () => {
        await api("POST", `/api/categories/${this.cat.id}/restore`);
        await this.refreshCategories();
        this.notify("The original list is back.");
      });
    },
    restoreMissing() {
      return this.attempt(async () => {
        await api("POST", "/api/categories/restore", { reset: false });
        await this.refreshCategories();
        this.notify("All original categories and sub-categories are there again.");
      });
    },
    resetCategories() {
      this.confirm("Restore factory defaults?", "All categories and sub-categories become the original ones. Those you added are removed. Your discs are not changed.", "Restore defaults", async () => {
        await api("POST", "/api/categories/restore", { reset: true });
        await this.refreshCategories(0);
        this.notify("The factory defaults are back.");
      });
    },

    /* ---------- library ---------- */

    get browsing() { return this.page === "library" && this.modern; },
    get tableLibrary() { return this.page === "library" && this.classic; },
    get unitSide() { return this.modern && !this.browsing; },
    async showLibrary(q) {
      await this.loadLibrary();
      return () => {
        Object.assign(this, { page: "library", rows: [], libText: q, libCategory: "", libDuplicates: false, libLetter: "", foldersOpen: false, chosen: null, sortKey: this.modern ? "title" : "slot", sortDir: 1 });
        this.drawLibrary();
      };
    },
    async loadLibrary() {
      const [all, known] = await Promise.all([api("GET", "/api/library"), api("GET", "/api/infos")]);
      infos = known;
      for (const l of this.table) all.push({ ...l, loose: l.id, unitId: "table", slot: l.id });
      const counts = new Map();
      for (const d of all) {
        d.same = sameTitle(d);
        counts.set(d.same, (counts.get(d.same) ?? 0) + 1);
      }
      library = all.map((d) => {
        const id = d.loose ? "Table" : discId(d.unitLabel, d.slot);
        const about = infos[d.info]?.fetched ? infos[d.info] : null; // or it was too old to keep
        const by = d.artist || about?.by || "";
        return Object.freeze({
          ...d, id, key: d.unitId + "/" + d.slot, name: d.title || "(no title)", twice: counts.get(d.same) > 1,
          href: d.loose ? "#/table/" + d.loose : `#/unit/${d.unitId}/${d.slot}`,
          place: d.loose ? "On the table" : `${d.unitLabel}: ${d.unitName}`,
          about, by, year: about?.year || "", cover: coverOf(about), letter: letterOf(d.title || d.artist),
          look: "look-" + (d.category ? [...d.category].reduce((n, c) => n + c.codePointAt(0), 0) % 5 : 0),
          text: fold([id, d.artist, d.title, d.category, d.subcategory, d.notes, d.unitName, d.from, about?.title, about?.original, by, about?.year, ...(about?.genres ?? []), ...(about?.cast ?? []).map((p) => p.name)].filter(Boolean).join("\n")),
          foldedNotes: fold(d.notes), note: "",
        });
      });
      this.categoryNames = uniq(all.map((d) => d.category));
      const letters = new Set(library.map((d) => d.letter));
      this.letters = LETTERS_OF.map((l) => ({ ...l, none: l.key !== "" && !letters.has(l.key) }));
      this.chosen = library.find((d) => d.key === this.chosenKey) ?? null;
      this.drawGroups();
    },

    /* ---------- the collection, the modern look of the library ---------- */

    get folderKind() { return FOLDERS.find((f) => f.id === this.view.folderBy) ?? FOLDERS[0]; },
    drawGroups() {
      const n = new Map();
      for (const d of library) for (const v of new Set(this.folderKind.of(d))) n.set(v, (n.get(v) ?? 0) + 1);
      const named = [...n].filter(([v]) => v).map(([v, k]) => ({ key: v, text: v, n: k.toLocaleString() })).sort((a, b) => collator.compare(a.text, b.text));
      this.groups = [{ key: ALL, text: "All discs", n: library.length.toLocaleString() }, ...(n.has("") ? [{ key: "", text: "(none)", n: n.get("").toLocaleString() }] : []), ...named];
      if (!this.groups.some((g) => g.key === this.folder)) this.folder = ALL;
    },
    groupCurrent(g) { return g.key === this.folder ? "true" : null; },
    groupClass(g) { return g.key === this.folder ? "is-active" : ""; },
    openGroup(g) {
      this.folder = g.key;
      this.foldersOpen = false;
      this.drawLibrary();
      this.$refs.items?.scrollTo(0, 0);
    },
    get folderName() { return this.groups.find((g) => g.key === this.folder)?.text ?? ""; },
    get foldersClass() { return this.foldersOpen ? "open" : ""; },
    pickLetter(key) { this.libLetter = key; this.drawLibrary(); },
    setView(key, value) {
      return this.attempt(async () => {
        this.view[key] = value;
        if (key === "folderBy") { this.folder = ALL; this.drawGroups(); this.drawLibrary(); }
        await this.saveSettings({ view: { ...this.view } });
      });
    },
    sizeCovers(v) { this.view.size = Number(v); },
    get coverStyle() { return `--cover: ${this.view.size}px`; },
    sortWith(key) { this.sortKey = key; this.sortDir = 1; this.drawLibrary(); },
    get sortSign() { return this.sortDir > 0 ? "\u25B2" : "\u25BC"; },
    get sortTitle() { return this.sortDir > 0 ? "Sorted from low to high. Turn around" : "Sorted from high to low. Turn around"; },

    get chosenKey() { return this.chosen?.key ?? ""; },
    choose(d) { this.chosen = d; },
    // The arrow keys go from disc to disc, as many at a time as are in a row.
    moveChoice(e) {
      const items = [...this.$refs.items.querySelectorAll(".item")];
      const at = items.indexOf(e.target.closest(".item"));
      if (at < 0) return;
      const line = items.filter((i) => i.offsetTop === items[0].offsetTop).length;
      const to = { ArrowDown: at + line, ArrowUp: at - line, ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: items.length - 1 }[e.key];
      if (!items[to]) return;
      e.preventDefault();
      items[to].focus();
      this.choose(this.rows[to]);
    },
    get info() { return this.chosen?.about ?? null; },
    get aboutLine() { return joined(this.chosen.by, this.chosen.year, this.info?.genres?.join(", ")); },
    get infoLine() {
      const i = this.info;
      if (!i) return "";
      const many = (n, one, more) => n && `${n} ${n === 1 ? one : more}`;
      return joined(i.original, many(i.seasons, "season", "seasons"), many(i.episodes, "episode", "episodes"), many(i.minutes, "minute", "minutes"), i.format, i.studio, i.country, i.rating && `rated ${i.rating} of 10`);
    },
    get kindLine() { return joined(this.chosen.category, this.chosen.subcategory); },
    get tracks() { return (this.info?.tracks ?? []).map((t, i) => ({ ...t, i })); },
    get cast() { return (this.info?.cast ?? []).map((p, i) => ({ ...p, i })); },
    get sourceText() { return `${this.info.title} at ${/^(movie|tv)-/.test(this.info.key) ? "TMDB" : "Discogs"}`; },
    editChosen() {
      const d = this.chosen;
      if (d.loose) return this.go(d.href);
      return this.attempt(async () => { await this.useUnit(d.unitId); await this.editDisc(d.slot); });
    },
    addHere() {
      const free = (u) => u && u.count < u.capacity;
      const here = this.view.folderBy === "unit" && this.units.find((u) => this.unitText(u) === this.folder);
      const u = [here, this.unitById(this.chosen?.unitId), ...this.units].find(free);
      return this.attempt(async () => {
        if (!u) throw new Error("There is no empty slot in any storage unit. Add a storage unit first.");
        await this.useUnit(u.id);
        await this.editDisc(this.nextFree);
      });
    },

    /* ---------- TMDB and Discogs ---------- */

    async showSources() {
      await this.countTodo();
      return () => { this.newKeys = {}; this.page = "sources"; };
    },
    async countTodo() {
      if (this.batch.running) return;
      todo = await api("GET", "/api/lookup/todo");
      const unclear = this.batch.unclear.filter((u) => todo.some((t) => t.name === u.name));
      this.batch = { ...this.batch, total: todo.length, done: 0, ended: false, unclear };
    },
    get sourceList() { return SOURCES.map((s) => ({ ...s, set: Boolean(this.sources[s.id]) })); },
    saveKeys(s) {
      return this.attempt(async () => {
        this.testing = s.id;
        try {
          this.sources = await api("PUT", `/api/sources/${s.id}`, Object.fromEntries(s.fields.map((f) => [f.id, this.newKeys[f.id] ?? ""])));
        } finally { this.testing = ""; }
        this.newKeys = {};
        await this.countTodo();
        this.notify(`${s.name} accepts the key.`);
      });
    },
    dropKeys(s) {
      return this.attempt(async () => {
        this.sources = await api("DELETE", `/api/sources/${s.id}`);
        await this.countTodo();
        this.notify(`The key for ${s.name} is gone from this computer.`);
      });
    },
    forgetSource(s) {
      this.confirm(`Remove all data from ${s.name}?`, "Covers, descriptions and links from there are removed from this catalog. Your own discs and notes stay as they are.", "Remove", async () => {
        await api("DELETE", `/api/lookup/${s.id}`);
        await this.countTodo();
        this.notify(`All data from ${s.name} is gone.`);
      });
    },
    async take(key, discs) {
      const i = await api("POST", "/api/lookup/take", { key, discs });
      infos[key] = i;
      return i;
    },

    get batchText() {
      const b = this.batch;
      const n = `${b.total.toLocaleString()} ${b.total === 1 ? "title" : "titles"}`;
      if (b.running) return `${b.done.toLocaleString()} of ${n} looked up. You can use the other pages meanwhile.`;
      if (b.ended) return `Found information for ${count(b.found)}.` + (b.unclear.length ? " The others need a choice from you." : "");
      if (!Object.values(this.sources).some(Boolean)) return "Enter a key first.";
      return b.total ? `${n} without information. A title is only used when it clearly matches, and nothing you wrote is changed. Music takes a few seconds for each title, because Discogs allows no more than that.` : "There is nothing left to look up.";
    },
    // A few at a time; the server keeps to the pace each source allows.
    async lookUpAll() {
      const counted = await this.attempt(async () => { await this.countTodo(); return true; });
      if (!counted) return;
      const mine = shown;
      // A queue for each source, because Discogs is slow and films need not wait for music.
      const queue = (source) => todo.filter((t) => sourceOf(t.query.kind) === source);
      const films = queue("tmdb"), music = queue("discogs");
      let problem = null;
      this.batch = { running: true, stop: false, total: todo.length, done: 0, found: 0, ended: false, unclear: [] };
      const on = () => !this.batch.stop && shown === mine;
      const work = async (list) => {
        try {
          while (on() && list.length) {
            const t = list.shift();
            let { key } = t, choices = [];
            if (!key) ({ sure: key, list: choices } = await api("POST", "/api/lookup/find", t.query));
            if (shown !== mine) return; // another catalog was opened
            if (key) { await this.take(key, t.discs); this.batch.found += t.discs.length; }
            else this.batch.unclear.push({ ...t, key: JSON.stringify(t.discs[0]), choices: choices.length });
            this.batch.done++;
          }
        } catch (e) {
          problem ??= e;
          this.batch.stop = true;
        }
      };
      await Promise.all([work(films), work(films), work(films), work(music)]);
      if (shown !== mine) return;
      Object.assign(this.batch, { running: false, ended: true });
      if (this.page === "library") await this.attempt(() => this.refresh());
      this.notify(problem ? problem.message : `Found information for ${count(this.batch.found)}.`, Boolean(problem));
    },
    unclearText(t) { return t.choices ? `${t.choices} possible` : "nothing found"; },

    /* ---------- the lookup window ---------- */

    get lookHeading() { return "Look up"; },
    // openLook asks for a title. done gets the one that was chosen.
    async openLook(q, copy, done) {
      this.lookup = { kind: q.kind || "video", title: q.title, artist: q.artist, year: q.year || "", whole: q.whole, list: [], busy: false, error: "", needsKey: false, nothing: false, canCopy: copy !== undefined, copy: Boolean(copy) };
      lookDone = done;
      this.$refs.lookDialog.showModal();
      if (q.title || q.artist) await this.lookNow();
    },
    guess({ artist, title, category, subcategory }) { return api("POST", "/api/lookup/guess", { artist, title, category, subcategory }); },
    closeLook() { looked++; this.$refs.lookDialog.close(); },
    async lookNow() {
      const mine = ++looked;
      const { kind, title, artist, whole } = this.lookup;
      Object.assign(this.lookup, { busy: true, error: "", nothing: false, needsKey: !this.sources[sourceOf(kind)], whole: "" });
      let list = [], error = "";
      try {
        ({ list } = await api("POST", "/api/lookup/find", { kind, title, artist: kind === "music" ? artist : "", year: Number(this.lookup.year) || 0, whole: kind === "music" ? "" : whole }));
      } catch (e) { error = e.message; }
      if (mine === looked) Object.assign(this.lookup, { busy: false, list, error, nothing: !error && list.length === 0 });
    },
    candidateText(c) { return joined(c.by, c.year); },
    async takeCandidate(c) {
      this.lookup.busy = true;
      try {
        await lookDone(c);
        this.closeLook();
      } catch (e) { this.lookup.error = e.message; }
      this.lookup.busy = false;
    },
    lookUpDisc() {
      return this.attempt(async () => this.openLook(await this.guess(this.disc), !this.disc.title.trim(), (c) => {
        Object.assign(this.disc, { info: c.key, pending: { ...c } });
        if (!this.lookup.copy) return;
        this.disc.title = c.title;
        if (c.by) this.disc.artist = c.by; // only music has one here
      }));
    },
    unlinkDisc() { Object.assign(this.disc, { info: "", pending: null }); },
    get discCover() { return this.disc.pending ? this.disc.pending.thumb || null : coverOf(infos[this.disc.info]); },
    get discLink() {
      const i = this.disc.pending ?? infos[this.disc.info];
      if (!this.disc.info || !i) return "";
      return i.title ? joined(i.title, i.by, i.year) : "Looked up more than six months ago";
    },
    // saveLink stores what was chosen in the form, after the disc itself.
    async saveLink(discs) {
      const { info, was } = this.disc;
      if (info === was) return;
      if (info) await this.take(info, discs); else await api("POST", "/api/lookup/unlink", discs);
      this.disc.was = info;
    },
    lookUpChosen() {
      const d = this.chosen;
      return this.attempt(async () => this.openLook(await this.guess(d), undefined, async (c) => { await this.take(c.key, [refOf(d)]); await this.refresh(); }));
    },
    unlinkChosen() {
      return this.attempt(async () => { await api("POST", "/api/lookup/unlink", [refOf(this.chosen)]); await this.refresh(); });
    },
    lookUpUnclear(t) {
      return this.attempt(() => this.openLook(t.query, undefined, async (c) => {
        await this.take(c.key, t.discs);
        this.batch.unclear = this.batch.unclear.filter((u) => u.key !== t.key);
        this.batch.found += t.discs.length;
      }));
    },
    drawLibrary() {
      if (this.page !== "library") return; // the search waits a moment, and the page can be left by then
      const { has, not } = terms(this.libText);
      const inFolder = (d) => this.classic || ((this.folder === ALL || this.folderKind.of(d).includes(this.folder)) && (!this.libLetter || d.letter === this.libLetter));
      const { libCategory: category, libDuplicates: twice } = this;
      const rows = library.filter((d) => has.every((w) => d.text.includes(w)) && !not.some((w) => d.text.includes(w)) && (!category || d.category === category) && (!twice || d.twice) && inFolder(d))
        .map((d) => (d.notes && has.some((w) => d.foldedNotes.includes(w)) ? { ...d, note: "Notes: " + d.notes } : d)); // show why it was found
      if (twice && this.sortKey === "slot") rows.sort((a, b) => collator.compare(a.same, b.same) * this.sortDir);
      else if (this.sortKey !== "slot") rows.sort(sorter(this.sortKey, this.sortDir));
      else if (this.sortDir < 0) rows.reverse(); // the server sends them in order
      this.libInfo = rows.length === library.length ? count(rows.length) : `${rows.length.toLocaleString()} of ${count(library.length)}`;
      this.rows = rows;
    },
    get libEmpty() { return library.length ? "No discs match your search." : "There are no discs yet."; },

    /* ---------- print ---------- */

    showPrint(id) {
      const u = this.unitById(id);
      if (!u) return this.missing();
      if (this.lostFile(u.type)) return () => { this.unit = u; this.page = "nomodel"; };
      return () => {
        const layouts = this.typeOf(u.type).layouts;
        const saved = this.settings.layouts?.[u.type];
        this.unit = u;
        this.print = {
          paper: "a4", design: "black", order: "slot", titleFirst: false, fullId: false, sx: 100, sy: 100, ox: 0, oy: 0,
          ...this.settings.print, layout: layouts.some((l) => l.id === saved) ? saved : layouts[0].id,
        };
        this.page = "print";
        this.previewUrl = this.printUrl();
      };
    },
    get layouts() { return this.typeOf(this.unit.type).layouts; },
    get layout() { return this.layouts.find((l) => l.id === this.print.layout) ?? this.layouts[0]; },
    get sizeText() { return `This sheet is ${this.layout.size}. Compare it with the old sheet in your unit.`; },
    get estimated() { return Boolean(this.layout.estimated); },
    get estimateText() { return `The size of this sheet is an estimate, because official measurements for the ${this.typeName(this.unit.type)} are missing. Print it on plain paper and compare it with your old sheet first.`; },
    get fullIdText() { return `Print the full ID (${discId(this.unit.label, 1)})`; },
    swatchClass(d) { return "sw-" + d.id; },
    swatchStyle(d) { return "background-color:" + d.color; },
    printUrl(extra = {}) {
      const o = this.print;
      return `/print/unit/${this.unit.id}?` + new URLSearchParams({ ...o, titleFirst: Number(o.titleFirst), fullId: Number(o.fullId), ...extra });
    },
    setPrint(key, value) {
      return this.attempt(async () => {
        this.print[key] = value;
        this.previewUrl = this.printUrl();
        const { layout, ...print } = this.print;
        await this.saveSettings({ print, layouts: { ...this.settings.layouts, [this.unit.type]: layout } });
      });
    },
    // Alpine's CSP build refuses bindings on a frame. A new one for every change
    // also keeps the previews out of the browser's Back button.
    drawPreview(box) {
      const frame = document.createElement("iframe");
      frame.className = "preview";
      frame.title = "Preview of the titlesheet";
      frame.src = this.previewUrl;
      box.replaceChildren(frame);
    },
    // The user tells what 150 mm on the test page measured; scaling undoes it.
    measured(key) { return String(Math.round((15000 / this.print[key]) * 2) / 2); },
    setMeasured(key, el) { if (el.value && el.reportValidity()) return this.setPrint(key, Math.round((15000 / el.value) * 1000) / 1000); },
    setOffset(key, el) { if (el.value && el.reportValidity()) return this.setPrint(key, Number(el.value)); },
    printSheet() { open(this.printUrl({ auto: 1 }), "_blank"); },
    printRuler() { open("/print/ruler?auto=1&paper=" + this.print.paper, "_blank"); },

    /* ---------- import and export ---------- */

    showTransfer() {
      return () => { this.clearImport(); this.page = "transfer"; };
    },
    clearImport() {
      importFile = null;
      Object.assign(this, { found: null, reading: "", dropping: false, impOptions: { types: {}, names: {}, overwrite: false, defaultType: "" } });
    },
    get phoneHref() { return "/phone.html?covers=" + Number(this.phoneCovers); },
    get dropClass() { return this.dropping ? "is-primary" : ""; },
    get readingText() { return `Reading ${this.reading}…`; },
    dropFile(e) { this.dropping = false; return this.startImport(e.dataTransfer.files[0]); },
    chooseFile(el) {
      const file = el.files[0];
      el.value = ""; // so the same file can be chosen again
      return this.startImport(file);
    },
    startImport(file) {
      if (!file) return;
      this.clearImport();
      importFile = file;
      return this.attempt(async () => {
        this.reading = file.name;
        try { await Promise.all([this.preview(), wait(150)]); } finally { this.reading = ""; }
      });
    },
    sendImport(commit) {
      const f = new FormData();
      f.append("options", JSON.stringify(this.impOptions));
      if (commit) f.append("commit", "1");
      f.append("file", importFile);
      return api("POST", "/api/import", f);
    },
    // preview shows what an import would do; the server stores nothing.
    async preview() {
      const file = importFile, mine = ++previews;
      const r = await this.sendImport(false);
      if (file === importFile && mine === previews) this.found = Object.freeze(r); // else a newer one is on its way
    },
    impSet(key, value) { this.impOptions[key] = value; return this.attempt(() => this.preview()); },
    impDefault(type) { this.impOptions.types = {}; return this.impSet("defaultType", type); },
    impType(label, type) { return this.impSet("types", { ...this.impOptions.types, [label]: type }); },
    impName(label, name) { this.impOptions.names[label] = name; },
    impMap(field, column) {
      const m = { ...this.found.mapping };
      if (Number(column) < 0) delete m[field]; else m[field] = Number(column);
      return this.impSet("mapping", m);
    },
    isMapped(field, i) { return (this.found.mapping[field] ?? -1) === i; },
    get foundCount() { return this.found ? this.found.added + this.found.updated : 0; },
    get foundTitle() { return "Check before you import"; },
    get importText() { return this.foundCount ? `Import ${count(this.foundCount)}` : "Nothing to import"; },
    get hasNewUnits() { return this.found.units.some((u) => u.new); },
    get canOverwrite() { return this.found.conflicts + this.found.updated > 0; },
    get nothingFound() { return this.foundCount + this.found.unchanged + this.found.conflicts === 0; },
    get problems() { return this.found.problems.slice(0, 100); },
    get stats() {
      const r = this.found;
      return [
        [r.added, "new discs", "is-success is-light"],
        [r.updated, "discs to update", "is-info is-light"],
        [r.unchanged, "already in the catalog", ""],
        [r.conflicts, "differ from the catalog and are left alone", "is-warning is-light"],
        [r.problems.length, "rows with a problem", "is-danger is-light"],
      ].filter(([n]) => n > 0).map(([n, text, cls]) => ({ n: n.toLocaleString(), text, cls }));
    },
    get fileColumns() { return [{ i: -1, text: "(none)" }, ...this.sampleHead]; },
    get sampleHead() { return this.found.header.map((c, i) => ({ i, text: c || "Column " + (i + 1) })); },
    get sampleRows() { return this.found.sample.map((r, i) => ({ i, cells: r.map((text, n) => ({ i: n, text })) })); },
    unitField(what, u) { return `${what} of unit ${u.label}`; },
    existing(u) { return u.name + " (existing)"; },
    rowsText(u) { return `${u.rows} / ${u.capacity}`; },
    importNow() {
      return this.attempt(async () => {
        const done = await this.sendImport(true);
        await this.reload();
        this.go("#/");
        this.notify(`Imported ${count(done.added + done.updated)}.`);
      });
    },
  }));
});
