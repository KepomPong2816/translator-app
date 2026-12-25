const STORAGE_KEY = "screen_translator_prefs_v2";
const LEGACY_STORAGE_KEY = "screen_translator_settings_v1";

const el = {
  overlayShell: document.getElementById("overlay-shell"),
  statusDot: document.getElementById("status-dot"),
  statusText: document.getElementById("status-text"),
  quotaPill: document.getElementById("quota-pill"),
  lockPill: document.getElementById("lock-pill"),
  toggleBtn: document.getElementById("toggle-btn"),
  selectAreaBtn: document.getElementById("select-area-btn"),
  lockBtn: document.getElementById("lock-btn"),
  settingsBtn: document.getElementById("settings-btn"),
  closeBtn: document.getElementById("close-btn"),
  settingsPanel: document.getElementById("settings-panel"),
  tabBtns: Array.from(document.querySelectorAll(".tab-btn")),
  tabPanes: {
    account: document.getElementById("tab-account"),
    ocr: document.getElementById("tab-ocr"),
    appearance: document.getElementById("tab-appearance"),
  },
  baseUrl: document.getElementById("base-url"),
  signedOutBox: document.getElementById("signed-out-box"),
  modeLoginBtn: document.getElementById("mode-login-btn"),
  modeRegisterBtn: document.getElementById("mode-register-btn"),
  registerNameWrap: document.getElementById("register-name-wrap"),
  authName: document.getElementById("auth-name"),
  authEmail: document.getElementById("auth-email"),
  authPassword: document.getElementById("auth-password"),
  authSubmitBtn: document.getElementById("auth-submit-btn"),
  signedInBox: document.getElementById("signed-in-box"),
  accountName: document.getElementById("account-name"),
  accountEmail: document.getElementById("account-email"),
  accountPlanBadge: document.getElementById("account-plan-badge"),
  accountExpiry: document.getElementById("account-expiry"),
  accountReqStat: document.getElementById("account-req-stat"),
  accountCharStat: document.getElementById("account-char-stat"),
  refreshAccountBtn: document.getElementById("refresh-account-btn"),
  logoutBtn: document.getElementById("logout-btn"),
  licenseCode: document.getElementById("license-code"),
  redeemBtn: document.getElementById("redeem-btn"),
  appVersion: document.getElementById("app-version"),
  updateStatus: document.getElementById("update-status"),
  checkUpdateBtn: document.getElementById("check-update-btn"),
  downloadUpdateBtn: document.getElementById("download-update-btn"),
  ocrLang: document.getElementById("ocr-lang"),
  sourceLang: document.getElementById("source-lang"),
  targetLang: document.getElementById("target-lang"),
  intervalMs: document.getElementById("interval-ms"),
  debounceMs: document.getElementById("debounce-ms"),
  preprocessOcr: document.getElementById("preprocess-ocr"),
  regionX: document.getElementById("region-x"),
  regionY: document.getElementById("region-y"),
  regionW: document.getElementById("region-w"),
  regionH: document.getElementById("region-h"),
  fontSize: document.getElementById("font-size"),
  fontSizeVal: document.getElementById("font-size-val"),
  bgOpacity: document.getElementById("bg-opacity"),
  opacityVal: document.getElementById("opacity-val"),
  showOriginal: document.getElementById("show-original"),
  subtitleMeta: document.getElementById("subtitle-meta"),
  cacheBadge: document.getElementById("cache-badge"),
  originalText: document.getElementById("original-text"),
  translatedText: document.getElementById("translated-text"),
  regionSelector: document.getElementById("region-selector"),
  selectionBox: document.getElementById("selection-box"),
  selectionSize: document.getElementById("selection-size"),
};

let running = false;
let selecting = false;
let authMode = "login";
let defaultBackendURL = "http://127.0.0.1:8000";
let pendingDownloadURL = "";
let savedOCRLang = "";
let virtualOrigin = { x: 0, y: 0 };
let dragStart = null;

function appBridge() {
  return window.go?.main?.App;
}

function formatNumber(n) {
  return Number(n || 0).toLocaleString();
}

function applyAppearance() {
  const size = Math.min(32, Math.max(12, parseInt(el.fontSize.value, 10) || 18));
  const opacityPct = Math.min(95, Math.max(20, parseInt(el.bgOpacity.value, 10) || 78));
  el.fontSizeVal.textContent = `${size}px`;
  el.opacityVal.textContent = `${opacityPct}%`;
  document.documentElement.style.setProperty("--subtitle-font-size", `${size}px`);
  document.documentElement.style.setProperty("--overlay-bg-alpha", (opacityPct / 100).toFixed(2));
  el.originalText.classList.toggle("hidden", !el.showOriginal.checked);
}

function readPrefs() {
  return {
    base_url: el.baseUrl.value.trim(),
    email: el.authEmail.value.trim(),
    ocr_lang: el.ocrLang.value,
    source_lang: el.sourceLang.value,
    target_lang: el.targetLang.value.trim() || "id",
    interval_ms: parseInt(el.intervalMs.value, 10) || 350,
    debounce_ms: Math.max(0, parseInt(el.debounceMs.value, 10) || 0),
    preprocess: !!el.preprocessOcr.checked,
    region: {
      x: parseInt(el.regionX.value, 10) || 0,
      y: parseInt(el.regionY.value, 10) || 0,
      width: parseInt(el.regionW.value, 10) || 800,
      height: parseInt(el.regionH.value, 10) || 180,
    },
    font_size: parseInt(el.fontSize.value, 10) || 18,
    bg_opacity: parseInt(el.bgOpacity.value, 10) || 78,
    show_original: !!el.showOriginal.checked,
  };
}

// Persists only non-sensitive UI preferences. Bearer tokens and passwords are never saved here.
function savePrefs() {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(readPrefs()));
  } catch (_) {
    // Ignore storage quota errors
  }
}

function loadPrefs() {
  try {
    let raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) {
      const legacyRaw = localStorage.getItem(LEGACY_STORAGE_KEY);
      if (legacyRaw) {
        const legacy = JSON.parse(legacyRaw);
        const migrated = {
          base_url: legacy.base_url || "",
          email: legacy.email || "",
          target_lang: legacy.target_lang || "id",
          interval_ms: legacy.interval_ms || 350,
          region: legacy.region || { x: 100, y: 600, width: 800, height: 180 },
        };
        localStorage.setItem(STORAGE_KEY, JSON.stringify(migrated));
        localStorage.removeItem(LEGACY_STORAGE_KEY);
        raw = JSON.stringify(migrated);
      }
    }
    if (raw) {
      const saved = JSON.parse(raw);
      if (saved.base_url) el.baseUrl.value = saved.base_url;
      if (saved.email) el.authEmail.value = saved.email;
      savedOCRLang = saved.ocr_lang || "";
      el.sourceLang.value = saved.source_lang || "";
      el.targetLang.value = saved.target_lang || "id";
      el.intervalMs.value = saved.interval_ms ?? 350;
      el.debounceMs.value = saved.debounce_ms ?? 300;
      el.preprocessOcr.checked = saved.preprocess !== false;
      el.regionX.value = saved.region?.x ?? 100;
      el.regionY.value = saved.region?.y ?? 600;
      el.regionW.value = saved.region?.width ?? 800;
      el.regionH.value = saved.region?.height ?? 180;
      el.fontSize.value = saved.font_size ?? 18;
      el.bgOpacity.value = saved.bg_opacity ?? 78;
      el.showOriginal.checked = saved.show_original !== false;
    }
  } catch (_) {
    // Ignore malformed localStorage
  }
  applyAppearance();
}

function readStartRequest() {
  const prefs = readPrefs();
  savePrefs();
  return {
    base_url: prefs.base_url || defaultBackendURL,
    target_lang: prefs.target_lang,
    source_lang: prefs.source_lang,
    ocr_lang: prefs.ocr_lang,
    preprocess: prefs.preprocess,
    debounce_ms: prefs.debounce_ms,
    interval_ms: prefs.interval_ms,
    region: prefs.region,
  };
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

function setAuthMode(mode) {
  authMode = mode === "register" ? "register" : "login";
  const isReg = authMode === "register";
  el.modeLoginBtn.classList.toggle("active", !isReg);
  el.modeRegisterBtn.classList.toggle("active", isReg);
  el.registerNameWrap.classList.toggle("hidden", !isReg);
  el.authSubmitBtn.textContent = isReg ? "Create Account" : "Sign In";
}

function updateUsageUI(usage) {
  if (!usage) {
    el.quotaPill.classList.add("hidden");
    return;
  }
  const plan = (usage.plan || "free").toLowerCase();
  const planLabel = plan.toUpperCase();
  const used = usage.requests_used ?? 0;
  const limit = usage.requests_limit ?? 0;

  el.quotaPill.textContent = `${planLabel} ${formatNumber(used)}/${formatNumber(limit)}`;
  el.quotaPill.className = `quota-pill ${plan === "pro" ? "pro" : "free"}`;

  el.accountPlanBadge.textContent = planLabel;
  el.accountPlanBadge.className = `quota-pill ${plan === "pro" ? "pro" : "free"}`;
  el.accountReqStat.textContent = `Requests: ${formatNumber(used)} / ${formatNumber(limit)}`;
  el.accountCharStat.textContent = `Chars: ${formatNumber(usage.characters_used)} / ${formatNumber(usage.characters_limit)}`;

  if (usage.plan_expires_at && plan === "pro") {
    const dt = new Date(usage.plan_expires_at);
    el.accountExpiry.textContent = `Expires: ${isNaN(dt.getTime()) ? usage.plan_expires_at : dt.toLocaleDateString()}`;
    el.accountExpiry.classList.remove("hidden");
  } else {
    el.accountExpiry.classList.add("hidden");
  }
}

function updateAuthUI(session) {
  if (!session || !session.authenticated) {
    el.signedOutBox.classList.remove("hidden");
    el.signedInBox.classList.add("hidden");
    el.quotaPill.classList.add("hidden");
    if (session?.base_url && !el.baseUrl.value.trim()) {
      el.baseUrl.value = session.base_url;
    }
    return;
  }

  el.signedOutBox.classList.add("hidden");
  el.signedInBox.classList.remove("hidden");
  if (session.base_url) {
    el.baseUrl.value = session.base_url;
  }
  if (session.user) {
    el.accountName.textContent = session.user.name || "Account";
    el.accountEmail.textContent = session.user.email || "";
  } else if (session.offline) {
    el.accountName.textContent = "Saved Session";
    el.accountEmail.textContent = "(offline)";
  }
  if (session.usage) {
    updateUsageUI(session.usage);
  }
}

function switchTab(name) {
  for (const btn of el.tabBtns) {
    btn.classList.toggle("active", btn.dataset.tab === name);
  }
  for (const [key, pane] of Object.entries(el.tabPanes)) {
    pane.classList.toggle("hidden", key !== name);
  }
}

async function startCapture() {
  const app = appBridge();
  if (!app) {
    setStatus("error", "Wails runtime unavailable");
    return;
  }
  const req = readStartRequest();
  try {
    await app.Start(req);
    running = true;
    el.toggleBtn.textContent = "Stop";
    el.settingsPanel.classList.add("hidden");
  } catch (err) {
    setStatus("error", String(err));
    if (String(err).toLowerCase().includes("sign in")) {
      el.settingsPanel.classList.remove("hidden");
      switchTab("account");
    }
  }
}

async function stopCapture() {
  const app = appBridge();
  try {
    if (app) await app.Stop();
  } finally {
    running = false;
    el.toggleBtn.textContent = "Start";
    setStatus("idle", "Stopped");
  }
}

async function finishRegionSelection(cancelled) {
  if (!selecting) return;
  selecting = false;
  dragStart = null;
  el.selectionBox.classList.add("hidden");
  el.regionSelector.classList.add("hidden");
  el.overlayShell.classList.remove("hidden");

  const app = appBridge();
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

el.tabBtns.forEach((btn) => {
  btn.addEventListener("click", () => switchTab(btn.dataset.tab));
});

el.modeLoginBtn.addEventListener("click", () => setAuthMode("login"));
el.modeRegisterBtn.addEventListener("click", () => setAuthMode("register"));

el.settingsBtn.addEventListener("click", () => {
  el.settingsPanel.classList.toggle("hidden");
});

el.closeBtn.addEventListener("click", () => {
  window.runtime?.Quit?.();
});

el.authSubmitBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app) {
    setStatus("error", "Wails runtime unavailable");
    return;
  }
  const baseUrl = el.baseUrl.value.trim() || defaultBackendURL;
  const email = el.authEmail.value.trim();
  const password = el.authPassword.value;
  try {
    let session;
    if (authMode === "register") {
      setStatus("running", "Creating account...");
      session = await app.Register({
        base_url: baseUrl,
        name: el.authName.value.trim(),
        email,
        password,
      });
    } else {
      setStatus("running", "Signing in...");
      session = await app.Login({
        base_url: baseUrl,
        email,
        password,
      });
    }
    el.authPassword.value = "";
    savePrefs();
    updateAuthUI(session);
    setStatus("idle", `Signed in as ${session.user?.email || email}`);
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.refreshAccountBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app?.RefreshAccount) return;
  try {
    const session = await app.RefreshAccount();
    updateAuthUI(session);
    setStatus("idle", "Account refreshed");
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.redeemBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app?.RedeemLicense) return;
  const code = el.licenseCode.value.trim();
  if (!code) {
    setStatus("error", "Enter a license key first");
    return;
  }
  try {
    setStatus("running", "Redeeming license...");
    const res = await app.RedeemLicense(code);
    el.licenseCode.value = "";
    updateUsageUI(res.usage);
    setStatus("idle", `Upgraded to ${(res.plan || "pro").toUpperCase()}!`);
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.logoutBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (app?.Logout) {
    try {
      await app.Logout();
    } catch (_) {
      // Clear local UI even if backend is offline.
    }
  }
  running = false;
  el.toggleBtn.textContent = "Start";
  updateAuthUI({ authenticated: false, base_url: el.baseUrl.value.trim() || defaultBackendURL });
  setStatus("idle", "Signed out");
});

el.checkUpdateBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app?.CheckForUpdate) return;
  const baseUrl = el.baseUrl.value.trim() || defaultBackendURL;
  el.updateStatus.textContent = "Checking...";
  el.downloadUpdateBtn.classList.add("hidden");
  pendingDownloadURL = "";
  try {
    const res = await app.CheckForUpdate(baseUrl);
    if (res.update_available) {
      el.updateStatus.textContent = `Update available: v${res.latest_version}`;
      if (res.download_url) {
        pendingDownloadURL = res.download_url;
        el.downloadUpdateBtn.classList.remove("hidden");
      }
    } else {
      el.updateStatus.textContent = "Up to date";
    }
  } catch (err) {
    el.updateStatus.textContent = "Check failed";
    setStatus("error", String(err));
  }
});

el.downloadUpdateBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app?.OpenExternalURL || !pendingDownloadURL) return;
  try {
    await app.OpenExternalURL(pendingDownloadURL);
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.lockBtn.addEventListener("click", async () => {
  const app = appBridge();
  if (!app) return;
  try {
    await app.ToggleClickThrough();
  } catch (err) {
    setStatus("error", String(err));
  }
});

el.selectAreaBtn.addEventListener("click", async () => {
  const app = appBridge();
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
  savePrefs();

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
  if (!running) {
    await startCapture();
  } else {
    await stopCapture();
  }
});

[el.fontSize, el.bgOpacity].forEach((input) => {
  input.addEventListener("input", () => {
    applyAppearance();
    savePrefs();
  });
});

el.showOriginal.addEventListener("change", () => {
  applyAppearance();
  savePrefs();
});

[
  el.baseUrl,
  el.ocrLang,
  el.sourceLang,
  el.targetLang,
  el.intervalMs,
  el.debounceMs,
  el.preprocessOcr,
  el.regionX,
  el.regionY,
  el.regionW,
  el.regionH,
].forEach((input) => {
  input.addEventListener("change", savePrefs);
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

  window.runtime.EventsOn("account:usage", (usage) => {
    if (usage) updateUsageUI(usage);
  });

  window.runtime.EventsOn("overlay:start-requested", async () => {
    if (selecting || running) return;
    await startCapture();
  });
}

async function init() {
  loadPrefs();
  const app = appBridge();
  if (!app) {
    if (!el.baseUrl.value) el.baseUrl.value = defaultBackendURL;
    return;
  }

  try {
    if (app.GetAppInfo) {
      const info = await app.GetAppInfo();
      if (info?.version) {
        el.appVersion.textContent = `v${info.version}`;
      }
      if (info?.default_backend_url) {
        defaultBackendURL = info.default_backend_url;
      }
      if (Array.isArray(info?.ocr_languages)) {
        for (const lang of info.ocr_languages) {
          const opt = document.createElement("option");
          opt.value = lang.tag;
          opt.textContent = `${lang.display_name} (${lang.tag})`;
          el.ocrLang.appendChild(opt);
        }
      }
      el.ocrLang.value = savedOCRLang;
    }
  } catch (_) {
    // Keep defaults if app info fails
  }

  if (!el.baseUrl.value.trim()) {
    el.baseUrl.value = defaultBackendURL;
  }

  try {
    if (app.LoadAuth) {
      const session = await app.LoadAuth();
      updateAuthUI(session);
      if (session?.message) {
        setStatus(session.offline ? "offline" : "idle", session.message);
      }
    }
  } catch (_) {
    updateAuthUI({ authenticated: false, base_url: el.baseUrl.value.trim() || defaultBackendURL });
  }
}

init();
