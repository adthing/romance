// Small conveniences. Everything works without this file.
document.addEventListener("submit", (e) => {
  const q = e.target.dataset.confirm || e.submitter?.dataset.confirm;
  if (q && !confirm(q)) return e.preventDefault();
  const b = e.submitter;
  if (b && b.dataset.busy) { b.textContent = b.dataset.busy; b.setAttribute("aria-busy", "true"); }
});
document.addEventListener("change", (e) => {
  if (e.target.matches("[data-submit]")) e.target.form.requestSubmit();
  // Ticking a game reveals what can be done with it.
  if (e.target.matches("input[name=game]") && e.target.checked) document.querySelector(".bulk").open = true;
});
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
  info.textContent = `${img.naturalWidth} × ${img.naturalHeight}` + (n ? ` · ${size}` : "");
}
document.addEventListener("load", (e) => { if (e.target.tagName === "IMG") describe(e.target); }, true);
document.querySelectorAll(".option img").forEach((img) => { if (img.complete) describe(img); });
