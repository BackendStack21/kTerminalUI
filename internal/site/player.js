// Plays the recorded sessions. Without this script the first frame of each is shown.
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
    let at = 0, timer = 0, on = !still, seen = false;

    const step = () => {
      const f = movie.f[at];
      if (!f) { // from the beginning
        at = 0;
        rows.forEach((r, i) => { r.innerHTML = first[i]; });
        key.textContent = bytes.textContent = "";
        return next();
      }
      for (const y in f.r) rows[y].innerHTML = f.r[y];
      if (f.k) key.textContent = f.k;
      bytes.textContent = f.b + (f.b === 1 ? " byte sent" : " bytes sent");
      at++;
      next();
    };
    const next = () => {
      clearTimeout(timer);
      if (on && seen) timer = setTimeout(step, movie.f[at] ? movie.f[at].d : 2000);
      button.textContent = on ? "Pause" : "Play";
    };
    button.onclick = () => { on = !on; next(); };
    button.setAttribute("aria-label", "Play or pause the preview of " + fig.dataset.demo);
    fig.see = (v) => { seen = v; next(); };
    fig.querySelector("figcaption").hidden = false;
    watch.observe(fig);
  }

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
