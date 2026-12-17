(function () {
  // Delegación global: funciona tanto en carga inicial como tras swaps de HTMX.

  function fmtDur(seg) {
    if (!seg || seg <= 0) return "";
    const m = Math.floor(seg / 60);
    const s = seg % 60;
    return `${m}:${s < 10 ? "0" : ""}${s}`;
  }

  // Registro del Service Worker (PWA) y banner de estado sin conexión.
  if ("serviceWorker" in navigator) {
    window.addEventListener("load", () => {
      navigator.serviceWorker.register("/sw.js").catch(() => {});
    });
  }
  const avisoOffline = document.getElementById("aviso-offline");
  function actualizarRed() {
    if (avisoOffline) avisoOffline.hidden = navigator.onLine !== false;
  }
  window.addEventListener("online", actualizarRed);
  window.addEventListener("offline", actualizarRed);
  actualizarRed();

  // Mostrar botones "Compartir" cuando el navegador soporta Web Share API.
  function revelarCompartir() {
    if (!navigator.share) return;
    document.querySelectorAll("[data-compartir-url]").forEach((b) => { b.hidden = false; });
  }
  revelarCompartir();
  document.addEventListener("htmx:afterSwap", revelarCompartir);

  // Copiar link al portapapeles en 1 toque.
  document.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-copiar]");
    if (!btn) return;
    const texto = btn.dataset.copiar;
    try {
      await navigator.clipboard.writeText(texto);
      const prev = btn.textContent;
      btn.textContent = "Copiado ✓";
      setTimeout(() => { btn.textContent = prev; }, 1800);
    } catch (_) {
      window.prompt("Copia el link:", texto);
    }
  });

  // Compartir nativo (WhatsApp, Telegram, etc. en móvil).
  document.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-compartir-url]");
    if (!btn || !navigator.share) return;
    try {
      await navigator.share({
        title: btn.dataset.compartirTitulo || "Multiparty",
        url: btn.dataset.compartirUrl,
      });
    } catch (_) {}
  });

  // Cambio de pestañas minimalistas (.tabs / .tab-panel).
  document.addEventListener("click", (e) => {
    const tab = e.target.closest("[data-tab-target]");
    if (!tab) return;
    const grupo = tab.closest("[data-tabs]");
    if (!grupo) return;
    const objetivo = tab.dataset.tabTarget;
    grupo.querySelectorAll("[data-tab-target]").forEach((b) => {
      const activo = b.dataset.tabTarget === objetivo;
      b.classList.toggle("activa", activo);
      b.setAttribute("aria-selected", activo ? "true" : "false");
    });
    grupo.querySelectorAll("[data-tab-panel]").forEach((p) => {
      p.hidden = p.dataset.tabPanel !== objetivo;
    });
  });

  // Selección de fuente de búsqueda (Universal / YouTube / Spotify).
  document.addEventListener("click", (e) => {
    const pill = e.target.closest("[data-fuente-btn]");
    if (!pill) return;
    const form = pill.closest(".buscador-form");
    if (!form) return;
    const inputFuente = form.querySelector('input[name="fuente"]');
    if (inputFuente) inputFuente.value = pill.dataset.fuenteBtn;
    form.querySelectorAll("[data-fuente-btn]").forEach((b) => {
      b.classList.toggle("activa", b === pill);
    });
  });

  // Envío del buscador integrado (grupo y Jam).
  document.addEventListener("submit", async (e) => {
    const form = e.target.closest(".buscador-form");
    if (!form) return;
    e.preventDefault();

    const codigo = form.dataset.codigo;
    const destino = form.dataset.destino || "pool"; // "pool" | "jam"
    const inputQ = form.querySelector('input[name="q"]');
    const inputFuente = form.querySelector('input[name="fuente"]');
    const contenedor = form.parentElement.querySelector(".resultados-busqueda");
    const estadoEl = form.parentElement.querySelector(".estado-busqueda");
    const btn = form.querySelector('button[type="submit"]');
    const q = (inputQ ? inputQ.value : "").trim();
    const fuente = inputFuente ? inputFuente.value : "universal";
    if (!q || !contenedor) return;

    btn.disabled = true;
    if (estadoEl) {
      estadoEl.textContent = "Buscando…";
      estadoEl.className = "nota estado-busqueda";
      estadoEl.hidden = false;
    }
    contenedor.innerHTML = "";

    try {
      const url = `/g/${encodeURIComponent(codigo)}/buscar?q=${encodeURIComponent(q)}&fuente=${encodeURIComponent(fuente)}`;
      const resp = await fetch(url);
      const data = await resp.json().catch(() => ({ ok: false, error: "Error al buscar." }));
      if (!data.ok) {
        if (estadoEl) {
          estadoEl.textContent = data.error || "No se pudo buscar.";
          estadoEl.className = "error estado-busqueda";
        }
        return;
      }
      const lista = data.resultados || [];
      if (lista.length === 0) {
        if (estadoEl) {
          estadoEl.textContent = "Sin resultados. Prueba con otro nombre o artista.";
          estadoEl.className = "nota estado-busqueda";
        }
        return;
      }
      if (estadoEl) estadoEl.hidden = true;

      for (const r of lista) {
        const li = document.createElement("li");
        li.className = "item-animado";

        const wrap = document.createElement("div");
        wrap.className = "cancion";
        if (r.portada) {
          const img = document.createElement("img");
          img.src = r.portada;
          img.alt = "";
          img.width = 48;
          img.height = 48;
          img.loading = "lazy";
          wrap.appendChild(img);
        } else {
          const div = document.createElement("div");
          div.className = "portada-vacia";
          div.setAttribute("aria-hidden", "true");
          wrap.appendChild(div);
        }

        const info = document.createElement("div");
        info.className = "info";
        const tit = document.createElement("strong");
        tit.textContent = r.titulo;
        info.appendChild(tit);
        const sub = document.createElement("span");
        sub.className = "nota";
        const dur = fmtDur(r.duracion_s);
        sub.textContent = [r.artista, dur].filter(Boolean).join(" · ");
        info.appendChild(sub);
        wrap.appendChild(info);
        li.appendChild(wrap);

        const btnAdd = document.createElement("button");
        btnAdd.type = "button";
        btnAdd.className = "secundario";
        btnAdd.textContent = "Agregar";
        btnAdd.addEventListener("click", async () => {
          btnAdd.disabled = true;
          btnAdd.textContent = "Agregando…";
          try {
            if (destino === "jam") {
              const respAdd = await fetch(`/g/${encodeURIComponent(codigo)}/jam/agregar`, {
                method: "POST",
                headers: { "Content-Type": "application/x-www-form-urlencoded" },
                body: new URLSearchParams({ enlace: r.url }),
              });
              const resAdd = await respAdd.json().catch(() => ({ ok: false }));
              if (resAdd.ok) {
                btnAdd.textContent = "Agregada ✓";
                window.dispatchEvent(new CustomEvent("mp:jam-estado", { detail: resAdd }));
              } else {
                btnAdd.disabled = false;
                btnAdd.textContent = "Agregar";
                if (estadoEl) {
                  estadoEl.textContent = resAdd.error || "No se pudo agregar.";
                  estadoEl.className = "error estado-busqueda";
                  estadoEl.hidden = false;
                }
              }
            } else {
              const respAdd = await fetch(`/g/${encodeURIComponent(codigo)}/aportes`, {
                method: "POST",
                headers: {
                  "Content-Type": "application/x-www-form-urlencoded",
                  "HX-Request": "true",
                },
                body: new URLSearchParams({ enlace: r.url }),
              });
              const html = await respAdd.text();
              const target = document.getElementById("grupo");
              if (respAdd.ok && target && html.includes('id="grupo"')) {
                target.outerHTML = html;
                if (window.htmx) window.htmx.process(document.getElementById("grupo"));
              } else {
                btnAdd.disabled = false;
                btnAdd.textContent = "Agregar";
              }
            }
          } catch (_) {
            btnAdd.disabled = false;
            btnAdd.textContent = "Agregar";
          }
        });
        li.appendChild(btnAdd);
        contenedor.appendChild(li);
      }
    } catch (_) {
      if (estadoEl) {
        estadoEl.textContent = "Error de conexión al buscar.";
        estadoEl.className = "error estado-busqueda";
      }
    } finally {
      btn.disabled = false;
    }
  });
})();
