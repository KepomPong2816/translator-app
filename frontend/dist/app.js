const STORAGE_KEY = "screen_translator_settings_v1";

const el = {
  overlayShell: document.getElementById("overlay-shell"),
  statusDot: document.getElementById("status-dot"),
  statusText: document.getElementById("status-text"),
  lockPill: document.getElementById("lock-pill"),
  toggleBtn: document.getElementById("toggle-btn"),
  selectAreaBtn: document.getElementById("select-area-btn"),
  lockBtn: document.getElementById("lock-btn"),
  settingsBtn: document.getElementById("settings-btn"),
  closeBtn: document.getElementById("close-btn"),
  settingsPanel: document.getElementById("settings-panel"),
  baseUrl: document.getElementById("base-url"),
  loginEmail: document.getElementById("login-email"),
  loginPassword: document.getElementById("login-password"),
  loginBtn: document.getElementById("login-btn"),
  logoutBtn: document.getElementById("logout-btn"),
  apiToken: document.getElementById("api-token"),
  targetLang: document.getElementById("target-lang"),
  intervalMs: document.getElementById("interval-ms"),
  regionX: document.getElementById("region-x"),
  regionY: document.getElementById("region-y"),
  regionW: document.getElementById("region-w"),
  regionH: document.getElementById("region-h"),
  cacheBadge: document.getElementById("cache-badge"),
  originalText: document.getElementById("original-text"),
  translatedText: document.getElementById("translated-text"),
  regionSelector: document.getElementById("region-selector"),
  selectionBox: document.getElementById("selection-box"),
  selectionSize: document.getElementById("selection-size"),
};

let running = false;
let selecting = false;
let virtualOrigin = { x: 0, y: 0 };
let dragStart = null;

function loadSettings() {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return;
    const saved = JSON.parse(raw);
    el.baseUrl.value = saved.base_url ?? "http://127.0.0.1:8000";
    el.loginEmail.value = saved.email ?? "demo@example.com";
    el.apiToken.value = saved.token ?? "";
    el.targetLang.value = saved.target_lang ?? "id";
    el.intervalMs.value = saved.interval_ms ?? 350;
    el.regionX.value = saved.region?.x ?? 100;
    el.regionY.value = saved.region?.y ?? 600;
    el.regionW.value = saved.region?.width ?? 800;
    el.regionH.value = saved.region?.height ?? 180;
  } catch (_) {
    // Ignore malformed local storage
  }
  syncAuthUI();
}

function readRequest() {
  const req = {
    base_url: el.baseUrl.value.trim() || "http://127.0.0.1:8000",
    email: el.loginEmail.value.trim() || "demo@example.com",
    token: el.apiToken.value.trim(),
    target_lang: el.targetLang.value.trim() || "id",
    source_lang: "",
    interval_ms: parseInt(el.intervalMs.value, 10) || 350,
    region: {
      x: parseInt(el.regionX.value, 10) || 0,
      y: parseInt(el.regionY.value, 10) || 0,
      width: parseInt(el.regionW.value, 10) || 800,
      height: parseInt(el.regionH.value, 10) || 180,
    },
  };
  localStorage.setItem(STORAGE_KEY, JSON.stringify(req));
  return req;
}

function syncAuthUI() {
  const hasToken = el.apiToken.value.trim() !== "";
  el.logoutBtn.classList.toggle("hidden", !hasToken);
}

function setStatus(state, message) {
  el.statusDot.className = `status-dot ${state || "idle"}`;
  el.statusText.textContent = message || state || "Idle";
}

function setClickThroughUI(enabled) {
  el.overlayShell.classList.toggle("click-through", !!enabled);
  el.lockPill.classList.toggle("hidden", !enabled);
  el.lockBtn.textContent = enabled ? "Unlock" : "Lock";
}

el.settingsBtn.addEventListener("click", () => {
  el.settingsPanel.classList.toggle("hidden");
});

el.closeBtn.addEventListener("click", () => {
  window.runtime?.Quit?.();
});

el.loginBtn.addEventListener("click", async () => {
  const app = window.go?.main?.App;
  if (!app) {
    setStatus("error", "Wails runtime unavailable");
    return;
  }
  try {
    setStatus("running", "Signing in...");
    const res = await app.Login({
      base_url: el.baseUrl.value.trim() || "http://127.0.0.1:8000",
      email: el.loginEmail.value.trim(),
      password: el.loginPassword.value,
    });
    el.apiToken.value = res.token || "";
    readRequest();
    syncAuthUI();
    setStatus("idle", `Signed in as ${res.user?.email || el.loginEmail.value.trim()}`);
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.logoutBtn.addEventListener("click", async () => {
  const app = window.go?.main?.App;
  const baseUrl = el.baseUrl.value.trim() || "http://127.0.0.1:8000";
  const token = el.apiToken.value.trim();

  if (app?.Logout) {
    try {
      await app.Logout({ base_url: baseUrl, token });
    } catch (_) {
      // Allow local sign-out even if the backend is currently offline.
    }
  }

  running = false;
  el.toggleBtn.textContent = "Start";
  el.apiToken.value = "";
  readRequest();
  syncAuthUI();
  setStatus("idle", "Signed out");
});

el.lockBtn.addEventListener("click", async () => {
  const app = window.go?.main?.App;
  if (!app) return;
  try {
    await app.SetClickThrough(true);
  } catch (err) {
    setStatus("error", String(err));
  }
});

async function finishRegionSelection(cancelled) {
  if (!selecting) return;
  selecting = false;
  dragStart = null;
  el.selectionBox.classList.add("hidden");
  el.regionSelector.classList.add("hidden");
  el.overlayShell.classList.remove("hidden");

  const app = window.go?.main?.App;
  if (app) {
    try {
      await app.EndRegionSelect();
    } catch (err) {
      setStatus("error", String(err));
    }
  }
  if (cancelled) {
    setStatus("idle", "Region selection cancelled");
  }
}

el.selectAreaBtn.addEventListener("click", async () => {
  const app = window.go?.main?.App;
  if (!app) {
    setStatus("error", "Wails runtime unavailable");
    return;
  }
  try {
    const bounds = await app.BeginRegionSelect();
    virtualOrigin = { x: bounds.x || 0, y: bounds.y || 0 };
    selecting = true;
    el.overlayShell.classList.add("hidden");
    el.selectionBox.classList.add("hidden");
    el.regionSelector.classList.remove("hidden");
    el.regionSelector.focus();
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.regionSelector.addEventListener("mousedown", (e) => {
  if (!selecting || e.button !== 0) return;
  dragStart = { x: e.clientX, y: e.clientY };
  el.selectionBox.style.left = `${e.clientX}px`;
  el.selectionBox.style.top = `${e.clientY}px`;
  el.selectionBox.style.width = "0px";
  el.selectionBox.style.height = "0px";
  el.selectionBox.classList.remove("hidden");
});

el.regionSelector.addEventListener("mousemove", (e) => {
  if (!selecting || !dragStart) return;
  const left = Math.min(dragStart.x, e.clientX);
  const top = Math.min(dragStart.y, e.clientY);
  const width = Math.abs(e.clientX - dragStart.x);
  const height = Math.abs(e.clientY - dragStart.y);
  el.selectionBox.style.left = `${left}px`;
  el.selectionBox.style.top = `${top}px`;
  el.selectionBox.style.width = `${width}px`;
  el.selectionBox.style.height = `${height}px`;
  const dpr = window.devicePixelRatio || 1;
  el.selectionSize.textContent = `${Math.round(width * dpr)} × ${Math.round(height * dpr)}`;
});

el.regionSelector.addEventListener("mouseup", async (e) => {
  if (!selecting || !dragStart) return;
  const left = Math.min(dragStart.x, e.clientX);
  const top = Math.min(dragStart.y, e.clientY);
  const cssW = Math.abs(e.clientX - dragStart.x);
  const cssH = Math.abs(e.clientY - dragStart.y);

  if (cssW < 12 || cssH < 12) {
    await finishRegionSelection(true);
    return;
  }

  const dpr = window.devicePixelRatio || 1;
  const x = virtualOrigin.x + Math.round(left * dpr);
  const y = virtualOrigin.y + Math.round(top * dpr);
  const width = Math.round(cssW * dpr);
  const height = Math.round(cssH * dpr);

  el.regionX.value = String(x);
  el.regionY.value = String(y);
  el.regionW.value = String(width);
  el.regionH.value = String(height);
  readRequest();

  await finishRegionSelection(false);
  setStatus("idle", `Region set: ${width}×${height} at (${x}, ${y})`);
});

window.addEventListener("keydown", async (e) => {
  if (selecting && e.key === "Escape") {
    e.preventDefault();
    await finishRegionSelection(true);
  }
});

el.toggleBtn.addEventListener("click", async () => {
  const app = window.go?.main?.App;
  if (!app) {
    setStatus("error", "Wails runtime unavailable");
    return;
  }

  if (!running) {
    const req = readRequest();
    try {
      await app.Start(req);
      running = true;
      el.toggleBtn.textContent = "Stop";
      el.settingsPanel.classList.add("hidden");
    } catch (err) {
      setStatus("error", String(err));
    }
  } else {
    try {
      await app.Stop();
    } finally {
      running = false;
      el.toggleBtn.textContent = "Start";
      setStatus("idle", "Stopped");
    }
  }
});

if (window.runtime?.EventsOn) {
  window.runtime.EventsOn("translation:update", (update) => {
    if (!update) return;
    el.originalText.textContent = update.original_text || "";
    el.translatedText.textContent = update.translated_text || "";
    el.cacheBadge.classList.toggle("hidden", !update.cached);
  });

  window.runtime.EventsOn("translation:status", (status) => {
    if (!status) return;
    setStatus(status.state, status.message);
    if (status.state === "idle") {
      running = false;
      el.toggleBtn.textContent = "Start";
    }
  });

  window.runtime.EventsOn("overlay:clickthrough", (payload) => {
    setClickThroughUI(!!payload?.enabled);
  });
}

loadSettings();
if (!el.baseUrl.value) el.baseUrl.value = "http://127.0.0.1:8000";
