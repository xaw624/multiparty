(function () {
  const root = document.getElementById("jam-app");
  if (!root) return;

  const codigo = root.dataset.codigo;
  const spotifyConectado = root.dataset.spotifyConectado === "true";
  const youtubeDisponible = root.dataset.youtubeDisponible === "true";
  const base = `/g/${encodeURIComponent(codigo)}/jam`;

  const elConexion = document.getElementById("jam-conexion");
  const elConexionTexto = elConexion ? elConexion.querySelector("span:last-child") : null;
  const elEcualizador = document.getElementById("jam-ecualizador");
  const elOyentes = document.getElementById("jam-oyentes");
  const elParticipantes = document.getElementById("jam-participantes");
  const elReaccionesFlotantes = document.getElementById("jam-reacciones-flotantes");
  const btnAutoPool = document.getElementById("btn-auto-pool");
  const elAviso = document.getElementById("jam-aviso");
  const elError = document.getElementById("jam-error");
  const elVacio = document.getElementById("jam-vacio");
  const elActual = document.getElementById("jam-actual");
  const elPortada = document.getElementById("jam-portada");
  const elPortadaVacia = document.getElementById("jam-portada-vacia");
  const elTitulo = document.getElementById("jam-titulo");
  const elArtista = document.getElementById("jam-artista");
  const elMeta = document.getElementById("jam-meta");
  const elTiempoActual = document.getElementById("jam-tiempo-actual");
  const elTiempoTotal = document.getElementById("jam-tiempo-total");
  const elBarra = document.getElementById("jam-barra");
  const btnPlayPause = document.getElementById("btn-play-pause");
  const btnSiguiente = document.getElementById("btn-siguiente");
  const btnActivarAudio = document.getElementById("btn-activar-audio");
  const elAbrirApp = document.getElementById("jam-abrir-app");
  const elModo = document.getElementById("jam-modo-select");
  const elModoNota = document.getElementById("jam-modo-nota");
  const elYTWrap = document.getElementById("jam-yt-wrap");
  const elEmbedFallback = document.getElementById("jam-embed-fallback");
  const elFallbackMsg = document.getElementById("jam-fallback-msg");
  const elFormEmbed = document.getElementById("jam-form-embed");
  const elInputEmbed = document.getElementById("jam-input-embed");
  const btnBuscarEmbed = document.getElementById("btn-buscar-embed");
  const elFormAgregar = document.getElementById("jam-form-agregar");
  const elInputEnlace = document.getElementById("jam-input-enlace");
  const btnCargarPool = document.getElementById("btn-cargar-pool");
  const elColaCount = document.getElementById("jam-cola-count");
  const elColaVacia = document.getElementById("jam-cola-vacia");
  const elCola = document.getElementById("jam-cola");
  const elHistCard = document.getElementById("jam-historial-card");
  const elHist = document.getElementById("jam-historial");

  let estado = null;
  let recibidoEn = Date.now();
  let arrastrandoBarra = false;
  let audioDesbloqueado = false;
  let ultimoTrackAvanzado = 0;

  // YouTube IFrame API state
  let ytCargado = false;
  let ytListo = false;
  let ytPlayer = null;
  let ytVideoActual = "";
  const intentosAutoEmbed = new Set();

  // Spotify sync deduplication
  let ultimoSpotifyKey = "";

  // Restaurar preferencia local de modo de escucha
  const modoGuardado = localStorage.getItem("mp_jam_modo");
  if (modoGuardado && Array.from(elModo.options).some((o) => o.value === modoGuardado)) {
    elModo.value = modoGuardado;
  }

  function mostrarAviso(msg) {
    if (!msg) {
      elAviso.hidden = true;
      return;
    }
    elError.hidden = true;
    elAviso.textContent = msg;
    elAviso.hidden = false;
  }

  function mostrarError(msg) {
    if (!msg) {
      elError.hidden = true;
      return;
    }
    elAviso.hidden = true;
    elError.textContent = msg;
    elError.hidden = false;
  }

  function fmtTiempo(ms) {
    const s = Math.max(0, Math.floor((ms || 0) / 1000));
    const min = Math.floor(s / 60);
    const seg = s % 60;
    return `${min}:${seg < 10 ? "0" : ""}${seg}`;
  }

  function posicionVivaMS() {
    if (!estado || !estado.actual) return 0;
    let pos = estado.posicion_ms || 0;
    if (estado.sonando) {
      pos += Math.max(0, Date.now() - recibidoEn);
    }
    const dur = duracionActualMS();
    if (dur > 0 && pos > dur) pos = dur;
    return pos;
  }

  function duracionActualMS() {
    if (!estado || !estado.actual) return 0;
    if (estado.actual.duracion_ms > 0) return estado.actual.duracion_ms;
    if (ytListo && ytPlayer && typeof ytPlayer.getDuration === "function") {
      const d = ytPlayer.getDuration();
      if (d > 0) return Math.round(d * 1000);
    }
    return 0;
  }

  async function postForm(ruta, params) {
    const body = new URLSearchParams(params || {});
    const resp = await fetch(ruta, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body,
    });
    const data = await resp.json().catch(() => ({ ok: false, error: "Respuesta inválida del servidor." }));
    return { resp, data };
  }

  async function enviarControl(params) {
    audioDesbloqueado = true;
    btnActivarAudio.hidden = true;
    const { data } = await postForm(`${base}/control`, params);
    if (!data.ok) {
      mostrarError(data.error || "No se pudo ejecutar la acción.");
      return;
    }
    mostrarError("");
    if (data.estado) aplicarEstado(data.estado);
  }

  // ---- YouTube IFrame Player ----

  function asegurarYouTubeAPI() {
    if (ytCargado) return;
    ytCargado = true;
    window.onYouTubeIframeAPIReady = function () {
      ytPlayer = new window.YT.Player("jam-yt-player", {
        height: "200",
        width: "100%",
        playerVars: {
          playsinline: 1,
          rel: 0,
          modestbranding: 1,
          origin: window.location.origin,
        },
        events: {
          onReady: function () {
            ytListo = true;
            sincronizarReproductor();
          },
          onStateChange: function (ev) {
            if (!window.YT) return;
            if (ev.data === window.YT.PlayerState.PLAYING) {
              audioDesbloqueado = true;
              btnActivarAudio.hidden = true;
              elEmbedFallback.hidden = true;
            }
            if (ev.data === window.YT.PlayerState.ENDED && estado && estado.actual) {
              const idActual = estado.actual.id;
              if (ultimoTrackAvanzado !== idActual) {
                ultimoTrackAvanzado = idActual;
                enviarControl({ accion: "siguiente", esperado_id: String(idActual) });
              }
            }
          },
          onError: function (ev) {
            manejarErrorEmbed(ev && ev.data);
          },
        },
      });
    };
    const tag = document.createElement("script");
    tag.src = "https://www.youtube.com/iframe_api";
    document.head.appendChild(tag);
  }

  async function buscarVersionEmbebible(automatico) {
    if (!estado || !estado.actual) return;
    const cid = estado.actual.cancion_id;
    const excluir = estado.actual.youtube_id || "";
    elEmbedFallback.hidden = false;
    elFallbackMsg.textContent = "Buscando otra versión embebible en YouTube…";
    const { data } = await postForm(`${base}/embed-alternativo`, {
      accion: "buscar",
      cancion_id: String(cid),
      excluir_id: excluir,
    });
    if (data.ok && data.estado) {
      elEmbedFallback.hidden = true;
      mostrarAviso(data.mensaje || "Se encontró una versión embebible en YouTube.");
      aplicarEstado(data.estado);
      return;
    }
    elFallbackMsg.textContent = data.error ||
      (automatico
        ? "Este video bloquea reproducción embebida. Ábrelo en tu app o pega otro link de YouTube abajo."
        : "No se encontró otra versión embebible. Pega un link alternativo de YouTube o ábrelo en tu app.");
  }

  function manejarErrorEmbed() {
    const esIP = /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname);
    if (esIP) {
      elModoNota.textContent = "YouTube bloquea videos musicales embebidos cuando abres la app por IP (" + window.location.hostname + ").";
      elEmbedFallback.hidden = false;
      elFallbackMsg.textContent = "Abre esta misma página usando «localhost» (http://localhost:" + (window.location.port || "8080") + window.location.pathname + ") o tu dominio en producción y sonarán todas.";
      return;
    }
    elModoNota.textContent = "Este video no permite reproducción embebida (restricción de la disquera en YouTube).";
    elEmbedFallback.hidden = false;
    if (estado && estado.actual && youtubeDisponible) {
      const clave = `${estado.actual.cancion_id}|${estado.actual.youtube_id}`;
      if (!intentosAutoEmbed.has(clave)) {
        intentosAutoEmbed.add(clave);
        buscarVersionEmbebible(true);
        return;
      }
    }
    elFallbackMsg.textContent = "Ábrela con «Abrir en mi app» o pega abajo otro link de YouTube (lyrics o audio) para reproducirla sincronizada aquí.";
  }

  function sincronizarYouTube() {
    if (!estado || !estado.actual) {
      elYTWrap.hidden = true;
      elEmbedFallback.hidden = true;
      if (ytListo && ytPlayer) ytPlayer.stopVideo();
      ytVideoActual = "";
      return;
    }
    const vid = estado.actual.youtube_id;
    if (!vid) {
      elYTWrap.hidden = true;
      elEmbedFallback.hidden = false;
      elModoNota.textContent = "Esta canción todavía no tiene video de YouTube emparejado.";
      elFallbackMsg.textContent = "Ábrela con «Abrir en mi app» o pega un link de YouTube abajo para reproducirla en la sala.";
      if (ytListo && ytPlayer) ytPlayer.pauseVideo();
      ytVideoActual = "";
      return;
    }

    elModoNota.textContent = "El reproductor se sincroniza automáticamente con todos los de la sala.";
    elYTWrap.hidden = false;
    asegurarYouTubeAPI();
    if (!ytListo || !ytPlayer) return;

    const segObjetivo = Math.floor(posicionVivaMS() / 1000);
    if (ytVideoActual !== vid) {
      ytVideoActual = vid;
      elEmbedFallback.hidden = true;
      if (estado.sonando) {
        ytPlayer.loadVideoById({ videoId: vid, startSeconds: segObjetivo });
        if (!audioDesbloqueado) {
          btnActivarAudio.hidden = false;
        }
      } else {
        ytPlayer.cueVideoById({ videoId: vid, startSeconds: segObjetivo });
      }
      return;
    }

    const stYT = ytPlayer.getPlayerState();
    const segActual = ytPlayer.getCurrentTime ? ytPlayer.getCurrentTime() : 0;
    if (Math.abs(segActual - segObjetivo) > 2.5) {
      ytPlayer.seekTo(segObjetivo, true);
    }
    if (estado.sonando) {
      if (stYT !== window.YT.PlayerState.PLAYING && stYT !== window.YT.PlayerState.BUFFERING) {
        ytPlayer.playVideo();
        if (!audioDesbloqueado) btnActivarAudio.hidden = false;
      }
    } else {
      if (stYT === window.YT.PlayerState.PLAYING) {
        ytPlayer.pauseVideo();
      }
    }
  }

  // ---- Spotify Sync ----

  async function sincronizarSpotify(forzar) {
    if (!spotifyConectado || !estado) return;
    const actualID = estado.actual ? estado.actual.id : 0;
    const posBucket = Math.floor((estado.posicion_ms || 0) / 2000);
    const key = `${actualID}|${estado.sonando}|${posBucket}`;
    if (!forzar && key === ultimoSpotifyKey) return;
    ultimoSpotifyKey = key;

    elModoNota.textContent = "Sincronizando con tu dispositivo activo de Spotify…";
    const { data } = await postForm(`${base}/spotify-sync`, {});
    if (!data.ok) {
      elModoNota.textContent = data.error || "No se pudo sincronizar con Spotify.";
      return;
    }
    elModoNota.textContent = estado.sonando
      ? "Reproduciendo sincronizado en tu Spotify."
      : "Spotify en pausa (sincronizado con la sala).";
  }

  function sincronizarReproductor(forzar) {
    const modo = elModo.value;
    if (modo === "youtube") {
      sincronizarYouTube();
      return;
    }
    elYTWrap.hidden = true;
    btnActivarAudio.hidden = true;
    if (ytListo && ytPlayer) {
      try { ytPlayer.pauseVideo(); } catch (_) {}
    }
    if (modo === "spotify") {
      sincronizarSpotify(Boolean(forzar));
    } else {
      elModoNota.textContent = "Modo enlaces: abre cada canción en tu app favorita mientras sigues la cola en vivo.";
    }
  }

  // ---- Renderizado del estado ----

  function renderLista(ul, items, esCola) {
    ul.innerHTML = "";
    for (const it of items) {
      const li = document.createElement("li");

      const wrap = document.createElement("div");
      wrap.className = "cancion";
      if (it.portada_url) {
        const img = document.createElement("img");
        img.src = it.portada_url;
        img.alt = "";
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
      if (it.link_url) {
        const a = document.createElement("a");
        a.href = it.link_url;
        a.target = "_blank";
        a.rel = "noopener";
        a.textContent = it.titulo;
        info.appendChild(a);
      } else {
        const sp = document.createElement("strong");
        sp.textContent = it.titulo;
        info.appendChild(sp);
      }
      const sub = document.createElement("span");
      sub.className = "nota";
      sub.textContent = `${it.artista ? it.artista + " · " : ""}de ${it.agregada_por}`;
      info.appendChild(sub);
      wrap.appendChild(info);
      li.appendChild(wrap);

      if (esCola) {
        const acc = document.createElement("div");
        acc.className = "jam-item-acciones";

        const btnPlay = document.createElement("button");
        btnPlay.type = "button";
        btnPlay.className = "secundario";
        btnPlay.textContent = "Poner ahora";
        btnPlay.addEventListener("click", () => enviarControl({ accion: "elegir", item_id: String(it.id) }));
        acc.appendChild(btnPlay);

        const btnQuitar = document.createElement("button");
        btnQuitar.type = "button";
        btnQuitar.className = "secundario";
        btnQuitar.textContent = "Quitar";
        btnQuitar.addEventListener("click", () => enviarControl({ accion: "quitar", item_id: String(it.id) }));
        acc.appendChild(btnQuitar);

        li.appendChild(acc);
      }

      ul.appendChild(li);
    }
  }

  function actualizarBarra() {
    if (!estado || !estado.actual || arrastrandoBarra) return;
    const pos = posicionVivaMS();
    const dur = duracionActualMS();
    elTiempoActual.textContent = fmtTiempo(pos);
    elTiempoTotal.textContent = dur > 0 ? fmtTiempo(dur) : "--:--";
    if (dur > 0) {
      elBarra.max = String(dur);
      elBarra.value = String(Math.min(pos, dur));
      elBarra.disabled = false;
      // Avance automático universal: funciona también en modo Spotify o Solo enlaces.
      if (estado.sonando && pos >= dur && (Date.now() - recibidoEn + (estado.posicion_ms || 0)) >= dur + 1200) {
        const idActual = estado.actual.id;
        if (ultimoTrackAvanzado !== idActual) {
          ultimoTrackAvanzado = idActual;
          enviarControl({ accion: "siguiente", esperado_id: String(idActual) });
        }
      }
    } else {
      elBarra.max = "100";
      elBarra.value = "0";
      elBarra.disabled = true;
    }
  }

  function lanzarReaccionFlotante(emoji, usuario) {
    if (!elReaccionesFlotantes) return;
    const burbuja = document.createElement("span");
    burbuja.className = "reaccion-burbuja";
    burbuja.style.left = `${12 + Math.random() * 72}%`;
    burbuja.textContent = usuario ? `${emoji} ${usuario}` : emoji;
    elReaccionesFlotantes.appendChild(burbuja);
    setTimeout(() => burbuja.remove(), 1700);
  }

  function aplicarEstado(nuevo) {
    estado = nuevo;
    recibidoEn = Date.now();

    const oy = estado.oyentes || 0;
    elOyentes.textContent = oy === 1 ? "1 en la sala" : `${oy} en la sala`;
    if (elParticipantes) {
      const lista = estado.oyentes_lista || [];
      elParticipantes.innerHTML = "";
      for (const nombre of lista) {
        const sp = document.createElement("span");
        sp.className = "etiqueta";
        sp.textContent = nombre;
        elParticipantes.appendChild(sp);
      }
    }
    if (btnAutoPool) {
      const activo = Boolean(estado.auto_pool);
      btnAutoPool.classList.toggle("activa", activo);
      btnAutoPool.textContent = activo ? "Auto-pool: Sí" : "Auto-pool: No";
    }

    if (!estado.actual) {
      elVacio.hidden = false;
      elActual.hidden = true;
      if (elEcualizador) elEcualizador.hidden = true;
    } else {
      elVacio.hidden = true;
      elActual.hidden = false;
      if (elEcualizador) {
        elEcualizador.hidden = !estado.sonando;
      }
      const a = estado.actual;
      elTitulo.textContent = a.titulo;
      if (a.link_url) {
        elTitulo.href = a.link_url;
        elAbrirApp.href = a.link_url;
        elAbrirApp.hidden = false;
      } else {
        elTitulo.removeAttribute("href");
        elAbrirApp.hidden = true;
      }
      elArtista.textContent = a.artista || "";
      const partesMeta = [`Agregada por ${a.agregada_por}`];
      if (estado.actualizado_por) {
        partesMeta.push(`${estado.sonando ? "Sonando" : "En pausa"} · ${estado.actualizado_por}`);
      }
      elMeta.textContent = partesMeta.join(" · ");

      if (a.portada_url) {
        elPortada.src = a.portada_url;
        elPortada.hidden = false;
        elPortadaVacia.hidden = true;
      } else {
        elPortada.hidden = true;
        elPortadaVacia.hidden = false;
      }

      btnPlayPause.textContent = estado.sonando ? "Pausar" : "Reproducir";
      actualizarBarra();
    }

    const cola = estado.cola || [];
    elColaCount.textContent = String(cola.length);
    elColaVacia.hidden = cola.length > 0;
    renderLista(elCola, cola, true);

    const hist = estado.historial || [];
    elHistCard.hidden = hist.length === 0;
    renderLista(elHist, hist, false);

    sincronizarReproductor(false);
  }

  // ---- Eventos de UI ----

  btnPlayPause.addEventListener("click", () => {
    if (!estado) return;
    enviarControl({ accion: estado.sonando ? "pause" : "play" });
  });

  btnSiguiente.addEventListener("click", () => {
    enviarControl({ accion: "siguiente" });
  });

  if (btnAutoPool) {
    btnAutoPool.addEventListener("click", () => {
      enviarControl({ accion: "auto_pool" });
    });
  }

  document.querySelectorAll("[data-reaccion]").forEach((btn) => {
    btn.addEventListener("click", () => {
      postForm(`${base}/reaccion`, { emoji: btn.dataset.reaccion });
    });
  });

  btnActivarAudio.addEventListener("click", () => {
    audioDesbloqueado = true;
    btnActivarAudio.hidden = true;
    if (ytListo && ytPlayer && estado && estado.actual && estado.actual.youtube_id) {
      ytPlayer.seekTo(Math.floor(posicionVivaMS() / 1000), true);
      ytPlayer.playVideo();
    }
  });

  elBarra.addEventListener("input", () => {
    arrastrandoBarra = true;
    elTiempoActual.textContent = fmtTiempo(Number(elBarra.value));
  });

  elBarra.addEventListener("change", () => {
    arrastrandoBarra = false;
    enviarControl({ accion: "seek", posicion_ms: String(Math.round(Number(elBarra.value))) });
  });

  elModo.addEventListener("change", () => {
    localStorage.setItem("mp_jam_modo", elModo.value);
    ultimoSpotifyKey = "";
    elEmbedFallback.hidden = true;
    sincronizarReproductor(true);
  });

  if (elFormEmbed) {
    elFormEmbed.addEventListener("submit", async (e) => {
      e.preventDefault();
      if (!estado || !estado.actual) return;
      const enlace = elInputEmbed.value.trim();
      if (!enlace) return;
      const btn = elFormEmbed.querySelector("button[type=submit]");
      btn.disabled = true;
      try {
        const { data } = await postForm(`${base}/embed-alternativo`, {
          accion: "link",
          cancion_id: String(estado.actual.cancion_id),
          enlace,
        });
        if (!data.ok) {
          elFallbackMsg.textContent = data.error || "No se pudo cambiar el video.";
          return;
        }
        elInputEmbed.value = "";
        elEmbedFallback.hidden = true;
        mostrarAviso(data.mensaje || "Video actualizado.");
        if (data.estado) aplicarEstado(data.estado);
      } finally {
        btn.disabled = false;
      }
    });
  }

  if (btnBuscarEmbed) {
    btnBuscarEmbed.addEventListener("click", () => buscarVersionEmbebible(false));
  }

  elFormAgregar.addEventListener("submit", async (e) => {
    e.preventDefault();
    const enlace = elInputEnlace.value.trim();
    if (!enlace) return;
    const btn = elFormAgregar.querySelector("button[type=submit]");
    btn.disabled = true;
    mostrarError("");
    mostrarAviso("");
    try {
      const { data } = await postForm(`${base}/agregar`, { enlace });
      if (!data.ok) {
        mostrarError(data.error || "No se pudo agregar la canción.");
        return;
      }
      elInputEnlace.value = "";
      mostrarAviso(data.mensaje || "Canción agregada.");
      if (data.estado) aplicarEstado(data.estado);
    } finally {
      btn.disabled = false;
    }
  });

  btnCargarPool.addEventListener("click", async () => {
    btnCargarPool.disabled = true;
    mostrarError("");
    mostrarAviso("");
    try {
      const { data } = await postForm(`${base}/cargar-pool`, {});
      if (!data.ok) {
        mostrarError(data.error || "No se pudieron cargar canciones del pool.");
        return;
      }
      mostrarAviso(data.mensaje || "");
      if (data.estado) aplicarEstado(data.estado);
    } finally {
      btnCargarPool.disabled = false;
    }
  });

  // ---- Estado inicial y SSE ----

  try {
    aplicarEstado(JSON.parse(root.dataset.inicial || "{}"));
  } catch (_) {}

  const es = new EventSource(`${base}/eventos`);
  es.addEventListener("open", () => {
    if (elConexionTexto) elConexionTexto.textContent = "En vivo";
    if (elConexion) elConexion.classList.add("conectado");
  });
  es.addEventListener("estado", (ev) => {
    if (elConexionTexto) elConexionTexto.textContent = "En vivo";
    if (elConexion) elConexion.classList.add("conectado");
    try {
      aplicarEstado(JSON.parse(ev.data));
    } catch (_) {}
  });
  es.addEventListener("reaccion", (ev) => {
    try {
      const r = JSON.parse(ev.data);
      lanzarReaccionFlotante(r.emoji, r.usuario);
    } catch (_) {}
  });
  es.addEventListener("error", () => {
    if (elConexionTexto) elConexionTexto.textContent = "Reconectando…";
    if (elConexion) elConexion.classList.remove("conectado");
  });

  window.addEventListener("mp:jam-estado", (ev) => {
    if (ev.detail && ev.detail.mensaje) mostrarAviso(ev.detail.mensaje);
    if (ev.detail && ev.detail.estado) aplicarEstado(ev.detail.estado);
  });

  setInterval(actualizarBarra, 500);
})();
