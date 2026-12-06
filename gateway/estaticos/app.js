const estado = {
  usuario: sessionStorage.getItem("unichat.usuario") || "",
  sala: null,
  salas: [],
  ws: null,
  mensajes: [],
  vistos: new Set(),
  pagina: 1,
  total: 0,
  enLinea: [],
  escribiendo: new Map(),
  heartbeat: null,
  reconectar: false,
  ultimoTecleo: 0,
};

const $ = (id) => document.getElementById(id);

function escapar(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}

async function api(ruta, opciones = {}) {
  const res = await fetch(ruta, {
    ...opciones,
    headers: { "Content-Type": "application/json", ...(opciones.headers || {}) },
  });
  const texto = await res.text();
  let data = null;
  try { data = texto ? JSON.parse(texto) : null; } catch { data = { error: texto }; }
  if (!res.ok) {
    const error = new Error(data?.error || res.statusText);
    error.estado = res.status;
    error.data = data;
    throw error;
  }
  return { data, headers: res.headers };
}

function entrar(nombre) {
  estado.usuario = nombre;
  sessionStorage.setItem("unichat.usuario", nombre);
  $("acceso").hidden = true;
  $("app").hidden = false;
  $("quien").textContent = nombre;
  estado.reconectar = true;
  conectar();
  cargarSalas();
}

$("form-acceso").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const nombre = $("nombre").value.trim();
  $("aviso-acceso").textContent = "";
  try {
    const { data } = await api("/api/usuarios", { method: "POST", body: JSON.stringify({ nombre }) });
    entrar(data.nombre);
  } catch (error) {
    $("aviso-acceso").textContent = error.estado === 409
      ? "409: ese nombre ya está registrado."
      : (error.message || "No se pudo registrar");
  }
});

$("entrar").addEventListener("click", async () => {
  const nombre = $("nombre").value.trim();
  $("aviso-acceso").textContent = "";
  try {
    const { data } = await api("/api/usuarios/" + encodeURIComponent(nombre));
    entrar(data.nombre);
  } catch (error) {
    $("aviso-acceso").textContent = error.estado === 404
      ? "Ese usuario no existe. Regístrate primero."
      : (error.message || "No se pudo entrar");
  }
});

$("salir").addEventListener("click", () => {
  estado.reconectar = false;
  if (estado.ws) estado.ws.close();
  clearInterval(estado.heartbeat);
  sessionStorage.removeItem("unichat.usuario");
  location.reload();
});

function conectar() {
  if (estado.ws && (estado.ws.readyState === WebSocket.OPEN || estado.ws.readyState === WebSocket.CONNECTING)) return;
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const ws = new WebSocket(`${proto}//${location.host}/ws?usuario=${encodeURIComponent(estado.usuario)}`);
  estado.ws = ws;
  $("conexion").textContent = "Conectando…";

  ws.onopen = () => {
    clearInterval(estado.heartbeat);
    estado.heartbeat = setInterval(() => enviar({ tipo: "heartbeat" }), 10000);
    if (estado.sala) enviar({ tipo: "unirse", salaId: estado.sala.id });
  };
  ws.onclose = () => {
    $("conexion").textContent = estado.reconectar
      ? "Conexión perdida. Reconectando… la conversación sigue en Redis."
      : "Desconectado";
    clearInterval(estado.heartbeat);
    if (estado.reconectar) setTimeout(conectar, 800);
  };
  ws.onmessage = (ev) => {
    let msg;
    try { msg = JSON.parse(ev.data); } catch { return; }
    alEvento(msg);
  };
}

function enviar(obj) {
  if (estado.ws && estado.ws.readyState === WebSocket.OPEN) {
    estado.ws.send(JSON.stringify(obj));
  }
}

function alEvento(msg) {
  if (msg.tipo === "bienvenida" || msg.tipo === "unido") {
    const via = msg.gateway ? ` vía ${msg.gateway}` : "";
    $("conexion").textContent = `Conectado a ${msg.instancia}${via}`;
  }
  if (msg.tipo === "unido" && estado.sala && msg.salaId === estado.sala.id) {
    cargarHistorial(1, false);
  }
  if (msg.tipo === "mensaje") incorporar([msg], false);
  if (msg.tipo === "presencia") {
    estado.enLinea = msg.usuarios || [];
    pintarEnLinea();
  }
  if (msg.tipo === "escribiendo") actualizarEscribiendo(msg);
  if (msg.tipo === "error") $("escribiendo").textContent = msg.texto;
}

function incorporar(lista, alPrincipio) {
  const nuevos = [];
  const sala = estado.sala && estado.sala.id;
  for (const m of lista) {
    if (sala && m.salaId && m.salaId !== sala) continue;
    if (!m.eventId || estado.vistos.has(m.eventId)) continue;
    estado.vistos.add(m.eventId);
    nuevos.push(m);
  }
  if (!nuevos.length) return;
  estado.mensajes = alPrincipio ? nuevos.concat(estado.mensajes) : estado.mensajes.concat(nuevos);
  pintarMensajes();
}

function pintarMensajes() {
  const caja = $("mensajes");
  const alFinal = caja.scrollHeight - caja.scrollTop - caja.clientHeight < 80;
  caja.innerHTML = estado.mensajes.map((m) => {
    const mia = m.usuario === estado.usuario ? " mia" : "";
    const hora = m.fecha ? new Date(m.fecha).toLocaleTimeString() : "";
    return `<article class="burbuja${mia}">
      <strong>${escapar(m.usuario)}</strong>
      <span>${escapar(m.texto)}</span>
      <div class="instancia">${escapar(hora)} · ${escapar(m.instancia || "")}</div>
    </article>`;
  }).join("");
  if (alFinal) caja.scrollTop = caja.scrollHeight;
  $("anteriores").hidden = !estado.sala || estado.mensajes.length >= estado.total;
}

function pintarEnLinea() {
  $("en-linea").innerHTML = estado.enLinea.map((u) =>
    `<li><strong>${escapar(u.nombre)}</strong><div class="meta">${escapar(u.instancia)}</div></li>`
  ).join("") || `<li class="meta">Nadie en línea</li>`;
}

function actualizarEscribiendo(msg) {
  if (!estado.sala || msg.salaId !== estado.sala.id || msg.usuario === estado.usuario) return;
  const previo = estado.escribiendo.get(msg.usuario);
  if (previo) clearTimeout(previo.timer);
  if (!msg.activo) {
    estado.escribiendo.delete(msg.usuario);
  } else {
    const timer = setTimeout(() => {
      estado.escribiendo.delete(msg.usuario);
      pintarEscribiendo();
    }, 3200);
    estado.escribiendo.set(msg.usuario, { timer });
  }
  pintarEscribiendo();
}

function pintarEscribiendo() {
  const nombres = [...estado.escribiendo.keys()];
  $("escribiendo").textContent = nombres.length
    ? nombres.join(", ") + (nombres.length === 1 ? " está escribiendo…" : " están escribiendo…")
    : "";
}

async function cargarSalas() {
  const { data } = await api("/api/salas?usuario=" + encodeURIComponent(estado.usuario));
  estado.salas = data;
  pintarSalas();
}

function pintarSalas() {
  $("salas").innerHTML = estado.salas.map((s) => {
    const activa = estado.sala && estado.sala.id === s.id ? " activa" : "";
    return `<li class="${activa.trim()}"><button class="sala" type="button" data-id="${s.id}">
      <strong>${escapar(s.nombre)}</strong>
      <div class="meta">${s.miembros} miembro(s)${s.unido ? " · unido" : ""}${s.notificar ? " · Telegram" : ""}</div>
    </button></li>`;
  }).join("") || `<li class="meta">Todavía no hay salas.</li>`;
}

$("salas").addEventListener("click", (ev) => {
  const boton = ev.target.closest("button[data-id]");
  if (!boton) return;
  abrirSala(Number(boton.dataset.id));
});

async function abrirSala(id) {
  let sala = estado.salas.find((s) => s.id === id);
  if (!sala) return;
  if (!sala.unido) {
    const { data } = await api(`/api/salas/${id}/miembros`, {
      method: "POST",
      body: JSON.stringify({ usuario: estado.usuario }),
    });
    sala = { ...sala, unido: true, notificar: data.notificar, miembros: data.miembros };
  }
  estado.sala = sala;
  estado.mensajes = [];
  estado.vistos.clear();
  estado.pagina = 1;
  estado.total = 0;
  estado.escribiendo.forEach((v) => clearTimeout(v.timer));
  estado.escribiendo.clear();
  pintarEscribiendo();
  $("titulo-sala").textContent = sala.nombre;
  $("notificar").checked = !!sala.notificar;
  $("texto").disabled = false;
  $("enviar").disabled = false;
  pintarSalas();
  pintarMensajes();
  enviar({ tipo: "unirse", salaId: sala.id });
  await cargarHistorial(1, false);
}

async function cargarHistorial(pagina, anteponer) {
  if (!estado.sala) return;
  const { data } = await api(`/api/historial/salas/${estado.sala.id}?pagina=${pagina}&tamano=50`);
  estado.total = data.total;
  estado.pagina = data.pagina;
  incorporar(data.mensajes || [], anteponer);
  pintarMensajes();
}

$("anteriores").addEventListener("click", () => cargarHistorial(estado.pagina + 1, true));

$("form-sala").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const nombre = $("nombre-sala").value.trim();
  try {
    const { data } = await api("/api/salas", {
      method: "POST",
      body: JSON.stringify({ nombre, creador: estado.usuario }),
    });
    $("nombre-sala").value = "";
    await cargarSalas();
    abrirSala(data.id);
  } catch (error) {
    $("escribiendo").textContent = error.message;
  }
});

$("notificar").addEventListener("change", async () => {
  if (!estado.sala) return;
  const notificar = $("notificar").checked;
  try {
    await api(`/api/salas/${estado.sala.id}/notificacion`, {
      method: "PATCH",
      body: JSON.stringify({ notificar }),
    });
    estado.sala.notificar = notificar;
    await cargarSalas();
  } catch (error) {
    $("notificar").checked = !notificar;
    $("escribiendo").textContent = error.message;
  }
});

$("form-mensaje").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const texto = $("texto").value.trim();
  if (!texto || !estado.sala) return;
  enviar({ tipo: "mensaje", salaId: estado.sala.id, texto });
  $("texto").value = "";
});

$("texto").addEventListener("input", () => {
  if (!estado.sala) return;
  const ahora = Date.now();
  if (ahora - estado.ultimoTecleo < 1000) return;
  estado.ultimoTecleo = ahora;
  enviar({ tipo: "escribiendo", salaId: estado.sala.id });
});

$("probar-balanceo").addEventListener("click", async () => {
  const filas = [];
  for (let i = 0; i < 8; i++) {
    const res = await fetch("/api/usuarios/instancia");
    const data = await res.json();
    filas.push(`${res.headers.get("X-Gateway") || "?"}  →  ${data.instancia}`);
  }
  $("balanceo").textContent = filas.join("\n");
});

if (estado.usuario) {
  $("nombre").value = estado.usuario;
  entrar(estado.usuario);
}
