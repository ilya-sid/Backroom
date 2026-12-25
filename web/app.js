const $ = (s) => document.querySelector(s),
  root = $("#root"),
  modal = $("#modal");
const read = async (n) => (await fetch("/" + n + ".json")).json();
const [palettes, icons, ru, en] = await Promise.all(
  ["palettes", "icons", "ru", "en"].map(read),
);
const dict = { ru, en };
let s = {},
  c = {},
  sys = {},
  auth,
  source,
  apps = [],
  mobile = matchMedia("(max-width:700px)"),
  query = "",
  filter = "",
  editing = null,
  live = false,
  timer,
  toastTimer,
  trail = [],
  lastAt = 0,
  mode = "apps",
  sortKey = "CPU",
  order = -1,
  taskQuery = "",
  taskFilter = "",
  taskRows = [],
  logRows = [],
  logID = "journal",
  logLevel = "",
  logQuery = "",
  period = "1h",
  chartKey = 0;
const esc = (v) =>
  String(v ?? "").replace(
    /[&<>"']/g,
    (k) =>
      ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[
        k
      ],
  );
const t = (k) => esc((dict[c.Lang] || ru)[k] ?? k),
  admin = () => auth?.Role === "admin",
  arr = (a) => a || [],
  num = (n, d = 0) =>
    n == null
      ? "—"
      : Number(n).toLocaleString(c.Lang || "ru", { maximumFractionDigits: d }),
  pct = (n) => (n == null ? "—" : num(n, 1) + "%"),
  temperature = (n) => (n == null ? "—" : n + " °C");
function size(n, speed = false) {
  if (n == null) return "—";
  let i = 0;
  while (n >= 1024 && i < 4) {
    i++;
    n /= 1024;
  }
  return (
    num(n, i ? 1 : 0) +
    " " +
    t(["byte", "kilo", "mega", "giga", "tera"][i]) +
    (speed ? "/" + t("second") : "")
  );
}
function age(v) {
  if (v == null || v < 0) return "—";
  return (
    (v >= 86400 ? Math.floor(v / 86400) + t("day") + " " : "") +
    String(Math.floor(v / 3600) % 24).padStart(2, 0) +
    ":" +
    String(Math.floor(v / 60) % 60).padStart(2, 0)
  );
}
const date = (v, what = "full") =>
  !v
    ? "—"
    : new Date(v * 1000).toLocaleString(c.Lang || "ru", {
        hourCycle: "h23",
        timeZone: c.Zone || "Europe/Moscow",
        dateStyle: what === "time" ? undefined : "medium",
        timeStyle:
          what === "date" ? undefined : what === "time" ? "medium" : "short",
      });
const icon = (k) =>
  `<svg viewBox="0 0 24 24" aria-hidden="true">${Object.hasOwn(icons, k) ? icons[k] : icons.package}</svg>`;
const brand = `<div class="brand"><svg viewBox="0 0 30 30"><path fill-rule="evenodd" d="M1 3h16v3h3v7h-3v3h3v8h-3v3H1zM6 7v5h9V7zm0 10v6h9v-6zm16 7h8v3h-8z"/></svg>Backroom</div>`;
const btn = (a, label, cls = "", v = "", i = "") =>
  `<button type="button" class="${cls}" data-a="${a}" data-v="${esc(v)}">${i ? icon(i) : ""}${t(label)}</button>`;
const ib = (a, i, label, v = "", cls = "") =>
  `<button type="button" class="icon ${cls}" title="${t(label)}" aria-label="${t(label)}" data-a="${a}" data-v="${esc(v)}">${icon(i)}</button>`;
function link(u, txt, cls = "btn") {
  if (!/^https?:\/\//i.test(u || "")) return "";
  return `<a class="${cls}" href="${esc(u)}" target="_blank" rel="noopener noreferrer">${txt}</a>`;
}
const row = (k, v) =>
  `<div class="row"><span>${t(k)}</span><span>${v ?? "—"}</span></div>`;
const dot = (color = "", title = "") =>
  `<i class="dot ${color}" title="${t(title)}"></i>`;
const clip = (v) => `<span class="clip" title="${esc(v)}">${esc(v)}</span>`;
const ops = (a, value) =>
  a
    .map((x) => {
      let [k, l] = Array.isArray(x) ? x : [x, x];
      return `<option value="${esc(k)}" ${k == value ? "selected" : ""}>${t(l)}</option>`;
    })
    .join("");
const field = (k, n, v = "", type = "text", extra = "") =>
  `<label>${t(k)}<input name="${esc(n)}" type="${type}" value="${esc(v)}" ${extra}></label>`;
const select = (k, n, a, v) =>
  `<label>${t(k)}<select name="${n}">${ops(a, v)}</select></label>`;
const check = (k, n, v) =>
  `<label>${t(k)}<input type="checkbox" name="${n}" ${v ? "checked" : ""}></label>`;
const submit = () =>
  `<div class="actions"><button class="primary">${t("apply")}</button>${btn("close", "cancel")}</div>`;
function toast(k) {
  clearTimeout(toastTimer);
  let box = $("#toast");
  (modal.open ? modal : document.body).append(box);
  box.textContent = (dict[c.Lang] || ru)[k] || t("error");
  toastTimer = setTimeout(() => {
    box.textContent = "";
  }, 3700);
}
function close() {
  clearInterval(timer);
  if ($("#toast")) document.body.append($("#toast"));
  modal.close();
  modal.innerHTML = "";
}
function show(title, body, wide = false) {
  close();
  modal.className = wide ? "wide" : "";
  modal.innerHTML = `<div class="title"><h2>${t(title)}</h2>${ib("close", "x", "close")}</div><div class="inside">${body}</div>`;
  modal.showModal();
  modal.scrollTop = 0;
}
modal.oncancel = (e) => {
  e.preventDefault();
  close();
};
async function api(path, data) {
  let res = await fetch(
    "/api/" + path,
    data === undefined
      ? {}
      : {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-CSRF": auth?.CSRF || "",
          },
          body: JSON.stringify(data),
        },
  );
  if (!res.ok) {
    if (res.status === 401 && path !== "login") login();
    throw Error(res.status);
  }
  return res.json();
}
addEventListener("unhandledrejection", (e) => {
  if (!navigator.onLine) {
    e.preventDefault();
    live = false;
    top();
    return;
  }
  toast(e.reason.message);
  console.error(e.reason);
});
function login() {
  live = false;
  editing = null;
  trail = [];
  lastAt = 0;
  source?.close();
  auth = null;
  close();
  root.innerHTML = `<form class="login">${brand}<p class="muted">${t("loginTitle")}</p>${field("password", "Password", "", "password", 'required autocomplete="current-password"')}<button class="primary">${t("login")}</button><button type="button" id="passkey-login">${t("passkeyLogin")}</button></form>`;
  $(".login").onsubmit = async (e) => {
    e.preventDefault();
    try {
      auth = await api("login", { User:"admin", ...Object.fromEntries(new FormData(e.target)) });
      await boot();
    } catch (err) {
      toast(err.message);
    }
  };
  $("#passkey-login").onclick = async () => {
    try {
      const Role = "admin";
      const begin = await api("passkeys/login/begin", { Role });
      const credential = await navigator.credentials.get({ publicKey: assertionOptions(begin.options) });
      auth = await api("passkeys/login/finish", { Role, ticket: begin.ticket, response: credential.toJSON ? credential.toJSON() : credentialJSON(credential) });
      await boot();
    } catch (err) { toast(err.message); }
  };
}
const decode64 = (s) => Uint8Array.from(atob(s.replace(/-/g,"+").replace(/_/g,"/")), c => c.charCodeAt(0));
const encode64 = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g,"-").replace(/\//g,"_").replace(/=+$/g,"");
function assertionOptions(v) {
  const p = v.publicKey;
  if (PublicKeyCredential.parseRequestOptionsFromJSON) return PublicKeyCredential.parseRequestOptionsFromJSON(p);
  return { ...p, challenge: decode64(p.challenge), allowCredentials: (p.allowCredentials || []).map(x => ({ ...x, id: decode64(x.id) })) };
}
function creationOptions(v) {
  const p = v.publicKey;
  if (PublicKeyCredential.parseCreationOptionsFromJSON) return PublicKeyCredential.parseCreationOptionsFromJSON(p);
  return { ...p, challenge: decode64(p.challenge), user: { ...p.user, id: decode64(p.user.id) }, excludeCredentials: (p.excludeCredentials || []).map(x => ({ ...x, id: decode64(x.id) })) };
}
function credentialJSON(c) {
  const r = c.response;
  return { id:c.id, rawId:encode64(c.rawId), type:c.type, response: r.attestationObject ? { clientDataJSON:encode64(r.clientDataJSON), attestationObject:encode64(r.attestationObject), transports:r.getTransports?.() || [] } : { clientDataJSON:encode64(r.clientDataJSON), authenticatorData:encode64(r.authenticatorData), signature:encode64(r.signature), userHandle:r.userHandle ? encode64(r.userHandle) : null } };
}
async function passkeySettings() {
  const ids = await api("passkeys");
  show("passkeys", `<p class="muted">${t("passkeyHint")}</p><form id="key-form">${field("password", "Password", "", "password", 'required autocomplete="current-password"')}<button class="primary">${t("passkeyAdd")}</button></form><div class="rows">${ids.map((id,i)=>`<div class="row"><span>${t("passkey")} ${i+1} · ${esc(id.slice(0,12))}</span>${btn("keyDelete","delete","danger",id)}</div>`).join("")}</div>`);
  settingsBack();
  $("#key-form").onsubmit = async e => {
    e.preventDefault();
    try {
      const Password = new FormData(e.target).get("Password");
      const begin = await api("passkeys/register/begin", { Role:auth.Role, Password });
      const credential = await navigator.credentials.create({ publicKey:creationOptions(begin.options) });
      await api("passkeys/register/finish", { Role:auth.Role, ticket:begin.ticket, response:credential.toJSON ? credential.toJSON() : credentialJSON(credential) });
      await passkeySettings(); toast("done");
    } catch(err) { toast(err.message); }
  };
}
async function boot() {
  let state = await api("state");
  trail = arr(state.recent);
  lastAt = trail.at(-1)?.At || 0;
  live = true;
  ingest(state, true);
  connect();
}
function connect() {
  source?.close();
  if (!auth || document.hidden) return;
  source = new EventSource("/api/events");
  source.onmessage = (e) => {
    live = true;
    ingest(JSON.parse(e.data));
  };
  source.onerror = () => {
    live = false;
    top();
    api("session").catch(() => {});
  };
}
document.addEventListener("visibilitychange", connect);
window.addEventListener("offline", () => {
  live = false;
  source?.close();
  top();
});
window.addEventListener("online", connect);
function palette(name) {
  const el = document.documentElement;
  const p = Object.hasOwn(palettes, name)
    ? palettes[name]
    : palettes["Classic Blue"];
  ["bg", "panel", "bar", "line", "fg", "muted", "accent", "alt"].forEach(
    (k, i) => el.style.setProperty("--" + k, p[i]),
  );
  const [r, g, b] = p[0]
    .slice(1)
    .match(/../g)
    .map((x) => parseInt(x, 16));
  el.dataset.light = 0.2126 * r + 0.7152 * g + 0.0722 * b > 150;
}
function ingest(v, force = false) {
  let changed = JSON.stringify(c) !== JSON.stringify(v.config);
  s = v;
  c = v.config;
  sys = s.system || {};
  document.documentElement.lang = c.Lang;
  palette(
    (auth?.Role === "viewer" && localStorage.getItem("br-theme")) || c.Theme,
  );
  if (sys.At && sys.At !== lastAt) {
    lastAt = sys.At;
    trail.push(sys);
    if (trail.length > 70) trail.shift();
  }
  prepare();
  if (!editing) {
    if (force || changed || !$("#grid")) build();
    paint();
  }
  top();
}
const glyph = {
  cpu: "cpu",
  memory: "memory-stick",
  disk: "hard-drive",
  network: "network",
  catalog: "layout-grid",
  favorites: "star",
  tasks: "activity",
  sessions: "users",
  history: "history",
  jellyfin: "circle-play",
  navidrome: "music",
  torrserver: "tv",
  qbittorrent: "download",
  samba: "folder",
  updates: "package",
  logs: "scroll-text",

  cockpit: "gauge",
  seerr: "clapperboard",
  filebrowser: "folder",
  "uptime-kuma": "heart-pulse",
  kinora: "film",
  radarr: "radio",
  sonarr: "tv",
  prowlarr: "search",
  "open-webui": "bot",
  "opengym-web-1": "dumbbell",
  netwatch: "globe",
  "soulsync-webui": "headphones",
  slskd: "music",
  searxng: "search",
  ssh: "terminal",
  caddy: "shield-check",
};
const pinned = ["favorites", "cpu", "memory", "disk", "network", "catalog"];
const optionals = [
  "sessions",
  "tasks",
  "navidrome",
  "qbittorrent",
  "jellyfin",
  "torrserver",
  "samba",
  "history",
  "updates",
  "logs",
];
const categories = () => [
  ...Array.from({ length: 9 }, (_, i) => "cat" + i),
  ...arr(c.Categories),
];
const getApp = (id) => apps.find((a) => a.ID === id);
const url = (a) =>
  a?.PreferRemote ? a.Remote || a.Local : a?.Local || a?.Remote;
let knownMonitors = new Set();
function prepare() {
  let list = [...arr(s.apps)];
  for (let [id, m] of Object.entries(c.Apps || {}))
    if (id.startsWith("custom-"))
      list.push({ ID: id, Kind: "manual", Name: m.Name });
  apps = list.map((raw) => {
    let a = { ...raw, ...c.Apps?.[raw.ID] };
    a.Icon = a.Icon || glyph[a.ID] || "package";
    let alias = { filebrowser: "Файлы", smbd: "Samba" }[a.ID] || raw.Name;
    let m = arr(s.kuma).find((m) =>
      a.Monitor
        ? m.ID === a.Monitor
        : m.Name.split(" · ").at(-1).split(" (")[0].toLowerCase() ===
            alias.toLowerCase() &&
          (a.PreferRemote
            ? m.Name.startsWith("Домен")
            : m.Name.startsWith("Дома")),
    );
    if (m) knownMonitors.add(a.ID);
    let run = ["active", "running"].includes(a.State);
    a.Status = m
      ? m.Status === 0
        ? run
          ? "webdown"
          : "down"
        : m.Status === 1
          ? "running"
          : m.Status === 3
            ? "maintenance"
            : "pending"
      : run
        ? "running"
        : a.State
          ? "stopped"
          : "unknown";
    if (!live || ((a.Monitor || knownMonitors.has(a.ID)) && !m))
      a.Status = "unknown";
    a.Color =
      {
        running: "ok",
        webdown: "bad",
        down: "bad",
        stopped: "bad",
        maintenance: "warn",
      }[a.Status] || "";
    return a;
  });
}
function top() {
  if (!$("header")) return;
  let a = arr(s.kuma),
    count = (n) => a.filter((m) => m.Status === n).length,
    flag =
      !live || !a.length || sys.At - s.kumaAt > c.Intervals.kuma * 2 + 10
        ? ""
        : count(0)
          ? "bad"
          : count(2) || count(3)
            ? "warn"
            : "ok";
  let danger =
    sys.CPU >= c.Thresholds.cpu ||
    sys.Temp >= c.Thresholds.temperature ||
    sys.Memory >= c.Thresholds.memory ||
    arr(sys.Disks).some(
      (d) =>
        d.OK === false ||
        d.Fill >= c.Thresholds.disk ||
        d.Temp >= c.Thresholds.driveTemp,
    );
  let markup = `${brand}<div class="clock"><time>${date(Date.now() / 1000, "date")}</time><b id="clock">${date(Date.now() / 1000, "time")}</b><span class="sep"></span><span>${t("uptime")} ${age(sys.Uptime)}</span></div><div class="inline"><button data-a="system">${dot(!live ? "" : danger ? "warn" : "ok")}<span class="systemLabel">${t("system")}</span> ${t(!live ? "offline" : danger ? "warning" : "normal")}</button><button data-a="kuma" title="${t("kuma")}">${dot(flag)} Kuma <span class="green" title="${t("running")}">${flag ? count(1) : "—"}</span> / <span class="red" title="${t("down")}">${flag ? count(0) : "—"}</span> / <span class="yellow" title="${t("maintenance")}">${flag ? count(3) : "—"}</span></button></div><div class="actions">${ib("theme", "palette", "theme")}${ib("alerts", "bell", "alerts", "", s.notices.length ? "accent" : "")}${ib("settings", "settings", "settings")}${ib("power", "power", "power", "", "danger")}</div>`;
  let focus = document.activeElement?.closest("header")?.querySelector(":focus")
    ?.dataset.a;
  $("header").innerHTML = markup;
  if (focus)
    $("header")
      .querySelector('[data-a="' + focus + '"]')
      ?.focus({ preventScroll: true });
  if ($("#health"))
    $("#health").innerHTML =
      dot(live ? "ok" : "bad") + t(live ? "online" : "offline");
}
setInterval(() => {
  if ($("#clock")) $("#clock").textContent = date(Date.now() / 1000, "time");
}, 1000);
function tiles(phone = mobile.matches, reset = false) {
  let a = phone
    ? [
        ["favorites", 4, 3],
        ["cpu", 4, 3],
        ["memory", 4, 3],
        ["disk", 4, 3],
        ["network", 4, 3],
        ["sessions", 4, 3],
        ["catalog", 4, 6],
        ["tasks", 4, 4],
        ["navidrome", 4, 3],
        ["qbittorrent", 4, 4],
      ]
    : [
        ["favorites", 12, 1],
        ["cpu", 3, 3],
        ["memory", 3, 3],
        ["disk", 3, 3],
        ["network", 3, 3],
        ["catalog", 6, 7],
        ["sessions", 3, 3],
        ["tasks", 3, 4],
        ["navidrome", 3, 4],
        ["qbittorrent", 3, 3],
      ];
  let def = a.map(([ID, W, H]) => ({ ID, W, H }));
  for (let id of optionals)
    if (!def.some((t) => t.ID === id))
      def.push({ ID: id, W: phone ? 4 : 3, H: 3, Hide: true });
  let saved = reset ? [] : arr(phone ? c.Mobile : c.Layout);
  let items = [
    ...saved,
    ...def.filter((t) => !saved.some((v) => v.ID === t.ID)),
  ].filter((t) => def.some((v) => v.ID === t.ID));
  return items.map((v) => ({
    ...v,
    W: Math.max(phone ? 2 : 3, Math.min(phone ? 4 : 12, v.W)),
    H: Math.max(v.ID === "favorites" ? 1 : 2, Math.min(v.H, 8)),
    Hide: !pinned.includes(v.ID) && v.Hide,
  }));
}
let favoritesObserver;
function sizeFavorites() {
  const tile = $("#favorites"), content = tile?.querySelector(".shortcuts");
  if (!content) return;
  const width = tile.clientWidth, count = content.querySelectorAll(".shortcut").length;
  if (!width) return;
  const columns = width <= 495 ? 2 : width <= 1100 ? 4 : 8;
  tile.style.setProperty("--fav-rows", Math.max(1, Math.ceil(count / columns)));
}
function build() {
  favoritesObserver?.disconnect();
  root.innerHTML = `<header></header><div id="grid" class="grid">${tiles()
    .filter((v) => !v.Hide && (v.ID !== "logs" || admin()))
    .map(
      ({ ID: k, W, H }) =>
        `<section class="tile" id="${k}" style="--w:${W};--h:${H}">${k === "favorites" ? "" : `<div class="title"><h2>${icon(glyph[k])}<span class="clip">${t(k)}</span></h2><div class="actions">${k === "catalog" && admin() ? ib("add", "plus", "custom") : ""}${k === "navidrome" && admin() ? ib("refresh", "refresh-cw", "refresh", k) : ""}${ib("detail", "maximize-2", "more", k)}</div></div>`}<div class="content ${k === "favorites" ? "shortcuts" : ""}">${k === "catalog" ? catalogTools() : ""}<div class="payload"></div></div></section>`,
    )
    .join(
      "",
    )}</div><footer><span id="health" class="inline"></span><div class="grow"></div>${[
    ["/", "search"],
    ["T", "tasks"],
    ["H", "history"],
    ["E", "layout"],
    [",", "settings"],
    ["Esc", "close"],
  ]
    .map(
      ([key, id]) =>
        `<button data-a="${id}"><kbd>${key}</kbd> ${t(id)}</button>`,
    )
    .join("")}</footer>`;
  const favorites = $("#favorites");
  if (favorites) {
    favoritesObserver = new ResizeObserver(sizeFavorites);
    favoritesObserver.observe(favorites);
  }
  if ($("#search")) {
    $("#search").oninput = (e) => {
      query = e.target.value;
      renderCatalog();
    };
    $("#filter").onchange = (e) => {
      filter = e.target.value;
      renderCatalog();
    };
  }
  if ($("#logs")) fetchLogs(true);
}
mobile.onchange = () => {
  if (auth && !editing) {
    build();
    paint();
    top();
  }
};
function replace(el, html) {
  if (!el || el._last === html || el.contains(document.activeElement)) return;
  el.innerHTML = html;
  el._last = html;
}
function paint() {
  for (let v of tiles()) {
    let k = v.ID,
      el = $("#" + k + " .payload");
    if (k === "favorites") el = $("#favorites .content");
    if (!el) continue;
    if (c.Off?.[k]) {
      replace(el, t("disabled"));
      continue;
    }
    if (k === "catalog") {
      renderCatalog();
      continue;
    }
    if (k === "logs") {
      if (Date.now() - lastLog > 1000 * c.Intervals.logs) fetchLogs(true);
      continue;
    }
    replace(el, render(k, false, v.Simple));
    if (k === "favorites") {
      el.style.setProperty("--count", el.querySelectorAll(".shortcut").length);
      sizeFavorites();
    }
  }
}
function catalogTools() {
  return `<div class="tools">${icon("search")}<input id="search" aria-label="${t("search")}" placeholder="${t("search")}…" value="${esc(query)}"><select id="filter" aria-label="${t("filter")}">${ops([["", "all"], "running", "stopped", "hidden", ...categories()], filter)}</select></div>`;
}
function renderCatalog() {
  let list = apps.filter(
    (a) =>
      !!a.Hidden === (filter === "hidden") &&
      (!filter ||
        filter === "hidden" ||
        filter === a.Status ||
        filter === a.Category) &&
      a.Name.toLowerCase().includes(query.toLowerCase()),
  );
  let cols = ["", ""],
    counts = [0, 0];
  for (let cat of categories()) {
    let group = list.filter(
      (a) =>
        a.Category === cat ||
        (cat === "cat8" && !categories().includes(a.Category)),
    );
    if (!group.length) continue;
    let i = counts[0] <= counts[1] ? 0 : 1;
    counts[i] += group.length + 1;
    cols[i] +=
      `<div class="category"><h3>${t(cat)}</h3>${group.map((a) => `<button class="app" data-a="app" data-v="${esc(a.ID)}" title="${t(a.Status)}">${dot(a.Color, a.Status)}${icon(a.Icon)}${clip(a.Name)}<small>${a.Port || ""}</small></button>`).join("")}</div>`;
  }
  replace(
    $("#catalog .payload"),
    `<div class="catalog"><div>${cols[0] || t(s.apps ? "empty" : "unknown")}</div><div>${cols[1]}</div></div>`,
  );
}
function meter(v, warn) {
  return `<div class="meter" aria-label="${pct(v)}">${Array.from({ length: 20 }, (_, i) => `<i class="${i * 5 < v ? (v >= warn ? "hot" : "on") : ""}"></i>`).join("")}</div>`;
}
function graph(a, b = [], cap = 0, h = 52) {
  let top = Math.max(1, cap, ...a, ...b),
    path = (l) =>
      l
        .map(
          (n, i) =>
            `${i ? "H" : "M"}${((i * 300) / Math.max(1, l.length - 1)).toFixed(1)}${i ? "V" : " "}${(h - 2 - (n / top) * (h - 4)).toFixed(1)}`,
        )
        .join(" ");
  return `<svg class="chart" style="height:${h}px" viewBox="0 0 300 ${h}" preserveAspectRatio="none"><path class="axis" d="${[0.25, 0.5, 0.75, 1].map((n) => "M0 " + n * h + "h300").join(" ")} ${[50, 100, 150, 200, 250].map((n) => "M" + n + " 0v" + h).join(" ")}"/><path d="${path(a)}"/><path class="second" d="${path(b)}"/></svg>`;
}

function render(k, full = false, simple = false) {
  let v = s[k],
    a = getApp(k),
    more = full && url(a) ? link(url(a), t("open") + " " + esc(a.Name)) : "";
  let missing = `<p class="muted">${t("unknown")}</p>`;
  switch (k) {
    case "favorites":
      return (
        arr(c.Favorites)
          .map(getApp)
          .filter(Boolean)
          .map((a) => {
            let label = icon(a.Icon) + clip(a.Name) + dot(a.Color, a.Status);
            return (
              link(url(a), label, "shortcut") ||
              `<button class="shortcut" data-a="app" data-v="${esc(a.ID)}">${label}</button>`
            );
          })
          .join("") || btn("settings", "favorites")
      );
    case "cpu":
      return (
        `<div class="band"><div class="line"><span class="big">${sys.Warm ? pct(sys.CPU) : "—"}</span><b>${temperature(sys.Temp)}</b></div>${meter(sys.CPU, c.Thresholds.cpu)}<div class="line"><span class="muted">${t("fan")}</span>${sys.Fan == null ? t("unknown") : num(sys.Fan) + " " + t("rpm")}</div>${
          simple
            ? ""
            : graph(
                trail.map((x) => x.CPU),
                [],
                100,
                46,
              )
        }</div>` +
        (full
          ? `<p>${esc(sys.Model)}</p>` +
            row("frequency", num(sys.MHz) + " " + t("mhz")) +
            row("core", sys.Cores) +
            row("threads", sys.Threads) +
            row("Load Average", esc(sys.Load)) +
            arr(sys.Core)
              .map((n, i) => row("CPU " + i, pct(n)))
              .join("") +
            btn("history", "history")
          : "")
      );
    case "memory":
      return (
        `<div class="line"><span class="big">${pct(sys.Memory)}</span><span>${size(sys.Used)} <small>/ ${size(sys.Total)}</small></span></div>${meter(sys.Memory, c.Thresholds.memory)}` +
        row("free", size(sys.Free)) +
        row("swap", size(sys.SwUsed) + " / " + size(sys.Swap)) +
        (!full && !simple
          ? graph(
              trail.map((x) => x.Memory),
              [],
              100,
              30,
            )
          : "") +
        (full
          ? row("used", size(sys.Used)) +
            row("total", size(sys.Total)) +
            graph(
              trail.map((x) => x.Memory),
              [],
              100,
            ) +
            btn("history", "history")
          : "")
      );
    case "disk":
      return (
        arr(sys.Disks)
          .map(
            (d) =>
              `<div class="drive"><div class="line"><span>${dot(d.OK == null ? "" : d.OK ? "ok" : "bad", "smart")} ${d.Type} <small>${esc(d.Name)}</small></span><small>${temperature(d.Temp)}</small><b>${d.Parts ? pct(d.Fill) : "—"}</b></div>${meter(d.Fill, c.Thresholds.disk)}${d.Parts && !simple ? `<div class="line tiny"><span>${size(d.Parts[0].Used)} / ${size(d.Parts[0].Total)}</span><span class="muted">${size(d.Parts[0].Free)} ${t("free").toLowerCase()}</span></div>` : ""}${
                full
                  ? row(d.Model, size(d.Size)) +
                    row(
                      "smart",
                      d.OK == null
                        ? t("unknown")
                        : t(d.OK ? "normal" : "warning"),
                    ) +
                    row("read", size(d.Read, true)) +
                    row("write", size(d.Write, true)) +
                    arr(d.Parts)
                      .map((m) =>
                        row(
                          m.Dev + " · " + m.Path,
                          size(m.Used) +
                            " / " +
                            size(m.Total) +
                            " · " +
                            t("free") +
                            " " +
                            size(m.Free),
                        ),
                      )
                      .join("")
                  : ""
              }</div>`,
          )
          .join("") || missing
      );
    case "network":
      return (
        `<div class="band"><div class="line"><span>↓ ${t("receive")}</span><b>${size(sys.Down, true)}</b></div><div class="line"><span>↑ ${t("send")}</span><span style="color:var(--alt)">${size(sys.Up, true)}</span></div>${graph(
          trail.map((x) => x.Down),
          trail.map((x) => x.Up),
          0,
          59,
        )}${arr(sys.Links)
          .map(
            (l) =>
              `<div class="line tiny">${dot(l.State === "up" ? "ok" : "bad")}${clip(l.IP?.[0] || l.Name)}<span>${l.Speed > 0 ? l.Speed + " " + t("mbps") : "—"}</span></div>` +
              (full
                ? row(l.Name, arr(l.IP).map(esc).join(" · ")) +
                  row("receive", size(l.RX)) +
                  row("send", size(l.TX))
                : ""),
          )
          .join("")}</div>` +
        (full && admin()
          ? btn("speed", "speed") +
            '<div id="result">' +
            speedResult() +
            "</div>"
          : "")
      );
    case "tasks":
      return `<div class="rank">${["CPU", "RAM"]
        .map(
          (key) =>
            `<div><b>${key}</b>${apps
              .filter((a) => a.RAM > 0)
              .sort((a, b) => b[key] - a[key])
              .slice(0, 5)
              .map(
                (a) =>
                  `<div class="line">${clip(a.Name)}<span>${key === "CPU" ? pct(a.CPU) : size(a.RAM)}</span></div>`,
              )
              .join("")}</div>`,
        )
        .join("")}</div>`;
    case "sessions":
      return sessions(full);
    case "history":
      return (
        graph(
          trail.map((x) => x.CPU),
          trail.map((x) => x.Memory),
          100,
          95,
        ) + '<div class="line"><b>CPU</b><span>RAM</span></div>'
      );
  }
  if (!v) return missing + more;
  switch (k) {
    case "navidrome":
      return (
        `<div class="big">${num(v.Tracks)} <small>${t("tracks")}</small></div>` +
        row("artists", num(v.Artists)) +
        row("albums", num(v.Albums)) +
        row("size", v.Size ? size(v.Size) : "—") +
        (simple ? "" : row("checked", date(v.At, "time"))) +
        more
      );
    case "qbittorrent":
      return (
        `<div class="line"><b>↓ ${size(v.Down, true)}</b>↑ ${size(v.Up, true)}</div><div class="line tiny"><span>${t("downloads")} ${arr(v.Active).length}</span>${t("seeds")} ${v.Seeds}</div>` +
        arr(v.Active)
          .map(
            (q) =>
              row(q.Name, pct(q.Progress * 100)) + meter(q.Progress * 100, 101),
          )
          .join("") +
        `<p class="accent">${t("completed")}</p>` +
        arr(v.Done)
          .map((q) =>
            full
              ? row(q.Name, size(q.Size) + " · " + date(q.completion_on))
              : `<div class="line tiny">${clip(q.Name)}<span>${size(q.Size)}</span></div>`,
          )
          .join("") +
        more
      );
    case "jellyfin":
      return (
        row("films", v.Films) +
        row("series", v.Series) +
        row("streams", arr(v.Sessions).length) +
        row("trans", v.Trans) +
        more
      );
    case "torrserver":
      return (
        row("streams", arr(v.Sessions).length) +
        row("receive", size(v.Speed, true)) +
        arr(v.Latest).map(clip).join("") +
        more
      );
    case "samba":
      return (
        row("sessions", arr(v.Sessions).length) +
        Object.entries(v.Shares || {})
          .map(([k, n]) => row(k, t("free") + " " + size(n)))
          .join("")
      );
    case "updates":
      return (
        row("updates", v.Count) +
        row("security", v.Security) +
        row("rebootNeeded", t(v.Reboot ? "yes" : "no")) +
        (admin() ? btn("refresh", "refresh", "", "updates") : "")
      );
  }
  return missing;
}
function speedResult() {
  let v = s.speed;
  return !v
    ? ""
    : typeof v === "string"
      ? t(v === "busy" ? "speedBusy" : "error")
      : row("receive", num(v.Download / 1e6, 1) + " " + t("mbps")) +
        row("send", num(v.Upload / 1e6, 1) + " " + t("mbps")) +
        row("ping", num(v.Ping) + " " + t("ms"));
}
function sessions(full) {
  let list = ["jellyfin", "torrserver", "sessions", "samba"].flatMap((k) =>
    arr(s[k]?.Sessions),
  );
  let line = (v) => {
    let addr = (v.IP || "").replace(/^ipv[46]:/, "").replace(/^::ffff:/, "");
    let local =
      /^(192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.|127\.|f[cd]|fe80:)/i.test(
        addr,
      );
    return `<div class="conn"><div class="line">${clip(v.Source + (v.User ? " · " + v.User : ""))}<small>${v.IP ? t(local ? "local" : "remote") : ""}</small></div>${full ? esc(v.Title) : clip(v.Title)}<small>${[v.Client, addr, v.Mode && (dict[c.Lang][v.Mode] || v.Mode), v.Source === "Jellyfin" ? t("observed") + " " + age(v.Age) : v.Age > 0 ? age(v.Age) : "", v.Speed ? size(v.Speed, true) : ""].filter(Boolean).map(esc).join(" · ")}</small></div>`;
  };
  return (
    (list.map(line).join("") || t(s.sessions ? "idle" : "unknown")) +
    (full
      ? `<details><summary>${t("tcp")} · ${arr(s.sessions?.TCP).length}</summary>${arr(s.sessions?.TCP).map(line).join("")}</details>`
      : "")
  );
}
function systemInfo() {
  show(
    "details",
    row("host", esc(sys.Host)) +
      row("system", esc(sys.OS)) +
      row("kernel", esc(sys.Kernel)) +
      row("cpu", esc(sys.Model)) +
      row("memory", size(sys.Total)) +
      row("boot", date(sys.At - sys.Uptime)) +
      row("uptime", age(sys.Uptime)) +
      row("processes", sys.Count) +
      row("updates", s.updates?.Count) +
      btn("history", "history"),
  );
}
function kuma() {
  let states = ["down", "running", "pending", "maintenance"];
  show(
    "kuma",
    `<div class="actions">${link(url(getApp("uptime-kuma")), t("open") + " Uptime Kuma")}<small>${t("checked")} ${date(s.kumaAt)}</small></div><div class="scroll"><table><thead><tr>${["service", "status", "ping", "availability", "duration"].map((k) => "<th>" + t(k) + "</th>").join("")}</tr></thead><tbody>${arr(
      s.kuma,
    )
      .map(
        (m) =>
          `<tr><td>${esc(m.Name)}</td><td>${dot(["bad", "ok", "", "warn"][m.Status])} ${t(states[m.Status])}</td><td>${m.Ping == null ? "—" : num(m.Ping) + " " + t("ms")}</td><td>${m.Ratio == null ? "—" : num(m.Ratio * 100, 3) + "%"}</td><td>${m.Since ? age(sys.At - m.Since) : "—"}</td></tr>`,
      )
      .join("")}</tbody></table>${s.kuma ? "" : t("unknown")}</div>`,
    true,
  );
}
function detail(k) {
  if (c.Off?.[k]) return toast("disabled");
  if (k === "catalog") return $("#search").focus();
  if (k === "tasks") return tasks();
  if (k === "history") return historyView();
  if (k === "logs") return logs();
  show(k, render(k, true));
  timer = setInterval(() => {
    if ($("#result")) $("#result").innerHTML = speedResult();
  }, 2000);
}
function info(id) {
  let a = getApp(id);
  if (!a) return toast("unknown");
  let links = ["Local", "Remote"]
    .map((k) =>
      a[k]
        ? row(
            k.toLowerCase(),
            link(a[k], esc(a[k]), "accent") + ib("copy", "files", "copy", a[k]),
          )
        : "",
    )
    .join("");
  let fav = arr(c.Favorites).includes(id);
  show(
    a.Name,
    row("status", dot(a.Color) + " " + t(a.Status)) +
      links +
      row("port", a.Port || "—") +
      row("method", t(a.Kind) + " " + esc(a.Project)) +
      row("version", esc(a.Version) || "—") +
      row("CPU", pct(a.CPU)) +
      row("RAM", size(a.RAM)) +
      row("uptime", age(a.Age)) +
      (admin()
        ? `<div class="actions">${btn("edit", "edit", "", id, "pencil")}${btn("favorite", fav ? "− " + t("favorites") : "+ " + t("favorites"), fav ? "selected" : "", id, "star")}${a.Kind === "manual" ? btn("deleteLink", "removeLink", "danger", id) : btn("logs", "logs", "", id)}</div><div class="actions">${a.Control ? ["start", "stop", "restart"].map((k) => btn("operation", k, "", k + "|" + id)).join("") : ""}${a.Kind !== "manual" ? btn("removal", "remove", "danger", id) : ""}</div>`
        : ""),
  );
}
function removal(id) {
  let a = getApp(id);
  show(
    "remove",
    row("name", esc(a.ID)) +
      row("method", esc(a.Kind + " " + a.Project)) +
      row("version", esc(a.Version) || "—") +
      row("paths", arr(a.Paths).map(esc).join("<br>") || "—") +
      (a.Remove
        ? `<p>${t("retain")}</p>${a.Purge ? check("purge", "Full", false) : ""}${btn("operation", "remove", "danger", "remove|" + id)}`
        : `<p class="yellow">${t("manualOnly")}</p>`),
  );
}
async function operation(v) {
  let [Op, ID, pid, start] = v.split("|"),
    Full = !!$("[name=Full]")?.checked;
  let p = await api("plan", {
    Op,
    ID,
    Full,
    PID: +pid || 0,
    Start: +start || 0,
  });
  let power = ["poweroff", "reboot", "restart-panel"].includes(Op);
  show(
    Op,
    `<p>${esc(ID || p.Name || "Backroom")} · ${t(Op)}?</p>${power ? `<p class="yellow">${t("checkActive")}</p>${sessions(true)}${render("qbittorrent", true)}` : ""}${Op === "remove" ? row("stop", esc(ID)) + row("version", esc(p.App.Version)) + row("paths", arr(p.App.Paths).map(esc).join("<br>") || "—") + `<p>${t(Full ? "purge" : "retain")}</p>` : ""}${Full ? field("typeName", "Name") : ""}<div class="actions">${btn("commit", "confirm", "danger")}${btn("close", "cancel")}</div>`,
  );
  $("[data-a=commit]").onclick = async (e) => {
    e.target.disabled = true;
    await api("action", {
      Ticket: p.Ticket,
      Name: $("[name=Name]")?.value || "",
    });
    close();
    toast("done");
  };
}
async function save(next, path = "config") {
  if (next.Days < c.Days && !confirm(t("warnHistory"))) return;
  let result = await api(path, next);
  editing = null;
  close();
  ingest({ ...s, config: result }, true);
  toast("done");
}
function clone() {
  return JSON.parse(JSON.stringify(c));
}
function editApp(id) {
  let a = getApp(id) || {
    ID: "custom-" + Date.now(),
    Category: "cat8",
    Icon: "globe",
  };
  show(
    "edit",
    `<form id="appForm">${field("name", "Name", a.Name, "text", 'required maxlength="95"')}${select("category", "Category", categories(), a.Category)}${select("icon", "Icon", Object.keys(icons), a.Icon)}${field("local", "Local", a.Local, "url")}${field("remote", "Remote", a.Remote, "url")}${check("prefer", "PreferRemote", a.PreferRemote)}${select("monitor", "Monitor", [["", "auto"], ...arr(s.kuma).map((m) => [m.ID, m.Name])], a.Monitor)}${check("hide", "Hidden", a.Hidden)}${submit()}</form>`,
  );
  $("#appForm").onsubmit = (e) => {
    e.preventDefault();
    let next = clone(),
      d = Object.fromEntries(new FormData(e.target));
    d.Hidden = !!d.Hidden;
    d.PreferRemote = !!d.PreferRemote;
    next.Apps ||= {};
    next.Apps[a.ID] = d;
    save(next);
  };
}
function settings() {
  const group = (title, items) => `<section class="settings-group"><h3>${t(title)}</h3><div class="settings-grid">${items}</div></section>`;
  const prefs = ["theme", "layout", "favorites", "categories", "integrations", "interval", "threshold", "history"];
  show("settings", `<div class="settings-sections">${group("settingsPanel", prefs.map(k => btn("pref", k, "", k)).join(""))}<section class="settings-group"><h3>${t("settingsGeneral")}</h3><form id="prefs">${select("language", "Lang", [["ru", "Русский"], ["en", "English"]], c.Lang)}${field("zone", "Zone", c.Zone)}<div class="actions"><button class="primary">${t("apply")}</button></div></form></section>${group("settingsData", btn("export", "export") + btn("import", "import") + btn("restore", "restore") + btn("reset", "resetAll", "danger") + '<input hidden type="file" id="upload" accept=".json">')}${group("settingsSecurity", btn("passkeys", "passkeys") + btn("changePassword", "changePassword") + btn("logout", "logout", "", "", "log-out"))}</div>`);
  if (!admin()) return;
  $("#prefs").onsubmit = (e) => {
    e.preventDefault();
    save({ ...c, ...Object.fromEntries(new FormData(e.target)) });
  };
  $("#upload").onchange = async (e) => {
    let f = e.target.files[0];
    if (!f || f.size > 131072) return toast("400");
    let d = JSON.parse(await f.text());
    if (confirm(t("import") + "?")) save(d);
  };
}
function settingsBack() { modal.querySelector(".title").insertAdjacentHTML("afterbegin", btn("settings", "back", "settings-back")); }
function pref(k) {
  if (k === "theme") { themes(); settingsBack(); return; }
  if (k === "layout") { layoutFromSettings = true; return layout(); }
  if (k === "favorites") return favoriteList();
  let content = "",
    next = clone();
  if (k === "categories")
    content = `<label>${t("settingsHint")}<textarea name="categories" rows="8">${esc(arr(c.Categories).join("\n"))}</textarea></label>`;
  if (k === "integrations")
    content = [
      "navidrome",
      "qbittorrent",
      "sessions",
      "samba",
      "torrserver",
      "jellyfin",
      "updates",
      "alerts",
      "tasks",
      "logs",
    ]
      .map((n) => check(n, n, !c.Off?.[n]))
      .join("");
  if (k === "threshold" || k === "interval")
    content = Object.entries(k === "threshold" ? c.Thresholds : c.Intervals)
      .map(([n, v]) => field(n, n, v, "number", 'min="1" required'))
      .join("");
  if (k === "history")
    content =
      field("days", "days", c.Days, "number", 'min="0" max="30"') +
      field("limit", "limit", c.MB, "number", 'min="1" max="64"');
  show(k, `<form id="pref">${content}${submit()}</form>`);
  settingsBack();
  $("#pref").onsubmit = (e) => {
    e.preventDefault();
    let f = new FormData(e.target);
    if (k === "categories") {
      next.Categories = [
        ...new Set(
          f
            .get("categories")
            .split("\n")
            .map((s) => s.trim())
            .filter(Boolean),
        ),
      ];
    }
    if (k === "integrations") {
      next.Off = {};
      for (let box of e.target.querySelectorAll("input"))
        next.Off[box.name] = !box.checked;
    }
    if (k === "threshold" || k === "interval")
      for (let [n, v] of f)
        next[k === "threshold" ? "Thresholds" : "Intervals"][n] = +v;
    if (k === "history") {
      next.MB = +f.get("limit");
      next.Days = +f.get("days");
    }
    save(next);
  };
}
function favoriteList() {
  let items = [...arr(c.Favorites)];
  function draw() {
    show(
      "favorites",
      items
        .map((id, i) =>
          row(
            getApp(id)?.Name || id,
            ib("favUp", "arrow-up", "move", i) +
              ib("favDown", "arrow-down", "move", i) +
              ib("favRemove", "x", "hide", i),
          ),
        )
        .join("") +
        `<div class="actions"><select id="favID">${ops(apps.filter((a) => !items.includes(a.ID)).map((a) => [a.ID, a.Name]))}</select>${btn("favAdd", "add")}${btn("favSave", "apply", "primary")}</div>`,
    );
    settingsBack();
    modal.querySelectorAll("[data-a^=fav]").forEach(
      (b) =>
        (b.onclick = () => {
          let i = +b.dataset.v;
          switch (b.dataset.a) {
            case "favUp":
              if (i > 0) items.splice(i - 1, 0, ...items.splice(i, 1));
              break;
            case "favDown":
              items.splice(i + 1, 0, ...items.splice(i, 1));
              break;
            case "favRemove":
              items.splice(i, 1);
              break;
            case "favAdd":
              if ($("#favID").value) items.push($("#favID").value);
              break;
            case "favSave":
              return save({ ...c, Favorites: items });
          }
          draw();
        }),
    );
  }
  draw();
}
function themes() {
  show(
    "theme",
    Object.keys(palettes)
      .map(
        (k) =>
          `<button class="app ${k === c.Theme ? "selected" : ""}" data-a="palette" data-v="${k}"><span style="background:${palettes[k][0]};color:${palettes[k][6]};border:1px solid ${palettes[k][3]};padding:4px 12px">Aa Яя</span>${k}</button>`,
      )
      .join(""),
  );
}

let editPhone = false, layoutFromSettings = false;
function layout(phone = mobile.matches, reset = false) {
  if (!admin()) return toast("noTools");
  close();
  editPhone = phone;
  editing = tiles(phone, reset);
  drawEditor();
}
function drawEditor() {
  let hidden = editing.filter((v) => v.Hide),
    used = editing.filter((v) => !v.Hide);
  root.innerHTML = `<div class="editbar"><b>${t("layout")}</b>${btn("desktop", "desktop", !editPhone ? "selected" : "")}${btn("mobile", "mobile", editPhone ? "selected" : "")}${hidden.length ? `<select id="widget">${ops(hidden.map((v) => v.ID))}</select>${btn("addWidget", "add")}` : ""}${btn("resetLayout", "resetLayout")}${btn("saveGrid", "apply", "primary")}${btn("cancelGrid", layoutFromSettings ? "back" : "cancel")}</div><p>${t("layoutHint")}</p><div class="grid" style="${editPhone ? "max-width:440px;grid-template-columns:repeat(4,minmax(0,1fr))" : ""}">${used
    .map(
      (v) =>
        `<section class="tile editable" data-id="${v.ID}" style="--w:${v.W};--h:${Math.max(v.H, 3)}"><div class="title" draggable="true">${icon("grip-vertical")}${t(v.ID)}<div class="actions">${ib("up", "arrow-up", "move", v.ID)}${ib("down", "arrow-down", "move", v.ID)}${pinned.includes(v.ID) ? "" : ib("hideWidget", "x", "hide", v.ID)}</div></div><div class="content">${select(
          "width",
          "W",
          Array.from(
            { length: editPhone ? 3 : 10 },
            (_, i) => i + (editPhone ? 2 : 3),
          ),
          v.W,
        )}${select("height", "H", v.ID === "favorites" ? [1, 2, 3, 4, 5, 6, 7, 8] : [2, 3, 4, 5, 6, 7, 8], v.H)}${["cpu", "memory", "disk", "navidrome"].includes(v.ID) ? check("simple", "Simple", v.Simple) : ""}</div></section>`,
    )
    .join("")}</div>`;
  root.querySelectorAll(".editable").forEach((el) => {
    let id = el.dataset.id,
      v = editing.find((v) => v.ID === id);
    el.onchange = (e) => {
      let input = e.target;
      v[input.name] = input.type === "checkbox" ? input.checked : +input.value;
      drawEditor();
    };
    el.ondragstart = (e) => {
      e.dataTransfer.setData("text/plain", id);
    };
    el.ondragover = (e) => {
      e.preventDefault();
      el.classList.add("drag");
    };
    el.ondragleave = () => el.classList.remove("drag");
    el.ondrop = (e) => {
      e.preventDefault();
      let from = editing.findIndex(
          (x) => x.ID === e.dataTransfer.getData("text/plain"),
        ),
        to = editing.indexOf(v);
      if (from >= 0) editing.splice(to, 0, ...editing.splice(from, 1));
      drawEditor();
    };
  });
}
function move(id, delta) {
  let used = editing.filter((v) => !v.Hide),
    i = used.findIndex((v) => v.ID === id),
    v = used[i];
  if (used[i + delta])
    editing.splice(
      editing.indexOf(used[i + delta]),
      0,
      ...editing.splice(editing.indexOf(v), 1),
    );
  drawEditor();
}
async function tasks() {
  let cols = ["Name", "PID", "CPU", "RAM", "User", "Age", "State", "Group"];
  show(
    "tasks",
    `<div class="tools">${btn("apps", "apps", mode === "apps" ? "selected" : "")}${btn("processes", "processes", mode === "processes" ? "selected" : "")}<input id="taskSearch" placeholder="${t("search")}" value="${esc(taskQuery)}"><select id="taskFilter"></select></div><div class="scroll"><table><thead><tr>${cols.map((k, i) => `<th>${btn("sort", ["name", "PID", "CPU", "RAM", "user", "uptime", "status", "group"][i], "", k)}</th>`).join("")}<th></th></tr></thead><tbody id="rows"></tbody></table></div>`,
    true,
  );
  $("#taskSearch").oninput = (e) => {
    taskQuery = e.target.value;
    drawTasks();
  };
  $("#taskFilter").onchange = (e) => {
    taskFilter = e.target.value;
    drawTasks();
  };
  async function fetchTasks() {
    if (mode === "processes") taskRows = arr(await api("tasks"));
    if (!$("#rows")) return;
    let rows = mode === "apps" ? apps : taskRows;
    $("#taskFilter").innerHTML = ops(
      [["", "all"], ...new Set(rows.map((a) => a.State).filter(Boolean))],
      taskFilter,
    );
    drawTasks();
  }
  timer = setInterval(fetchTasks, c.Intervals.tasks * 1000);
  await fetchTasks();
}
function drawTasks() {
  let rows = (mode === "apps" ? apps : taskRows).filter(
    (a) =>
      (!taskFilter || a.State === taskFilter) &&
      [a.Name, a.User, a.PID, a.Group, a.ID]
        .join(" ")
        .toLowerCase()
        .includes(taskQuery.toLowerCase()),
  );
  rows.sort(
    (a, b) =>
      order *
      (typeof a[sortKey] === "number"
        ? a[sortKey] - b[sortKey]
        : String(a[sortKey]).localeCompare(String(b[sortKey]))),
  );
  $("#rows").innerHTML =
    rows
      .map(
        (a) =>
          `<tr><td>${esc(a.Name)}</td><td>${a.PID || "—"}</td><td>${pct(a.CPU)}</td><td>${size(a.RAM)}</td><td>${esc(a.User || "—")}</td><td>${age(a.Age)}</td><td>${t(a.Status || a.State)}</td><td>${esc(a.ID || a.Group)}</td><td>${admin() ? (a.Control || getApp(a.ID)?.Control ? ib("operation", "square", "stop", "stop|" + a.ID) + ib("operation", "refresh-cw", "restart", "restart|" + a.ID) : a.Kill ? ib("operation", "x", "kill", "kill||" + a.PID + "|" + a.Start) : "") : ""}</td></tr>`,
      )
      .join("") || '<tr><td colspan="9">' + t("empty") + "</td></tr>";
}
let lastLog = 0;
async function fetchLogs(widget = false) {
  if (!admin() || c.Off?.logs) return;
  let id = widget ? "journal" : logID;
  if (widget) lastLog = Date.now();
  try {
    let lines = arr(await api("logs?id=" + encodeURIComponent(id))).reverse();
    if (widget)
      return replace(
        $("#logs .payload"),
        lines.slice(0, 8).map(clip).join("") || t("empty"),
      );
    if ($("#logList") && id === logID) {
      logRows = lines;
      drawLogs();
    }
  } catch {
    if (!widget) toast("error");
  }
}
function drawLogs() {
  $("#logList").innerHTML =
    logRows
      .filter(
        (l) =>
          l.toLowerCase().includes(logQuery.toLowerCase()) &&
          (!logLevel ||
            (logLevel === "errors"
              ? /error|fail|crit|ошиб/i
              : /warn|предупр/i
            ).test(l)),
      )
      .map((l) => `<div class="log">${esc(l)}</div>`)
      .join("") || t("empty");
}
function logs(v) {
  logID = v || "journal";
  show(
    "logs",
    `<div class="tools"><select id="logID">${ops(["journal", ...apps.filter((a) => a.Kind !== "manual").map((a) => [a.ID, a.Name])], logID)}</select><select id="level">${ops([["", "all"], "errors", "warnings"], logLevel)}</select><input id="logSearch" placeholder="${t("search")}" value="${esc(logQuery)}"></div><div class="scroll" id="logList"></div>`,
    true,
  );
  $("#logID").onchange = (e) => {
    logID = e.target.value;
    fetchLogs();
  };
  $("#level").onchange = (e) => {
    logLevel = e.target.value;
    drawLogs();
  };
  $("#logSearch").oninput = (e) => {
    logQuery = e.target.value;
    drawLogs();
  };
  fetchLogs();
  timer = setInterval(() => fetchLogs(), c.Intervals.logs * 1000);
}
async function historyView() {
  let keys = ["CPU", "RAM", t("temperature"), t("receive"), t("send")];
  arr(sys.Disks)
    .slice(0, 3)
    .forEach((d, i) => {
      keys[5 + i] = d.Name + " %";
      keys[8 + i] = d.Name + " °C";
    });
  show(
    "history",
    `<div class="tools"><select id="series">${ops(
      keys.map((k, i) => [i, k]),
      chartKey,
    )}</select>${["1h", "1d", "7d", "30d"].map((k, i) => btn("period", ["1 " + t("hour"), "1 " + t("day"), "7 " + t("day"), "30 " + t("day")][i], k === period ? "selected" : "", k)).join("")}</div><div id="chart"></div>`,
    true,
  );
  $("#series").onchange = (e) => {
    chartKey = +e.target.value;
    historyView();
  };
  let h = await api("history?period=" + period);
  if (!$("#chart")) return;
  let a = h.map((v) => v.Values[chartKey]),
    format = (n) =>
      [3, 4].includes(chartKey)
        ? size(n, true)
        : chartKey === 2 || chartKey >= 8
          ? temperature(num(n, 1))
          : pct(n);
  $("#chart").innerHTML = h.length
    ? `<div class="line"><b>${format(Math.max(...a))}</b>${format(a.at(-1))}</div>${graph(a, [], 0, 190)}<div class="line"><small>${date(h[0].At)}</small><small>${date(h.at(-1).At)}</small></div>`
    : t("empty");
}
function alerts() {
  show(
    "alerts",
    (admin() ? btn("clear", "clear") : "") +
      s.notices
        .map((n) =>
          row(
            date(n.At),
            dot(n.Clear ? "ok" : "warn") +
              " " +
              (n.Clear ? t("restored") + " · " : "") +
              t(n.Code) +
              " " +
              esc(n.Name),
          ),
        )
        .join("") +
      (!s.notices.length ? t("empty") : ""),
  );
}
async function dispatch(a, v = "") {
  switch (a) {
    case "close":
      close();
      break;
    case "logout":
      await api("logout", {});
      login();
      break;
    case "detail":
      detail(v);
      break;
    case "system":
      systemInfo();
      break;
    case "kuma":
      kuma();
      break;
    case "power":
      show(
        "power",
        admin()
          ? `<div class="actions">${["restart-panel", "reboot", "poweroff"].map((k) => btn("operation", k, k === "poweroff" ? "danger" : "", k)).join("")}</div>`
          : t("noTools"),
      );
      break;
    case "operation":
      await operation(v);
      break;
    case "app":
      info(v);
      break;
    case "copy":
      if (navigator.clipboard) await navigator.clipboard.writeText(v);
      else {
        let el = document.createElement("textarea");
        modal.append(el);
        el.value = v;
        el.select();
        document.execCommand("copy");
        el.remove();
      }
      toast("done");
      break;
    case "edit":
      editApp(v);
      break;
    case "add":
      editApp("");
      break;
    case "favorite": {
      let f = arr(c.Favorites);
      await save({
        ...c,
        Favorites: f.includes(v) ? f.filter((x) => x !== v) : [...f, v],
      });
      break;
    }
    case "removal":
      removal(v);
      break;
    case "deleteLink":
      if (confirm(t("removeLink") + "?")) {
        let n = clone();
        delete n.Apps[v];
        n.Favorites = arr(n.Favorites).filter((k) => k !== v);
        await save(n);
      }
      break;
    case "speed":
      if (confirm(t("speedWarn"))) {
        await api("speed", {});
        toast("speedBusy");
      }
      break;
    case "refresh":
      await api("refresh?id=" + v, {});
      toast("done");
      break;
    case "theme":
      themes();
      break;
    case "palette":
      if (admin()) await save({ ...c, Theme: v });
      else {
        localStorage.setItem("br-theme", v);
        palette(v);
        close();
      }
      break;
    case "settings":
      settings();
      break;
    case "passkeys":
      await passkeySettings();
      break;
    case "changePassword":
      show("changePassword", `<form id="password-form">${field("currentPassword","Current","","password",'required autocomplete="current-password"')}${field("newPassword","New","","password",'required minlength="12" autocomplete="new-password"')}${field("repeatPassword","Repeat","","password",'required minlength="12" autocomplete="new-password"')}<button class="primary">${t("apply")}</button></form>`);
      settingsBack();
      $("#password-form").onsubmit = async e => { e.preventDefault(); const data=Object.fromEntries(new FormData(e.target)); if (data.New !== data.Repeat) { toast("passwordMismatch"); return; } try { await api("password",data); close(); toast("done"); } catch(err) { toast(err.message); } };
      break;
    case "keyDelete":
      if (confirm(t("delete") + "?")) {
        const Password = prompt(t("password"));
        if (Password) { await api("passkeys/delete", { Role:auth.Role, Password, ID:v }); await passkeySettings(); }
      }
      break;
    case "pref":
      pref(v);
      break;
    case "restore":
    case "reset":
      if (confirm(t(a) + "?")) await save({}, a);
      break;
    case "export": {
      let el = document.createElement("a");
      el.href = URL.createObjectURL(
        new Blob([JSON.stringify(c, null, 2)], { type: "application/json" }),
      );
      el.download = "backroom.json";
      el.click();
      setTimeout(() => URL.revokeObjectURL(el.href), 5000);
      break;
    }
    case "import":
      $("#upload").click();
      break;
    case "alerts":
      alerts();
      break;
    case "clear":
      await api("clear", {});
      s.notices = [];
      alerts();
      break;
    case "layout":
      layout();
      break;
    case "desktop":
      layout(false);
      break;
    case "mobile":
      layout(true);
      break;
    case "resetLayout":
      layout(editPhone, true);
      break;
    case "saveGrid":
      await save({ ...c, [editPhone ? "Mobile" : "Layout"]: editing });
      break;
    case "cancelGrid":
      editing = null;
      build();
      paint();
      top();
      if (layoutFromSettings) { layoutFromSettings = false; settings(); }
      break;
    case "hideWidget":
      editing.find((x) => x.ID === v).Hide = true;
      drawEditor();
      break;
    case "addWidget":
      editing.find((x) => x.ID === $("#widget").value).Hide = false;
      drawEditor();
      break;
    case "up":
    case "down":
      move(v, a === "up" ? -1 : 1);
      break;
    case "tasks":
      tasks();
      break;
    case "apps":
    case "processes":
      mode = a;
      taskFilter = "";
      tasks();
      break;
    case "sort":
      order = sortKey === v ? -order : -1;
      sortKey = v;
      drawTasks();
      break;
    case "history":
      historyView();
      break;
    case "period":
      period = v;
      historyView();
      break;
    case "logs":
      logs(v);
      break;
    case "search":
      $("#search")?.focus();
      break;
  }
}
document.addEventListener("click", (e) => {
  let b = e.target.closest("[data-a]");
  if (b) dispatch(b.dataset.a, b.dataset.v);
});
document.addEventListener("keydown", (e) => {
  if (
    !auth ||
    modal.open ||
    e.altKey ||
    e.ctrlKey ||
    e.metaKey ||
    e.target.matches("input,textarea,select")
  )
    return;
  let k = editing
    ? e.key === "Escape"
      ? "cancelGrid"
      : ""
    : {
        "/": "search",
        t: "tasks",
        е: "tasks",
        h: "history",
        р: "history",
        e: "layout",
        у: "layout",
        ",": "settings",
      }[e.key];
  if (k) {
    e.preventDefault();
    dispatch(k);
  }
});
try {
  auth = await api("session");
  await boot();
} catch {
  login();
}
