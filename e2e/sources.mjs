// A stand-in for TMDB and Discogs, with made-up answers. Any title is found,
// except those with "Nowhere" in it; "Twins" is found twice.
import { createServer } from "node:http";
import { deflateSync, crc32 } from "node:zlib";

// picture makes a PNG with a colour of its own for every number.
export function picture(n, w, h) {
  const row = (y) => Buffer.from([0, ...Array.from({ length: w }, (_, x) => {
    const light = 0.45 + (0.5 * y) / h, disc = Math.abs(Math.hypot(x - w / 2, y - h * 0.62) - w * 0.27) < w * 0.12;
    return [0, 1, 2].map((c) => Math.min(255, Math.round((60 + ((n * [37, 71, 113][c]) % 160)) * light * (disc ? 1.5 : 1))));
  }).flat()]);
  const chunk = (type, data) => {
    const body = Buffer.concat([Buffer.from(type), data]), out = Buffer.alloc(body.length + 8);
    out.writeUInt32BE(data.length, 0);
    body.copy(out, 4);
    out.writeUInt32BE(crc32(body), body.length + 4);
    return out;
  };
  const head = Buffer.alloc(13);
  head.writeUInt32BE(w, 0);
  head.writeUInt32BE(h, 4);
  head.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from("89504e470d0a1a0a", "hex"), chunk("IHDR", head), chunk("IDAT", deflateSync(Buffer.concat(Array.from({ length: h }, (_, y) => row(y))))), chunk("IEND", Buffer.alloc(0))]);
}

const titles = new Map(); // what an id stands for
const idOf = (title) => {
  const id = [...title].reduce((n, c) => (n * 31 + c.codePointAt(0)) % 999983, 7);
  titles.set(String(id), title);
  return id;
};
const GENRES = ["Action", "Comedy", "Drama", "Science Fiction", "Thriller", "Animation"];
const YEARS = { "The Matrix": 1999, "Blade Runner": 1982, Nevermind: 1991 };
const yearOf = (title) => YEARS[title] ?? 1960 + (idOf(title) % 60);

const day = (t) => yearOf(t) + "-05-01";

function searchFilms(kind, title) {
  if (/nowhere/i.test(title) || (kind === "movie") !== !/show/i.test(title)) return { results: [] };
  const name = kind === "movie" ? "title" : "name", date = kind === "movie" ? "release_date" : "first_air_date";
  const one = (t, id = idOf(t)) => ({ id, [name]: t, ["original_" + name]: t, [date]: day(t), overview: `A story called ${t}.`, poster_path: `/${id}.jpg`, vote_count: 100 });
  return { results: /twins/i.test(title) ? [one(title), one(title, idOf(title + " ")), { ...one("Another"), poster_path: null }] : [one(title)] };
}

function oneFilm(kind, n) {
    const t = titles.get(String(n)).trim();
    const film = { title: t, original_title: t, release_date: day(t), runtime: 90 + (n % 60) };
    const show = { name: t, original_name: t, first_air_date: day(t), number_of_seasons: 3, number_of_episodes: 30, episode_run_time: [45], created_by: [{ name: "Casey Creator" }] };
    return {
      ...(kind === "movie" ? film : show), overview: `A story called ${t}. Someone wants something, and someone else is in the way.`, poster_path: `/${n}.jpg`, vote_average: 5 + (n % 45) / 10,
      genres: [{ name: GENRES[n % 6] }, { name: GENRES[(n + 2) % 6] }], production_companies: [{ name: "Example Pictures" }], production_countries: [{ name: "Denmark" }],
      credits: { cast: [{ name: "Alex Actor", character: "The Hero" }, { name: "Robin Role", character: "The Friend" }], crew: [{ name: ["Dana Director", "Lee Lens", "Kim Cut"][n % 3], job: "Director" }] },
    };
}

function searchAlbums(q, port) {
    const title = q.get("release_title") ?? q.get("q") ?? q.get("barcode") ?? "a", id = idOf(title);
    if (/nowhere/i.test(title)) return { results: [] };
    return { results: [{ id, title: `${q.get("artist") ?? "Various"} - ${title}`, year: String(yearOf(title)), genre: ["Rock"], thumb: `http://127.0.0.1:${port}/i/${id}.jpg`, format: ["CD"], country: "Europe", label: ["Example Records"], catno: "EX 1" }] };
}

function oneAlbum(id, port) {
    const t = titles.get(id);
    return { title: t, year: yearOf(t), artists: [{ name: "Nirvana" }], genres: ["Rock"], styles: ["Grunge"], tracklist: [{ position: "1", title: "First song", duration: "5:01" }, { position: "2", title: "Second song", duration: "4:14" }], images: [{ type: "primary", uri: `http://127.0.0.1:${port}/i/${id}.jpg` }] };
}

function answer(url, port) {
  const path = url.pathname;
  let m;
  if (path === "/3/authentication") return { success: true };
  if ((m = path.match(/^\/3\/search\/(movie|tv)$/))) return searchFilms(m[1], url.searchParams.get("query"));
  if ((m = path.match(/^\/3\/(movie|tv)\/(\d+)$/)) && titles.has(m[2])) return oneFilm(m[1], Number(m[2]));
  if (path === "/database/search") return searchAlbums(url.searchParams, port);
  if ((m = path.match(/^\/(?:masters|releases)\/(\d+)$/)) && titles.has(m[1])) return oneAlbum(m[1], port);
}

// startSources listens on port, or on a free one. The key "wrong" is refused.
export async function startSources(port = 0) {
  const asked = [];
  const self = { asked, delay: 0, close: () => server.close() }; // delay: how long an answer takes, in ms
  const server = createServer(async (req, res) => {
    if (self.delay) await new Promise((r) => setTimeout(r, self.delay));
    const url = new URL(req.url, "http://127.0.0.1"), at = server.address().port;
    asked.push(url.pathname);
    const pic = url.pathname.match(/^\/(?:t\/p\/w(\d+)|i)\/(\d+)\.jpg$/);
    if (pic) return res.writeHead(200, { "Content-Type": "image/png" }).end(picture(Number(pic[2]), Number(pic[1] ?? 300), pic[1] ? Math.round(pic[1] * 1.5) : 300));
    const key = url.searchParams.get("api_key") ?? req.headers.authorization ?? "";
    const a = answer(url, at);
    const code = !key || key.includes("wrong") ? 401 : a ? 200 : 404;
    res.writeHead(code, { "Content-Type": "application/json" }).end(JSON.stringify(code === 200 ? a : { message: "no" }));
  });
  await new Promise((ready) => server.listen(port, "127.0.0.1", ready));
  return Object.assign(self, { url: `http://127.0.0.1:${server.address().port}` });
}

if (import.meta.filename === process.argv[1]) console.log("TMDB and Discogs stand-in:", (await startSources(Number(process.argv[2] ?? 0))).url);
