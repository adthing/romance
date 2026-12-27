// Small conveniences. Everything works without this file.
document.addEventListener("submit", (e) => {
  const q = e.target.dataset.confirm || e.submitter?.dataset.confirm;
  if (q && !confirm(q)) return e.preventDefault();
  const b = e.submitter;
  if (b && b.dataset.busy) { b.textContent = b.dataset.busy; b.setAttribute("aria-busy", "true"); }
});
document.addEventListener("change", (e) => {
  if (e.target.matches("[data-submit]")) e.target.form.requestSubmit();
});
// Menus close when you click elsewhere or press Escape.
const closeMenus = (keep) => document.querySelectorAll(".menu[open]").forEach((m) => { if (!m.contains(keep)) m.open = false; });
document.addEventListener("click", (e) => closeMenus(e.target));
document.addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  const m = document.querySelector(".menu[open]");
  if (m?.contains(document.activeElement)) m.querySelector("summary").focus();
  closeMenus(null);
});
// Ticked games are remembered while you page through one list, and after an
// error. Opening another list or using them starts again.
const list = document.querySelector("[data-ticks]");
if (list) {
  const boxes = [...list.querySelectorAll("input[name=game]")];
  const count = list.querySelector(".ticked"), untick = list.querySelector("[data-untick]");
  const read = (k) => { try { return JSON.parse(sessionStorage.getItem(k)) || {}; } catch { return {}; } };
  const write = (k) => { try { sessionStorage.setItem(k, JSON.stringify({ list: list.dataset.ticks, ids: [...ids] })); } catch {} };
  let ids = new Set();
  const show = () => {
    boxes.forEach((b) => { b.checked = ids.has(b.value); });
    const away = ids.size - boxes.filter((b) => b.checked).length;
    list.classList.toggle("any-ticked", ids.size > 0); // some may be on other pages
    if (count) count.textContent = `${ids.size} ticked` + (away ? `, ${away} on other pages` : "");
    if (untick) untick.hidden = !ids.size;
  };
  const load = () => {
    const saved = read(document.querySelector(".notice-error[role=alert]") ? "used" : "ticks");
    ids = new Set(saved.list === list.dataset.ticks ? saved.ids : []);
    sessionStorage.removeItem("used");
    write("ticks");
    show();
  };
  list.addEventListener("change", (e) => {
    if (e.target.name !== "game") return;
    ids[e.target.checked ? "add" : "delete"](e.target.value);
    write("ticks");
    show();
  });
  untick?.addEventListener("click", () => {
    ids.clear();
    write("ticks");
    show();
    list.querySelector("[type=search]").focus({ preventScroll: true }); // this button is now hidden
  });
  list.addEventListener("submit", () => {
    const here = new Set(boxes.map((b) => b.value));
    for (const id of ids) {
      if (!here.has(id)) list.append(Object.assign(document.createElement("input"), { type: "hidden", name: "game", value: id }));
    }
    write("used");
    sessionStorage.removeItem("ticks");
  });
  addEventListener("pageshow", load);
}
// "Edit details" opens the form it leads to.
const openTarget = () => { const d = location.hash && document.getElementById(location.hash.slice(1)); if (d?.tagName === "DETAILS") d.open = true; };
addEventListener("hashchange", openTarget);
openTarget();
// A picture that can't be loaded says so instead of showing a broken icon.
document.addEventListener("error", (e) => {
  if (e.target.tagName !== "IMG") return;
  const s = document.createElement("span");
  s.className = "cover-empty";
  s.textContent = "Image unavailable";
  e.target.replaceWith(s);
}, true);
// A picture downloaded while the page loads gets its size filled in here. Later
// visits have it from the server.
async function describe(img) {
  const info = img.closest(".option")?.querySelector("[data-info]");
  if (!info || info.textContent || !img.naturalWidth) return;
  const r = await fetch(img.src, { method: "HEAD" }).catch(() => null);
  const n = r?.ok ? Number(r.headers.get("Content-Length")) : 0;
  const size = n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + " MB" : n >= 1 << 10 ? (n >> 10) + " KB" : n + " B";
  info.textContent = `${img.naturalWidth} × ${img.naturalHeight}` + (n ? `, ${size}` : "");
}
document.addEventListener("load", (e) => { if (e.target.tagName === "IMG") describe(e.target); }, true);
document.querySelectorAll(".option img").forEach((img) => { if (img.complete) describe(img); });
