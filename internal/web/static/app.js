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
