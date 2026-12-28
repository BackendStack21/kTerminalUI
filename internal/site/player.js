// Plays the recorded sessions. Without this script one frame of each is shown.
(() => {
  const movies = JSON.parse(document.getElementById("movies").textContent);
  const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
  const watch = new IntersectionObserver((list) => {
    for (const e of list) e.target.see(e.isIntersecting);
  }, { threshold: 0.4 });

  for (const fig of document.querySelectorAll("[data-demo]")) {
    const movie = movies[fig.dataset.demo];
    if (!movie) continue;
    const rows = [...fig.querySelectorAll("svg > g > g")];
    const first = rows.map((r) => r.innerHTML);
    const [button, key, bytes] = fig.querySelector("figcaption").children;
    let at = movie.f.length, timer = 0, on = !still, seen = false;

    const step = () => {
      const f = movie.f[at];
      if (!f) { // from the beginning
        at = 0;
        rows.forEach((r, i) => { r.innerHTML = movie.s?.[i] ?? first[i]; });
        key.textContent = bytes.textContent = "";
        return next();
      }
      for (const y in f.r) rows[y].innerHTML = f.r[y];
      if (f.k) key.textContent = f.k;
      bytes.textContent = f.b.toLocaleString("en") + (f.b === 1 ? " byte sent" : " bytes sent");
      at++;
      next();
    };
    const next = () => {
      clearTimeout(timer);
      if (on && seen) timer = setTimeout(step, movie.f[at] ? movie.f[at].d : 2000);
      button.textContent = on ? "Pause" : "Play";
      button.setAttribute("aria-label", button.textContent + " the recording of " + fig.dataset.demo);
    };
    button.onclick = () => { on = !on; next(); };
    fig.see = (v) => { seen = v; next(); };
    fig.querySelector("figcaption").hidden = false;
    watch.observe(fig);
  }

  // Marks where the reader is in the list of components.
  const index = document.querySelector(".index");
  const spy = new IntersectionObserver((list) => {
    for (const e of list) {
      const link = index.querySelector(`[href="#${e.target.id}"]`);
      if (!e.isIntersecting) {
        link.removeAttribute("aria-current");
        continue;
      }
      link.setAttribute("aria-current", "true");
      index.scrollTo({ left: link.offsetLeft - 24 });
    }
  }, { rootMargin: "-30% 0px -69% 0px" });
  document.querySelectorAll(".component").forEach((c) => spy.observe(c));

  // Not all browsers open what a link leads into.
  const reveal = () => {
    let id = "";
    try { id = decodeURIComponent(location.hash.slice(1)); } catch { return; }
    const target = id && document.getElementById(id);
    const closed = target?.closest("details:not([open])");
    if (closed) {
      closed.open = true;
      target.scrollIntoView();
    }
  };
  addEventListener("hashchange", reveal);
  reveal();

  // Keep component API documentation printable even though it starts collapsed on screen.
  let reopened = [];
  addEventListener("beforeprint", () => {
    reopened = [...document.querySelectorAll(".component > .api:not([open])")];
    for (const d of reopened) d.open = true;
  });
  addEventListener("afterprint", () => {
    for (const d of reopened) d.open = false;
    reopened = [];
  });

  for (const b of document.querySelectorAll("[data-copy]")) {
    b.onclick = async () => {
      try {
        await navigator.clipboard.writeText(b.dataset.copy);
        b.textContent = "Copied";
      } catch {
        b.textContent = "Press Ctrl+C";
        getSelection().selectAllChildren(b.previousElementSibling);
      }
      setTimeout(() => { b.textContent = "Copy"; }, 1500);
    };
    b.hidden = false;
  }
})();
