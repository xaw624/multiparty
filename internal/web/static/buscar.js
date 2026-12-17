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

  // ---- Navegación principal por secciones dentro de un grupo ----

  function activarSeccion(grupoEl, nombre, guardar) {
    if (!grupoEl || !nombre) return;
    const paneles = grupoEl.querySelectorAll("[data-seccion-panel]");
    if (!paneles.length) return;
    let existe = false;
    paneles.forEach((p) => {
      const ok = p.dataset.seccionPanel === nombre;
      if (ok) existe = true;
      p.hidden = !ok;
    });
    if (!existe) return;
    grupoEl.querySelectorAll("[data-seccion-btn]").forEach((b) => {
      const activo = b.dataset.seccionBtn === nombre;
      b.classList.toggle("activa", activo);
      if (b.classList.contains("nav-item")) {
        b.setAttribute("aria-current", activo ? "page" : "false");
      }
    });
    if (guardar && grupoEl.dataset.grupoCodigo) {
      try {
        sessionStorage.setItem("mp_sec_" + grupoEl.dataset.grupoCodigo, nombre);
      } catch (_) {}
    }
  }

  function inicializarSeccionGrupo() {
    const grupoEl = document.getElementById("grupo");
    if (!grupoEl) return;
    const q = new URLSearchParams(window.location.search);
    const desdeURL = q.get("sec");
    const aviso = q.get("aviso");
    const codigo = grupoEl.dataset.grupoCodigo || "";
    let elegida = grupoEl.dataset.secDefault || "musica";

    if (desdeURL) {
      elegida = desdeURL;
    } else if (aviso === "conectado" || aviso === "desconectado" || aviso === "error" || aviso === "sin-permiso" || aviso === "en-uso") {
      elegida = "ajustes";
    } else if (elegida !== "agregar") {
      try {
        const guardada = sessionStorage.getItem("mp_sec_" + codigo);
        if (guardada) elegida = guardada;
      } catch (_) {}
    }
    activarSeccion(grupoEl, elegida, Boolean(desdeURL));
  }

  inicializarSeccionGrupo();
  document.addEventListener("htmx:afterSwap", inicializarSeccionGrupo);

  document.addEventListener("click", (e) => {
    const btn = e.target.closest("[data-seccion-btn]");
    if (!btn) return;
    const grupoEl = document.getElementById("grupo");
    if (!grupoEl) return;
    activarSeccion(grupoEl, btn.dataset.seccionBtn, true);
    window.scrollTo({ top: 0, behavior: "smooth" });
  });

  // ---- Compartir y copiar invitación ----

  function revelarCompartir() {
    if (!navigator.share) return;
    document.querySelectorAll("[data-compartir-url]").forEach((b) => { b.hidden = false; });
  }
  revelarCompartir();
  document.addEventListener("htmx:afterSwap", revelarCompartir);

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

  // ---- Pestañas internas (Buscar / Pegar link / Lista completa) ----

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

  // ---- Buscador integrado con paginación ----

  async function ejecutarBusqueda(form, pagina) {
    const codigo = form.dataset.codigo;
    const destino = form.dataset.destino || "pool";
    const inputQ = form.querySelector('input[name="q"]');
    const inputFuente = form.querySelector('input[name="fuente"]');
    const panel = form.parentElement;
    const contenedor = panel.querySelector(".resultados-busqueda");
    const estadoEl = panel.querySelector(".estado-busqueda");
    const pagEl = panel.querySelector(".paginacion");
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
    if (pagEl) {
      pagEl.innerHTML = "";
      pagEl.hidden = true;
    }

    try {
      const url = `/g/${encodeURIComponent(codigo)}/buscar?q=${encodeURIComponent(q)}&fuente=${encodeURIComponent(fuente)}&pagina=${pagina}`;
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
          estadoEl.textContent = pagina > 1
            ? "No hay más resultados en esta página."
            : "Sin resultados. Prueba con otro nombre o artista.";
          estadoEl.className = "nota estado-busqueda";
        }
        if (pagina > 1 && pagEl) {
          renderPaginacion(pagEl, form, pagina, false);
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
                const nuevoGrupo = document.getElementById("grupo");
                if (window.htmx && nuevoGrupo) window.htmx.process(nuevoGrupo);
                inicializarSeccionGrupo();
                revelarCompartir();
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

      if (pagEl && (pagina > 1 || data.hay_mas)) {
        renderPaginacion(pagEl, form, data.pagina || pagina, Boolean(data.hay_mas));
      }
    } catch (_) {
      if (estadoEl) {
        estadoEl.textContent = "Error de conexión al buscar.";
        estadoEl.className = "error estado-busqueda";
      }
    } finally {
      btn.disabled = false;
    }
  }

  function renderPaginacion(pagEl, form, pagina, hayMas) {
    pagEl.innerHTML = "";
    const btnPrev = document.createElement("button");
    btnPrev.type = "button";
    btnPrev.className = "secundario";
    btnPrev.textContent = "← Anterior";
    btnPrev.disabled = pagina <= 1;
    btnPrev.addEventListener("click", () => ejecutarBusqueda(form, pagina - 1));

    const indicador = document.createElement("span");
    indicador.className = "nota";
    indicador.textContent = `Página ${pagina}`;

    const btnNext = document.createElement("button");
    btnNext.type = "button";
    btnNext.className = "secundario";
    btnNext.textContent = "Siguiente →";
    btnNext.disabled = !hayMas;
    btnNext.addEventListener("click", () => ejecutarBusqueda(form, pagina + 1));

    pagEl.appendChild(btnPrev);
    pagEl.appendChild(indicador);
    pagEl.appendChild(btnNext);
    pagEl.hidden = false;
  }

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
    const inputQ = form.querySelector('input[name="q"]');
    if (inputQ && inputQ.value.trim() !== "") {
      ejecutarBusqueda(form, 1);
    }
  });

  document.addEventListener("submit", (e) => {
    const form = e.target.closest(".buscador-form");
    if (!form) return;
    e.preventDefault();
    ejecutarBusqueda(form, 1);
  });
})();
